package job

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/validator"
	"github.com/BGLuis/slime-rpg/pkg/workspace"
)

// inject reinsere as traduções em cada arquivo e grava o resultado na pasta de
// processamento. Devolve o status final de cada arquivo para o metadado.
func (j *Job) inject(ws *workspace.Workspace, files []*extractedFile, translations map[uniqueKey]string, cached map[uniqueKey]bool) map[string]string {
	statuses, all := j.injectFiles(ws, files, translations, cached)
	for _, f := range files {
		if _, ok := statuses[f.file.Rel]; !ok {
			statuses[f.file.Rel] = metadata.StatusPartial
		}
	}

	j.mu.Lock()
	defer j.mu.Unlock()
	j.originals, j.shared, j.format, j.blocked = nil, nil, nil, ErrGameNotWritten
	j.corrected = make(map[string]bool)
	j.hidden, j.marked = make(map[string]bool), make(map[string]metadata.File)
	next := 0
	for _, f := range files {
		if f.err == nil {
			f.first = next
			next += len(f.segments)
		}
	}
	j.segments = all
	j.segmentsMap = make(map[string]*model.Segment, len(all))
	for i, s := range all {
		// O id leva só o nome do arquivo: dois a/texto.json e b/texto.json se
		// repetem, e a correção de um iria para o outro.
		if _, taken := j.segmentsMap[s.ID()]; taken {
			if unique, err := model.NewSegment(fmt.Sprintf("%s@%d", s.ID(), i), s.Source(), s.Kind(), s.Context(), s.Constraints()); err == nil {
				s = unique.WithTarget(s.Target())
				all[i] = s
			}
		}
		j.segmentsMap[s.ID()] = s
	}
	return statuses
}

// injectFiles faz o trabalho de inject e devolve também os segmentos gravados,
// na ordem dos arquivos. Um segmento que já traz tradução fica com ela. Um arquivo
// que falhou fica sem status: é assim que WriteCorrections sabe que a correção não
// foi gravada.
func (j *Job) injectFiles(ws *workspace.Workspace, files []*extractedFile, translations map[uniqueKey]string, cached map[uniqueKey]bool) (map[string]string, []*model.Segment) {
	statuses := make(map[string]string)
	var all []*model.Segment
	var assets *validator.AssetIndex
	if webRoot := validator.FindWebRootForGame(ws.InputDir()); webRoot != "" {
		assets = validator.NewAssetIndex(webRoot)
	}

	for _, f := range files {
		rel := f.file.Rel
		if f.err != nil {
			continue
		}
		if len(f.segments) == 0 {
			data, rewritten := f.data, false
			if rw, ok := f.file.Format.(formats.Rewriter); ok {
				if out, changed, err := rw.Rewrite(rel, f.data); err == nil && changed {
					data, rewritten = out, true
				}
			}
			if !ws.IsInPlace() || rewritten {
				if err := writeProcess(ws, rel, data); err != nil {
					j.updateFile(rel, event.StatusError, i18n.T("job_file_save_fail", err), 0, 0)
					continue
				}
			}
			if rewritten {
				statuses[rel] = metadata.StatusSuccess
				msg := i18n.T("job_file_font")
				if strings.EqualFold(filepath.Base(rel), "plugins.js") {
					msg = i18n.T("job_file_language")
				}
				j.updateFile(rel, event.StatusSuccess, msg, 0, 0)
				continue
			}
			statuses[rel] = metadata.StatusUnchanged
			j.updateFile(rel, event.StatusIgnore, i18n.T("job_file_no_texts"), 0, 0)
			continue
		}

		resolved := make([]*model.Segment, len(f.segments))
		missing := 0
		allCached := true
		for i, s := range f.segments {
			k := uniqueKey{s.Kind(), s.Source()}
			target := cmp.Or(s.Target(), translations[k], s.Source())
			resolved[i] = s.WithTarget(target)
			if !cached[k] {
				allCached = false
				if j.untranslated(resolved[i]) && !f.reviewed[s.ID()] && !f.guarded[s.ID()] {
					missing++
				}
			}
		}
		safe, guardWarnings := validator.GuardSegments(ws.InputDir(), rel, resolved, assets)
		for i, s := range safe {
			if s.Target() != resolved[i].Target() {
				if f.guarded == nil {
					f.guarded = make(map[string]bool)
				}
				f.guarded[s.ID()] = true
			}
		}
		resolved = safe
		for _, w := range guardWarnings {
			j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
				Phase:   event.PhaseCommitting,
				Message: i18n.T("job_guard", w),
			})
		}
		all = append(all, resolved...)

		out, err := f.file.Format.Inject(rel, f.data, resolved, j.cfg.SourceLang, j.cfg.TargetLang)
		if err == nil {
			err = writeProcess(ws, rel, out)
		}
		if err != nil {
			j.updateFile(rel, event.StatusError, i18n.T("job_file_save_fail", err), 0, len(resolved))
			continue
		}

		total := len(resolved)
		switch {
		case missing > 0:
			statuses[rel] = metadata.StatusPartial
			j.updateFile(rel, event.StatusPartial, i18n.T("job_file_partial", total-missing, total), total-missing, total)
		case allCached:
			statuses[rel] = metadata.StatusSuccess
			j.updateFile(rel, event.StatusCached, i18n.T("job_file_cached"), total, total)
		default:
			statuses[rel] = metadata.StatusSuccess
			j.updateFile(rel, event.StatusSuccess, i18n.T("job_file_done"), total, total)
		}
	}

	return statuses, all
}

