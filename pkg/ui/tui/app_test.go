package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestModel_StepTransitions(t *testing.T) {
	game, _ := writeGame(t)
	m := NewModel(game)
	if m.view != ViewOpenGame {
		t.Fatalf("expected initial view to be ViewOpenGame, got %v", m.view)
	}

	// Step 1 -> Step 2
	newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newM.(*Model)
	if m.view != ViewConfigure {
		t.Fatalf("expected view ViewConfigure after Enter, got %v", m.view)
	}

	// Esc returns to Step 1
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = newM.(*Model)
	if m.view != ViewOpenGame {
		t.Fatalf("expected view ViewOpenGame after Esc, got %v", m.view)
	}

	// Sem jogo detectado na pasta, Enter em Configurar não inicia nada.
	m.setGame(t.TempDir(), nil)
	m.view = ViewConfigure
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newM.(*Model)
	if m.view != ViewConfigure || m.statusMsg == "" || m.job != nil {
		t.Fatalf("esperava permanecer em Configurar com aviso, view=%v status=%q", m.view, m.statusMsg)
	}

	// Revisar volta ao Resultado com Esc
	m.view = ViewReviewing
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = newM.(*Model)
	if m.view != ViewResult {
		t.Fatalf("expected view ViewResult, got %v", m.view)
	}

	// From Step 4, 'n' starts a new game (returns to Step 1)
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = newM.(*Model)
	if m.view != ViewOpenGame {
		t.Fatalf("expected view ViewOpenGame, got %v", m.view)
	}
}

