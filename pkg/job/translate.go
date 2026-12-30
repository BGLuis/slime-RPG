package job

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/engine"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline"
)

type uniqueKey struct {
	kind   model.SegmentKind
	source string
}

// translate deduplica os segmentos de todos os arquivos e os traduz numa única
// passada do pipeline, para que um texto repetido em vários arquivos custe uma
// só consulta à memória e uma só requisição ao provedor.
func (j *Job) translate(ctx context.Context, plan *formats.Plan, det *detector.DetectionResult, files []*extractedFile) (map[uniqueKey]string, map[uniqueKey]bool, *engine.Engine, error) {
	index := make(map[uniqueKey]int)
	var unique []*model.Segment
	total := 0
	for _, f := range files {
		for _, s := range f.segments {
			total++
			k := uniqueKey{s.Kind(), s.Source()}
			if _, seen := index[k]; seen {
				continue
			}
			seg, err := model.NewSegment(fmt.Sprintf("u#%d", len(unique)), s.Source(), s.Kind(), nil, nil)
			if err != nil {
				continue
			}
			index[k] = len(unique)
			unique = append(unique, seg)
		}
	}

	bypass := func() bool { return false }
	if b, ok := j.prov.(interface{ CanBypassRateLimit() bool }); ok {
		bypass = b.CanBypassRateLimit
	}
	var throttleOnce sync.Once
	var uncachedTotal int
	var pctx *pipeline.Context
	var storeErr error
	eng := engine.New(j.prov, engine.Options{
		MemoryOnly:         j.cfg.MemoryOnly,
		CanBypassRateLimit: bypass,
		Wait:               j.waitIfPaused,
		OnProgress: func(done, totalUnique int) {
			j.mu.Lock()
			if totalUnique > 0 && uncachedTotal > 0 {
				if done >= totalUnique {
					j.newCount = uncachedTotal
				} else {
					j.newCount = (done * uncachedTotal) / totalUnique
				}
			} else {
				j.newCount = done
			}
			j.mu.Unlock()
			j.publishProgress()
		},
		OnBatch: func(texts, translations []string) {
			// O lote já foi pago ao provedor: cancelar o job não pode descartá-lo.
			if err := pctx.StoreFinished(context.WithoutCancel(ctx), texts, translations); err != nil {
				storeErr = err
			}
		},
		OnAnswered: func() {
			j.mu.Lock()
			j.answeredAt = time.Now()
			j.mu.Unlock()
		},
		OnRateLimited: func() {
			j.mu.Lock()
			j.limitedAt = time.Now()
			j.mu.Unlock()
			throttleOnce.Do(func() {
				j.bus.PublishEvent(event.EventProviderThrottled, event.ProviderThrottledEvent{
					Provider:       j.cfg.ProviderName,
					CanEnableProxy: !bypass(),
					Message:        i18n.T("job_throttled"),
				})
			})
		},
	})

	j.mu.Lock()
	j.segmentsTotal = total
	j.cachedCount, j.newCount = 0, 0
	j.mu.Unlock()

	if len(unique) == 0 {
		return map[uniqueKey]string{}, map[uniqueKey]bool{}, eng, nil
	}

	engineID := j.cfg.ProviderName
	if j.prov != nil {
		engineID = j.prov.ID()
	}
	pctx = pipeline.NewContext(unique, j.cfg.SourceLang, j.cfg.TargetLang, engineID, nil, eng)
	if j.mem != nil {
		if j.cfg.SwitchEngine {
			j.mem.SetPolicy(memory.Policy{SwitchEngine: true})
		}
		pctx.Memory = j.mem
	}
	pctx.Masker = plan.Format.Masker()
	pctx.Game = det.GameName

	if err := pipeline.NewPipeline(&pipeline.CacheLookupStep{}).Execute(ctx, pctx); err != nil {
		return nil, nil, eng, err
	}
	cachedUnique := make(map[int]bool)
	for i, s := range pctx.Segments {
		if s.IsResolved() {
			cachedUnique[i] = true
		}
	}

	cachedSegs := 0
	for _, f := range files {
		for _, s := range f.segments {
			if cachedUnique[index[uniqueKey{s.Kind(), s.Source()}]] {
				cachedSegs++
			}
		}
	}
	j.mu.Lock()
	j.cachedCount = cachedSegs
	uncachedTotal = max(total-cachedSegs, 0)
	j.mu.Unlock()
	j.publishProgress()

	uncachedUnique := len(unique) - len(cachedUnique)
	if uncachedUnique > 0 {
		j.setPhase(event.PhaseTranslating, i18n.T("job_translating", uncachedUnique))
	} else {
		j.setPhase(event.PhaseTranslating, i18n.T("job_memory_apply"))
	}

	rest := pipeline.NewPipeline(
		&pipeline.PatternDetectionStep{},
		&pipeline.MaskingStep{},
		&pipeline.TranslationStep{},
		&pipeline.UnmaskingStep{},
		&pipeline.FixingStep{},
	)
	if err := rest.Execute(ctx, pctx); err != nil {
		if storeErr != nil {
			err = fmt.Errorf("%w; %w", err, storeErr)
		}
		return nil, nil, eng, err
	}

	if j.mem != nil && uncachedUnique > 0 {
		j.setPhase(event.PhaseTranslating, i18n.T("job_memory_save"))
	}
	if err := pipeline.NewPipeline(&pipeline.CacheStoreStep{}).Execute(ctx, pctx); err != nil {
		return nil, nil, eng, err
	}
	// Com os lotes já gravados, o passo acima pode terminar sem notar o cancelamento.
	if err := ctx.Err(); err != nil {
		return nil, nil, eng, err
	}

	translations := make(map[uniqueKey]string, len(unique))
	cached := make(map[uniqueKey]bool, len(cachedUnique))
	for k, i := range index {
		translations[k] = pctx.Segments[i].Target()
		if cachedUnique[i] {
			cached[k] = true
		}
	}
	return translations, cached, eng, nil
}

func (j *Job) lookup(ctx context.Context, sources []string) map[string]string {
	if j.mem == nil || len(sources) == 0 {
		return nil
	}
	engineID := j.cfg.ProviderName
	if j.prov != nil {
		engineID = j.prov.ID()
	}
	hits, err := j.mem.LookupBatch(ctx, j.cfg.SourceLang, j.cfg.TargetLang, engineID, sources)
	if err != nil {
		return nil
	}
	return hits
}
