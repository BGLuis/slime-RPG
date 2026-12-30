// Package engine envia textos ao provedor de tradução com as garantias do
// TranslationEngine da versão Python: deduplicação, lotes dimensionados pelas
// capacidades do provedor, concorrência limitada, uma única camada de retry com
// backoff exponencial, circuit breaker e fallback item a item.
package engine

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/provider"
)

// Options ajusta o comportamento do motor. Campos zerados usam os padrões do Python.
type Options struct {
	MaxRetries int           // tentativas por lote (padrão 5); esgotá-las pode abrir o circuit breaker
	BaseDelay  time.Duration // atraso inicial do backoff (padrão 500ms)
	MaxDelay   time.Duration // teto do backoff (padrão 30s)

	// MemoryOnly devolve o texto original sem chamar o provedor (modo offline).
	MemoryOnly bool

	// CanBypassRateLimit informa se um HTTP 429 pode ser contornado, por exemplo
	// com o pool de proxies ativo. Sem isso o motor para de chamar o provedor, como
	// o Python faz quando o IP direto é bloqueado e não há proxies.
	CanBypassRateLimit func() bool

	// Wait bloqueia antes de cada lote enquanto o job estiver pausado.
	Wait func(ctx context.Context) error

	// OnProgress recebe a quantidade de textos únicos concluídos e o total.
	OnProgress func(done, total int)

	// OnBatch recebe cada lote assim que ele termina, mesmo que outro já tenha
	// falhado, para que o chamador guarde o que TranslateBatch descarta ao devolver
	// erro. Texto que o provedor não traduziu vem igual ao original. As chamadas
	// nunca são simultâneas.
	OnBatch func(texts, translations []string)

	// OnRateLimited é chamado a cada HTTP 429 recebido.
	OnRateLimited func()
	// OnAnswered é chamado a cada resposta sem erro do provedor. Um lote que falhou
	// também conta em OnProgress, que por isso não prova que o provedor voltou.
	OnAnswered func()
}

// Stats resume a última execução.
type Stats struct {
	Requests    int  // chamadas feitas ao provedor
	Successes   int  // sucessos que o circuito considera; 0 = nenhuma chamada voltou sem erro
	Failed      int  // textos devolvidos sem tradução após esgotar as tentativas
	RateLimited bool // o provedor bloqueou o IP e não havia como contornar
	Throttled   bool // um lote falhou depois de um HTTP 429 contornável
	CircuitOpen bool // falhas consecutivas desligaram o provedor

	// ThrottledOutage indica que um lote com 429 contornável falhou com o circuito já
	// aberto. Throttled sozinho não explica a queda: pode vir de um texto recusado
	// muito antes dela.
	ThrottledOutage bool
}

// Engine implementa pipeline.Translator sobre um provider.Provider.
type Engine struct {
	prov  provider.Provider
	opts  Options
	sleep func(ctx context.Context, d time.Duration) error

	successes   atomic.Int32
	circuitOpen atomic.Bool
	rateLimited atomic.Bool
	throttled   atomic.Bool
	requests    atomic.Int32
	failed      atomic.Int32

	throttledOutage atomic.Bool
}

// New cria um motor para o provedor informado.
func New(p provider.Provider, opts Options) *Engine {
	if opts.MaxRetries <= 0 {
		opts.MaxRetries = 5
	}
	if opts.BaseDelay <= 0 {
		opts.BaseDelay = 500 * time.Millisecond
	}
	if opts.MaxDelay <= 0 {
		opts.MaxDelay = 30 * time.Second
	}
	return &Engine{prov: p, opts: opts, sleep: sleepCtx}
}

// Stats devolve os contadores acumulados.
func (e *Engine) Stats() Stats {
	return Stats{
		Requests:    int(e.requests.Load()),
		Successes:   int(e.successes.Load()),
		Failed:      int(e.failed.Load()),
		RateLimited: e.rateLimited.Load(),
		Throttled:   e.throttled.Load(),
		CircuitOpen: e.circuitOpen.Load(),

		ThrottledOutage: e.throttledOutage.Load(),
	}
}

// TranslateBatch traduz os textos preservando a ordem. Textos repetidos são
// enviados uma vez e textos em branco não são enviados. Um lote que falha devolve
// os textos originais: só autenticação inválida e cancelamento viram erro, pois
// nenhuma tentativa posterior teria sucesso.
func (e *Engine) TranslateBatch(ctx context.Context, texts []string, srcLang, tgtLang string) ([]string, error) {
	results := make([]string, len(texts))
	copy(results, texts)

	positions := make(map[string][]int)
	var unique []string
	for i, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		if _, seen := positions[text]; !seen {
			unique = append(unique, text)
		}
		positions[text] = append(positions[text], i)
	}
	if len(unique) == 0 || e.opts.MemoryOnly || e.prov == nil {
		return results, nil
	}

	batches := makeBatches(unique, provider.CapabilitiesOf(e.prov))
	workers := min(provider.CapabilitiesOf(e.prov).Concurrency, len(batches))

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		done     int
		fatalErr error
		next     = make(chan []string)
		wg       sync.WaitGroup
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for batch := range next {
				out, err := e.runBatch(ctx, batch, srcLang, tgtLang)
				mu.Lock()
				if err != nil {
					if fatalErr == nil {
						fatalErr = err
					}
					cancel()
					mu.Unlock()
					continue
				}
				for i, src := range batch {
					for _, pos := range positions[src] {
						results[pos] = out[i]
					}
				}
				if e.opts.OnBatch != nil {
					e.opts.OnBatch(batch, out)
				}
				done += len(batch)
				if e.opts.OnProgress != nil {
					e.opts.OnProgress(done, len(unique))
				}
				mu.Unlock()
			}
		}()
	}

