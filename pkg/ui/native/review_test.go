package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/egoist/mygo/ui"
)

const (
	mapLine   = "こんにちは"
	titleLine = "勇者の旅"
)

// reviewing traduz o jogo e abre a revisão.
func reviewing(t *testing.T) (h *harness, mapPath string) {
	t.Helper()
	h = newHarness(t)
	root, mapPath := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	if h.app.runErr != nil {
		t.Fatal(h.app.runErr)
	}
	h.click(i18n.T("ui_review_title"))
	if h.app.screen != screenReview {
		t.Fatalf("a revisão não abriu: %q", h.Texts())
	}
	return h, mapPath
}

// edit escolhe o texto source na tabela e troca a tradução dele pelo teclado.
func (h *harness) edit(source, target string) {
	h.t.Helper()
	h.click(source)
	if got := h.app.review.items[h.app.review.current].Source; got != source {
		h.t.Fatalf("o editor mostra %q, quer %q", got, source)
	}
	h.typeInto(i18n.T("ui_review_target"), "")
	h.Key(ui.Cmd, ui.KeyA)
	if target == "" {
		h.Key(0, ui.KeyBackspace)
	} else {
		h.Type(target)
	}
	if h.app.review.draft != target {
		h.t.Fatalf("editor = %q, quer %q", h.app.review.draft, target)
	}
}

func fileHas(t *testing.T, path, text string) bool {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), text)
}

