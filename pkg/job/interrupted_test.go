package job

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

// interruptedProvider recebe um texto por chamada, o que torna "a chamada N"
// determinística, e deixa cada teste decidir o que acontece em cada chamada.
type interruptedProvider struct {
	concurrency int
	answer      func(ctx context.Context, call int, text string) (string, error)

	mu       sync.Mutex
	calls    int
	received []string
	answered []string
}

func (p *interruptedProvider) ID() string { return "google" }

func (p *interruptedProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{MaxItems: 1, Concurrency: p.concurrency}
}

func (p *interruptedProvider) TranslateBatch(ctx context.Context, texts []string, _, _ string) ([]string, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.received = append(p.received, texts...)
	p.mu.Unlock()

	out, err := p.answer(ctx, call, texts[0])
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.answered = append(p.answered, texts...)
	p.mu.Unlock()
	return []string{out}, nil
}

func interruptedTranslate(_ context.Context, _ int, text string) (string, error) {
	return "PT " + text, nil
}

func interruptedLines(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("これは%d番目の台詞です。", i+1)
	}
	return lines
}

// interruptedGame cria um jogo cujos únicos textos são as falas informadas.
func interruptedGame(t *testing.T, lines []string) (game, mapPath string) {
	t.Helper()
	var list []string
	for _, line := range lines {
		quoted, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, fmt.Sprintf(`{"code":401,"indent":0,"parameters":[%s]}`, quoted))
	}
	game = filepath.Join(t.TempDir(), "Hero")
	data := filepath.Join(game, "www", "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	mapPath = filepath.Join(data, "Map001.json")
	for path, content := range map[string]string{
		filepath.Join(data, "System.json"): `{"gameTitle":""}`,
		mapPath:                            `{"events":[null,{"id":1,"pages":[{"list":[` + strings.Join(list, ",") + `]}]}]}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return game, mapPath
}

func interruptedRun(t *testing.T, ctx context.Context, game string, mem *memory.TranslationMemory, prov provider.Provider) error {
	t.Helper()
	bus := event.NewBus()
	defer bus.Close()
	return NewJob(baseConfig(game), bus, mem, prov).Run(ctx)
}

func interruptedCount(t *testing.T, mem *memory.TranslationMemory) int {
	t.Helper()
	n, err := mem.Count(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

func interruptedSorted(texts []string) []string {
	out := slices.Clone(texts)
	slices.Sort(out)
	return out
}

func TestInterruptedRunKeepsFinishedTranslationsAndResumes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		onCall  func(ctx context.Context, cancel context.CancelFunc) error
		wantErr error
	}{
		{"autenticação recusada", func(context.Context, context.CancelFunc) error { return provider.ErrAuthFailed }, provider.ErrAuthFailed},
		{"cancelamento", func(ctx context.Context, cancel context.CancelFunc) error { cancel(); <-ctx.Done(); return ctx.Err() }, context.Canceled},
		// O provedor bloqueado não derruba o job, mas devolve os textos originais:
		// eles não podem virar tradução na memória.
		{"provedor bloqueado", func(context.Context, context.CancelFunc) error { return provider.ErrRateLimited }, ErrRateLimited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := interruptedLines(40)
			game, _ := interruptedGame(t, lines)
			mem := newMemory(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			first := &interruptedProvider{concurrency: 1, answer: func(ctx context.Context, call int, text string) (string, error) {
				if call >= 20 {
					return "", tc.onCall(ctx, cancel)
				}
				return "PT " + text, nil
			}}
			if err := interruptedRun(t, ctx, game, mem, first); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, esperava %v", err, tc.wantErr)
			}
			if got := interruptedCount(t, mem); got != 19 {
				t.Errorf("memória com %d traduções, esperava as 19 já respondidas", got)
			}

			second := &interruptedProvider{concurrency: 1, answer: interruptedTranslate}
			if err := interruptedRun(t, context.Background(), game, mem, second); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(second.received, lines[19:]) {
				t.Errorf("a segunda execução pediu %q, esperava só os que faltavam %q", second.received, lines[19:])
			}
			if got := interruptedCount(t, mem); got != 40 {
				t.Errorf("memória com %d traduções depois da segunda execução, esperava 40", got)
			}
		})
	}
}

func TestInterruptedConcurrentRunKeepsEveryAnsweredText(t *testing.T) {
	lines := interruptedLines(200)
	game, _ := interruptedGame(t, lines)
	mem := newMemory(t)

	first := &interruptedProvider{concurrency: 8, answer: func(_ context.Context, call int, text string) (string, error) {
		if call == 100 {
			return "", provider.ErrAuthFailed
		}
		return "PT " + text, nil
	}}
	if err := interruptedRun(t, context.Background(), game, mem, first); !errors.Is(err, provider.ErrAuthFailed) {
		t.Fatalf("err = %v, esperava ErrAuthFailed", err)
	}
	if got := interruptedCount(t, mem); got != len(first.answered) || got < 99 {
		t.Errorf("memória com %d traduções, o provedor respondeu %d", got, len(first.answered))
	}

	second := &interruptedProvider{concurrency: 8, answer: interruptedTranslate}
	if err := interruptedRun(t, context.Background(), game, mem, second); err != nil {
		t.Fatal(err)
	}
	if got := interruptedSorted(append(second.received, first.answered...)); !slices.Equal(got, interruptedSorted(lines)) {
		t.Errorf("as duas execuções juntas deveriam pedir cada texto uma vez, obteve %d de %d", len(got), len(lines))
	}
}

func TestInterruptedRunDoesNotKeepTranslationWithLostPlaceholder(t *testing.T) {
	broken := `\N[1]、こんにちは。`
	lines := append([]string{broken}, interruptedLines(10)...)
	game, _ := interruptedGame(t, lines)
	mem := newMemory(t)

	prov := &interruptedProvider{concurrency: 1, answer: func(_ context.Context, call int, text string) (string, error) {
		switch {
		case call == 1:
			return "Olá.", nil
		case call >= 5:
			return "", provider.ErrAuthFailed
		}
		return "PT " + text, nil
	}}
	if err := interruptedRun(t, context.Background(), game, mem, prov); !errors.Is(err, provider.ErrAuthFailed) {
		t.Fatalf("err = %v, esperava ErrAuthFailed", err)
	}
	if !strings.Contains(prov.received[0], "__XTOK_") {
		t.Fatalf("o primeiro texto deveria ir mascarado ao provedor: %q", prov.received[0])
	}
	if got := interruptedCount(t, mem); got != 3 {
		t.Errorf("memória com %d traduções, esperava as 3 íntegras", got)
	}
	if target, found, _ := mem.Lookup(context.Background(), "ja", "pt", "google", broken); found {
		t.Errorf("tradução que perdeu o placeholder foi gravada: %q", target)
	}
}

// Falas que só diferem no código protegido viram o mesmo texto mascarado e custam
// uma requisição: a resposta precisa ser gravada para cada uma delas.
func TestInterruptedRunKeepsEverySegmentBehindOneMaskedText(t *testing.T) {
	lines := append([]string{`\N[1]、こんにちは。`, `\N[2]、こんにちは。`}, interruptedLines(5)...)
	game, _ := interruptedGame(t, lines)
	mem := newMemory(t)

	prov := &interruptedProvider{concurrency: 1, answer: func(_ context.Context, call int, text string) (string, error) {
		if call >= 2 {
			return "", provider.ErrAuthFailed
		}
		return "PT " + text, nil
	}}
	if err := interruptedRun(t, context.Background(), game, mem, prov); !errors.Is(err, provider.ErrAuthFailed) {
		t.Fatalf("err = %v, esperava ErrAuthFailed", err)
	}
	for _, source := range lines[:2] {
		if target, _, _ := mem.Lookup(context.Background(), "ja", "pt", "google", source); target != "PT "+source {
			t.Errorf("tradução de %q = %q, esperava %q", source, target, "PT "+source)
		}
	}
}

// Cancelar durante a última resposta não deixa erro no provedor nem gravação
// pendente: mesmo assim o job tem de parar antes de alterar o jogo.
func TestCancelDuringLastAnswerStopsBeforeWritingTheGame(t *testing.T) {
	game, mapPath := interruptedGame(t, interruptedLines(5))
	original := read(t, mapPath)
	mem := newMemory(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	prov := &interruptedProvider{concurrency: 1, answer: func(_ context.Context, call int, text string) (string, error) {
		if call == 5 {
			cancel()
		}
		return "PT " + text, nil
	}}
	if err := interruptedRun(t, ctx, game, mem, prov); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, esperava context.Canceled", err)
	}
	if got := interruptedCount(t, mem); got != 5 {
		t.Errorf("memória com %d traduções, esperava 5", got)
	}
	if read(t, mapPath) != original {
		t.Error("um job cancelado não pode alterar o jogo")
	}
}

// interruptedBus chama onSaving quando o job anuncia a gravação final na memória.
type interruptedBus struct {
	event.Bus
	onSaving func()
}

func (b *interruptedBus) PublishEvent(topic event.EventType, payload any) {
	if ev, ok := payload.(event.PhaseChangedEvent); ok && strings.HasPrefix(ev.Message, "Salvando na Memória") {
		b.onSaving()
	}
	b.Bus.PublishEvent(topic, payload)
}

// Com todos os lotes já gravados, a gravação final não tem o que escrever e não
// falha por causa do cancelamento: o job precisa verificá-lo por conta própria.
func TestCancelDuringFinalStoreStopsBeforeWritingTheGame(t *testing.T) {
	game, mapPath := interruptedGame(t, interruptedLines(5))
	original := read(t, mapPath)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	saving := false
	bus := &interruptedBus{Bus: event.NewBus(), onSaving: func() { saving = true; cancel() }}
	defer bus.Close()

	prov := &interruptedProvider{concurrency: 1, answer: interruptedTranslate}
	err := NewJob(baseConfig(game), bus, newMemory(t), prov).Run(ctx)
	if !saving {
		t.Fatal("o job não anunciou a gravação final")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, esperava context.Canceled", err)
	}
	if read(t, mapPath) != original {
		t.Error("um job cancelado não pode alterar o jogo")
	}
}

func TestInterruptedRunReportsBatchesItCouldNotStore(t *testing.T) {
	for _, tc := range []struct {
		name      string
		interrupt func(cancel context.CancelFunc) error
		wantErr   error
	}{
		{"autenticação recusada", func(context.CancelFunc) error { return provider.ErrAuthFailed }, provider.ErrAuthFailed},
		{"cancelamento", func(cancel context.CancelFunc) error { cancel(); return context.Canceled }, context.Canceled},
	} {
		for _, storeFails := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/gravação falha=%v", tc.name, storeFails), func(t *testing.T) {
				game, _ := interruptedGame(t, interruptedLines(5))
				mem := newMemory(t)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				prov := &interruptedProvider{concurrency: 1, answer: func(_ context.Context, call int, text string) (string, error) {
					if call >= 2 {
						return "", tc.interrupt(cancel)
					}
					if storeFails {
						_ = mem.Close()
					}
					return "PT " + text, nil
				}}

				err := interruptedRun(t, ctx, game, mem, prov)
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, esperava %v", err, tc.wantErr)
				}
				want := i18n.T("err_step", "Translation", tc.wantErr)
				if storeFails {
					want += "; " + i18n.T("err_store_batch", memory.ErrDBClosed)
				}
				if err.Error() != want {
					t.Errorf("mensagem = %q, esperava %q", err, want)
				}
			})
		}
	}
}
