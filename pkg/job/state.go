package job

import (
	"context"
	"strings"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
)

// FileProgress rastreia o status individual de cada arquivo no grid.
type FileProgress struct {
	Path    string           `json:"path"`
	Status  event.StatusType `json:"status"`
	Message string           `json:"message"`
	Done    int              `json:"done"`
	Total   int              `json:"total"`
	Unread  []string         `json:"unread,omitempty"` // classes do jogo que não puderam ser lidas
	Outcome string           `json:"-"`                // Message sem o aviso das classes; vazio quando ela não leva o aviso
}

// Snapshot representa o estado integral do job consultável a qualquer instante (thread-safe).
type Snapshot struct {
	Phase          event.PhaseType `json:"phase"`
	GameName       string          `json:"game_name"`
	GamePath       string          `json:"game_path"`
	Engine         string          `json:"engine"`
	Provider       string          `json:"provider"`
	SourceLang     string          `json:"source_lang"`
	TargetLang     string          `json:"target_lang"`
	FilesTotal     int             `json:"files_total"`
	FilesDone      int             `json:"files_done"`
	SegmentsTotal  int             `json:"segments_total"`
	SegmentsDone   int             `json:"segments_done"`
	SegmentsCached int             `json:"segments_cached"`
	SegmentsNew    int             `json:"segments_new"`
	RateLimited    bool            `json:"rate_limited"`
	Throttled      bool            `json:"-"` // o provedor está limitando as requisições agora
	RateLimitCD    int             `json:"rate_limit_cooldown"`
	Files          []FileProgress  `json:"files"`
	Duration       time.Duration   `json:"duration"`
	BackupPath     string          `json:"backup_path"`
	MetaPath       string          `json:"meta_path"`
	ExitCode       int             `json:"exit_code"`
}

// Snapshot retorna uma cópia segura e consistente do estado atual.
func (j *Job) Snapshot() Snapshot {
	j.mu.RLock()
	defer j.mu.RUnlock()

	dur := time.Duration(0)
	if !j.startTime.IsZero() {
		if !j.endTime.IsZero() {
			dur = j.endTime.Sub(j.startTime)
		} else {
			dur = time.Since(j.startTime)
		}
	}

	gameName := i18n.T("job_game")
	engineName := "Desconhecido"
	if j.detection != nil {
		gameName = j.detection.GameName
		engineName = string(j.detection.Engine)
	}

	filesCopy := make([]FileProgress, len(j.files))
	copy(filesCopy, j.files)

	filesDone := 0
	for _, f := range j.files {
		switch f.Status {
		case event.StatusSuccess, event.StatusCached, event.StatusPartial, event.StatusIgnore, event.StatusError:
			filesDone++
		}
	}

	metaPath := j.metaPath
	if metaPath == "" {
		metaPath = metadata.Path(j.cfg.GamePath)
	}

	return Snapshot{
		Phase:          j.phase,
		GameName:       gameName,
		GamePath:       j.cfg.GamePath,
		Engine:         engineName,
		Provider:       j.cfg.ProviderName,
		SourceLang:     j.cfg.SourceLang,
		TargetLang:     j.cfg.TargetLang,
		FilesTotal:     len(j.files),
		FilesDone:      filesDone,
		SegmentsTotal:  max(j.segmentsTotal, len(j.segments)),
		SegmentsDone:   j.cachedCount + j.newCount,
		SegmentsCached: j.cachedCount,
		SegmentsNew:    j.newCount,
		RateLimited:    j.rateLimited,
		Throttled:      j.throttled(time.Now()),
		Files:          filesCopy,
		Duration:       dur,
		BackupPath:     j.backupPath,
		MetaPath:       metaPath,
		ExitCode:       j.exitCode,
	}
}

// throttleHold segura o aviso de limite depois do último 429: com vários lotes em
// voo, respostas e recusas se alternam e ele piscaria.
const throttleHold = 3 * time.Second

func (j *Job) throttled(now time.Time) bool {
	return !j.limitedAt.IsZero() && (j.answeredAt.Before(j.limitedAt) || now.Sub(j.limitedAt) < throttleHold)
}

// Pause pausa a execução ativa dos workers de tradução.
func (j *Job) Pause() {
	j.mu.Lock()
	defer j.mu.Unlock()

	if j.isPaused || j.phase != event.PhaseTranslating {
		return
	}
	j.isPaused = true
	j.resumeChan = make(chan struct{})
	j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
		Phase:   event.PhaseTranslating,
		Message: i18n.T("job_paused"),
	})
}

// Resume retoma a execução dos workers pausados.
func (j *Job) Resume() {
	j.mu.Lock()
	defer j.mu.Unlock()

	if !j.isPaused {
		return
	}
	j.isPaused = false
	if j.resumeChan != nil {
		close(j.resumeChan)
		j.resumeChan = nil
	}
	j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
		Phase:   event.PhaseTranslating,
		Message: i18n.T("job_resumed"),
	})
}

