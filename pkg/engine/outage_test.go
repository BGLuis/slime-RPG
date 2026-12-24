package engine

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/provider"
)

func outageTexts(n int) []string {
	texts := make([]string, n)
	for i := range texts {
		texts[i] = fmt.Sprintf("t%d", i)
	}
	return texts
}

func outageProvider(concurrency int, translate func([]string) ([]string, error)) *fakeProvider {
	return &fakeProvider{
		caps:      provider.Capabilities{MaxChars: 5000, MaxItems: 1, Concurrency: concurrency},
		translate: translate,
		delay:     10 * time.Millisecond,
	}
}

// Os lotes em voo falham juntos quando o provedor pisca: isso é uma falha só, e
// todos ainda têm tentativas para se recuperar.
func TestOutageBlipFailingEveryParallelBatchIsRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		e := New(outageProvider(10, func(texts []string) ([]string, error) {
			if calls.Add(1) <= 10 {
				return nil, provider.ErrUnavailable
			}
			return prefix(texts)
		}), Options{})

		got, err := e.TranslateBatch(context.Background(), outageTexts(100), "ja", "pt")
		if err != nil {
			t.Fatal(err)
		}
		if s := e.Stats(); s.Failed != 0 || s.CircuitOpen || s.Requests != 110 {
			t.Errorf("stats = %+v, esperava 110 requisições sem falha e circuito fechado", s)
		}
		for i, text := range got {
			if want := fmt.Sprintf("pt:t%d", i); text != want {
				t.Fatalf("texto %d = %q, esperava %q", i, text, want)
			}
		}
	})
}

// O jitter espalha as novas tentativas dos lotes paralelos; cada uma delas não
// pode contar como uma nova queda. O provedor volta em momentos diferentes, todos
// antes da quinta tentativa (a mais cedo possível sai em 7,5s).
func TestOutageShorterThanAllRetriesLosesNothing(t *testing.T) {
	for _, outage := range []time.Duration{600 * time.Millisecond, 2 * time.Second, 5 * time.Second, 7400 * time.Millisecond} {
		t.Run(outage.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				e := New(outageProvider(10, func(texts []string) ([]string, error) {
					if time.Since(start) < outage {
						return nil, provider.ErrUnavailable
					}
					return prefix(texts)
				}), Options{})

				if _, err := e.TranslateBatch(context.Background(), outageTexts(100), "ja", "pt"); err != nil {
					t.Fatal(err)
				}
				if s := e.Stats(); s.Failed != 0 || s.CircuitOpen {
					t.Errorf("stats = %+v, esperava nenhuma falha e circuito fechado", s)
				}
			})
		})
	}
}

// Fora do ar de vez, só os lotes já em voo gastam as tentativas deles.
func TestOutageForGoodStopsSendingBatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := New(outageProvider(10, func([]string) ([]string, error) {
			return nil, provider.ErrUnavailable
		}), Options{})

		if _, err := e.TranslateBatch(context.Background(), outageTexts(100), "ja", "pt"); err != nil {
			t.Fatal(err)
		}
		s := e.Stats()
		if !s.CircuitOpen || s.Failed != 100 {
			t.Errorf("stats = %+v, esperava circuito aberto e 100 falhas", s)
		}
		if s.Requests > 50 {
			t.Errorf("%d requisições, esperava no máximo 50 (10 lotes em voo x 5 tentativas)", s.Requests)
		}
	})
}

// Um lote que o provedor recusa sempre não desliga os outros, que seguem passando.
func TestOutageOfOneBatchKeepsTheOthersGoing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := outageProvider(2, func(texts []string) ([]string, error) {
			if texts[0] == "t0" {
				return nil, provider.ErrUnavailable
			}
			return prefix(texts)
		})
		p.delay = time.Second
		e := New(p, Options{})

		if _, err := e.TranslateBatch(context.Background(), outageTexts(40), "ja", "pt"); err != nil {
			t.Fatal(err)
		}
		if s := e.Stats(); s.Failed != 1 || s.CircuitOpen {
			t.Errorf("stats = %+v, esperava só o lote recusado sem tradução", s)
		}
	})
}

// Com respostas lentas, o único sucesso pode chegar logo depois da segunda tentativa
// do lote recusado: ele vale até a última, senão um texto ruim desligaria o provedor.
func TestOutageOfOneBatchWithSlowRepliesKeepsCircuitClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var healthy atomic.Int32
		p := outageProvider(2, func(texts []string) ([]string, error) {
			if texts[0] == "t0" {
				return nil, provider.ErrUnavailable
			}
			if healthy.Add(1) == 1 {
				time.Sleep(time.Second)
			} else {
				time.Sleep(20 * time.Second)
			}
			return prefix(texts)
		})
		p.delay = 0
		e := New(p, Options{})

		if _, err := e.TranslateBatch(context.Background(), outageTexts(10), "ja", "pt"); err != nil {
			t.Fatal(err)
		}
		if s := e.Stats(); s.Failed != 1 || s.CircuitOpen {
			t.Errorf("stats = %+v, esperava só o lote recusado sem tradução e circuito fechado", s)
		}
	})
}

// Quando a queda pega os últimos lotes, os que saíram junto com eles e deram certo
// não provam que o provedor continua no ar: não há lote seguinte para descobrir.
func TestOutageHittingTheLastBatchesOpensCircuit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		e := New(outageProvider(10, func(texts []string) ([]string, error) {
			if calls.Add(1) >= 10 {
				return nil, provider.ErrUnavailable
			}
			return prefix(texts)
		}), Options{})

		if _, err := e.TranslateBatch(context.Background(), outageTexts(10), "ja", "pt"); err != nil {
			t.Fatal(err)
		}
		if s := e.Stats(); !s.CircuitOpen || s.Failed != 1 {
			t.Errorf("stats = %+v, esperava circuito aberto e 1 falha", s)
		}
	})
}

// No fallback item a item cada resposta boa também prova que o provedor está no ar:
// o lote que esgota as tentativas nesse meio-tempo não pode desligá-lo.
func TestOutageOfOneBatchDuringPerItemFallbackKeepsCircuitClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		texts := outageTexts(40)
		p := outageProvider(2, func(batch []string) ([]string, error) {
			switch {
			case batch[0] == "t20":
				return nil, provider.ErrUnavailable
			case len(batch) > 1:
				return []string{"merged"}, nil
			}
			return prefix(batch)
		})
		p.caps.MaxItems = 20
		p.delay = time.Second
		e := New(p, Options{})

		got, err := e.TranslateBatch(context.Background(), texts, "ja", "pt")
		if err != nil {
			t.Fatal(err)
		}
		if s := e.Stats(); s.Failed != 20 || s.CircuitOpen {
			t.Errorf("stats = %+v, esperava só os 20 textos do lote recusado e circuito fechado", s)
		}
		if got[19] != "pt:t19" {
			t.Errorf("o fallback parou no meio: último texto = %q", got[19])
		}
	})
}
