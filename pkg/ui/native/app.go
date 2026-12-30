// Package native é a interface desktop desenhada pelo MyGo na GPU, sem webview.
package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/provider/proxy"
	"github.com/BGLuis/slime-rpg/pkg/settings"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/egoist/mygo/ui"
)

type screen int

const (
	screenGame screen = iota
	screenConfigure
	screenRun
	screenReview
)

const progressInterval = 100 * time.Millisecond

// providerIDs acompanha os rótulos do seletor; o último item é o modo só-memória, sem provedor.
var providerIDs = []string{"google", "deepl", "ollama", ""}

var providerHints = []string{"ui_hint_google", "ui_hint_deepl", "ui_hint_ollama", "tui_hint_memory"}

// extractorIDs são os extratores do seletor (chaves i18n "extractor_<id>"); "" é a detecção automática.
var extractorIDs = []string{"", "rpgmaker", "wolfrpg", "antoolkit", "unityloc", "playmaker", "unityassets", "godot", "csv", "json"}

// deps são os pontos de contato com a janela e o sistema, trocados nos testes.
type deps struct {
	// post executa fn na thread principal e pede um novo quadro.
	post        func(fn func())
	pickFolder  func() (string, error)
	openPath    func(path string) error
	newProvider session.ProviderFactory
	openMemory  session.MemoryOpener
	// saveLanguage grava o idioma da interface para as próximas execuções.
	saveLanguage func(l i18n.Lang) error
	// saveTheme grava settings.ThemeLight ou settings.ThemeDark.
	saveTheme   func(theme string) error
	setTitle    func(title string)
	closeWindow func()
	// estimateDelay evita reestimar a cada tecla digitada nas opções.
	estimateDelay time.Duration
}

// app é o estado da interface. Só a thread principal o lê e altera; as
// goroutines devolvem resultados por deps.post.
type app struct {
	deps
	screen screen
	err    error
	// prefErr é a última falha ao gravar uma preferência, que sai de err quando uma
	// gravação posterior dá certo.
	prefErr error

	theme     string  // escolhido pelo usuário; vazio segue o sistema
	dark      bool    // tema do quadro atual
	shown     screen  // tela do quadro anterior
	direction float32 // 1 quando a tela atual veio de um avanço, -1 de uma volta

	pathInput string
	gamePath  string
	detected  *detector.DetectionResult // resultado da detecção automática
	extractor string                    // escolhido pelo usuário; "" usa a detecção
	game      *detector.DetectionResult // detected com o extrator escolhido
	detecting bool
	detectSeq int

	provider             int
	source, target       string
	incremental, proxies bool
	apiKey, ollamaModel  string
	ollamaHost           string
	fields               map[string]string
	estimate             *event.EstimateEvent
	estimating           bool
	estimateErr          error
	estimateKey          string
	estimateSeq          int
	cancelEstimate       context.CancelFunc

	job        *job.Job
	mem        *memory.TranslationMemory // do job atual: a revisão ainda grava nela
	snapshot   job.Snapshot
	cancelRun  context.CancelFunc
	runDone    chan error // resultado do job que a janela ainda não mostrou
	runErr     error
	finished   bool
	paused     bool
	canceling  bool
	askCancel  bool
	phaseMsg   string
	registered bool // o logo do resultado já se encaixou
	files      ui.ListState

	reviewable bool // o job terminou com textos para revisar
	review     reviewState
	unwritten  bool       // há correção que ainda não foi mandada para o jogo
	writing    bool       // as correções estão indo para os arquivos do jogo
	writeDone  chan error // resultado da gravação que a janela ainda não mostrou
	written    int
	writeErr   error
}

func newApp(d deps) *app {
	return &app{deps: d, source: "ja", target: "pt", incremental: true, proxies: proxy.EnabledByEnv(), fields: map[string]string{}}
}

func (a *app) hasGame() bool {
	return a.game != nil && a.game.Engine != detector.EngineUnknown
}

func (a *app) memoryOnly() bool { return providerIDs[a.provider] == "" }

// openGame detecta o jogo em path sem travar a interface.
func (a *app) openGame(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	// O backup fica ao lado da pasta do jogo, então "." precisa virar um caminho com nome.
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	a.detectSeq++
	seq := a.detectSeq
	a.pathInput, a.detecting, a.err = path, true, nil
	go func() {
		det, err := detector.Detect(path)
		a.post(func() {
			if seq == a.detectSeq {
				a.setGame(path, det, err)
			}
		})
	}()
}

func (a *app) setGame(path string, det *detector.DetectionResult, err error) {
	a.detecting = false
	a.gamePath, a.detected = path, det
	a.source = "ja"
	if det != nil && det.ProbableLang != "" {
		a.source = det.ProbableLang
	}
	a.setExtractor("")
	if err != nil {
		a.err = i18n.NewError("gui_open_fail", path, err)
	}
}