// waitIfPaused bloqueia o envio de novos lotes enquanto o job estiver pausado.
func (j *Job) waitIfPaused(ctx context.Context) error {
	j.mu.RLock()
	ch := j.resumeChan
	j.mu.RUnlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Cancel interrompe a execução com segurança.
func (j *Job) Cancel() {
	j.mu.Lock()
	defer j.mu.Unlock()

	if j.cancelFn != nil {
		j.cancelFn()
	}
}

// Bus retorna o barramento de eventos do job.
func (j *Job) Bus() event.Bus {
	return j.bus
}

func (j *Job) initFiles(files []formats.File) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.files = make([]FileProgress, len(files))
	j.fileIndex = make(map[string]int, len(files))
	for i, f := range files {
		j.files[i] = FileProgress{Path: f.Rel, Status: event.StatusWaiting, Message: i18n.T("job_file_queued")}
		j.fileIndex[f.Rel] = i
	}
}

func (j *Job) setPhase(phase event.PhaseType, msg string) {
	j.mu.Lock()
	j.phase = phase
	j.mu.Unlock()
	j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{Phase: phase, Message: msg})
}

func (j *Job) setUnread(rel string, classes []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if i, ok := j.fileIndex[rel]; ok {
		j.files[i].Unread = classes
	}
}

// maxUnreadShown limita as classes citadas na mensagem de um arquivo.
const maxUnreadShown = 3

// MessageNaming monta a mensagem de um arquivo com aviso citando até shown classes. Os
// nomes vêm antes do resultado porque a coluna da janela corta o fim.
func (f FileProgress) MessageNaming(shown int) string {
	names := strings.Join(f.Unread[:min(len(f.Unread), shown)], ", ")
	if rest := len(f.Unread) - shown; rest > 0 {
		names = i18n.T("job_file_unread_more", names, rest)
	}
	return i18n.T("job_file_unread", names, f.Outcome)
}

func (j *Job) updateFile(rel string, status event.StatusType, msg string, done, total int) {
	j.mu.Lock()
	i, ok := j.fileIndex[rel]
	if ok {
		f := FileProgress{Path: rel, Status: status, Message: msg, Done: done, Total: total, Unread: j.files[i].Unread}
		switch status {
		case event.StatusSuccess, event.StatusCached, event.StatusPartial, event.StatusIgnore:
			if len(f.Unread) > 0 {
				f.Outcome = msg
				f.Message = f.MessageNaming(maxUnreadShown)
				msg = f.Message
			}
		}
		j.files[i] = f
	}
	j.mu.Unlock()
	if ok {
		j.bus.PublishEvent(event.EventFileStatus, event.FileStatusEvent{File: rel, Status: status, Message: msg, Current: done, Total: total})
	}
}

// markReverted passa a parcial um arquivo que a verificação pós-tradução alterou.
// Um erro ou um parcial anterior diz mais ao usuário e fica como está.
func (j *Job) markReverted(rel string) {
	j.mu.RLock()
	i, ok := j.fileIndex[rel]
	var f FileProgress
	if ok {
		f = j.files[i]
	}
	j.mu.RUnlock()
	if ok && f.Status != event.StatusError && f.Status != event.StatusPartial {
		j.updateFile(rel, event.StatusPartial, i18n.T("job_file_reverted"), f.Done, f.Total)
	}
}

func (j *Job) publishProgress() {
	j.mu.RLock()
	ev := event.SegmentProgressEvent{
		Done:          j.cachedCount + j.newCount,
		Cached:        j.cachedCount,
		NewTranslated: j.newCount,
		Total:         j.segmentsTotal,
	}
	j.mu.RUnlock()
	j.bus.PublishEvent(event.EventSegmentProgress, ev)
}

// finish publica o encerramento com o resumo por arquivo.
func (j *Job) finish(runErr error) {
	j.mu.Lock()
	j.running = false
	j.cancelFn = nil
	j.isPaused = false
	j.phase = event.PhaseFinished
	j.endTime = time.Now()

	summary := event.JobFinishedEvent{
		Duration:       j.endTime.Sub(j.startTime),
		SegmentsTotal:  j.segmentsTotal,
		SegmentsCached: j.cachedCount,
		SegmentsNew:    j.newCount,
		BackupPath:     j.backupPath,
		MetaPath:       j.metaPath,
	}
	for _, f := range j.files {
		switch f.Status {
		case event.StatusSuccess, event.StatusCached:
			summary.FilesComplete++
		case event.StatusPartial:
			summary.FilesPartial++
		case event.StatusError:
			summary.FilesError++
		}
	}
	j.exitCode = 0
	if runErr != nil || summary.FilesError > 0 {
		j.exitCode = 1
	}
	summary.ExitCode = j.exitCode
	j.mu.Unlock()

	msg := i18n.T("job_finished")
	if runErr != nil {
		msg = i18n.T("job_interrupted", runErr)
	}
	j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{Phase: event.PhaseFinished, Message: msg})
	j.bus.PublishEvent(event.EventJobFinished, summary)
}
