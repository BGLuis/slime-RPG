package tui

import (
	"context"
	"errors"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/BGLuis/slime-rpg/pkg/validator"
	tea "github.com/charmbracelet/bubbletea"
)

// providerIDs acompanha Model.providers; o último item é o modo só-memória, sem provedor.
var providerIDs = []string{"google", "deepl", "ollama", ""}

// providerHints são as chaves i18n da dica de cada provedor, na mesma ordem de providerIDs.
var providerHints = []string{"ui_hint_google", "ui_hint_deepl", "ui_hint_ollama", "tui_hint_memory"}

type (
	ProviderFactory = session.ProviderFactory
	ProviderParams  = session.ProviderParams
	MemoryOpener    = session.MemoryOpener

	// Healer verifica o jogo e desfaz os trechos que o quebram; ver validator.Heal.
	Healer = func(ctx context.Context, gameDir string, opts validator.Options, candidateFiles []string, logFn func(string)) (*validator.HealResult, error)
)

// Option personaliza as dependências do Model (os testes injetam provedor falso).
type Option func(*Model)

func WithProviderFactory(f ProviderFactory) Option { return func(m *Model) { m.newProvider = f } }

func WithMemoryOpener(f MemoryOpener) Option { return func(m *Model) { m.openMemory = f } }

func WithHealer(f Healer) Option { return func(m *Model) { m.heal = f } }

// SignalFilter faz SIGINT e SIGTERM valerem um ctrl+c. Sem ele o Bubble Tea
// encerra sem passar pelo Update, no meio de uma troca de arquivos do jogo.
func SignalFilter(model tea.Model, msg tea.Msg) tea.Msg {
	switch msg.(type) {
	case tea.QuitMsg, tea.InterruptMsg:
		if m, ok := model.(*Model); ok && !m.quitting {
			return tea.KeyMsg{Type: tea.KeyCtrlC}
		}
	}
	return msg
}

type eventMsg struct {
	ch  <-chan event.Envelope
	env event.Envelope
}

type runDoneMsg struct {
	job *job.Job
	err error
}

// correctionsMsg traz o resultado de uma gravação das correções no jogo.
type correctionsMsg struct {
	files int
	err   error
}

// checkDoneMsg traz o resultado da verificação pedida na tela de resultado.
type checkDoneMsg struct {
	job *job.Job
	res *validator.HealResult
	err error
}

func (m *Model) memoryOnly() bool { return m.selectedProvider == len(providerIDs)-1 }

// extractorOptions repassa só os campos do extrator preenchidos (a chave do DeepL fica de fora).
func (m *Model) extractorOptions() map[string]string {
	if m.detectedGame == nil {
		return nil
	}
	opts := map[string]string{}
	for _, f := range job.ExtractorSchema(string(m.detectedGame.Engine)).Fields {
		if v := strings.TrimSpace(m.fieldValues[f.Key]); v != "" {
			opts[f.Key] = v
		}
	}
	return opts
}