func TestModel_KeyInteractions(t *testing.T) {
	game, _ := writeGame(t)
	m := NewModel(game)

	// Navigation in Step 1
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.selectedFolderIndex != 1 {
		t.Errorf("expected selectedFolderIndex 1, got %d", m.selectedFolderIndex)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedFolderIndex != 0 {
		t.Errorf("expected selectedFolderIndex 0, got %d", m.selectedFolderIndex)
	}

	// Move to Step 2
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Toggle incremental with Space
	origInc := m.incremental
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	if m.incremental == origInc {
		t.Errorf("expected incremental to toggle on space")
	}

	// Change provider with Left/Right
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.selectedProvider != 1 {
		t.Errorf("expected selectedProvider 1, got %d", m.selectedProvider)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if m.selectedProvider != 0 {
		t.Errorf("expected selectedProvider 0, got %d", m.selectedProvider)
	}

	// Move to Reviewing
	m.view = ViewReviewing
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.selectedFilter != 1 {
		t.Errorf("expected selectedFilter 1 after Tab, got %d", m.selectedFilter)
	}
}

func TestModel_Rendering(t *testing.T) {
	m := NewModel(".")

	views := []ViewState{ViewOpenGame, ViewConfigure, ViewTranslating, ViewReviewing, ViewResult}
	for _, v := range views {
		m.view = v
		out := m.View()
		if len(out) == 0 {
			t.Errorf("view %v rendered empty string", v)
		}
		if !strings.Contains(out, "Slime") {
			t.Errorf("view %v output missing 'Slime'", v)
		}
	}

	// Test quit rendering
	m.quitting = true
	quitOut := m.View()
	if !strings.Contains(quitOut, "finalizado") {
		t.Errorf("expected quit message in view output, got: %s", quitOut)
	}
}

func TestModel_QuitKeys(t *testing.T) {
	m := NewModel(".")

	// 'q' in ViewOpenGame quits
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if !m.quitting || cmd == nil {
		t.Fatalf("expected quitting true and quit cmd on 'q'")
	}

	// reset
	m.quitting = false
	// ctrl+c always quits
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !m.quitting || cmd == nil {
		t.Fatalf("expected quitting true and quit cmd on ctrl+c")
	}
}

func TestConfigureShowsExtractorOptionsAndAcceptsInput(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.csv"), []byte("id,text\n1,hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewModel(dir)
	m.view = ViewConfigure
	if !strings.Contains(m.View(), "Delimitador") {
		t.Fatal("a tela Configurar devia listar as opções do CSV detectado")
	}
	for !m.editingText() {
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n', 'o', 't', 'e'}})
	if got := m.fieldValues["csv.columns"]; got != "note" {
		t.Errorf("csv.columns = %q, esperava note", got)
	}
}

// Na tela Configurar, ↑↓ escolhem a linha e ←→ mudam só o valor dela; num campo de
// texto as letras são digitadas e as setas não podem trocar o serviço por baixo do usuário.
func TestConfigureNavigatesByFocusedRow(t *testing.T) {
	game, _ := writeGame(t)
	m := NewModel(game)
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	key := func(k tea.KeyType) { m.Update(tea.KeyMsg{Type: k}) }

	key(tea.KeyDown) // origem
	key(tea.KeyLeft)
	if m.sourceLang != "it" {
		t.Errorf("← na origem devia voltar ja→it, deu %q", m.sourceLang)
	}
	key(tea.KeyDown) // destino
	key(tea.KeyRight)
	if m.targetLang != "en" || m.sourceLang != "it" {
		t.Errorf("→ no destino devia mudar só o destino: origem=%q destino=%q", m.sourceLang, m.targetLang)
	}

	key(tea.KeyUp)
	key(tea.KeyUp) // serviço
	key(tea.KeyLeft)
	if m.providers[m.selectedProvider] != i18n.T("tui_provider_memory") {
		t.Errorf("← no primeiro serviço devia dar a volta até o último, deu %q", m.providers[m.selectedProvider])
	}
	key(tea.KeyLeft) // Ollama: ganha os campos de modelo e endereço
	for !m.editingText() {
		key(tea.KeyDown)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("sdx")})
	key(tea.KeyRight)
	if got := m.fieldValues["ollama_model"]; got != "sdx" || providerIDs[m.selectedProvider] != "ollama" {
		t.Errorf("campo em foco devia receber as letras e manter o Ollama: valor=%q serviço=%d", got, m.selectedProvider)
	}
	if m.targetLang != "en" || m.enableProxies {
		t.Error("atalhos s/d/x não podem agir enquanto se digita num campo")
	}

	key(tea.KeyUp) // verificação pós-tradução
	if m.focusedRow().kind != rowCheck {
		t.Fatalf("esperava foco em rowCheck, está em %v", m.focusedRow().kind)
	}
	key(tea.KeyUp) // incremental: proxies não aparece fora do Google
	if m.focusedRow().kind != rowIncremental {
		t.Fatalf("esperava foco em incremental, está em %v", m.focusedRow().kind)
	}
}

func TestConfigureBoolFieldTogglesInsteadOfTyping(t *testing.T) {
	m := NewModel(t.TempDir())
	m.setGame(t.TempDir(), &detector.DetectionResult{Engine: "wolfrpg"})
	m.view = ViewConfigure
	for m.focusedRow().field.Key != formats.OptWolfPreserveTit {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	if got := m.extractorOptions()[formats.OptWolfPreserveTit]; got != "false" {
		t.Errorf("espaço devia desligar o padrão true, opção = %q", got)
	}
}

// Nenhuma linha pode passar da largura do terminal, nem com texto japonês (2 colunas por letra).
func TestViewsFitTerminalWidth(t *testing.T) {
	game, _ := writeGame(t)
	for _, width := range []int{60, 80, 120} {
		m := NewModel(game)
		m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
		m.selectedProvider = 2
		m.detectedGame.GameName = strings.Repeat("勇者の旅", 10)
		m.snapshot.Files = []job.FileProgress{{Path: strings.Repeat("マップ/", 20), Status: "error", Message: strings.Repeat("失敗", 30)}}
		m.reviewItems = []job.ReviewItem{{Source: strings.Repeat("こんにちは", 30), Target: "olá", File: "Map001.json"}}
		for _, v := range []ViewState{ViewOpenGame, ViewConfigure, ViewTranslating, ViewReviewing, ViewResult} {
			m.view = v
			lines := strings.Split(m.View(), "\n")
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > width {
					t.Errorf("largura %d, view %v, linha %d com %d colunas: %q", width, v, i, w, ansi.Strip(l))
				}
			}
			if v != ViewConfigure {
				continue
			}
			// Bordas das caixas alinhadas: toda linha da caixa tem a mesma largura que o topo.
			var boxW int
			for _, l := range lines {
				l = strings.TrimSpace(ansi.Strip(l))
				switch {
				case strings.HasPrefix(l, "╭"):
					boxW = ansi.StringWidth(strings.SplitAfter(l, "╮")[0])
				case boxW > 0 && strings.HasPrefix(l, "│"):
					if got := ansi.StringWidth(l[:strings.Index(l[3:], "│")+3+len("│")]); got != boxW {
						t.Errorf("largura %d: linha da caixa com %d colunas, topo com %d: %q", width, got, boxW, l)
					}
				}
			}
		}
	}
}

// A mensagem termina com o que fazer; cortada na largura do terminal, perderia isso.
func TestResultShowsWholeProviderFailure(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	for _, l := range i18n.Supported {
		i18n.Set(l)
		for _, runErr := range []error{provider.ErrCircuitBreakerOpen, job.ErrRateLimited, job.ErrProxiesLimited} {
			for _, width := range []int{minContentWidth, 80} {
				m := NewModel(t.TempDir())
				m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
				m.view, m.runErr = ViewResult, runErr
				out := ansi.Strip(m.View())
				if !strings.Contains(strings.Join(strings.Fields(out), " "), session.RunErrorText(runErr)) {
					t.Errorf("%s, %d colunas: mensagem cortada:\n%s", l, width, out)
				}
			}
		}
	}
}

// Pode faltar na tradução o texto das classes não lidas. A tela as cita sem tratar o arquivo como
// parcial ou com erro, e sem empurrar o código de saída para fora de um terminal comum.
func TestResultNamesTheClassesThatCouldNotBeRead(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	const path = "Game_Data/StreamingAssets/Languages/es_translation.tjson"
	classes := []string{"ANToolkit.Localization.Translation", "ANToolkit.Localization.UILocalization",
		"Asuna.NewMissions.NewMissionTask", "TMPro.TMP_Text", "TMPro.TextMeshPro", "TMPro.TextMeshProUGUI", "UnityEngine.UI.Text"}
	show := func(height int, statusMsg string, runErr error, f job.FileProgress, others ...job.FileProgress) (screen, text string) {
		m := NewModel(t.TempDir())
		m.Update(tea.WindowSizeMsg{Width: 80, Height: height})
		m.view, m.runErr, m.statusMsg = ViewResult, runErr, statusMsg
		m.snapshot.SegmentsNew, m.snapshot.SegmentsCached = 12345, 12345 // as contagens ocupam duas linhas
		f.Path, f.Unread = path, classes
		f.Message = f.MessageNaming(3)
		m.snapshot.Files = append([]job.FileProgress{{Path: "lido.json", Status: event.StatusSuccess}, f}, others...)
		screen = ansi.Strip(m.View())
		return screen, strings.Join(strings.Fields(screen), " ")
	}
	var tags map[event.StatusType]string
	check := func(statusMsg string, runErr error, f job.FileProgress, out, text string) {
		t.Helper()
		where := fmt.Sprintf("%s, %v, rodapé %q", i18n.Current(), runErr, statusMsg)
		for _, want := range []string{strings.TrimSpace(i18n.T("tui_result_exit", 0)), tags[f.Status] + " " + path + ":", classes[0], session.RunErrorText(runErr), statusMsg} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: falta %q na tela:\n%s", where, want, out)
			}
		}
		if !regexp.MustCompile(`(e mais|and) [4-6]`).MatchString(text) {
			t.Errorf("%s: falta a contagem das outras classes:\n%s", where, out)
		}
		if !strings.Contains(text, f.Outcome) && !strings.Contains(text, "…") {
			t.Errorf("%s: o fim da mensagem sumiu sem reticências:\n%s", where, out)
		}
		if n := len(strings.Split(out, "\n")); n > 24 {
			t.Errorf("%s: a tela tem %d linhas num terminal de 24", where, n)
		}
	}
	for _, l := range i18n.Supported {
		i18n.Set(l)
		tags = map[event.StatusType]string{
			event.StatusSuccess: strings.TrimSpace(i18n.T("tui_tag_notice")), event.StatusPartial: strings.TrimSpace(i18n.T("tui_tag_partial")),
		}
		success := job.FileProgress{Status: event.StatusSuccess, Outcome: i18n.T("job_file_done")}
		partial := job.FileProgress{Status: event.StatusPartial, Outcome: i18n.T("job_file_partial", 1234, 12345)}

		out, text := show(40, "", nil, success)
		whole := success
		whole.Unread = classes
		for _, want := range []string{strings.TrimSpace(i18n.T("tui_tag_notice")) + " " + path + ": " + whole.MessageNaming(3), "● 2 ", "● 0 "} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: falta %q na tela:\n%s", l, want, out)
			}
		}
		if strings.Contains(out, "lido.json") {
			t.Errorf("%s: um arquivo sem aviso não entra na lista:\n%s", l, out)
		}

		for _, tc := range []struct {
			file   job.FileProgress
			runErr error
		}{
			{success, nil},
			{partial, provider.ErrCircuitBreakerOpen}, {partial, job.ErrRateLimited}, {partial, job.ErrProxiesLimited},
		} {
			for _, statusMsg := range []string{"", "aviso do rodapé"} {
				failed := job.FileProgress{Path: "quebrado.json", Status: event.StatusError, Message: i18n.T("job_file_extract_fail", "EOF")}
				out, text := show(24, statusMsg, tc.runErr, tc.file, failed)
				if !strings.Contains(text, failed.Path) && !strings.Contains(text, i18n.T("tui_trans_more", 1)) {
					t.Errorf("%s, %v, rodapé %q: o arquivo com erro sumiu:\n%s", l, tc.runErr, statusMsg, out)
				}
				check(statusMsg, tc.runErr, tc.file, out, text)
				out, text = show(24, statusMsg, tc.runErr, tc.file)
				check(statusMsg, tc.runErr, tc.file, out, text)
			}
		}
	}
}