// setExtractor troca o extrator do jogo aberto. As opções preenchidas eram do anterior.
func (a *app) setExtractor(id string) {
	a.extractor, a.game, a.err = id, a.detected, nil
	a.fields = map[string]string{}
	if a.detected == nil {
		return
	}
	if id != "" {
		a.game, a.err = formats.ForceExtractor(a.detected, id)
	}
}

// errMsg é o aviso da tela, montado a cada quadro para seguir o idioma.
func (a *app) errMsg() string {
	switch {
	case a.err != nil:
		return strings.TrimSpace(session.RunErrorText(a.err))
	case a.detecting || a.detected == nil || a.hasGame():
		return ""
	}
	return i18n.T("tui_no_game_found", a.gamePath)
}

// setLanguage troca o idioma já nesta sessão, mesmo que a preferência não possa ser gravada.
func (a *app) setLanguage(l i18n.Lang) {
	i18n.Set(l)
	a.setTitle(i18n.T("ui_title"))
	a.prefSaved(a.saveLanguage(l))
}

// toggleTheme troca o tema já nesta sessão, mesmo que a preferência não possa ser gravada.
func (a *app) toggleTheme() {
	a.theme = settings.ThemeDark
	if a.dark {
		a.theme = settings.ThemeLight
	}
	a.prefSaved(a.saveTheme(a.theme))
}

func (a *app) prefSaved(err error) {
	if err != nil {
		a.prefErr = i18n.NewError("lang_save_fail", err)
		a.err = a.prefErr
	} else if a.err == a.prefErr {
		a.err = nil
	}
}

func (a *app) browse() {
	go func() {
		path, err := a.pickFolder()
		a.post(func() {
			if err != nil {
				a.err = err
				return
			}
			a.openGame(path)
		})
	}()
}

func (a *app) openInFileManager(path string) {
	go func() {
		if err := a.openPath(path); err != nil {
			a.post(func() { a.err = i18n.NewError("gui_open_fail", path, err) })
		}
	}()
}

func (a *app) schema() []job.ConfigSchemaField {
	if a.game == nil {
		return nil
	}
	return job.ExtractorSchema(string(a.game.Engine)).Fields
}

func (a *app) extractorOptions() map[string]string {
	opts := map[string]string{}
	for _, f := range a.schema() {
		if v := strings.TrimSpace(a.fields[f.Key]); v != "" {
			opts[f.Key] = v
		}
	}
	return opts
}

func (a *app) config() job.Config {
	cfg := job.Config{
		GamePath:         a.gamePath,
		ProviderName:     providerIDs[a.provider],
		SourceLang:       a.source,
		TargetLang:       a.target,
		Incremental:      a.incremental,
		EnableProxies:    a.proxies,
		BackupEnabled:    true,
		MemoryOnly:       a.memoryOnly(),
		Extractor:        a.extractor,
		ExtractorOptions: a.extractorOptions(),
		RequireFiles:     true,
	}
	if cfg.MemoryOnly {
		cfg.ProviderName = providerIDs[0]
	}
	return cfg
}

func (a *app) providerParams(cfg job.Config) session.ProviderParams {
	return session.ProviderParams{
		ID: cfg.ProviderName, APIKey: strings.TrimSpace(a.apiKey), Model: strings.TrimSpace(a.ollamaModel),
		Host: strings.TrimSpace(a.ollamaHost), Proxies: cfg.EnableProxies,
	}
}

// syncEstimate agenda uma nova estimativa quando algo que a influencia mudou.
func (a *app) syncEstimate() {
	cfg := a.config()
	key := fmt.Sprint(cfg.GamePath, "|", a.provider, "|", strings.TrimSpace(a.apiKey) != "", "|", cfg.SourceLang, "|", cfg.TargetLang, "|", cfg.Incremental, "|", cfg.Extractor, "|", cfg.ExtractorOptions)
	if key == a.estimateKey {
		return
	}
	a.stopEstimate()
	a.estimateKey, a.estimating, a.estimateErr = key, true, nil
	seq := a.estimateSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelEstimate = cancel
	// Sem o provedor (DeepL sem chave, só memória) a estimativa sai sem o tempo.
	var prov provider.Provider
	if !cfg.MemoryOnly {
		prov, _ = a.newProvider(a.providerParams(cfg))
	}
	go func() {
		defer cancel()
		select {
		case <-time.After(a.estimateDelay):
		case <-ctx.Done():
			return
		}
		est, err := a.runEstimate(ctx, cfg, prov)
		a.post(func() {
			if seq != a.estimateSeq {
				return
			}
			a.estimating, a.estimate, a.estimateErr = false, est, err
		})
	}()
}

func (a *app) stopEstimate() {
	a.estimateSeq++
	a.estimateKey, a.estimating = "", false
	if a.cancelEstimate != nil {
		a.cancelEstimate()
		a.cancelEstimate = nil
	}
}

func (a *app) runEstimate(ctx context.Context, cfg job.Config, prov provider.Provider) (*event.EstimateEvent, error) {
	mem, err := a.openMemory()
	if err != nil {
		return nil, err
	}
	defer mem.Close()
	// O provedor só informa sua capacidade: a estimativa não deve tocar a rede.
	return job.NewJob(cfg, nil, mem, prov).Estimate(ctx)
}

