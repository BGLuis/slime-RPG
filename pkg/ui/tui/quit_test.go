package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	tea "github.com/charmbracelet/bubbletea"
)

// quitProvider manda um texto por lote e só responde quando o teste libera,
// mesmo com o job cancelado: é o lote que já estava a caminho.
type quitProvider struct {
	asked  chan context.Context
	answer chan struct{}
}

func (*quitProvider) ID() string { return "google" }

func (*quitProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{MaxChars: 5000, MaxItems: 1, Concurrency: 1}
}

func (q *quitProvider) TranslateBatch(ctx context.Context, texts []string, _, _ string) ([]string, error) {
	q.asked <- ctx
	<-q.answer
	return []string{"PT[" + texts[0] + "]"}, nil
}

// quitTranslating dispara o job e volta com o primeiro lote no provedor.
func quitTranslating(t *testing.T) (p *pump, prov *quitProvider, batch context.Context, mapPath string) {
	t.Helper()
	game, mapPath := writeGame(t)
	prov = &quitProvider{asked: make(chan context.Context, 8), answer: make(chan struct{}, 8)}
	m := NewModel(game,
		WithProviderFactory(func(ProviderParams) (provider.Provider, error) { return prov, nil }),
		WithMemoryOpener(testMemory(t)))
	m.view = ViewConfigure
	p = newPump(t, m)
	p.key(enter)
	select {
	case batch = <-prov.asked:
	case <-time.After(10 * time.Second):
		t.Fatal("o job nunca chamou o provedor")
	}
	return p, prov, batch, mapPath
}

// quitMemorySize conta os textos da memória; falha se ela já foi fechada.
func quitMemorySize(t *testing.T, mem *memory.TranslationMemory) int {
	t.Helper()
	hits, err := mem.LookupBatch(context.Background(), "ja", "pt", "google", []string{"こんにちは", "勇者の旅"})
	if err != nil {
		t.Fatalf("a memória não pode estar fechada: %v", err)
	}
	return len(hits)
}

func TestQuittingWaitsForTheRunningJob(t *testing.T) {
	p, prov, batch, mapPath := quitTranslating(t)
	mem, opened := p.m.mem, p.m.openMemory

	if _, cmd := p.m.Update(ctrlC); cmd != nil || p.m.quitting {
		t.Fatal("o primeiro ctrl+c encerrou com o job em andamento")
	}
	if batch.Err() == nil {
		t.Error("o primeiro ctrl+c não cancelou o job")
	}
	if !strings.Contains(p.m.View(), "Encerrando…") {
		t.Errorf("a tela não mostra que o job está encerrando:\n%s", p.m.View())
	}
	if n := quitMemorySize(t, mem); n != 0 {
		t.Fatalf("%d textos na memória antes de o lote voltar", n)
	}

	prov.answer <- struct{}{}
	finished := false
	for !p.m.quitting {
		select {
		case msg := <-p.msgs:
			_, finished = msg.(runDoneMsg)
			_, cmd := p.m.Update(msg)
			if p.m.quitting && cmd == nil {
				t.Error("o fim do job não devolveu tea.Quit")
			}
			p.run(cmd)
		case <-time.After(10 * time.Second):
			t.Fatal("o fim do job não encerrou a TUI")
		}
	}
	if !finished {
		t.Error("encerrou antes do fim do job")
	}
	if p.m.mem != nil {
		t.Error("a memória deveria estar fechada depois de sair")
	}
	again, err := opened()
	if err != nil {
		t.Fatal(err)
	}
	if n := quitMemorySize(t, again); n != 1 {
		t.Errorf("%d textos na memória, esperava o lote que terminou depois do ctrl+c", n)
	}
	if got, _ := os.ReadFile(mapPath); string(got) != mapJSON {
		t.Errorf("o job cancelado gravou no jogo: %s", got)
	}
}

func TestSecondCtrlCForcesTheExitDuringAJob(t *testing.T) {
	p, prov, _, _ := quitTranslating(t)
	mem := p.m.mem
	p.key(ctrlC)
	_, cmd := p.m.Update(ctrlC)
	if cmd == nil || !p.m.quitting {
		t.Fatal("o segundo ctrl+c não encerrou")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("o segundo ctrl+c devolveu %T, esperava tea.QuitMsg", cmd())
	}
	quitMemorySize(t, mem)

	prov.answer <- struct{}{}
	p.until(func() bool { return p.m.finished })
}

func TestQuittingEndsAPausedJob(t *testing.T) {
	p, prov, _, _ := quitTranslating(t)
	p.until(func() bool { return p.m.snapshot.Phase == event.PhaseTranslating })
	p.key(runeKey('p'))
	if !p.m.paused {
		t.Fatal("p não pausou o job")
	}
	prov.answer <- struct{}{}
	p.until(func() bool { return p.m.snapshot.SegmentsNew > 0 })

	p.key(ctrlC)
	p.until(func() bool { return p.m.quitting })
	if !p.m.finished {
		t.Error("encerrou antes do fim do job")
	}
	if len(prov.asked) > 0 {
		t.Error("o job pausado pediu outro lote")
	}
}

// Quem cancela com c e logo sai também espera: o job ainda está encerrando.
func TestQuittingAfterCancelWaitsForTheJob(t *testing.T) {
	p, prov, _, _ := quitTranslating(t)
	p.key(runeKey('c'))
	p.key(ctrlC)
	if p.m.quitting {
		t.Fatal("encerrou com o job ainda em andamento")
	}
	prov.answer <- struct{}{}
	p.until(func() bool { return p.m.quitting })
}

// O fim do aviso diz o que se perde ao insistir em sair: cortado, ele não avisa.
func TestQuitWarningsFitIn80Columns(t *testing.T) {
	game, _ := writeGame(t)
	t.Cleanup(func() { i18n.Set(i18n.PT) })
	for _, lang := range []i18n.Lang{i18n.PT, i18n.EN} {
		i18n.Set(lang)
		m := NewModel(game)
		m.width = 80
		for _, key := range []string{"tui_review_leaving", "tui_job_stopping", "tui_check_stopping"} {
			m.statusMsg = i18n.T(key)
			if !strings.Contains(m.View(), m.statusMsg) {
				t.Errorf("%s em %v não cabe em 80 colunas: %q", key, lang, m.statusMsg)
			}
		}
	}
}