// noticeScreen mostra o resultado com o aviso de três classes entre before e after arquivos com erro.
func noticeScreen(t *testing.T, height, before, after int) string {
	t.Helper()
	m := NewModel(t.TempDir())
	m.Update(tea.WindowSizeMsg{Width: 80, Height: height})
	m.view, m.statusMsg = ViewResult, strings.Repeat("rodapé ", 20)
	notice := job.FileProgress{Path: "es_translation.tjson", Status: event.StatusSuccess, Outcome: strings.Repeat("resultado ", 12) + "fim",
		Unread: []string{"T." + strings.Repeat("First", 8), "T." + strings.Repeat("Second", 8), "T." + strings.Repeat("Third", 8)}}
	notice.Message = notice.MessageNaming(3)
	failed := job.FileProgress{Path: "quebrado.json", Status: event.StatusError, Message: strings.Repeat("falhou ", 20)}
	m.snapshot.Files = slices.Concat([]job.FileProgress{{Path: "lido.json", Status: event.StatusSuccess}},
		slices.Repeat([]job.FileProgress{failed}, before), []job.FileProgress{notice}, slices.Repeat([]job.FileProgress{failed}, after))
	files := slices.Clone(m.snapshot.Files)
	out := ansi.Strip(m.View())
	if !slices.EqualFunc(m.snapshot.Files, files, func(a, b job.FileProgress) bool { return a.Path == b.Path }) {
		t.Error("desenhar a tela mudou os arquivos do job")
	}
	for l := range strings.SplitSeq(out, "\n") {
		if strings.HasSuffix(l, "…") {
			t.Errorf("altura %d: o texto cortado encosta na borda do terminal: %q", height, l)
		}
	}
	return out
}

