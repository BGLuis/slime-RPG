package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	tea "github.com/charmbracelet/bubbletea"
)

func runeKey(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

// correctionsReviewing traduz o jogo e abre a revisão na fala do mapa.
func correctionsReviewing(t *testing.T) (p *pump, mapPath string) {
	t.Helper()
	game, mapPath := writeGame(t)
	m := NewModel(game,
		WithProviderFactory(func(ProviderParams) (provider.Provider, error) { return &fakeProvider{}, nil }),
		WithMemoryOpener(testMemory(t)))
	m.view = ViewConfigure
	p = newPump(t, m)
	p.key(enter)
	p.until(func() bool { return m.view == ViewResult })
	if m.runErr != nil {
		t.Fatal(m.runErr)
	}
	t.Cleanup(m.stopJob)
	p.key(runeKey('r'))
	return p, mapPath
}

// correctionsEdit acrescenta suffix à tradução da fala do mapa, pelo teclado.
func correctionsEdit(p *pump, suffix string) {
	p.t.Helper()
	for i := 0; p.m.selectedItem().Source != "こんにちは"; i++ {
		if i > len(p.m.reviewItems) {
			p.t.Fatal("a revisão não lista a fala do mapa")
		}
		p.key(tea.KeyMsg{Type: tea.KeyDown})
	}
	p.key(runeKey('e'))
	for _, r := range suffix {
		p.key(runeKey(r))
	}
	p.key(enter)
}

func mapHas(t *testing.T, mapPath, text string) bool {
	t.Helper()
	b, err := os.ReadFile(mapPath)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), text)
}

func TestLeavingTheReviewWritesTheCorrectionToTheGame(t *testing.T) {
	for name, key := range map[string]tea.KeyMsg{
		"esc": {Type: tea.KeyEsc}, "enter": enter, "ctrl+s": {Type: tea.KeyCtrlS},
	} {
		t.Run(name, func(t *testing.T) {
			p, mapPath := correctionsReviewing(t)
			correctionsEdit(p, "!")

			_, cmd := p.m.Update(key)
			if p.m.view != ViewResult || cmd == nil {
				t.Fatalf("view=%v cmd=%v, esperava o resultado e a gravação", p.m.view, cmd)
			}
			if mapHas(t, mapPath, "PT[こんにちは]!") {
				t.Fatal("a gravação não pode acontecer dentro do Update, que trava a tela")
			}
			p.run(cmd)
			p.until(func() bool { return p.m.writing == 0 })
			if !mapHas(t, mapPath, "PT[こんにちは]!") {
				t.Error("a correção não chegou ao mapa")
			}
			if !strings.Contains(p.m.statusMsg, "1 arquivo") {
				t.Errorf("aviso = %q", p.m.statusMsg)
			}
		})
	}
}

func TestLeavingTheReviewWithoutCorrectionsShowsNoWarning(t *testing.T) {
	p, _ := correctionsReviewing(t)
	p.key(tea.KeyMsg{Type: tea.KeyEsc})
	p.until(func() bool { return p.m.writing == 0 })
	if p.m.statusMsg != "" {
		t.Errorf("aviso = %q", p.m.statusMsg)
	}
}

func TestFailedWriteIsShownAndDoesNotTrapTheUser(t *testing.T) {
	p, mapPath := correctionsReviewing(t)
	correctionsEdit(p, "!")
	if err := os.Remove(mapPath); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mapPath, "ocupado"), 0o755); err != nil {
		t.Fatal(err)
	}

	p.key(tea.KeyMsg{Type: tea.KeyCtrlC})
	p.until(func() bool { return p.m.writing == 0 })
	if p.m.quitting || !strings.Contains(p.m.statusMsg, "Nem todas") {
		t.Fatalf("o erro precisa aparecer antes de sair: quitting=%v aviso=%q", p.m.quitting, p.m.statusMsg)
	}
	if strings.Contains(p.m.statusMsg, "\n") {
		t.Errorf("o aviso ocupa uma linha só: %q", p.m.statusMsg)
	}
	p.key(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !p.m.quitting {
		t.Error("a segunda tentativa deveria sair")
	}
}

