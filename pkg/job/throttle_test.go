package job

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/provider"
)

func TestThrottledLastsUntilTheProviderAnswersAgain(t *testing.T) {
	limit := time.Now()
	after := func(d time.Duration) time.Time { return limit.Add(d) }
	for name, tc := range map[string]struct {
		limited, answered, now time.Time
		want                   bool
	}{
		"nunca limitou":                  {answered: limit, now: after(time.Hour)},
		"sem resposta depois do limite":  {limited: limit, answered: after(-time.Second), now: after(time.Hour), want: true},
		"nenhuma resposta até agora":     {limited: limit, now: after(time.Hour), want: true},
		"respondeu, mas o limite é novo": {limited: limit, answered: after(time.Second), now: after(throttleHold / 2), want: true},
		"voltou a responder":             {limited: limit, answered: after(time.Second), now: after(throttleHold)},
	} {
		t.Run(name, func(t *testing.T) {
			j := &Job{limitedAt: tc.limited, answeredAt: tc.answered}
			if got := j.throttled(tc.now); got != tc.want {
				t.Errorf("throttled = %v, quer %v", got, tc.want)
			}
		})
	}
}

// bypassProvider recusa a primeira requisição e, como o Google com proxies, pode tentar de novo.
type bypassProvider struct {
	fakeProvider
	refuse sync.Once
}

func (p *bypassProvider) CanBypassRateLimit() bool { return true }

func (p *bypassProvider) TranslateBatch(ctx context.Context, texts []string, src, tgt string) (out []string, err error) {
	p.refuse.Do(func() { err = provider.ErrRateLimited })
	if err != nil {
		return nil, err
	}
	return p.fakeProvider.TranslateBatch(ctx, texts, src, tgt)
}

// Um lote que falhou também avança o progresso; só uma resposta prova que o provedor voltou.
func TestOnlyAnswersEndTheThrottling(t *testing.T) {
	later := func(j *Job) time.Time { return j.limitedAt.Add(throttleHold) }

	back := NewJob(baseConfig(writeGame(t)), nil, newMemory(t), &bypassProvider{})
	if err := back.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if back.limitedAt.IsZero() || back.throttled(later(back)) {
		t.Error("o provedor voltou a responder e o job continua limitado")
	}

	stuck := NewJob(baseConfig(writeGame(t)), nil, newMemory(t), &fakeProvider{fail: provider.ErrRateLimited})
	_ = stuck.Run(t.Context())
	if !stuck.throttled(later(stuck)) {
		t.Error("sem nenhuma resposta o job deveria continuar limitado")
	}
}