func TestResultWithNoticeKeepsTheExitCodeOnTheScreen(t *testing.T) {
	for before := range 6 {
		for after := range 6 {
			out := noticeScreen(t, 24, before, after)
			if !strings.Contains(out, strings.TrimSpace(i18n.T("tui_result_exit", 0))) {
				t.Errorf("%d erros antes e %d depois: o código de saída sumiu:\n%s", before, after, out)
			}
			tagged := strings.TrimSpace(i18n.T("tui_tag_error")) + " quebrado.json: falhou"
			if before > 0 && !strings.Contains(strings.Join(strings.Fields(out), " "), tagged) {
				t.Errorf("%d erros antes e %d depois: falta um arquivo com a etiqueta de erro:\n%s", before, after, out)
			}
		}
	}
}

// Cada linha a mais do terminal mostra mais do aviso, até a mensagem caber inteira.
func TestNoticeUsesTheRowsOfTheTerminal(t *testing.T) {
	for before := range 2 {
		// state conta as classes citadas e diz se a mensagem está inteira e se há linha em branco depois dela.
		state := func(height int) (named int, whole, blank bool, out string) {
			out = noticeScreen(t, height, before, 0)
			for _, class := range []string{"T.First", "T.Second", "T.Third"} {
				if strings.Contains(out, class) {
					named++
				}
			}
			lines := strings.Split(out, "\n")
			box := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "╭") })
			return named, named == 3 && strings.Contains(out, "fim"), box > 0 && strings.TrimSpace(lines[box-1]) == "", out
		}
		height := 40
		for ; height > 0; height-- {
			if _, whole, _, _ := state(height); !whole {
				break
			}
		}
		if _, _, blank, out := state(height + 1); !blank || len(strings.Split(out, "\n")) != height+1 {
			t.Errorf("%d erros antes: a mensagem inteira e a linha em branco deveriam aparecer assim que cabem em %d linhas:\n%s", before, height+1, out)
		}
		if named, _, _, out := state(height); named != 2 {
			t.Errorf("%d erros antes: com uma linha a menos, %d classes citadas, esperava 2:\n%s", before, named, out)
		}
		for ; height >= 24; height-- {
			if named, _, _, out := state(height); named == 0 {
				t.Errorf("%d erros antes: nenhuma classe citada em %d linhas:\n%s", before, height, out)
			}
		}
	}
}