// untranslated indica um segmento que voltou igual ao original: entre idiomas
// diferentes isso é falha do provedor ou da máscara. Traduções idênticas vindas
// da memória (ex.: nome próprio revisado) não passam por aqui.
func (j *Job) untranslated(s *model.Segment) bool {
	if strings.EqualFold(j.cfg.SourceLang, j.cfg.TargetLang) {
		return false
	}
	return strings.TrimSpace(s.Target()) == strings.TrimSpace(s.Source())
}

// repack regrava os contêineres com arquivos traduzidos e gera o Data.wolf
// quando o modo de reempacotamento está ligado. Falhar aqui só perde o
// contêiner: os arquivos soltos traduzidos continuam sendo gravados.
func (j *Job) repack(plan *formats.Plan, ws *workspace.Workspace) error {
	rebuildErr := plan.Rebuild(ws.ProcessDir())
	if rebuildErr != nil {
		j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
			Phase:   event.PhaseCommitting,
			Message: i18n.T("job_rebuild_fail", rebuildErr),
		})
	}
	rel, err := plan.Repack(ws.ProcessDir())
	if err == nil {
		return rebuildErr
	}
	_ = os.Remove(filepath.Join(ws.ProcessDir(), filepath.FromSlash(rel)))
	j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
		Phase:   event.PhaseCommitting,
		Message: i18n.T("job_repack_fail", rel, err),
	})
	return errors.Join(rebuildErr, err)
}

