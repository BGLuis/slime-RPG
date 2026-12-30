package job

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/engine"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/workspace"
)

var (
	ErrJobAlreadyRunning = i18n.NewError("err_job_running")
	ErrJobNotPaused      = errors.New("job is not paused")
	ErrNoGameSelected    = i18n.NewError("err_no_game_path")
	ErrSameLanguage      = i18n.NewError("ui_err_same_language")
	ErrNoProvider        = i18n.NewError("err_no_provider")
	ErrNoFiles           = i18n.NewError("ui_est_no_files")
	ErrRateLimited       = i18n.NewError("tui_run_rate_limited")
	ErrProxiesLimited    = i18n.NewError("tui_run_proxies_limited")
	ErrReviewRejected    = i18n.NewError("err_review_rejected")
	ErrCorrectionRefused = i18n.NewError("ui_review_format")
	ErrEmptyCorrection   = i18n.NewError("ui_review_empty")
	ErrNameTaken         = i18n.NewError("ui_review_name_taken")
	ErrGameNotWritten    = i18n.NewError("ui_review_not_written")
	ErrWriteCancelled    = i18n.NewError("err_write_cancelled")
	ErrNeedsFullRun      = i18n.NewError("err_needs_full_run")
	ErrGameUpdated       = i18n.NewError("err_game_updated")
	ErrContainerOutput   = i18n.NewError("err_container_output")
)

// Job gerencia e orquestra o ciclo de vida completo de tradução.
type Job struct {
	mu        sync.RWMutex
	cfg       Config
	bus       event.Bus
	mem       *memory.TranslationMemory
	prov      provider.Provider
	detection *detector.DetectionResult

	phase      event.PhaseType
	running    bool
	startTime  time.Time
	endTime    time.Time
	cancelFn   context.CancelFunc
	isPaused   bool
	resumeChan chan struct{}

	files         []FileProgress
	fileIndex     map[string]int
	segments      []*model.Segment
	segmentsMap   map[string]*model.Segment
	segmentsTotal int
	cachedCount   int
	newCount      int
	rateLimited   bool
	limitedAt     time.Time // último HTTP 429
	answeredAt    time.Time // última resposta sem erro do provedor
	exitCode      int
	backupPath    string
	metaPath      string

	// Estado da revisão, válido enquanto o job existir.
	writeMu   sync.Mutex               // serializa WriteCorrections
	originals []*extractedFile         // arquivos com texto do último Run gravado, com o conteúdo original
	shared    []*extractedFile         // arquivos que o Run pulou e que têm textos em comum com originals
	hidden    map[string]bool          // textos cuja tradução já está no original de um arquivo pulado
	marked    map[string]metadata.File // arquivos que markPending marcou, como estavam no metadado
	cached    map[uniqueKey]bool       // textos que o Run resolveu pela memória
	corrected map[string]bool          // id do segmento corrigido -> falta gravar no jogo
	blocked   error                    // por que as correções não podem ir para o jogo; nil se podem
	format    formats.Format           // formato do último Run gravado
	inPlace   bool                     // o último Run gravou na própria pasta do jogo
	outputDir string                   // pasta em que o último Run gravou
	recheck   bool                     // o jogo foi alterado fora do job depois do Run
}

// NewJob cria um novo orquestrador para a configuração fornecida.
func NewJob(cfg Config, bus event.Bus, mem *memory.TranslationMemory, prov provider.Provider) *Job {
	if bus == nil {
		bus = event.NewBus()
	}
	return &Job{
		cfg:         cfg,
		bus:         bus,
		mem:         mem,
		prov:        prov,
		phase:       event.PhasePrescan,
		fileIndex:   make(map[string]int),
		segmentsMap: make(map[string]*model.Segment),
		corrected:   make(map[string]bool),
		blocked:     ErrGameNotWritten,
	}
}