func TestNoticeIsIndentedUnderItsFile(t *testing.T) {
	column := func(text string) int {
		for l := range strings.SplitSeq(noticeScreen(t, 40, 0, 0), "\n") {
			if before, _, ok := strings.Cut(l, text); ok {
				return ansi.StringWidth(before)
			}
		}
		return -1
	}
	if tag, message := column("▲ "+strings.TrimSpace(i18n.T("tui_tag_notice"))), column("Textos não lidos"); tag < 0 || message <= tag {
		t.Errorf("a mensagem começa na coluna %d e a etiqueta do arquivo na %d", message, tag)
	}
}

// Num terminal ainda menor o código de saída pode sair, mas o aviso não.
func TestShortResultStillNamesAClassThatCouldNotBeRead(t *testing.T) {
	if out := noticeScreen(t, 18, 0, 0); !strings.Contains(out, "es_translation.tjson") || !strings.Contains(out, "T.First") {
		t.Errorf("o aviso sumiu da tela:\n%s", out)
	}
	if out := noticeScreen(t, 3, 0, 0); !strings.Contains(out, "Slime") {
		t.Errorf("sem altura para o corpo, a tela inteira deveria ser desenhada:\n%s", out)
	}
}

// A lista só encolhe para caber por causa de um aviso.
func TestResultWithoutNoticeKeepsItsRows(t *testing.T) {
	m := NewModel(t.TempDir())
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.view = ViewResult
	for i := range maxFileRows + 2 {
		status := []event.StatusType{event.StatusError, event.StatusPartial}[i%2]
		m.snapshot.Files = append(m.snapshot.Files, job.FileProgress{Path: fmt.Sprintf("%d.json", i), Status: status, Message: "falhou"})
	}
	out := ansi.Strip(m.View())
	if got := strings.Count(out, ".json: falhou"); got != maxFileRows {
		t.Errorf("%d arquivos listados, esperava %d:\n%s", got, maxFileRows, out)
	}
	lines := strings.Split(out, "\n")
	more := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, i18n.T("tui_trans_more", 2)) })
	if more < 0 || strings.TrimSpace(lines[more+1]) != "" {
		t.Errorf("falta a contagem do resto seguida de uma linha em branco:\n%s", out)
	}
}

func TestViewKeepsHeaderWhenTerminalIsShort(t *testing.T) {
	game, _ := writeGame(t)
	m := NewModel(game)
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	m.view = ViewConfigure
	m.selectedProvider = 2
	out := m.View()
	if n := len(strings.Split(out, "\n")); n > 20 {
		t.Errorf("view com %d linhas num terminal de 20", n)
	}
	if !strings.Contains(out, "Slime") || !strings.Contains(out, "enter") {
		t.Error("cabeçalho e rodapé precisam continuar visíveis")
	}
}

func TestReviewShowsDetailsInShortTerminal(t *testing.T) {
	game, _ := writeGame(t)
	m := NewModel(game)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 22})
	m.view = ViewReviewing
	m.selectedFilter = 1
	for i := 0; i < 15; i++ {
		m.reviewItems = append(m.reviewItems, job.ReviewItem{
			ID:     "Armors.json#item:" + string(rune('a'+i)),
			File:   "Armors.json",
			Source: "大盾",
			Target: "大盾",
			Status: "partial",
		})
	}
	out := ansi.Strip(m.View())
	for _, want := range []string{"1/15", "[Armors.json]", "Arquivo:", "Origem:", "Tradução:"} {
		if !strings.Contains(out, want) {
			t.Errorf("esperava %q na tela de revisão:\n%s", want, out)
		}
	}
}

func TestFileTagsHaveTheSameWidth(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	for _, l := range i18n.Supported {
		i18n.Set(l)
		width := ansi.StringWidth(i18n.T("tui_tag_error"))
		for _, tag := range []string{"tui_tag_partial", "tui_tag_notice"} {
			if got := ansi.StringWidth(i18n.T(tag)); got != width {
				t.Errorf("%s: %s tem %d colunas, esperava %d", l, tag, got, width)
			}
		}
	}
}
