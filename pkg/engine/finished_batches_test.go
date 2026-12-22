package engine

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/provider"
)

type finishedBatchProvider struct {
	concurrency int
	answer      func(ctx context.Context, text string) (string, error)
}

func (p *finishedBatchProvider) ID() string { return "fake" }

func (p *finishedBatchProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{MaxItems: 1, Concurrency: p.concurrency}
}

func (p *finishedBatchProvider) TranslateBatch(ctx context.Context, texts []string, _, _ string) ([]string, error) {
	out, err := p.answer(ctx, texts[0])
	if err != nil {
		return nil, err
	}
	return []string{out}, nil
}

func TestOnBatchReceivesBatchAnsweredAfterAnotherFailed(t *testing.T) {
	started := make(chan struct{})
	prov := &finishedBatchProvider{concurrency: 2, answer: func(ctx context.Context, text string) (string, error) {
		if text == "recusado" {
			<-started
			return "", provider.ErrAuthFailed
		}
		close(started)
		// O motor cancela os demais lotes ao registrar a falha: responder só depois
		// disso garante que este termina por último.
		<-ctx.Done()
		return "PT " + text, nil
	}}

	var got []string
	eng := New(prov, Options{OnBatch: func(texts, translations []string) {
		got = append(got, texts[0]+"="+translations[0])
	}})
	if _, err := eng.TranslateBatch(context.Background(), []string{"lento", "recusado"}, "ja", "pt"); !errors.Is(err, provider.ErrAuthFailed) {
		t.Fatalf("err = %v, esperava ErrAuthFailed", err)
	}
	if want := []string{"lento=PT lento"}; !slices.Equal(got, want) {
		t.Errorf("lotes entregues = %q, esperava %q", got, want)
	}
}

// Sem isso, resultados incompletos passariam por uma tradução terminada.
func TestCancelWithoutFailedBatchIsReported(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	prov := &finishedBatchProvider{concurrency: 1, answer: func(_ context.Context, text string) (string, error) {
		cancel()
		return "PT " + text, nil
	}}
	if _, err := New(prov, Options{}).TranslateBatch(ctx, []string{"a"}, "ja", "pt"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, esperava context.Canceled", err)
	}
}
