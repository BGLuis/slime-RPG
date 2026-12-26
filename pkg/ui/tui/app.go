package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/BGLuis/slime-rpg/pkg/ui/theme"
	"github.com/BGLuis/slime-rpg/pkg/validator"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// ViewState representa a tela ativa do Stepper na TUI.
type ViewState int

const (
	ViewOpenGame ViewState = iota
	ViewConfigure
	ViewTranslating
	ViewReviewing
	ViewResult
)

// Model é o modelo de estado Bubble Tea unificado para a TUI.
type Model struct {
	view      ViewState
	width     int
	height    int
	job       *job.Job
	snapshot  job.Snapshot
	eventChan <-chan event.Envelope

	// Execução do job
	gamePath    string
	newProvider ProviderFactory
	openMemory  MemoryOpener
	heal        Healer
	mem         *memory.TranslationMemory
	cancel      context.CancelFunc
	runErr      error
	finished    bool
	paused      bool
	phaseMsg    string
	throttleMsg string

	// Estado da Etapa 1 (Abrir Jogo)
	detectedGame        *detector.DetectionResult
	selectedFolderIndex int
	folderOptions       []string
	pathInput           bool
	pathBuf             string

	// Estado da Etapa 2 (Configurar)
	selectedProvider int
	providers        []string
	sourceLang       string
	targetLang       string
	incremental      bool
	enableProxies    bool
	validateCheck    bool
	fieldValues      map[string]string // opções do extrator e chave do DeepL, por ConfigSchemaField.Key
	focus            int               // índice em configRows()
	estimate         *event.EstimateEvent
	estimating       bool
	estimateErr      string
	estimateSeq      int
	estimateKey      string

	// Estado da Etapa 3.5 (Revisar)
	selectedFilter     int
	filterLabels       []string
	reviewItems        []job.ReviewItem
	selectedSegmentIdx int
	editing            bool
	editBuf            string
	unwritten          bool // há correção que ainda não foi mandada para o jogo
	writing            int  // gravações das correções em andamento
	writeCtx           context.Context
	cancelWrite        context.CancelFunc

	// Verificação da tela de resultado
	cancelCheck context.CancelFunc // nil quando não há verificação em andamento
	afterCheck  *tea.KeyMsg        // tecla que cancelou a verificação, atendida quando ela terminar

	// Mensagens de status / rodapé
	statusMsg string
	leaving   bool // saindo assim que nada mais estiver em andamento
	quitting  bool
}

// NewModel inicializa a TUI com detecção automática na pasta atual.
func NewModel(initialDir string, opts ...Option) *Model {
	if initialDir == "" {
		initialDir = "."
	}
	m := &Model{
		newProvider:  session.NewProvider,
		openMemory:   session.OpenMemory,
		heal:         validator.Heal,
		view:         ViewOpenGame,
		width:        100,
		height:       32,
		providers:    []string{"Google Translate", "DeepL", "Ollama", i18n.T("tui_provider_memory")},
		targetLang:   "pt",
		incremental:  true,
		filterLabels: []string{i18n.T("tui_filter_all"), i18n.T("tui_filter_partial")},
	}
	det, _ := detector.Detect(initialDir)
	m.setGame(initialDir, det)
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// hasGame diz se há um jogo reconhecido na pasta escolhida.
func (m *Model) hasGame() bool {
	return m.detectedGame != nil && m.detectedGame.Engine != detector.EngineUnknown
}

// setGame troca o jogo escolhido e zera o que dependia do anterior.
func (m *Model) setGame(path string, det *detector.DetectionResult) {
	m.gamePath, m.detectedGame = path, det
	m.fieldValues = map[string]string{}
	m.focus = 0
	m.sourceLang = "ja"
	if det != nil && det.ProbableLang != "" {
		m.sourceLang = det.ProbableLang
	}
	m.folderOptions = []string{i18n.T("tui_open_type_path")}
	if m.hasGame() {
		m.folderOptions = append([]string{i18n.T("tui_open_detected", det.DataDir, det.Engine)}, m.folderOptions...)
	}
	m.selectedFolderIndex = 0
}

// Init inicializa os comandos iniciais do Bubble Tea.
func (m *Model) Init() tea.Cmd {
	return nil
}

// Update processa teclas e mensagens de eventos.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case eventMsg:
		return m, m.handleEvent(msg)

	case estimateMsg:
		m.handleEstimate(msg)
		return m, nil

	case runDoneMsg:
		return m, m.handleRunDone(msg)

	case correctionsMsg:
		return m, m.handleCorrections(msg)

	case checkDoneMsg:
		return m, m.handleCheckDone(msg)

	case tea.KeyMsg:
		if m.leaving {
			if msg.String() == "ctrl+c" {
				return m, m.insistOnQuit()
			}
			return m, nil
		}
		switch msg.String() {
		case "ctrl+c":
			return m, m.quit()
		case "q":
			if (m.view == ViewOpenGame && !m.pathInput) || m.view == ViewResult {
				return m, m.quit()
			}
		case "esc":
			switch {
			case m.editing:
				m.editing = false
				return m, nil
			case m.pathInput:
				m.pathInput = false
				return m, nil
			case m.view == ViewReviewing:
				m.view = ViewResult
				return m, m.writeCorrections()
			case m.view == ViewConfigure:
				m.view = ViewOpenGame
				return m, nil
			}
		}

		// Roteia teclas por tela
		switch m.view {
		case ViewOpenGame:
			return m.updateOpenGame(msg)
		case ViewConfigure:
			return m.updateConfigure(msg)
		case ViewTranslating:
			return m.updateTranslating(msg)
		case ViewReviewing:
			return m.updateReviewing(msg)
		case ViewResult:
			return m.updateResult(msg)
		}
	}

	return m, nil
}