// noFiles diz se o extrator em uso não achou nada para traduzir no jogo.
func (a *app) noFiles() bool {
	return !a.estimating && a.estimate != nil && a.estimate.FilesTotal == 0
}

func (a *app) start() {
	if a.noFiles() {
		return
	}
	a.err = a.startJob()
}

func (a *app) startJob() error {
	if !a.hasGame() {
		return i18n.NewError("tui_no_game_detected", a.gamePath)
	}
	if a.job != nil && !a.finished {
		return job.ErrJobAlreadyRunning
	}
	if a.writing {
		return i18n.NewError("tui_review_writing")
	}
	cfg := a.config()
	if err := formats.ValidateOptions(cfg.ExtractorOptions); err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	var prov provider.Provider
	if !cfg.MemoryOnly {
		var err error
		if prov, err = a.newProvider(a.providerParams(cfg)); err != nil {
			return err
		}
	}
	mem, err := a.openMemory()
	if err != nil {
		return err
	}
	a.stopEstimate()
	a.closeMemory()

	bus := event.NewBus()
	events := bus.SubscribeEvents(4096)
	j := job.NewJob(cfg, bus, mem, prov)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	a.job, a.mem, a.cancelRun, a.runDone = j, mem, cancel, done
	a.snapshot = j.Snapshot()
	a.runErr, a.phaseMsg, a.registered = nil, "", false
	a.finished, a.paused, a.canceling, a.askCancel = false, false, false, false
	a.reviewable, a.unwritten, a.written, a.writeErr = false, false, 0, nil
	a.screen = screenRun

	go a.watch(j, events)
	go func() {
		err := j.Run(ctx)
		cancel()
		bus.Close()
		done <- err
		close(done)
		a.post(func() { a.finishRun(j, err) })
	}()
	return nil
}

// watch leva o progresso à interface em intervalos fixos: jogos grandes emitem
// milhares de eventos e cada atualização redesenha a janela.
func (a *app) watch(j *job.Job, events <-chan event.Envelope) {
	tick := time.NewTicker(progressInterval)
	defer tick.Stop()
	var phase string
	dirty, throttled := false, false
	for {
		select {
		case env, ok := <-events:
			if !ok {
				return
			}
			dirty = true
			if e, ok := env.Data.(event.PhaseChangedEvent); ok {
				phase = e.Message
			}
		case <-tick.C:
			// O fim do limite não gera evento: enquanto ele dura, relê o job.
			if !dirty && !throttled {
				continue
			}
			dirty = false
			snap, phase := j.Snapshot(), phase
			throttled = snap.Throttled
			a.post(func() {
				if a.job == j && !a.finished {
					a.snapshot, a.phaseMsg = snap, phase
				}
			})
		}
	}
}

func (a *app) finishRun(j *job.Job, err error) {
	if a.job != j {
		return
	}
	a.snapshot, a.runErr, a.runDone = j.Snapshot(), err, nil
	a.finished, a.paused, a.canceling, a.askCancel = true, false, false, false
	a.reviewable = len(j.SegmentsForReview()) > 0
}

func (a *app) canPause() bool {
	return !a.finished && !a.canceling && a.snapshot.Phase == event.PhaseTranslating
}

func (a *app) togglePause() {
	if !a.canPause() {
		return
	}
	if a.paused {
		a.job.Resume()
	} else {
		a.job.Pause()
	}
	a.paused = !a.paused
}

func (a *app) cancelJob() {
	if a.job == nil || a.finished {
		return
	}
	a.canceling = true
	a.cancelRun()
}

func (a *app) back() {
	switch {
	case a.screen == screenConfigure:
		a.stopEstimate()
		a.screen, a.err = screenGame, nil
	case a.screen == screenReview:
		a.closeReview()
	case a.screen == screenRun && a.finished && !a.writing:
		a.screen, a.err = screenConfigure, nil
	}
}

func (a *app) newGame() {
	if a.writing {
		return
	}
	a.stopEstimate()
	a.screen, a.err = screenGame, nil
}

func (a *app) closeMemory() {
	if a.mem != nil {
		_ = a.mem.Close()
		a.mem = nil
	}
}

// shutdown cancela o que estiver rodando e espera o job e a gravação das
// correções terminarem, para não encerrar o processo no meio da gravação dos
// arquivos do jogo.
func (a *app) shutdown() {
	a.stopEstimate()
	if a.job != nil {
		a.cancelRun()
		if a.runDone != nil {
			if err := <-a.runDone; err != nil && !errors.Is(err, context.Canceled) {
				// A janela já fechou: o terminal é o único lugar que resta para o aviso.
				fmt.Fprintln(os.Stderr, i18n.T("job_interrupted", session.RunErrorText(err)))
			}
		}
		a.finishCorrections()
		a.closeMemory()
	}
}