func (h *harness) remembered(source string) string {
	h.t.Helper()
	mem, err := h.app.openMemory()
	if err != nil {
		h.t.Fatal(err)
	}
	defer mem.Close()
	got, _, err := mem.Lookup(context.Background(), "ja", "pt", "google", source)
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

func TestCorrectionIsInTheGameAfterTheReviewCloses(t *testing.T) {
	leave := map[string]func(h *harness){
		"Voltar": func(h *harness) { h.click(i18n.T("gui_back")) },
		"Esc":    func(h *harness) { h.Key(0, ui.KeyEscape) },
	}
	for name, close := range leave {
		t.Run(name, func(t *testing.T) {
			h, mapPath := reviewing(t)
			h.snapshot("9-revisao")
			h.edit(mapLine, "Olá!")
			h.click(i18n.T("ui_btn_save"))
			if !h.HasText(i18n.T("tui_review_saved")) || h.remembered(mapLine) != "Olá!" {
				t.Errorf("salvar deveria avisar e gravar na memória: %q", h.Texts())
			}
			h.snapshot("10-revisao-salva")
			if fileHas(t, mapPath, "Olá!") {
				t.Error("a correção só vai para o jogo quando a revisão fecha")
			}

			close(h)
			if h.app.screen != screenRun {
				t.Fatalf("a revisão não fechou: %q", h.Texts())
			}
			h.waitFor("gravação", func() bool { return !h.app.writing })
			if !fileHas(t, mapPath, "Olá!") {
				t.Error("a correção não chegou ao mapa")
			}
			if !h.HasText(i18n.T("tui_review_written", 1)) {
				t.Errorf("o resultado não mostra a gravação: %q", h.Texts())
			}
			h.snapshot("11-correcoes-gravadas")
		})
	}
}

func TestLockedCorrectionSurvivesALaterReview(t *testing.T) {
	h, _ := reviewing(t)
	h.edit(mapLine, "Olá!")
	h.click(i18n.T("ui_btn_lock"))
	if err := h.app.mem.Store(context.Background(), memory.Entry{
		SrcLang: "ja", TgtLang: "pt", SourceText: mapLine, TargetText: "Oi", Engine: "manual", Status: memory.StatusReviewed,
	}); err != nil {
		t.Fatal(err)
	}
	if got := h.remembered(mapLine); got != "Olá!" {
		t.Errorf("memória = %q, quer o texto travado", got)
	}
}

// Deixar o texto de qualquer jeito salva a edição, como o botão Salvar.
func TestUnsavedTextIsKeptWhenLeavingIt(t *testing.T) {
	leave := map[string]func(h *harness){
		"outra linha":   func(h *harness) { h.click(titleLine) },
		"outro filtro":  func(h *harness) { h.click(i18n.T("tui_filter_partial")) },
		"fechar":        func(h *harness) { h.Key(0, ui.KeyEscape) },
		"fechar janela": func(h *harness) { h.app.shutdown() },
	}
	for name, do := range leave {
		t.Run(name, func(t *testing.T) {
			h, mapPath := reviewing(t)
			h.edit(mapLine, "Olá!")
			do(h)
			if got := h.remembered(mapLine); got != "Olá!" {
				t.Fatalf("a edição se perdeu: memória = %q", got)
			}
			if name == "outra linha" {
				if got := h.app.review.items[h.app.review.current].Source; got != titleLine || h.app.review.draft != "PT["+titleLine+"]" {
					t.Errorf("editor = %q com %q, quer o texto escolhido", got, h.app.review.draft)
				}
			}
			h.app.shutdown()
			if !fileHas(t, mapPath, "Olá!") {
				t.Error("a correção não chegou ao mapa")
			}
		})
	}
}

func TestLeavingAnUneditedTextSavesNothing(t *testing.T) {
	h, _ := reviewing(t)
	h.click(titleLine)
	h.click(mapLine)
	h.click(i18n.T("gui_back"))
	if h.app.writing || h.app.unwritten {
		t.Error("nada foi corrigido e mesmo assim o jogo seria regravado")
	}
}

func TestRefusedCorrectionIsShownAndDoesNotTrapTheUser(t *testing.T) {
	h, mapPath := reviewing(t)
	h.edit(mapLine, "")
	h.click(i18n.T("ui_btn_save"))
	if !h.HasText(i18n.T("ui_review_empty")) || h.app.unwritten {
		t.Fatalf("a recusa deveria aparecer: %q", h.Texts())
	}

	h.click(titleLine)
	if !h.HasText(i18n.T("ui_review_refused")) {
		t.Fatalf("trocar de texto deveria perguntar antes de descartar: %q", h.Texts())
	}
	h.snapshot("12-correcao-recusada")
	h.Key(0, ui.KeyEscape)
	if h.app.screen != screenReview || h.app.review.items[h.app.review.current].Source != mapLine || h.app.review.draft != "" {
		t.Fatalf("Esc no aviso continua a edição: tela %v, editor %q", h.app.screen, h.app.review.draft)
	}
	h.click(titleLine)
	h.click(i18n.T("ui_review_discard"))
	if got := h.app.review.items[h.app.review.current].Source; got != titleLine {
		t.Errorf("descartar deveria seguir para o texto escolhido, está em %q", got)
	}

	h.edit(mapLine, "")
	h.Key(0, ui.KeyEscape)
	h.click(i18n.T("ui_review_discard"))
	if h.app.screen != screenRun {
		t.Errorf("descartar deveria fechar a revisão: %q", h.Texts())
	}
	if !fileHas(t, mapPath, "PT["+mapLine+"]") {
		t.Error("um texto recusado não pode mudar o jogo")
	}
}

func TestWindowAsksBeforeClosingWithARefusedText(t *testing.T) {
	h, _ := reviewing(t)
	closed := false
	h.app.closeWindow = func() { closed = true }
	h.edit(mapLine, "")
	if h.app.canClose() {
		t.Fatal("a janela fecharia perdendo a edição sem avisar")
	}
	h.Frame()
	h.click(i18n.T("ui_review_keep"))
	if closed || h.app.screen != screenReview {
		t.Fatal("continuar editando não pode fechar a janela")
	}
	h.app.canClose()
	h.Frame()
	h.click(i18n.T("ui_review_discard"))
	if !closed || !h.app.canClose() {
		t.Error("descartar deveria fechar a janela")
	}
}

// writingCorrections devolve a janela com a gravação em curso: o teste ainda não
// entregou o resultado dela à thread principal.
func writingCorrections(t *testing.T) (h *harness, mapPath string) {
	t.Helper()
	h, mapPath = reviewing(t)
	h.edit(mapLine, "Olá!")
	h.click(i18n.T("gui_back"))
	if !h.app.writing || !h.HasText(i18n.T("tui_review_writing")) {
		t.Fatalf("a gravação deveria estar em curso e aparecer: %q", h.Texts())
	}
	return h, mapPath
}

// Voltar, outro jogo e traduzir mexeriam nos arquivos que a gravação está trocando.
func TestNothingElseTouchesTheGameDuringTheWrite(t *testing.T) {
	h, _ := writingCorrections(t)
	for _, key := range []string{"gui_back", "ui_btn_new_game", "ui_review_title"} {
		h.click(i18n.T(key))
	}
	h.Key(0, ui.KeyEscape)
	h.app.back()
	h.app.newGame()
	if h.app.screen != screenRun {
		t.Fatalf("saiu do resultado com a gravação em curso: tela %v", h.app.screen)
	}
	writing := h.app.job
	h.app.start()
	if h.app.job != writing || h.app.errMsg() != i18n.T("tui_review_writing") {
		t.Errorf("traduziu com a gravação em curso: aviso %q", h.app.errMsg())
	}
	h.waitFor("gravação", func() bool { return !h.app.writing })
	h.click(i18n.T("ui_btn_new_game"))
	if h.app.screen != screenGame {
		t.Error("terminada a gravação, outro jogo deveria abrir")
	}
}

func TestShutdownWaitsForAWriteInProgress(t *testing.T) {
	h, mapPath := writingCorrections(t)
	h.app.shutdown()
	if !fileHas(t, mapPath, "Olá!") {
		t.Error("a janela fechou antes de a correção chegar ao mapa")
	}
	if h.app.mem != nil {
		t.Error("a memória deveria estar fechada")
	}
}

// Uma gravação que falha volta a ficar pendente: sem a espera, a goroutine dela
// ainda mexeria no jogo com a memória fechada e o processo saindo.
func TestShutdownOnlyEndsAfterTheWriteGoroutine(t *testing.T) {
	h, _ := writingCorrections(t)
	h.waitFor("gravação", func() bool { return !h.app.writing })
	write, closed := make(chan error), make(chan struct{})
	h.app.writeDone = write
	go func() {
		h.app.shutdown()
		close(closed)
	}()
	select {
	case <-closed:
		t.Error("a janela fechou com a gravação em curso")
	case <-time.After(50 * time.Millisecond):
	}
	close(write)
	<-closed
}

// reviewingRefusedName abre a revisão de um jogo em que "勇者" é também o nome de uma
// imagem: a correção é aceita na revisão e recusada na gravação.
func reviewingRefusedName(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	root, _ := writeGame(t)
	for path, content := range map[string]string{
		"img/pictures/勇者.png": "png",
		"js/plugins.js":       "var $plugins =\n[\n{\"name\":\"P\",\"status\":true,\"description\":\"\",\"parameters\":{\"Title Text\":\"勇者\"}}\n];\n",
	} {
		path = filepath.Join(root, "www", filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	h.click(i18n.T("ui_review_title"))
	h.edit("勇者", "Heroi")
	return h
}

// Uma correção recusada não fica pendente, e a gravação refeita no fechamento não a
// informa: o motivo só existe no resultado que a janela não chegou a mostrar.
func TestClosingDuringTheWriteReportsARefusedCorrectionOnce(t *testing.T) {
	for lang, start := range map[i18n.Lang]string{
		i18n.PT: "Nem todas as correções chegaram ao jogo: correção recusada, pois quebraria o jogo: plugins.js#",
		i18n.EN: "Not every correction reached the game: correction refused, it would break the game: plugins.js#",
	} {
		t.Run(string(lang), func(t *testing.T) {
			h := reviewingRefusedName(t)
			h.app.setLanguage(lang)
			h.Frame()
			h.click(i18n.T("gui_back"))
			if !h.app.writing {
				t.Fatal("a gravação deveria estar em curso")
			}
			if got := stderrOf(t, h.app.shutdown); !strings.HasPrefix(got, start) || strings.Count(got, "\n") != 1 {
				t.Errorf("terminal = %q, quer uma linha com %q", got, start)
			}
		})
	}
}

func TestClosingAfterTheRefusalWasShownDoesNotRepeatIt(t *testing.T) {
	h := reviewingRefusedName(t)
	h.click(i18n.T("gui_back"))
	h.waitFor("gravação", func() bool { return !h.app.writing })
	if h.app.writeErr == nil {
		t.Fatal("a correção deveria ser recusada na gravação")
	}
	if got := stderrOf(t, h.app.shutdown); got != "" {
		t.Errorf("a janela já tinha mostrado o motivo: %q", got)
	}
}

func TestClosingDuringAFailedWriteReportsItOnce(t *testing.T) {
	h, mapPath := reviewing(t)
	h.edit(mapLine, "Olá!")
	occupy(t, mapPath)
	h.click(i18n.T("gui_back"))
	if !h.app.writing {
		t.Fatal("a gravação deveria estar em curso")
	}
	if got := stderrOf(t, h.app.shutdown); strings.Count(got, mapPath) != 1 || strings.Count(got, "\n") != 1 {
		t.Errorf("terminal = %q, quer a falha uma vez", got)
	}
}

// A verificação do jogo é repetida na gravação do fechamento e acha o mesmo erro.
func TestClosingReportsAProblemFoundByBothWritesOnce(t *testing.T) {
	h := newHarness(t)
	root, mapPath := writeGame(t)
	engine := filepath.Join(root, "www", "js", "rpg_core.js")
	if err := os.MkdirAll(filepath.Dir(engine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(engine, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	// Um mapa alterado depois da tradução liga a verificação; sem um backup bom ela
	// não tem como consertar o System.json.
	for path, content := range map[string]string{
		mapPath: mapJSON,
		filepath.Join(root, "www", "data", "System.json"):       "{quebrado",
		filepath.Join(root+"-ja", "www", "data", "System.json"): "{quebrado",
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.click(i18n.T("ui_review_title"))
	h.edit(mapLine, "Olá!")
	id := h.current().ID
	h.click(i18n.T("gui_back"))
	for deadline := time.Now().Add(10 * time.Second); len(h.app.writeDone) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a primeira gravação não terminou")
		}
	}
	if err := h.app.job.ApplyCorrection(id, "Oi!", false); err != nil {
		t.Fatal(err)
	}
	got := stderrOf(t, h.app.shutdown)
	if strings.Count(got, "encontrou 1 erro") != 1 || !fileHas(t, mapPath, "Oi!") {
		t.Errorf("terminal = %q, quer o erro da verificação uma vez", got)
	}
}

func TestClosingDuringASuccessfulWriteReportsNothing(t *testing.T) {
	h, _ := writingCorrections(t)
	if got := stderrOf(t, h.app.shutdown); got != "" {
		t.Errorf("terminal = %q, quer vazio", got)
	}
}

// occupy põe uma pasta no lugar do arquivo, para a gravação falhar; restore a desfaz.
func occupy(t *testing.T, path string) (restore func()) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "ocupado"), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFailedWriteIsShownAndTriedAgain(t *testing.T) {
	h, mapPath := reviewing(t)
	h.edit(mapLine, "Olá!")
	restore := occupy(t, mapPath)
	h.click(i18n.T("gui_back"))
	h.waitFor("gravação", func() bool { return !h.app.writing })
	if h.app.writeErr == nil || !h.HasText(i18n.T("tui_review_write_fail", h.app.writeErr)) {
		t.Fatalf("a falha deveria aparecer: %v, %q", h.app.writeErr, h.Texts())
	}
	h.snapshot("13-falha-ao-gravar")

	restore()
	h.click(i18n.T("ui_review_title"))
	h.click(i18n.T("gui_back"))
	h.waitFor("nova gravação", func() bool { return !h.app.writing })
	if h.app.writeErr != nil || !fileHas(t, mapPath, "Olá!") {
		t.Errorf("fechar a revisão de novo deveria gravar: %v", h.app.writeErr)
	}
}

// A revisão grava na memória do job, que fica aberta até outro job tomar o lugar.
func TestMemoryStaysOpenUntilTheJobIsReplaced(t *testing.T) {
	h, _ := reviewing(t)
	first := h.app.mem
	store := func(mem *memory.TranslationMemory) error {
		return mem.Store(context.Background(), memory.Entry{
			SrcLang: "ja", TgtLang: "pt", SourceText: "a", TargetText: "b", Engine: "google", Status: memory.StatusMachine,
		})
	}
	if err := store(first); err != nil {
		t.Fatalf("a memória deveria estar aberta na revisão: %v", err)
	}
	h.click(i18n.T("gui_back"))
	h.click(i18n.T("gui_back"))
	h.waitFor("estimativa", func() bool { return !h.app.estimating })
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do segundo job", func() bool { return h.app.finished })
	if err := store(first); !errors.Is(err, memory.ErrDBClosed) {
		t.Errorf("a memória do job anterior deveria estar fechada: %v", err)
	}
	if err := store(h.app.mem); err != nil {
		t.Errorf("a memória do job novo deveria estar aberta: %v", err)
	}
}

func TestReviewStartsOnPartialTexts(t *testing.T) {
	h := newHarness(t)
	h.prov.skip = []string{titleLine}
	root, _ := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	h.click(i18n.T("ui_review_title"))
	if len(h.app.review.items) != 1 || h.app.review.items[0].Source != titleLine {
		t.Fatalf("a revisão deveria começar pelos parciais: %+v", h.app.review.items)
	}
	h.edit(titleLine, "A jornada")
	h.click(i18n.T("ui_btn_save"))
	h.click(i18n.T("tui_filter_all"))
	if len(h.app.review.items) != 2 {
		t.Errorf("todos os textos = %+v", h.app.review.items)
	}
	h.click(i18n.T("tui_filter_partial"))
	if !h.HasText(i18n.T("tui_review_empty")) {
		t.Errorf("sem parciais a tela deveria dizer que acabou: %q", h.Texts())
	}
	h.snapshot("14-sem-parciais")
}

// reviewingPartials abre a revisão com os três textos do jogo parciais.
func reviewingPartials(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	const currency = "金貨"
	h.prov.skip = []string{mapLine, titleLine, currency}
	root, mapPath := writeGame(t)
	system := `{"gameTitle":"` + titleLine + `","currencyUnit":"` + currency + `"}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(mapPath), "System.json"), []byte(system), 0o644); err != nil {
		t.Fatal(err)
	}
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	h.click(i18n.T("ui_review_title"))
	if r := h.app.review; r.filter != 1 || len(r.items) != 3 || r.items[0].Source != mapLine || r.items[1].Source != titleLine {
		t.Fatalf("a revisão deveria abrir com os três parciais: %+v", r.items)
	}
	return h
}

// Se o texto salvo saísse da lista no primeiro clique, o segundo cairia na linha de baixo.
func TestDoubleClickOpensTheClickedRowAfterASave(t *testing.T) {
	h := reviewingPartials(t)
	row, ok := h.Find(titleLine)
	if !ok {
		t.Fatalf("o texto não está na lista: %q", h.Texts())
	}
	h.edit(mapLine, "Olá!")
	for range 2 {
		h.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	}
	if got := h.current().Source; got != titleLine {
		t.Errorf("o clique duplo abriu %q, quer %q", got, titleLine)
	}
	if got := h.remembered(mapLine); got != "Olá!" {
		t.Errorf("a edição se perdeu: memória = %q", got)
	}
}

const itemLine = "%s を手に入れた"

// writeGodotGame cria um jogo com um arquivo para cada texto.
func writeGodotGame(t *testing.T, lines ...string) (root string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "Iria")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	files := make([]godottest.File, len(lines))
	for i, line := range lines {
		files[i] = godottest.File{Path: fmt.Sprintf("data/%03d.json", i), Data: []byte(`{"text":"` + line + `"}`)}
	}
	if err := os.WriteFile(filepath.Join(root, "Game.pck"), godottest.Pack(0, files...), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// reviewingGodot abre a revisão de um jogo com o mesmo texto em dois arquivos.
func reviewingGodot(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.configure(writeGodotGame(t, itemLine, itemLine))
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	h.click(i18n.T("ui_review_title"))
	if r := h.app.review; h.app.screen != screenReview || len(r.items) != 2 {
		t.Fatalf("a revisão deveria mostrar as duas ocorrências: %+v", r.items)
	}
	return h
}

func (h *harness) retype(target string) {
	h.t.Helper()
	h.typeInto(i18n.T("ui_review_target"), "")
	h.Key(ui.Cmd, ui.KeyA)
	h.Type(target)
}

// Num jogo Godot corrigir uma ocorrência corrige todas: a outra linha não pode
// continuar com o texto antigo.
func TestCorrectionShowsInTheOtherOccurrences(t *testing.T) {
	h := reviewingGodot(t)
	h.retype("Obteve %s")
	h.click(i18n.T("ui_btn_save"))
	for i, it := range h.app.review.items {
		if it.Target != "Obteve %s" {
			t.Errorf("ocorrência %d = %+v", i, it)
		}
	}
}

func TestRefusalIsExplainedInTheInterfaceLanguage(t *testing.T) {
	for _, tc := range []struct {
		lang         i18n.Lang
		target, want string
	}{
		{i18n.PT, "", "A tradução não pode ficar vazia."},
		{i18n.EN, "", "The translation cannot be empty."},
		{i18n.PT, "Item obtido!", "O jogo não aceita este texto: mantenha códigos como %s e %d iguais aos do original."},
		{i18n.EN, "Item obtido!", "The game does not accept this text: keep codes such as %s and %d as in the original."},
	} {
		t.Run(string(tc.lang)+"/"+tc.target, func(t *testing.T) {
			h := reviewingGodot(t)
			h.app.setLanguage(tc.lang)
			h.Frame()
			h.retype(tc.target)
			if tc.target == "" {
				h.Key(0, ui.KeyBackspace)
			}
			h.click(i18n.T("ui_btn_save"))
			if !slices.Contains(h.Texts(), tc.want) {
				t.Errorf("aviso no editor: %q", h.Texts())
			}
			h.Key(0, ui.KeyEscape)
			shown := 0
			for _, text := range h.Texts() {
				if text == tc.want {
					shown++
				}
			}
			if !h.HasText(i18n.T("ui_review_refused")) || shown != 2 {
				t.Errorf("a pergunta também deveria explicar a recusa: %q", h.Texts())
			}
			if tc.lang == i18n.PT && tc.target != "" {
				h.snapshot("17-formato-recusado")
			}
		})
	}
}

func TestOtherReviewErrorsKeepTheirText(t *testing.T) {
	if got := reviewErrorText(errors.New("disco cheio")); got != "disco cheio" {
		t.Errorf("reviewErrorText = %q", got)
	}
}

// O resultado de um job não pode falar das correções do anterior.
func TestNextJobForgetsTheCorrectionsOfThePreviousOne(t *testing.T) {
	again := func(h *harness) {
		h.click(i18n.T("gui_back"))
		h.click(i18n.T("ui_btn_translate"))
		h.app.openReview()
		if h.app.screen != screenRun {
			h.t.Error("a revisão abriu com o job ainda em curso")
		}
		h.waitFor("fim do segundo job", func() bool { return h.app.finished })
		if h.app.runErr != nil {
			h.t.Fatal(h.app.runErr)
		}
	}
	t.Run("gravadas", func(t *testing.T) {
		h, _ := reviewing(t)
		h.edit(mapLine, "Olá!")
		h.click(i18n.T("gui_back"))
		h.waitFor("gravação", func() bool { return !h.app.writing })
		if !h.HasText(i18n.T("tui_review_written", 1)) {
			t.Fatalf("o primeiro job deveria mostrar a gravação: %q", h.Texts())
		}
		again(h)
		if h.HasText(i18n.T("tui_review_written", 1)) {
			t.Error("o segundo job mostra a gravação do primeiro")
		}
	})
	t.Run("falha", func(t *testing.T) {
		h, mapPath := reviewing(t)
		h.edit(mapLine, "Olá!")
		restore := occupy(t, mapPath)
		h.click(i18n.T("gui_back"))
		h.waitFor("gravação", func() bool { return !h.app.writing })
		if h.app.writeErr == nil {
			t.Fatal("a gravação deveria falhar")
		}
		failure := i18n.T("tui_review_write_fail", h.app.writeErr)
		restore()
		again(h)
		if h.HasText(failure) {
			t.Error("o segundo job mostra a falha do primeiro")
		}
		h.click(i18n.T("ui_review_title"))
		h.click(i18n.T("gui_back"))
		if h.app.writing {
			t.Error("nada foi corrigido no segundo job e o jogo seria regravado")
		}
	})
}

func (h *harness) current() job.ReviewItem {
	return h.app.review.items[h.app.review.current]
}

// O texto salvo deixa de ser parcial. Se o seguinte tomasse o lugar dele, um clique
// duplo o gravaria sem tradução, e a execução incremental não o refaria mais.
func TestSavingTwiceOnPartialsLeavesTheNextTextAlone(t *testing.T) {
	for _, button := range []string{"ui_btn_save", "ui_btn_lock"} {
		t.Run(button, func(t *testing.T) {
			h := reviewingPartials(t)
			h.edit(mapLine, "Olá!")
			h.click(i18n.T(button))
			h.snapshot("15-parcial-salvo")
			h.click(i18n.T(button))
			if got := h.current(); got.Source != mapLine || got.Target != "Olá!" || h.app.review.draft != "Olá!" {
				t.Errorf("o editor saiu do texto salvo: %+v, %q", got, h.app.review.draft)
			}
			if !h.HasText(i18n.T("tui_review_saved")) {
				t.Errorf("o aviso de salvo sumiu: %q", h.Texts())
			}
			if got := h.remembered(mapLine); got != "Olá!" {
				t.Errorf("memória do texto salvo = %q", got)
			}
			if got := h.remembered(titleLine); got != "" {
				t.Errorf("o outro texto foi gravado sem ninguém o corrigir: %q", got)
			}

			h.click(titleLine)
			if r := h.app.review; h.current().Source != titleLine || r.draft != titleLine {
				t.Errorf("editor = %+v com %q, quer o texto escolhido", h.current(), r.draft)
			}
			if saved := h.app.review.items[0]; saved.Source != mapLine || saved.Status != "ok" {
				t.Errorf("o texto salvo deveria continuar na lista, já traduzido: %+v", saved)
			}
			h.click(i18n.T("gui_back"))
			h.waitFor("gravação", func() bool { return !h.app.writing })
			h.click(i18n.T("gui_back"))
			h.waitFor("estimativa", func() bool { return !h.app.estimating && h.app.estimate != nil })
			if got := h.app.estimate.FilesToProcess; got != 1 {
				t.Errorf("arquivos a refazer = %d, quer só o do texto ainda parcial", got)
			}
		})
	}
}

func TestSavingAnUneditedTextStoresNothingButLockingDoes(t *testing.T) {
	h := reviewingPartials(t)
	h.click(i18n.T("ui_btn_save"))
	if got := h.remembered(mapLine); got != "" || h.app.unwritten || h.app.review.saved {
		t.Errorf("salvar sem editar gravou %q", got)
	}
	h.click(i18n.T("ui_btn_lock"))
	if got := h.remembered(mapLine); got != mapLine || !h.app.review.saved {
		t.Errorf("travar sem editar deveria manter o texto como está: memória = %q", got)
	}
}

func TestUnsavedPartialTextIsKeptWhenLeavingIt(t *testing.T) {
	leave := map[string]func(h *harness){
		"outra linha":   func(h *harness) { h.click(titleLine) },
		"outro filtro":  func(h *harness) { h.click(i18n.T("tui_filter_all")) },
		"fechar":        func(h *harness) { h.Key(0, ui.KeyEscape) },
		"fechar janela": func(h *harness) { h.app.canClose(); h.app.shutdown() },
	}
	for name, do := range leave {
		t.Run(name, func(t *testing.T) {
			h := reviewingPartials(t)
			h.edit(mapLine, "Olá!")
			do(h)
			if got := h.remembered(mapLine); got != "Olá!" {
				t.Errorf("a edição se perdeu: memória = %q", got)
			}
			if got := h.remembered(titleLine); got != "" {
				t.Errorf("o outro texto foi gravado: %q", got)
			}
			want := map[string]string{"outra linha": titleLine, "outro filtro": mapLine}[name]
			if want != "" && h.current().Source != want {
				t.Errorf("editor em %q, quer %q", h.current().Source, want)
			}
		})
	}
}

func TestKeyboardChoosesTheTextToReview(t *testing.T) {
	h, _ := reviewing(t)
	h.click(h.app.review.items[0].Source)
	h.Key(0, ui.KeyDown)
	if r := h.app.review; r.current != 1 || r.draft != r.items[1].Target {
		t.Errorf("seta para baixo: linha %d, editor %q", r.current, r.draft)
	}
}

// reviewingSkippedGodot abre a revisão da segunda tradução de um jogo Godot, que
// pula um arquivo com o mesmo texto, editado fora do Slime.
func reviewingSkippedGodot(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	root := writeGodotGame(t, titleLine, titleLine)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	meta := metadata.Load(root)
	entry := meta.Files["data/001.json"]
	entry.Status = metadata.StatusPartial
	meta.Files["data/001.json"] = entry
	if _, err := metadata.Save(root, meta); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", "000.json"), []byte(`{"text":"Aventura"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h.click(i18n.T("gui_back"))
	h.waitFor("estimativa", func() bool { return !h.app.estimating && h.app.estimate != nil })
	if got := h.app.estimate; got.FilesToProcess != 1 || got.FilesTotal != 2 {
		t.Fatalf("a segunda tradução deveria pular um arquivo: %+v", got)
	}
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do segundo job", func() bool { return h.app.finished })
	h.click(i18n.T("ui_review_title"))
	return h
}

// occupyingProvider impede a gravação do jogo depois que os textos já foram lidos.
type occupyingProvider struct {
	*fakeProvider
	occupy func()
}

func (p occupyingProvider) TranslateBatch(ctx context.Context, texts []string, source, target string) ([]string, error) {
	p.occupy()
	return p.fakeProvider.TranslateBatch(ctx, texts, source, target)
}

// reviewingUnwrittenGame abre a revisão de uma tradução que não chegou ao jogo.
func reviewingUnwrittenGame(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	root, mapPath := writeGame(t)
	var once sync.Once
	h.app.newProvider = func(session.ProviderParams) (provider.Provider, error) {
		return occupyingProvider{h.prov, func() { once.Do(func() { occupy(t, mapPath) }) }}, nil
	}
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	if h.app.runErr == nil {
		t.Fatal("a tradução deveria falhar ao gravar")
	}
	h.click(i18n.T("ui_review_title"))
	return h
}

// stderrOf devolve o que fn escreveu no terminal.
func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stderr")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	stderr := os.Stderr
	os.Stderr = f
	defer func() { os.Stderr = stderr }()
	fn()
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// O aviso é a única instrução que o usuário recebe para a correção chegar ao jogo.
func TestBlockedCorrectionsSayWhatToDo(t *testing.T) {
	for _, tc := range []struct {
		name   string
		review func(t *testing.T) *harness
		source string
		want   map[i18n.Lang]string
	}{
		{"tradução que pulou arquivos", reviewingSkippedGodot, titleLine, map[i18n.Lang]string{
			i18n.PT: `Nem todas as correções chegaram ao jogo: elas estão salvas só na memória, porque esta tradução pulou arquivos que podem ter o mesmo texto. Em Configurar, desmarque "Só o que mudou" e traduza de novo.`,
			i18n.EN: `Not every correction reached the game: they are saved only to memory, because this translation skipped files that may have the same text. In Configure, uncheck "Only what changed" and translate again.`,
		}},
		{"tradução não gravada", reviewingUnwrittenGame, mapLine, map[i18n.Lang]string{
			i18n.PT: "Nem todas as correções chegaram ao jogo: esta tradução não foi gravada no jogo. As correções estão salvas na memória: traduza de novo para levá-las ao jogo.",
			i18n.EN: "Not every correction reached the game: this translation was not written to the game. The corrections are saved to memory: translate again to take them to the game.",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.review(t)
			h.edit(tc.source, "Olá!")
			h.click(i18n.T("gui_back"))
			h.waitFor("gravação", func() bool { return !h.app.writing })
			for lang, want := range tc.want {
				h.app.setLanguage(lang)
				h.Frame()
				if !slices.Contains(h.Texts(), want) {
					t.Errorf("%s: aviso no resultado: %q", lang, h.Texts())
				}
				if got := stderrOf(t, h.app.finishCorrections); got != want+"\n" {
					t.Errorf("%s: aviso no terminal = %q", lang, got)
				}
			}
			h.snapshot("18-" + strings.ReplaceAll(tc.name, " ", "-"))
		})
	}
}

func TestResultCountsFollowTheCorrections(t *testing.T) {
	h := reviewingPartials(t)
	h.edit(mapLine, "Olá!")
	h.click(i18n.T("gui_back"))
	if want := i18n.T("gui_result_counts", 0, 2, 0); !h.HasText(want) {
		t.Fatalf("antes da gravação os dois arquivos são parciais: %q", h.Texts())
	}
	h.waitFor("gravação", func() bool { return !h.app.writing })
	if want := i18n.T("gui_result_counts", 1, 1, 0); !h.HasText(want) {
		t.Errorf("o mapa foi corrigido e gravado, quer %q: %q", want, h.Texts())
	}
}

// O aviso fala do que acabou de acontecer com o texto: em outro texto, ou depois de
// uma nova edição, ele mentiria.
func TestNoticeGoesAwayWithTheTextItIsAbout(t *testing.T) {
	notices := map[string]func(h *harness) string{
		"salvo": func(h *harness) string {
			h.edit(mapLine, "Olá!")
			h.click(i18n.T("ui_btn_save"))
			return i18n.T("tui_review_saved")
		},
		"erro": func(h *harness) string {
			if err := h.app.mem.Close(); err != nil {
				h.t.Fatal(err)
			}
			h.click(mapLine)
			h.click(i18n.T("ui_btn_lock"))
			return i18n.T("review_err_memory", memory.ErrDBClosed)
		},
	}
	leave := map[string]func(h *harness){
		"outro texto": func(h *harness) { h.click(titleLine) },
		"digitar":     func(h *harness) { h.typeInto(i18n.T("ui_review_target"), "x") },
	}
	for notice, show := range notices {
		for name, do := range leave {
			t.Run(notice+"/"+name, func(t *testing.T) {
				h, _ := reviewing(t)
				want := show(h)
				if !slices.Contains(h.Texts(), want) {
					t.Fatalf("o aviso %q deveria aparecer: %q", want, h.Texts())
				}
				do(h)
				if slices.Contains(h.Texts(), want) {
					t.Errorf("o aviso continua na tela: %q", h.Texts())
				}
			})
		}
	}
}

func TestFilterWithoutTheOpenTextStartsOnItsFirstOne(t *testing.T) {
	h := newHarness(t)
	h.prov.skip = []string{mapLine}
	root, _ := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	h.click(i18n.T("ui_review_title"))
	h.click(i18n.T("tui_filter_all"))
	h.click(titleLine)
	h.click(i18n.T("tui_filter_partial"))
	if r := h.app.review; len(r.items) != 1 || h.current().Source != mapLine || r.draft != mapLine {
		t.Errorf("editor em %d de %+v com %q, quer o texto parcial", r.current, r.items, r.draft)
	}
}

// Sem rolar a lista, o texto do editor ficaria fora da tela depois da troca de filtro.
func TestListScrollsToTheOpenText(t *testing.T) {
	h := newHarness(t)
	lines := make([]string, 80)
	for i := range lines {
		lines[i] = fmt.Sprintf("こんにちは%02d", i)
	}
	last := lines[len(lines)-1]
	h.prov.skip = []string{last}
	h.configure(writeGodotGame(t, lines...))
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	h.click(i18n.T("ui_review_title"))
	h.click(i18n.T("tui_filter_all"))
	h.Frame()
	if len(h.app.review.items) != len(lines) || h.current().Source != last {
		t.Fatalf("a revisão deveria continuar no texto parcial: %+v", h.current())
	}
	onList := 0
	for _, text := range h.Texts() {
		if text == last {
			onList++
		}
	}
	if onList != 2 {
		t.Errorf("o texto deveria estar na lista e no editor: %q", h.Texts())
	}
}
