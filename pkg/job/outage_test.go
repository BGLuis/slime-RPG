package job

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

// outageProvider envia um texto por vez e falha com os erros de fail, em ordem,
// depois das primeiras healthy chamadas. O último erro se repete; nil é um sucesso.
type outageProvider struct {
	healthy     int
	concurrency int
	fail        []error
	refused     string // se preenchido, só este texto falha

	mu    sync.Mutex
	calls int
}

func (p *outageProvider) ID() string { return "google" }

func (p *outageProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{MaxChars: 5000, MaxItems: 1, Concurrency: p.concurrency}
}

func (p *outageProvider) TranslateBatch(_ context.Context, texts []string, _, _ string) ([]string, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.mu.Unlock()
	time.Sleep(time.Second)
	if failed := call - p.healthy; failed > 0 && len(p.fail) > 0 && (p.refused == "" || p.refused == texts[0]) {
		if err := p.fail[min(failed, len(p.fail))-1]; err != nil {
			return nil, err
		}
	}
	return []string{"PT[" + texts[0] + "]"}, nil
}

// outageRun roda o job numa bolha do synctest, em que o backoff não custa tempo
// real. Sem Memória de Tradução: a goroutine do database/sql prenderia a bolha.
func outageRun(t *testing.T, cfg Config, prov provider.Provider) (snap Snapshot, err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var j *Job
		j, err = runJob(t, cfg, nil, prov)
		snap = j.Snapshot()
	})
	return snap, err
}

func TestOutageFromTheStartFailsTheRun(t *testing.T) {
	game := writeGame(t)
	snap, err := outageRun(t, baseConfig(game), &outageProvider{concurrency: 10, fail: []error{provider.ErrUnavailable}})
	if !errors.Is(err, provider.ErrCircuitBreakerOpen) {
		t.Fatalf("esperava ErrCircuitBreakerOpen, obteve %v", err)
	}
	if snap.ExitCode != 1 || snap.RateLimited {
		t.Errorf("snapshot = %+v", snap)
	}
	if read(t, filepath.Join(game, "www", "data", "Map001.json")) != mapJSON {
		t.Error("sem traduções o mapa deveria continuar igual ao original")
	}
}

// A queda no meio não pode jogar fora o que já foi traduzido, e o que faltou
// precisa ficar parcial para a próxima execução incremental tentar de novo.
func TestOutageMidwayKeepsWhatWasTranslated(t *testing.T) {
	const mapRel, systemRel = "www/data/Map001.json", "www/data/System.json"
	game := writeGame(t)
	cfg := baseConfig(game)
	cfg.Incremental = true

	// O mapa vem antes do System.json e tem dois textos.
	_, err := outageRun(t, cfg, &outageProvider{healthy: 2, concurrency: 1, fail: []error{provider.ErrUnavailable}})
	if !errors.Is(err, provider.ErrCircuitBreakerOpen) {
		t.Fatalf("esperava ErrCircuitBreakerOpen, obteve %v", err)
	}
	mapOut := read(t, filepath.Join(game, filepath.FromSlash(mapRel)))
	if !strings.Contains(mapOut, "PT[こんにちは]") || !strings.Contains(mapOut, "PT[勝利！]") {
		t.Errorf("mapa traduzido antes da queda não foi gravado: %s", mapOut)
	}
	meta := metadata.Load(game)
	if meta == nil {
		t.Fatal("meta.json não gravado")
	}
	if got := meta.Files[mapRel].Status; got != metadata.StatusSuccess {
		t.Errorf("status do mapa = %q, esperava %q", got, metadata.StatusSuccess)
	}
	if got := meta.Files[systemRel].Status; got != metadata.StatusPartial {
		t.Errorf("status do System.json = %q, esperava %q", got, metadata.StatusPartial)
	}

	snap, err := outageRun(t, cfg, &outageProvider{concurrency: 1})
	if err != nil || snap.ExitCode != 0 {
		t.Fatalf("com o provedor de volta: err=%v exit=%d", err, snap.ExitCode)
	}
	if len(snap.Files) != 1 || snap.Files[0].Path != systemRel || snap.Files[0].Status != event.StatusSuccess {
		t.Errorf("só o arquivo parcial deveria ser refeito: %+v", snap.Files)
	}
	if !strings.Contains(read(t, filepath.Join(game, filepath.FromSlash(systemRel))), "PT[勇者の旅]") {
		t.Error("System.json não foi completado na segunda execução")
	}
}