// View renderiza a tela atual ajustada a m.width x m.height.
func (m *Model) View() string {
	if m.quitting {
		return i18n.T("tui_quit")
	}
	w := m.contentWidth()
	rule := strings.Repeat(theme.SymBarThin, w)

	head := []string{m.renderStepperHeader(w), rule, ""}
	foot := []string{"", rule}
	if m.statusMsg != "" {
		foot = append(foot, "  "+theme.StyleTagWarning.Render(theme.SymWarning+" "+truncate(m.statusMsg, w-6)))
	}
	for _, l := range wrapJoin(strings.Split(strings.TrimSpace(m.renderFooter()), " · "), " · ", w-2) {
		foot = append(foot, "  "+l)
	}
	room := m.height - len(head) - len(foot)

	var body string
	switch m.view {
	case ViewOpenGame:
		body = m.renderOpenGame()
	case ViewConfigure:
		body = m.renderConfigure()
	case ViewTranslating:
		body = m.renderTranslating()
	case ViewReviewing:
		body = m.renderReviewing()
	case ViewResult:
		body = m.renderResult(room)
	}

	// Sem o corte, o terminal descarta as primeiras linhas e o cabeçalho some.
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if room > 0 && len(lines) > room {
		lines = lines[:room]
	}
	all := append(append(head, lines...), foot...)
	for i, l := range all {
		all[i] = truncate(l, m.width)
	}
	return theme.StyleApp.Render(strings.Join(all, "\n"))
}

func (m *Model) renderStepperHeader(width int) string {
	names := []string{i18n.T("tui_step_game"), i18n.T("tui_step_config"), i18n.T("tui_step_translate"), i18n.T("tui_step_result")}
	current := map[ViewState]int{ViewOpenGame: 0, ViewConfigure: 1, ViewTranslating: 2, ViewReviewing: 2, ViewResult: 3}[m.view]

	steps := make([]string, len(names))
	for i, name := range names {
		switch {
		case i < current:
			steps[i] = theme.StyleMuted.Render(theme.SymCheck + " " + name)
		case i == current:
			steps[i] = theme.StyleAccent.Render(theme.SymBullet + " " + name)
		default:
			steps[i] = fmt.Sprintf("%d %s", i+1, name)
		}
	}
	full := " Slime    " + strings.Join(steps, "  "+theme.SymArrow+"  ")
	if ansi.StringWidth(full) <= width {
		return full
	}
	return fmt.Sprintf(" Slime  %s  %s", steps[current], theme.StyleMuted.Render(fmt.Sprintf("%d/%d", current+1, len(names))))
}

func (m *Model) renderFooter() string {
	switch m.view {
	case ViewOpenGame:
		if m.pathInput {
			return i18n.T("tui_foot_path")
		}
		return i18n.T("tui_foot_open")
	case ViewConfigure:
		return i18n.T("tui_foot_config")
	case ViewTranslating:
		return i18n.T("tui_foot_translating")
	case ViewReviewing:
		if m.editing {
			return i18n.T("tui_foot_edit")
		}
		return i18n.T("tui_foot_review")
	case ViewResult:
		return i18n.T("tui_foot_result")
	default:
		return i18n.T("tui_foot_default")
	}
}