// startJob monta o job com o estado da tela Configurar e o dispara em segundo plano.
func (m *Model) startJob() (tea.Cmd, error) {
	if !m.hasGame() {
		return nil, errors.New(i18n.T("tui_no_game_detected", m.gamePath))
	}
	opts := m.extractorOptions()
	if err := formats.ValidateOptions(opts); err != nil {
		return nil, err
	}
	id := providerIDs[m.selectedProvider]
	cfg := job.Config{
		GamePath:        m.gamePath,
		ProviderName:    "google",
		SourceLang:      m.sourceLang,
		TargetLang:      m.targetLang,
		Incremental:     m.incremental,
		EnableProxies:   m.enableProxies,
		BackupEnabled:   true,
		MemoryOnly:      m.memoryOnly(),
		ValidateRuntime: m.validateCheck,

		ExtractorOptions: opts,
	}
	if id != "" {
		cfg.ProviderName = id
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	var prov provider.Provider
	if !cfg.MemoryOnly {
		var err error
		if prov, err = m.newProvider(ProviderParams{
			ID: id, APIKey: m.fieldValues["api_key"], Model: strings.TrimSpace(m.fieldValues["ollama_model"]),
			Host: strings.TrimSpace(m.fieldValues["ollama_host"]), Proxies: m.enableProxies,
		}); err != nil {
			return nil, err
		}
	}
	mem, err := m.openMemory()
	if err != nil {
		return nil, err
	}

	bus := event.NewBus()
	j := job.NewJob(cfg, bus, mem, prov)
	ctx, cancel := context.WithCancel(context.Background())
	ch := bus.SubscribeEvents(4096)

	m.job, m.mem, m.cancel, m.eventChan = j, mem, cancel, ch
	m.snapshot, m.runErr, m.paused, m.phaseMsg, m.throttleMsg, m.statusMsg = j.Snapshot(), nil, false, "", "", ""

	run := func() tea.Msg { return runDoneMsg{job: j, err: j.Run(ctx)} }
	return tea.Batch(run, waitEvent(ch)), nil
}

func waitEvent(ch <-chan event.Envelope) tea.Cmd {
	return func() tea.Msg {
		env, ok := <-ch
		if !ok {
			return nil
		}
		return eventMsg{ch: ch, env: env}
	}
}

func (m *Model) applyEvent(env event.Envelope) {
	switch e := env.Data.(type) {
	case event.PhaseChangedEvent:
		m.phaseMsg = e.Message
	case event.ProviderThrottledEvent:
		m.throttleMsg = e.Message
	}
}

func (m *Model) handleEvent(msg eventMsg) tea.Cmd {
	if msg.ch != m.eventChan {
		return nil
	}
	m.applyEvent(msg.env)
	closed := false
	for !closed {
		select {
		case env, ok := <-msg.ch:
			if !ok {
				closed = true
				break
			}
			m.applyEvent(env)
		default:
			m.snapshot = m.job.Snapshot()
			return waitEvent(msg.ch)
		}
	}
	m.snapshot = m.job.Snapshot()
	return nil
}

func (m *Model) handleRunDone(msg runDoneMsg) tea.Cmd {
	if msg.job != m.job {
		return nil
	}
	m.snapshot = m.job.Snapshot()
	m.runErr = msg.err
	m.finished = true
	m.paused = false
	if m.cancel != nil {
		m.cancel()
	}
	m.job.Bus().UnsubscribeEvents(m.eventChan)
	m.eventChan = nil
	if m.view == ViewTranslating {
		m.view = ViewResult
	}
	return m.leaveIfIdle()
}

// writeCorrections leva ao jogo as correções da revisão. O job enfileira as
// gravações: a de uma segunda revisão espera a da primeira terminar.
func (m *Model) writeCorrections() tea.Cmd {
	if m.job == nil || !m.finished {
		return nil
	}
	if m.unwritten {
		m.unwritten = false
		m.statusMsg = i18n.T("tui_review_writing")
	}
	if m.writing == 0 {
		m.writeCtx, m.cancelWrite = context.WithCancel(context.Background())
	}
	m.writing++
	j, ctx := m.job, m.writeCtx
	return func() tea.Msg {
		n, err := j.WriteCorrections(ctx)
		return correctionsMsg{files: n, err: err}
	}
}

func (m *Model) handleCorrections(msg correctionsMsg) tea.Cmd {
	m.writing--
	if m.writing == 0 {
		m.cancelWrite()
	}
	m.snapshot = m.job.Snapshot()
	switch {
	case errors.Is(msg.err, job.ErrWriteCancelled):
		// O usuário insistiu em sair, já avisado de que a correção não iria ao jogo.
	case msg.err != nil:
		// Continua aberto para o usuário ler o erro; sair de novo encerra.
		m.leaving = false
		m.statusMsg = i18n.T("tui_review_write_fail", strings.ReplaceAll(msg.err.Error(), "\n", "; "))
	case msg.files > 0:
		m.statusMsg = i18n.T("tui_review_written", msg.files)
	}
	return m.leaveIfIdle()
}

// startCheck verifica o jogo traduzido em segundo plano, porque o navegador pode
// levar minutos.
func (m *Model) startCheck() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelCheck = cancel
	m.statusMsg = i18n.T("tui_check_running")
	j, snap, heal := m.job, m.job.Snapshot(), m.heal
	return func() tea.Msg {
		res, err := heal(ctx, snap.GamePath, validator.Options{
			OriginalDir: snap.BackupPath,
			RunRuntime:  true,
		}, nil, nil)
		return checkDoneMsg{job: j, res: res, err: err}
	}
}

