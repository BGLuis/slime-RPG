package native

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/egoist/mygo/ui"
)

// writeUnknownGame cria uma pasta que a detecção não reconhece: o JSON está
// fundo demais para ela.
func writeUnknownGame(t *testing.T) (root, textPath string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "Textos")
	textPath = filepath.Join(root, "a", "b", "falas.json")
	if err := os.MkdirAll(filepath.Dir(textPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(textPath, []byte(`{"text":"こんにちは"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, textPath
}

func TestChosenExtractorOpensUnrecognizedFolder(t *testing.T) {
	h := newHarness(t)
	root, textPath := writeUnknownGame(t)
	h.open(root)
	if h.HasText(i18n.T("ui_use_game")) || h.app.errMsg() == "" {
		t.Fatalf("a detecção não deveria reconhecer a pasta: %q", h.Texts())
	}
	h.snapshot("5-nao-reconhecido")

	h.click(i18n.T("extractor_auto"))
	h.snapshot("6-extratores")
	h.click(i18n.T("extractor_json"))
	if h.app.errMsg() != "" {
		t.Errorf("o aviso de pasta sem jogo ficou na tela: %q", h.app.errMsg())
	}
	h.snapshot("7-extrator-escolhido")
	h.click(i18n.T("ui_use_game"))
	h.waitFor("estimativa", func() bool { return h.app.estimate != nil })
	if h.app.estimate.SegmentsTotal != 1 {
		t.Errorf("estimativa = %+v, quer o texto que só o extrator escolhido lê", h.app.estimate)
	}
	if got := h.app.config().Extractor; got != "json" {
		t.Errorf("job.Config.Extractor = %q, quer json", got)
	}

	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	if h.app.runErr != nil {
		t.Fatal(h.app.runErr)
	}
	got, err := os.ReadFile(textPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "PT[こんにちは]") {
		t.Errorf("o job não usou o extrator escolhido: %s", got)
	}
}

func TestAutomaticExtractorBlocksUnrecognizedFolderAgain(t *testing.T) {
	h := newHarness(t)
	root, _ := writeUnknownGame(t)
	h.open(root)
	h.choose(i18n.T("extractor_auto"), i18n.T("extractor_json"))
	h.choose(i18n.T("extractor_json"), i18n.T("extractor_auto"))
	if h.HasText(i18n.T("ui_use_game")) || h.app.errMsg() == "" {
		t.Errorf("sem extrator a pasta não deveria avançar: %q", h.Texts())
	}
}

func TestChosenExtractorReplacesTheDetectedOne(t *testing.T) {
	h := newHarness(t)
	root, mapPath := writeGame(t)
	h.configure(root)
	detected := h.app.estimate

	h.click(i18n.T("gui_back"))
	h.choose(i18n.T("extractor_auto"), i18n.T("extractor_json"))
	h.click(i18n.T("ui_use_game"))
	h.app.fields[formats.OptJSONKeys] = "gameTitle"
	h.Frame()
	h.waitFor("nova estimativa", func() bool { return !h.app.estimating && h.app.estimate != detected })
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })

	if got, _ := os.ReadFile(mapPath); string(got) != mapJSON {
		t.Errorf("o extrator json com json.keys=gameTitle não lê a fala do mapa: %s", got)
	}
	got, err := os.ReadFile(filepath.Join(filepath.Dir(mapPath), "System.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "PT[勇者の旅]") {
		t.Errorf("System.json = %s", got)
	}
}

func TestChangingOnlyTheExtractorEstimatesAgain(t *testing.T) {
	h := newHarness(t)
	root, _ := writeUnknownGame(t)
	h.open(root)
	h.choose(i18n.T("extractor_auto"), i18n.T("extractor_csv"))
	h.click(i18n.T("ui_use_game"))
	h.waitFor("estimativa do csv", func() bool { return !h.app.estimating })
	h.click(i18n.T("gui_back"))
	h.choose(i18n.T("extractor_csv"), i18n.T("extractor_json"))
	h.click(i18n.T("ui_use_game"))
	h.waitFor("estimativa do json", func() bool { return !h.app.estimating })
	if est := h.app.estimate; est == nil || est.SegmentsTotal != 1 {
		t.Errorf("estimativa = %+v, quer a do extrator novo", est)
	}
}

// As chaves das opções mudam de um extrator para o outro: uma opção que sobrasse
// iria para o job sem aparecer na tela.
func TestChangingTheExtractorClearsItsOptions(t *testing.T) {
	h := newHarness(t)
	root, _ := writeUnknownGame(t)
	h.open(root)
	h.choose(i18n.T("extractor_auto"), i18n.T("extractor_json"))
	h.app.fields[formats.OptJSONKeys] = "text"
	h.choose(i18n.T("extractor_json"), i18n.T("extractor_csv"))
	h.choose(i18n.T("extractor_csv"), i18n.T("extractor_json"))
	if got := h.app.config().ExtractorOptions; len(got) != 0 {
		t.Errorf("opções do extrator anterior = %v", got)
	}
}

func TestOpeningAnotherGameGoesBackToAutomatic(t *testing.T) {
	h := newHarness(t)
	unknown, _ := writeUnknownGame(t)
	h.open(unknown)
	h.choose(i18n.T("extractor_auto"), i18n.T("extractor_csv"))

	root, _ := writeGame(t)
	h.open(root)
	if got := h.app.config().Extractor; got != "" {
		t.Errorf("job.Config.Extractor = %q no jogo novo, quer a detecção automática", got)
	}
	if !h.HasText(i18n.T("extractor_auto")) || !h.HasText(i18n.T("ui_use_game")) {
		t.Errorf("o jogo novo deveria estar detectado: %q", h.Texts())
	}
}

// shortcutTranslate põe o foco na tela antes: sem foco o atalho não chega a ela.
func (h *harness) shortcutTranslate() {
	h.Key(0, ui.KeyTab)
	h.Key(ui.Cmd, ui.KeyEnter)
}

// O atalho de traduzir passa por cima do botão desligado.
func TestShortcutDoesNotTranslateWithoutFiles(t *testing.T) {
	h := newHarness(t)
	root, _ := writeUnknownGame(t)
	h.open(root)
	h.choose(i18n.T("extractor_auto"), i18n.T("extractor_csv"))
	h.click(i18n.T("ui_use_game"))
	h.waitFor("estimativa", func() bool { return !h.app.estimating })
	h.shortcutTranslate()
	if h.app.screen != screenConfigure || h.app.job != nil {
		t.Error("o atalho começou um job sem arquivo para traduzir")
	}
}

func TestTranslatingWithoutFilesBeforeTheEstimateEndsIsNotASuccess(t *testing.T) {
	start := map[string]func(h *harness){
		"botão":  func(h *harness) { h.click(i18n.T("ui_btn_translate")) },
		"atalho": (*harness).shortcutTranslate,
	}
	for name, do := range start {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			root, _ := writeUnknownGame(t)
			h.open(root)
			h.choose(i18n.T("extractor_auto"), i18n.T("extractor_csv"))
			h.click(i18n.T("ui_use_game"))
			if !h.app.estimating {
				t.Fatal("a estimativa deveria estar em curso")
			}
			do(h)
			h.waitFor("fim do job", func() bool { return h.app.finished })
			if h.HasText(i18n.T("tui_result_ok")) || !h.HasText(i18n.T("ui_est_no_files")) {
				t.Errorf("o resultado deveria dizer que nada foi traduzido: %q", h.Texts())
			}
			h.snapshot("16-nada-traduzido")
			if _, err := os.Stat(root + "-ja"); !os.IsNotExist(err) {
				t.Error("sem arquivo para traduzir não há o que copiar para o backup")
			}
		})
	}
}

// A execução incremental sem mudanças também termina sem arquivos, e deu certo.
func TestTranslatingAnUnchangedGameAgainIsASuccess(t *testing.T) {
	h := newHarness(t)
	root, _ := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	h.click(i18n.T("gui_back"))
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do segundo job", func() bool { return h.app.finished })
	if len(h.app.snapshot.Files) != 0 || !h.HasText(i18n.T("tui_result_ok")) {
		t.Errorf("nada mudou no jogo e isso não é falha: %v, %q", h.app.runErr, h.Texts())
	}
}

// A contagem é da engine detectada: com outro extrator ela mentiria.
func TestFileCountIsOnlyShownForTheDetectedEngine(t *testing.T) {
	h := newHarness(t)
	root, _ := writeGame(t)
	h.open(root)
	counted := i18n.T("tui_cfg_info", h.app.detected.Engine, h.app.detected.DataDir, 2)
	if !h.HasText(counted) {
		t.Fatalf("falta a contagem do jogo detectado: %q", h.Texts())
	}
	h.choose(i18n.T("extractor_auto"), i18n.T("extractor_json"))
	if info := fmt.Sprintf("%s · %s", h.app.game.Engine, h.app.game.DataDir); !slices.Contains(h.Texts(), info) {
		t.Errorf("quer %q sem a contagem: %q", info, h.Texts())
	}
	h.choose(i18n.T("extractor_json"), i18n.T("extractor_rpgmaker"))
	if !h.HasText(counted) {
		t.Errorf("o extrator da engine detectada mantém a contagem: %q", h.Texts())
	}
}

func TestExtractorWithoutFilesExplainsAndLetsGoBack(t *testing.T) {
	// O csv não acha arquivos; o godot recusa a pasta. Os dois precisam de saída.
	for _, id := range []string{"csv", "godot"} {
		t.Run(id, func(t *testing.T) {
			h := newHarness(t)
			root, _ := writeUnknownGame(t)
			h.open(root)
			h.choose(i18n.T("extractor_auto"), i18n.T("extractor_"+id))
			h.click(i18n.T("ui_use_game"))
			h.waitFor("estimativa", func() bool { return !h.app.estimating })
			if !h.HasText(i18n.T("ui_est_no_files")) && !h.HasText(i18n.T("tui_est_fail")) {
				t.Errorf("nada explica que o extrator não serve: %q", h.Texts())
			}
			h.snapshot("8-sem-arquivos-" + id)
			h.click(i18n.T("ui_btn_translate"))
			if h.app.screen == screenRun {
				h.waitFor("fim do job", func() bool { return h.app.finished })
				if h.app.runErr == nil {
					t.Error("traduzir nada não pode terminar como sucesso")
				}
				h.click(i18n.T("gui_back"))
			}
			h.click(i18n.T("gui_back"))
			h.choose(i18n.T("extractor_"+id), i18n.T("extractor_json"))
			if !h.HasText(i18n.T("ui_use_game")) {
				t.Errorf("deveria poder escolher outro extrator: %q", h.Texts())
			}
		})
	}
}

func TestDetectingAnotherFolderHidesTheWarningOfTheOldOne(t *testing.T) {
	h := newHarness(t)
	unknown, _ := writeUnknownGame(t)
	h.open(unknown)
	root, _ := writeGame(t)
	h.app.openGame(root)
	h.Frame()
	if h.HasText(i18n.T("tui_no_game_found", unknown)) {
		t.Errorf("o aviso da pasta anterior continua na tela: %q", h.Texts())
	}
}