func writeProcess(ws *workspace.Workspace, rel string, data []byte) error {
	path := ws.ProcessPath(filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// recordMetadata grava .slime/meta.json cruzando original e tradução. Uma falha
// aqui nunca invalida a tradução já gravada.
func (j *Job) recordMetadata(ws *workspace.Workspace, plan *formats.Plan, det *detector.DetectionResult, backupDir string, statuses map[string]string) {
	previous := metadata.Load(ws.OutputDir())
	j.saveMetadata(ws, j.buildMetadata(ws, plan, det, backupDir, statuses, previous))
}

// recordInterrupted registra uma gravação que parou no meio. Sem o hash novo, a
// próxima execução tomaria os arquivos já trocados por editados à mão e leria a
// tradução como original. Os demais ficam como estavam, e tudo o que esta execução
// ia gravar fica parcial: a próxima incremental refaz os arquivos juntos.
func (j *Job) recordInterrupted(ws *workspace.Workspace, plan *formats.Plan, det *detector.DetectionResult, backupDir string, statuses map[string]string, extracted []*extractedFile, committed []string) {
	previous := metadata.Load(ws.OutputDir())
	meta := j.buildMetadata(ws, plan, det, backupDir, statuses, previous)
	now := meta.Files
	meta.Files = make(map[string]metadata.File)
	if previous != nil {
		maps.Copy(meta.Files, previous.Files)
	}
	source := make(map[string][]byte)
	for _, f := range extracted {
		source[f.file.Rel] = f.data
	}
	onlyInGame := make(map[string]bool)
	for _, path := range committed {
		rel := filepath.ToSlash(path)
		entry, ok := now[rel]
		if !ok {
			continue
		}
		// O backup não tem o texto de um arquivo editado à mão ou atualizado depois
		// dele: refeito a partir do backup, o arquivo perderia esse texto. Uma tradução
		// anterior do próprio Slime (execução sem backup) não tem o que perder; o hash de
		// um arquivo sem tradução é o do jogo, e não o dela.
		read := fmt.Sprintf("%x", sha256.Sum256(source[rel]))
		old := meta.Files[rel]
		ours := old.Status != metadata.StatusUnchanged && read == old.TranslatedSHA256
		if ws.IsInPlace() && entry.OriginalSHA256 != nil && read != *entry.OriginalSHA256 && !ours {
			onlyInGame[rel] = true
			continue
		}
		meta.Files[rel] = entry
	}
	redo := hasOriginals(ws, backupDir)
	for rel, status := range statuses {
		if status == metadata.StatusUnchanged || onlyInGame[rel] {
			continue
		}
		entry, known := meta.Files[rel]
		// Fora do metadado, um arquivo conta como novo e é lido do próprio jogo; mas,
		// sem os originais, ninguém aponta os arquivos novos.
		if known == redo {
			entry.Status = metadata.StatusPartial
			meta.Files[rel] = entry
		}
	}
	j.saveMetadata(ws, meta)
}

const reserveName = ".slime-reserve.tmp"

// reserveMetadata ocupa, na pasta traduzida, o espaço que o metadado vai precisar:
// com o disco cheio, recordInterrupted não teria onde gravar. release o devolve.
func reserveMetadata(ws *workspace.Workspace, statuses map[string]string) (release func()) {
	size := 4096
	if info, err := os.Stat(metadata.Path(ws.OutputDir())); err == nil {
		size += int(info.Size())
	}
	for rel := range statuses {
		size += len(rel) + 300 // dois hashes, o status e os nomes dos campos
	}
	data := make([]byte, size)
	_, _ = rand.Read(data) // zeros não ocupariam espaço num disco com compressão
	path := filepath.Join(ws.OutputDir(), reserveName)
	if os.MkdirAll(ws.OutputDir(), 0o755) == nil {
		_ = os.WriteFile(path, data, 0o644)
	}
	return func() { _ = os.Remove(path) }
}

// hasOriginals diz se uma nova execução ainda acha os originais dos arquivos que
// esta grava.
func hasOriginals(ws *workspace.Workspace, backupDir string) bool {
	return !ws.IsInPlace() || isDir(backupDir)
}

// buildMetadata monta o metadado do que está agora na pasta traduzida.
func (j *Job) buildMetadata(ws *workspace.Workspace, plan *formats.Plan, det *detector.DetectionResult, backupDir string, statuses map[string]string, previous *metadata.Meta) *metadata.Meta {
	translatedDir := ws.OutputDir()
	originalDir := ""
	switch {
	case isDir(backupDir):
		originalDir = backupDir
	case !ws.IsInPlace():
		originalDir = ws.InputDir()
	case previous != nil:
		if resolved := metadata.ResolveOriginalDir(translatedDir, previous); isDir(resolved) {
			originalDir = resolved
		}
	}

	return metadata.Build(translatedDir, originalDir, metadata.BuildOptions{
		Origin:     metadata.OriginJob,
		Extractor:  plan.Format.Name(),
		Translator: j.cfg.ProviderName,
		LangSource: j.cfg.SourceLang,
		LangTarget: j.cfg.TargetLang,
		Extensions: plan.Format.Extensions(),
		Filter:     plan.Format.Handles,
		FileStatus: statuses,
		Previous:   previous,
		GameName:   det.GameName,
		Engine:     string(det.Engine),
	})
}

func (j *Job) saveMetadata(ws *workspace.Workspace, meta *metadata.Meta) {
	path, err := metadata.Save(ws.OutputDir(), meta)
	if err != nil {
		j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
			Phase:   event.PhaseCommitting,
			Message: i18n.T("job_metadata_fail", err),
		})
		return
	}
	j.mu.Lock()
	j.metaPath = path
	j.mu.Unlock()
}