// Dois lotes em voo na última tentativa: um esgota as tentativas e abre o circuito,
// o outro recebe um 429. O 429 tem uma saída que o usuário pode tomar (proxies ou
// VPN), então a mensagem dele vence.
func TestOutageWithRateLimitReportsRateLimit(t *testing.T) {
	game := writeGame(t)
	fail := slices.Repeat([]error{provider.ErrUnavailable}, 9)
	fail = append(fail, provider.ErrRateLimited)
	snap, err := outageRun(t, baseConfig(game), &outageProvider{concurrency: 2, fail: fail})
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("esperava ErrRateLimited, obteve %v", err)
	}
	if !snap.RateLimited || snap.ExitCode != 1 {
		t.Errorf("snapshot = %+v", snap)
	}
}

type batchProvider interface {
	provider.Provider
	Capabilities() provider.Capabilities
}

type proxiedProvider struct{ batchProvider }

func (proxiedProvider) CanBypassRateLimit() bool { return true }

// Com os proxies ligados o 429 só derruba o job quando eles também falham. O erro
// precisa citar o limite, e sem mandar ligar os proxies que já estão ligados.
func TestOutageAfterRateLimitWithProxies(t *testing.T) {
	limited, down := provider.ErrRateLimited, provider.ErrUnavailable
	for _, tc := range []struct {
		name string
		prov *outageProvider
		want error
	}{
		{"429 persistente", &outageProvider{concurrency: 1, fail: []error{limited}}, ErrProxiesLimited},
		{"proxies caem depois do 429", &outageProvider{concurrency: 1, fail: []error{limited, down}}, ErrProxiesLimited},
		{"429 superado antes da queda", &outageProvider{concurrency: 1, fail: []error{limited, nil, down}}, provider.ErrCircuitBreakerOpen},
		// Os outros textos dão certo enquanto um esgota as tentativas: o arquivo dele
		// fica parcial, mas o provedor está no ar.
		{"429 em um só texto", &outageProvider{concurrency: 2, fail: []error{limited}, refused: "こんにちは"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prov := proxiedProvider{tc.prov}
			snap, err := outageRun(t, baseConfig(writeGame(t)), prov)
			if !errors.Is(err, tc.want) {
				t.Fatalf("esperava %v, obteve %v", tc.want, err)
			}
			if limited := tc.want == ErrProxiesLimited; snap.RateLimited != limited || (snap.ExitCode == 1) != (tc.want != nil) {
				t.Errorf("snapshot = %+v", snap)
			}
			if partial := slices.ContainsFunc(snap.Files, func(f FileProgress) bool { return f.Status == event.StatusPartial }); !partial {
				t.Errorf("nenhum arquivo parcial: %+v", snap.Files)
			}
		})
	}
}

// Um texto perdido por 429 no começo não explica uma queda bem depois: culpar o
// limite mandaria o usuário esperar em vez de conferir o serviço.
func TestOutageLongAfterRateLimitDoesNotBlameIt(t *testing.T) {
	lines := interruptedLines(100)
	game, _ := interruptedGame(t, lines)
	refused := 0
	answer := func(_ context.Context, call int, text string) (string, error) {
		time.Sleep(time.Second)
		switch {
		case text == lines[0]:
			refused++
			return "", provider.ErrRateLimited
		case call > 60:
			return "", provider.ErrUnavailable
		}
		return "PT " + text, nil
	}
	snap, err := outageRun(t, baseConfig(game), proxiedProvider{&interruptedProvider{concurrency: 2, answer: answer}})
	if refused != 5 {
		t.Fatalf("o texto recusado deveria esgotar as 5 tentativas antes da queda, foram %d", refused)
	}
	if !errors.Is(err, provider.ErrCircuitBreakerOpen) || snap.RateLimited {
		t.Errorf("err = %v, RateLimited = %v", err, snap.RateLimited)
	}
}

// Quem abre o circuito pode ser outro lote, enquanto o que recebeu o 429 ainda espera
// a vez de tentar de novo.
func TestOutageOpenedByAnotherBatchStillNamesRateLimit(t *testing.T) {
	lines := interruptedLines(2)
	game, _ := interruptedGame(t, lines)
	limited := false
	answer := func(_ context.Context, _ int, text string) (string, error) {
		if text == lines[0] && !limited {
			limited = true
			time.Sleep(5 * time.Second)
			return "", provider.ErrRateLimited
		}
		time.Sleep(time.Second)
		return "", provider.ErrUnavailable
	}
	snap, err := outageRun(t, baseConfig(game), proxiedProvider{&interruptedProvider{concurrency: 2, answer: answer}})
	if !errors.Is(err, ErrProxiesLimited) || !snap.RateLimited {
		t.Errorf("err = %v, RateLimited = %v", err, snap.RateLimited)
	}
}
