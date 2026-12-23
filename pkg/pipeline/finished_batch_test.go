package pipeline_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline"
)

// finishedBatchMemory registra as gravações e pode recusar as primeiras.
type finishedBatchMemory struct {
	*memory.TranslationMemory
	failures int
	attempts int
	writes   []string
	linked   []string
}

func (m *finishedBatchMemory) StoreBatch(ctx context.Context, entries []memory.Entry) error {
	m.attempts++
	if m.failures > 0 {
		m.failures--
		return errors.New("disco cheio")
	}
	for _, e := range entries {
		m.writes = append(m.writes, e.SourceText+"="+e.TargetText)
	}
	return m.TranslationMemory.StoreBatch(ctx, entries)
}

func (m *finishedBatchMemory) LinkGameSegments(ctx context.Context, game string, hashes []string) error {
	m.linked = append(m.linked, hashes...)
	return m.TranslationMemory.LinkGameSegments(ctx, game, hashes)
}

// runFinishedBatches entrega cada texto ao StoreFinished assim que é traduzido,
// como o motor faz, e só então devolve o lote completo ao pipeline.
func runFinishedBatches(t *testing.T, mem pipeline.Memory, segs []*model.Segment, translate func(string) string) (*pipeline.Context, []error) {
	t.Helper()
	ctx := context.Background()
	var pctx *pipeline.Context
	var errs []error
	tr := &mockTranslator{translateFn: func(texts []string, _, _ string) ([]string, error) {
		out := make([]string, len(texts))
		sent := map[string]bool{}
		for i, text := range texts {
			out[i] = translate(text)
			if sent[text] {
				continue
			}
			sent[text] = true
			if err := pctx.StoreFinished(ctx, texts[i:i+1], out[i:i+1]); err != nil {
				errs = append(errs, err)
			}
		}
		return out, nil
	}}
	pctx = pipeline.NewContext(segs, "en", "pt", "google", mem, tr)
	pctx.Game = "GameA"
	if err := pipeline.DefaultPipeline().Execute(ctx, pctx); err != nil {
		t.Fatal(err)
	}
	return pctx, errs
}

func TestFinishedBatchesAreStoredOnceUnderTheSameRules(t *testing.T) {
	mem := &finishedBatchMemory{TranslationMemory: newMemory(t)}
	if err := mem.Store(context.Background(), memory.Entry{SrcLang: "en", TgtLang: "pt", Engine: "ollama", SourceText: "Cached", TargetText: "Em cache"}); err != nil {
		t.Fatal(err)
	}
	answers := map[string]string{
		"Hi __XTOK_0__":   "Oi __XTOK_0__",
		"Lost __XTOK_0__": "Perdido",
		"say":             "“diga”",
		"Same":            "Same",
	}
	pctx, errs := runFinishedBatches(t, mem, []*model.Segment{
		newSegment(t, "cached", "Cached", model.KindDialogue),
		newSegment(t, "hi1", `Hi \N[1]`, model.KindDialogue),
		newSegment(t, "hi2", `Hi \N[2]`, model.KindDialogue),
		newSegment(t, "lost", `Lost \N[1]`, model.KindDialogue),
		newSegment(t, "script", "say", model.KindScript),
		newSegment(t, "same", "Same", model.KindDialogue),
	}, func(text string) string { return answers[text] })
	if errs != nil {
		t.Fatal(errs)
	}

	want := []string{`Hi \N[1]=Oi \N[1]`, `Hi \N[2]=Oi \N[2]`, `say="diga"`}
	if !slices.Equal(mem.writes, want) {
		t.Errorf("gravações = %q, esperava cada tradução válida uma única vez: %q", mem.writes, want)
	}
	if want := []string{memory.SourceHash("Cached")}; !slices.Equal(mem.linked, want) {
		t.Errorf("vínculos com o jogo = %q, esperava só o acerto de cache", mem.linked)
	}
	if want := (pipeline.Stats{Total: 6, Cached: 1, Translated: 3, Failed: 1}); pctx.Stats != want {
		t.Errorf("Stats = %+v, esperava %+v", pctx.Stats, want)
	}
}

// Com o banco travado por outro processo cada tentativa espera o busy_timeout
// inteiro: insistir a cada lote multiplicaria essa espera pelo número de lotes.
func TestFailedBatchStoreLeavesTheRestToTheFinalStep(t *testing.T) {
	mem := &finishedBatchMemory{TranslationMemory: newMemory(t), failures: 1}
	pctx, errs := runFinishedBatches(t, mem, []*model.Segment{
		newSegment(t, "a", "One", model.KindDialogue),
		newSegment(t, "b", "Two", model.KindDialogue),
		newSegment(t, "c", "Three", model.KindDialogue),
	}, func(text string) string { return "PT " + text })

	if len(errs) != 3 {
		t.Errorf("erros = %v, esperava um para cada lote não gravado", errs)
	}
	if mem.attempts != 2 {
		t.Errorf("%d tentativas de gravação, esperava a que falhou e a do passo final", mem.attempts)
	}
	if want := []string{"One=PT One", "Two=PT Two", "Three=PT Three"}; !slices.Equal(mem.writes, want) {
		t.Errorf("gravações = %q, esperava %q", mem.writes, want)
	}
	if pctx.Stats.Translated != 3 {
		t.Errorf("Stats.Translated = %d, esperava 3", pctx.Stats.Translated)
	}
}

func TestBrokenMaskDoesNotDropTheRestOfItsBatch(t *testing.T) {
	ctx := context.Background()
	mem := &finishedBatchMemory{TranslationMemory: newMemory(t)}
	interrupted := errors.New("interrompido")
	var pctx *pipeline.Context
	tr := &mockTranslator{translateFn: func(texts []string, _, _ string) ([]string, error) {
		if err := pctx.StoreFinished(ctx, texts, []string{"Antes", "Perdido", "Depois"}); err != nil {
			t.Error(err)
		}
		// A interrupção impede que o passo final grave o que o lote deixou de fora.
		return nil, interrupted
	}}
	pctx = pipeline.NewContext([]*model.Segment{
		newSegment(t, "before", "Before", model.KindDialogue),
		newSegment(t, "lost", `Lost \N[1]`, model.KindDialogue),
		newSegment(t, "after", "After", model.KindDialogue),
	}, "en", "pt", "google", mem, tr)
	if err := pipeline.DefaultPipeline().Execute(ctx, pctx); !errors.Is(err, interrupted) {
		t.Fatalf("err = %v, esperava a interrupção", err)
	}

	if want := []string{"Before=Antes", "After=Depois"}; !slices.Equal(mem.writes, want) {
		t.Errorf("gravações = %q, esperava %q", mem.writes, want)
	}
}