// Sair com uma correção pendente grava no jogo antes, e só depois fecha a memória.
func TestQuittingWritesPendingCorrectionsFirst(t *testing.T) {
	p, mapPath := correctionsReviewing(t)
	correctionsEdit(p, "!")

	_, cmd := p.m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if p.m.quitting || p.m.mem == nil {
		t.Fatal("saiu antes de gravar a correção")
	}
	if p.key(runeKey('e')); p.m.editing {
		t.Error("uma correção feita durante a saída se perderia")
	}
	p.run(cmd)
	p.until(func() bool { return p.m.quitting })
	if !mapHas(t, mapPath, "PT[こんにちは]!") {
		t.Error("a correção não chegou ao mapa")
	}
	if p.m.mem != nil {
		t.Error("a memória deveria estar fechada depois de sair")
	}
}

// A verificação pode levar minutos: insistir em sair desiste da gravação e fecha.
func TestSecondCtrlCLeavesWithoutTheCorrections(t *testing.T) {
	p, mapPath := correctionsReviewing(t)
	correctionsEdit(p, "!")
	_, write := p.m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if p.m.writeCtx.Err() != nil || !strings.Contains(p.m.statusMsg, "sem levar as correções") {
		t.Fatalf("o primeiro ctrl+c só avisa: ctx=%v aviso=%q", p.m.writeCtx.Err(), p.m.statusMsg)
	}
	p.key(tea.KeyMsg{Type: tea.KeyCtrlC})
	p.run(write)
	p.until(func() bool { return p.m.writing == 0 })
	if !p.m.quitting {
		t.Errorf("deveria encerrar em vez de ficar aberto com o aviso %q", p.m.statusMsg)
	}
	if mapHas(t, mapPath, "PT[こんにちは]!") {
		t.Error("a gravação cancelada chegou ao mapa")
	}
}

func TestQuittingWaitsForAWriteInProgress(t *testing.T) {
	p, mapPath := correctionsReviewing(t)
	correctionsEdit(p, "!")
	_, write := p.m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if _, cmd := p.m.Update(runeKey('q')); cmd != nil || p.m.quitting {
		t.Fatal("q não pode encerrar com a gravação em curso")
	}
	p.run(write)
	p.until(func() bool { return p.m.quitting })
	if !mapHas(t, mapPath, "PT[こんにちは]!") {
		t.Error("a correção não chegou ao mapa")
	}
}

// Trocar de jogo ou verificar durante a gravação mexeria nos mesmos arquivos.
func TestResultKeysWaitForAWriteInProgress(t *testing.T) {
	p, _ := correctionsReviewing(t)
	correctionsEdit(p, "!")
	_, write := p.m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	p.key(runeKey('n'))
	if p.m.view != ViewResult || p.m.job == nil {
		t.Fatal("n trocou de jogo com a gravação em curso")
	}
	p.m.statusMsg = ""
	p.key(runeKey('v'))
	if p.m.statusMsg != i18n.T("tui_review_writing") {
		t.Errorf("v verificou o jogo com a gravação em curso: %q", p.m.statusMsg)
	}
	p.run(write)
	p.until(func() bool { return p.m.writing == 0 })
	p.key(runeKey('n'))
	if p.m.view != ViewOpenGame {
		t.Error("terminada a gravação, n deveria abrir outro jogo")
	}
}

// Voltar à revisão com a gravação em curso e corrigir de novo: vale a última.
func TestCorrectingAgainDuringTheWriteKeepsTheLastText(t *testing.T) {
	p, mapPath := correctionsReviewing(t)
	correctionsEdit(p, "!")
	p.key(tea.KeyMsg{Type: tea.KeyEsc})
	p.key(runeKey('r'))
	correctionsEdit(p, "?")
	p.key(tea.KeyMsg{Type: tea.KeyEsc})
	p.until(func() bool { return p.m.writing == 0 })
	if !mapHas(t, mapPath, `"PT[こんにちは]!?"`) {
		b, _ := os.ReadFile(mapPath)
		t.Errorf("mapa = %s", b)
	}
}

func TestReviewShowsTheMemoryError(t *testing.T) {
	p, mapPath := correctionsReviewing(t)
	if err := p.m.mem.Close(); err != nil {
		t.Fatal(err)
	}
	correctionsEdit(p, "!")
	if !strings.Contains(p.m.statusMsg, memory.ErrDBClosed.Error()) {
		t.Errorf("aviso = %q, esperava o erro da memória", p.m.statusMsg)
	}
	p.key(tea.KeyMsg{Type: tea.KeyEsc})
	p.until(func() bool { return p.m.writing == 0 })
	if mapHas(t, mapPath, "PT[こんにちは]!") {
		t.Error("uma correção que não foi salva não pode ir para o jogo")
	}
}