feed:
	for _, b := range batches {
		select {
		case next <- b:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()

	if fatalErr != nil {
		return nil, fatalErr
	}
	// O cancelamento pode chegar sem que nenhum lote falhe por causa dele.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// CountBatches diz em quantos lotes o motor divide textos distintos para o provedor.
func CountBatches(texts []string, caps provider.Capabilities) int {
	return len(makeBatches(texts, caps))
}

// makeBatches agrupa textos até o limite de caracteres e de itens do provedor,
// contando o tamanho do delimitador que o provedor usa para uni-los.
func makeBatches(texts []string, caps provider.Capabilities) [][]string {
	const delimiterLen = len("\n<span> </span>\n")
	var (
		batches [][]string
		current []string
		size    int
	)
	for _, text := range texts {
		n := len([]rune(text)) + delimiterLen
		itemLimit := caps.MaxItems > 0 && len(current) >= caps.MaxItems
		charLimit := len(current) > 0 && size+n >= caps.MaxChars
		if itemLimit || charLimit {
			batches = append(batches, current)
			current, size = nil, 0
		}
		current = append(current, text)
		size += n
	}
	if len(current) > 0 {
		batches = append(batches, current)
	}
	return batches
}

// runBatch tenta o lote até MaxRetries vezes. Erros transitórios recebem backoff
// exponencial com jitter; resposta com contagem divergente cai para o fallback
// item a item; esgotadas as tentativas, devolve os textos originais.
//
// O circuito abre quando um lote esgota as tentativas sem que nenhum outro tenha
// sucesso enquanto isso. Somar as falhas de todos os lotes não serve: uma queda
// curta derruba de uma vez todos os que estão em voo, e o jitter espalha as novas
// tentativas deles, que pareceriam quedas seguidas.
func (e *Engine) runBatch(ctx context.Context, batch []string, srcLang, tgtLang string) ([]string, error) {
	var successesBefore int32
	throttled := false
	for attempt := range e.opts.MaxRetries {
		if e.unavailable() {
			break
		}
		if e.opts.Wait != nil {
			if err := e.opts.Wait(ctx); err != nil {
				return nil, err
			}
		}

		// Conta a partir da segunda tentativa: um lote enviado junto com a primeira
		// pode dar certo logo antes da queda, o que não prova que o provedor voltou.
		if attempt <= 1 {
			successesBefore = e.successes.Load()
		}
		e.requests.Add(1)
		out, err := e.prov.TranslateBatch(ctx, batch, srcLang, tgtLang)
		if err == nil {
			e.successes.Add(1)
			if e.opts.OnAnswered != nil {
				e.opts.OnAnswered()
			}
			if len(out) == len(batch) {
				return out, nil
			}
			if len(batch) == 1 {
				break
			}
			return e.perItem(ctx, batch, srcLang, tgtLang)
		}

		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if errors.Is(err, provider.ErrAuthFailed) {
			return nil, err
		}
		if errors.Is(err, provider.ErrRateLimited) {
			if e.opts.OnRateLimited != nil {
				e.opts.OnRateLimited()
			}
			if e.opts.CanBypassRateLimit == nil || !e.opts.CanBypassRateLimit() {
				e.rateLimited.Store(true)
				break
			}
			throttled = true
		}

		if attempt < e.opts.MaxRetries-1 {
			backoff := min(e.opts.MaxDelay, e.opts.BaseDelay<<attempt) + time.Duration(rand.Int64N(int64(50*time.Millisecond)))
			if err := e.sleep(ctx, backoff); err != nil {
				return nil, err
			}
		} else if e.successes.Load() == successesBefore {
			e.circuitOpen.Store(true)
		}
	}

	if throttled {
		e.throttled.Store(true)
		if e.circuitOpen.Load() {
			e.throttledOutage.Store(true)
		}
	}
	e.failed.Add(int32(len(batch)))
	return batch, nil
}

// perItem traduz um texto por requisição quando o provedor devolve um lote com
// tamanho diferente do enviado, o que tornaria impossível alinhar as traduções.
// Cada texto é um lote próprio, com as mesmas novas tentativas dos demais.
func (e *Engine) perItem(ctx context.Context, batch []string, srcLang, tgtLang string) ([]string, error) {
	out := make([]string, 0, len(batch))
	for _, text := range batch {
		res, err := e.runBatch(ctx, []string{text}, srcLang, tgtLang)
		if err != nil {
			return nil, err
		}
		out = append(out, res...)
	}
	return out, nil
}

func (e *Engine) unavailable() bool {
	return e.circuitOpen.Load() || e.rateLimited.Load()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