// Estimate faz a varredura pré-voo: extrai os textos e consulta a Memória de
// Tradução para dizer quantos segmentos ainda precisam do provedor.
func (j *Job) Estimate(ctx context.Context) (*event.EstimateEvent, error) {
	if err := j.cfg.Validate(); err != nil {
		return nil, err
	}

	det, plan, err := j.prepare()
	if err != nil {
		return nil, err
	}
	defer plan.Close()
	backupDir := j.backupDirFor(plan)
	takeUpdatedContainers(plan, plan.Root)
	files := plan.Files
	if j.cfg.Incremental {
		files = j.incrementalFiles(plan, plan.Root, backupDir)
	}

	extracted := j.extractAll(ctx, plan.Root, backupDir, files)
	var sources []string
	for _, f := range extracted {
		for _, s := range f.segments {
			sources = append(sources, s.Source())
		}
	}

	cached := 0
	var uncached []string
	seen := make(map[string]bool)
	hits := j.lookup(ctx, sources)
	for _, src := range sources {
		if _, ok := hits[src]; ok {
			cached++
		} else if !seen[src] {
			seen[src] = true
			uncached = append(uncached, src)
		}
	}

	j.mu.Lock()
	j.detection = det
	j.backupPath = backupDir
	j.phase = event.PhaseEstimating
	j.mu.Unlock()

	est := &event.EstimateEvent{
		FilesTotal:        len(plan.Files),
		FilesToProcess:    len(files),
		SegmentsTotal:     len(sources),
		SegmentsCached:    cached,
		EstimatedDuration: j.estimateDuration(uncached),
		BackupPath:        backupDir,
	}
	j.bus.PublishEvent(event.EventEstimate, *est)
	return est, nil
}

// estimateDuration supõe ~1,5s por lote, dividido pela concorrência do provedor.
func (j *Job) estimateDuration(texts []string) time.Duration {
	if len(texts) == 0 || j.cfg.MemoryOnly || j.prov == nil {
		return 0
	}
	caps := provider.CapabilitiesOf(j.prov)
	batches := engine.CountBatches(texts, caps)
	waves := (batches + caps.Concurrency - 1) / caps.Concurrency
	return time.Duration(waves) * 1500 * time.Millisecond
}