func (m *Model) handleCheckDone(msg checkDoneMsg) tea.Cmd {
	if msg.job != m.job {
		return nil
	}
	m.cancelCheck()
	m.cancelCheck = nil
	if m.leaving {
		return m.leaveIfIdle()
	}
	// Interrompida, a verificação deixa no jogo os consertos que já tinha concluído.
	kept := ""
	if msg.res != nil && len(msg.res.Actions) > 0 {
		kept = i18n.T("tui_check_kept", len(msg.res.Actions))
	}
	if key := m.afterCheck; key != nil {
		m.afterCheck = nil
		_, cmd := m.updateResult(*key)
		m.statusMsg = kept
		return cmd
	}
	switch {
	case msg.err != nil && kept != "":
		m.statusMsg = kept + ": " + msg.err.Error()
	case msg.err != nil:
		m.statusMsg = msg.err.Error()
	case msg.res.Report.HasErrors():
		m.statusMsg = i18n.T("tui_check_err", msg.res.Report.ErrorCount(), msg.res.Report.Issues[0].Message)
	case len(msg.res.Actions) > 0:
		m.statusMsg = i18n.T("tui_check_healed", len(msg.res.Actions))
	default:
		m.statusMsg = i18n.T("tui_check_ok", msg.res.Report.WarningCount())
	}
	return nil
}

// busy diz se algo em segundo plano ainda usa os arquivos do jogo ou a memória.
func (m *Model) busy() bool { return m.running() || m.writing > 0 || m.cancelCheck != nil }

func (m *Model) running() bool { return m.job != nil && !m.finished }

// leaveIfIdle conclui a saída pedida enquanto havia algo em andamento.
func (m *Model) leaveIfIdle() tea.Cmd {
	if m.leaving && !m.busy() {
		return m.quit()
	}
	return nil
}

// quit encerra a TUI. O que estiver em andamento termina antes, correções fora
// do jogo são gravadas, e só então a memória é fechada.
func (m *Model) quit() tea.Cmd {
	var cmd tea.Cmd
	switch {
	case m.running():
		m.cancel()
		m.statusMsg = i18n.T("tui_job_stopping")
	case m.cancelCheck != nil:
		m.cancelCheck()
		m.statusMsg = i18n.T("tui_check_stopping")
	case m.unwritten || m.writing > 0:
		if m.unwritten {
			cmd = m.writeCorrections()
		}
		m.statusMsg = i18n.T("tui_review_leaving")
	default:
		m.stopJob()
		m.quitting = true
		return tea.Quit
	}
	m.leaving = true
	return cmd
}

// insistOnQuit atende um novo ctrl+c durante a espera: desiste da gravação das
// correções ou abandona o job. A verificação cancelada é sempre esperada, porque
// está devolvendo os arquivos do jogo ao lugar.
func (m *Model) insistOnQuit() tea.Cmd {
	if m.writing > 0 {
		m.cancelWrite()
	}
	if m.running() {
		// A memória fica aberta: o Run abandonado ainda pode estar gravando nela.
		m.quitting = true
		return tea.Quit
	}
	return nil
}

// stopJob cancela o job em andamento e libera a memória; chamado ao sair ou trocar de jogo.
func (m *Model) stopJob() {
	if m.cancel != nil {
		m.cancel()
	}
	if m.job != nil {
		m.job.Cancel()
	}
	if m.mem != nil {
		_ = m.mem.Close()
		m.mem = nil
	}
}

func (m *Model) togglePause() {
	if m.job == nil || m.finished || m.snapshot.Phase != event.PhaseTranslating {
		return
	}
	if m.paused {
		m.job.Resume()
	} else {
		m.job.Pause()
	}
	m.paused = !m.paused
}