// Run executa a tradução completa: backup, seleção incremental, extração,
// tradução deduplicada entre arquivos, reinjeção, gravação atômica e registro em
// .slime/meta.json. Falhas por arquivo não interrompem os demais.
func (j *Job) Run(ctx context.Context) (err error) {
	if err := j.cfg.Validate(); err != nil {
		return err
	}
	if j.prov == nil && !j.cfg.MemoryOnly {
		return ErrNoProvider
	}

	j.mu.Lock()
	if j.running {
		j.mu.Unlock()
		return ErrJobAlreadyRunning
	}
	ctx, cancel := context.WithCancel(ctx)
	j.running = true
	j.cancelFn = cancel
	j.startTime = time.Now()
	j.endTime = time.Time{}
	j.mu.Unlock()

	defer func() {
		cancel()
		j.finish(err)
	}()

	j.setPhase(event.PhasePrescan, i18n.T("job_scanning"))

	det, plan, err := j.prepare()
	if err != nil {
		return err
	}
	defer plan.Close()
	if j.cfg.RequireFiles && len(plan.Files) == 0 {
		return ErrNoFiles
	}
	j.mu.Lock()
	j.detection = det
	j.mu.Unlock()
	j.initFiles(plan.Files)

	ws, err := workspace.New(plan.Root, j.cfg.OutputDir)
	if err != nil {
		return err
	}
	defer ws.Cleanup()

	backupDir := ""
	if j.cfg.BackupEnabled {
		j.setPhase(event.PhasePrescan, i18n.T("job_backup"))
		backupDir = j.backupDirFor(plan)
		if _, err := ws.EnsureBackup(backupDir, plan.BackupByCopy); err != nil {
			return i18n.NewError("err_backup", backupDir, err)
		}
	}
	j.mu.Lock()
	j.backupPath = backupDir
	j.mu.Unlock()

	takeUpdatedContainers(plan, ws.OutputDir())
	files := plan.Files
	if j.cfg.Incremental {
		files = j.incrementalFiles(plan, ws.OutputDir(), backupDir)
		if len(files) != len(plan.Files) {
			j.initFiles(files)
		}
	}

	j.setPhase(event.PhasePrescan, i18n.T("job_extracting"))
	extracted := j.extractAll(ctx, ws.InputDir(), backupDir, files)
	if err := ctx.Err(); err != nil {
		return err
	}

	j.setPhase(event.PhaseTranslating, i18n.T("job_memory_lookup"))
	translations, cached, eng, err := j.translate(ctx, plan, det, extracted)
	if err != nil {
		return err
	}

	j.setPhase(event.PhaseCommitting, i18n.T("job_preparing"))
	statuses := j.inject(ws, extracted, translations, cached)
	sources, err := keepSources(ws, backupDir, extracted, statuses)
	if err != nil {
		return i18n.NewError("err_keep_original", err)
	}
	shared, sharedErr := j.skippedWithSameText(ctx, ws, plan, backupDir, extracted)
	if err := ctx.Err(); err != nil {
		return err
	}
	j.repack(plan, ws)

	if j.cfg.Review != nil && !j.cfg.Review(ws.ProcessDir()) {
		return ErrReviewRejected
	}

	plan.Close() // o Windows não substitui um contêiner aberto
	releaseMetadata := reserveMetadata(ws, statuses)
	j.setPhase(event.PhaseCommitting, i18n.T("job_writing"))
	// Com o contêiner no fim, uma gravação que para no meio não deixa nele, como se
	// fossem originais, as traduções de arquivos soltos que não chegaram ao disco. Sem
	// cópia dos originais fica a ordem dos nomes: no fim, um contêiner bloqueado pelo
	// jogo aberto sempre deixaria soltas traduções que a próxima execução leria como
	// originais.
	var last func(rel string) bool
	if hasOriginals(ws, backupDir) {
		last = func(rel string) bool { return !plan.Includes(rel) }
	}
	committed, err := ws.CommitOrdered(last)
	releaseMetadata()
	if err != nil {
		if len(committed) > 0 {
			j.recordInterrupted(ws, plan, det, backupDir, statuses, sources, committed)
		}
		return i18n.NewError("err_commit", err)
	}
	j.keepOriginals(ws, plan, extracted, cached)
	j.keepShared(shared, sharedErr)

	j.setPhase(event.PhaseCommitting, i18n.T("job_metadata"))
	j.recordMetadata(ws, plan, det, backupDir, statuses, sources)

	if err := j.validateRuntime(ctx, ws, plan, det, backupDir, files, statuses); err != nil {
		return err
	}

	stats := eng.Stats()
	if stats.RateLimited || stats.ThrottledOutage {
		j.mu.Lock()
		j.rateLimited = true
		j.mu.Unlock()
	}
	switch {
	case stats.RateLimited:
		return ErrRateLimited
	case stats.ThrottledOutage:
		return ErrProxiesLimited
	case stats.CircuitOpen:
		return provider.ErrCircuitBreakerOpen
	}
	return nil
}

// prepare detecta o jogo e monta o plano de arquivos.
func (j *Job) prepare() (*detector.DetectionResult, *formats.Plan, error) {
	det, err := detector.Detect(j.cfg.GamePath)
	if err != nil {
		return nil, nil, err
	}
	if j.cfg.Extractor != "" {
		if det, err = formats.ForceExtractor(det, j.cfg.Extractor); err != nil {
			return nil, nil, err
		}
	}
	plan, err := formats.ForJob(det, j.cfg.ExtractorOptions, j.cfg.SourceLang, j.cfg.TargetLang)
	if err != nil {
		return nil, nil, err
	}
	return det, plan, nil
}

// backupDirFor segue a convenção da versão Python: <pasta>-<idioma de origem>.
func (j *Job) backupDirFor(plan *formats.Plan) string {
	return filepath.Clean(plan.Root) + "-" + j.cfg.SourceLang
}

func isDir(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
