package job

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/workspace"
)

// ApplyCorrection permite editar um segmento ou travá-lo como locked na tela de Revisão.
// A correção vai para a Memória de Tradução na hora e para o jogo em WriteCorrections;
// se a memória não puder ser gravada, o segmento não muda.
func (j *Job) ApplyCorrection(segmentID, newTarget string, locked bool) error {
	if newTarget == "" {
		return ErrEmptyCorrection
	}
	j.mu.Lock()
	defer j.mu.Unlock()

	seg, found := j.segmentsMap[segmentID]
	if !found {
		return fmt.Errorf("segment %s not found", segmentID)
	}
	if f, ok := j.format.(formats.Accepter); ok && !f.Accepts(seg.Source(), newTarget) {
		return ErrCorrectionRefused
	}
	if j.mem != nil {
		if err := j.storeCorrection(seg.Source(), newTarget, locked); err != nil {
			return i18n.NewError("review_err_memory", err)
		}
	}

	// O código de um jogo Godot compara textos entre arquivos (chave de JSON,
	// constante de script): corrigir uma ocorrência só quebraria a comparação.
	allOccurrences := j.detection != nil && j.detection.Engine == detector.EngineGodot
	for i, s := range j.segments {
		if s.ID() == segmentID || (allOccurrences && s.Source() == seg.Source()) {
			updated := s.WithTarget(newTarget)
			j.segments[i] = updated
			j.segmentsMap[s.ID()] = updated
			j.corrected[s.ID()] = true
		}
	}
	j.markPending()
	return nil
}

// markPending marca como parciais, no metadado, os arquivos com correção que
// ainda não chegou ao jogo: se o programa fechar antes de WriteCorrections, a
// próxima execução incremental os refaz com o texto da memória. Exige j.mu.
func (j *Job) markPending() {
	// Durante um Run ou uma gravação o metadado é de quem os executa; a gravação
	// marca no fim o que chegou depois dela.
	if j.running {
		return
	}
	// Sem uma cópia do original, a próxima execução leria o texto já traduzido.
	if j.metaPath == "" || (!j.cfg.BackupEnabled && j.inPlace) {
		return
	}
	files := j.correctedFiles()
	dir := filepath.Dir(filepath.Dir(j.metaPath))
	meta := metadata.Load(dir)
	if len(files) == 0 || meta == nil {
		return
	}
	for _, f := range files {
		if entry, ok := meta.Files[f.file.Rel]; ok {
			entry.Status = metadata.StatusPartial
			// Um arquivo alterado fora do job (a tecla v conserta o jogo) passaria por
			// editado à mão, e a próxima execução o pularia. Com o hash novo só recheck
			// lembra dessa alteração.
			onDisk := metadata.SHA256File(filepath.Join(dir, filepath.FromSlash(f.file.Rel)))
			if onDisk != "" && onDisk != entry.TranslatedSHA256 {
				entry.TranslatedSHA256 = onDisk
				j.recheck = true
			}
			meta.Files[f.file.Rel] = entry
		}
	}
	_, _ = metadata.Save(dir, meta)
}

func (j *Job) storeCorrection(source, target string, locked bool) error {
	ctx := context.Background()
	entry := memory.Entry{
		SrcLang:    j.cfg.SourceLang,
		TgtLang:    j.cfg.TargetLang,
		SourceText: source,
		TargetText: target,
		Engine:     "manual",
		Status:     memory.StatusReviewed,
	}
	if locked {
		entry.Status = memory.StatusLocked
	}
	if err := j.mem.Store(ctx, entry); err != nil || locked {
		return err
	}
	// A memória ignora, sem erro, uma revisão sobre um texto travado: a edição
	// do usuário substitui a trava anterior e continua travada.
	stored, ok, err := j.mem.Lookup(ctx, entry.SrcLang, entry.TgtLang, entry.Engine, source)
	if err != nil || !ok || stored == target {
		return err
	}
	entry.Status = memory.StatusLocked
	return j.mem.Store(ctx, entry)
}

// WriteCorrections leva ao jogo as correções feitas desde a última gravação e
// devolve quantos arquivos mudaram. Só os arquivos com segmento corrigido são
// refeitos, a partir do original guardado pelo Run; sem correção pendente, não
// faz nada. Em caso de erro o que não chegou ao jogo continua pendente.
//
// Cancelar ctx antes do fim da verificação pós-tradução desiste da gravação: o
// jogo e o metadado ficam como estavam, salvo consertos já concluídos em outros
// arquivos, e o erro é ErrWriteCancelled.
func (j *Job) WriteCorrections(ctx context.Context) (written int, err error) {
	j.writeMu.Lock()
	defer j.writeMu.Unlock()

	j.mu.Lock()
	if j.running {
		j.mu.Unlock()
		return 0, ErrJobAlreadyRunning
	}
	var pending []string
	for id, waiting := range j.corrected {
		if waiting {
			pending = append(pending, id)
		}
	}
	if len(pending) == 0 {
		j.mu.Unlock()
		return 0, nil
	}
	if j.blocked != nil {
		defer j.mu.Unlock()
		return 0, j.blocked
	}
	files := j.correctedFiles()
	shown := slices.Clone(j.files)
	for _, id := range pending {
		j.corrected[id] = false
	}
	j.running = true
	j.mu.Unlock()

	retry := pending
	defer func() {
		j.mu.Lock()
		j.running = false
		for _, id := range retry {
			j.corrected[id] = true
		}
		j.markPending()
		j.mu.Unlock()
	}()

	det, plan, err := j.prepare()
	if err != nil {
		return 0, err
	}
	defer plan.Close()
	ws, err := workspace.New(plan.Root, j.cfg.OutputDir)
	if err != nil {
		return 0, err
	}
	defer ws.Cleanup()

	var rels []string
	for _, f := range files {
		rels = append(rels, f.file.Rel)
	}
	previous := make(map[string][]byte)
	for _, rel := range append(slices.Clone(rels), metadata.DirName+"/"+metadata.FileName) {
		data, err := os.ReadFile(ws.OutputPath(filepath.FromSlash(rel)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, err
		}
		previous[rel] = data
	}
	if meta := metadata.Load(ws.OutputDir()); meta != nil {
		for _, rel := range rels {
			onDisk := metadata.SHA256File(ws.OutputPath(filepath.FromSlash(rel)))
			j.recheck = j.recheck || onDisk != meta.Files[rel].TranslatedSHA256
		}
	}
	statuses, injected := j.injectFiles(ws, files, nil, j.cached)
	containerErr := j.repack(plan, ws)
	checkCtx := ctx
	if plan.HasContainers() {
		// Num jogo com contêiner a verificação não abre o navegador nem altera
		// arquivos: termina logo, e não há por que desfazer um contêiner inteiro.
		checkCtx = context.WithoutCancel(ctx)
	}
	plan.Close() // o Windows não substitui um contêiner aberto
	backupDir := ""
	if j.cfg.BackupEnabled {
		backupDir = j.backupDirFor(plan)
	}
	if ctx.Err() != nil {
		return 0, ErrWriteCancelled
	}
	if committed, err := ws.Commit(); err != nil {
		recordReplaced(ws, committed)
		return 0, i18n.NewError("review_err_commit", err)
	}
	j.recordMetadata(ws, plan, det, backupDir, statuses)

	var checkErr error
	if j.cfg.ValidateRuntime || j.recheck {
		checkErr = j.healCorrections(checkCtx, ws, plan, det, backupDir, rels, statuses)
		if checkCtx.Err() != nil && errors.Is(checkErr, checkCtx.Err()) {
			if err := undoWrite(ws, previous); err != nil {
				return 0, i18n.NewError("review_err_undo", err)
			}
			j.mu.Lock()
			for _, rel := range rels {
				if i, ok := j.fileIndex[rel]; ok {
					j.files[i] = shown[i]
				}
			}
			j.mu.Unlock()
			// O que a verificação já consertou em outros arquivos fica no jogo.
			maps.DeleteFunc(statuses, func(rel, _ string) bool { return slices.Contains(rels, rel) })
			if len(statuses) > 0 {
				j.recordMetadata(ws, plan, det, backupDir, statuses)
			}
			return 0, ErrWriteCancelled
		}
	}

	var problems []error
	retry = nil
	for _, f := range files {
		if _, ok := statuses[f.file.Rel]; ok {
			written++
			continue
		}
		retry = append(retry, f.pending...)
		problems = append(problems, i18n.NewError("review_err_file", f.file.Rel))
	}
	if containerErr != nil {
		retry = pending
		problems = append(problems, i18n.NewError("review_err_container", containerErr))
	}
	if refused := j.syncRefused(files, injected); len(refused) > 0 {
		problems = append(problems, settledProblem{i18n.NewError("review_err_refused", strings.Join(refused, ", "))})
	}
	if checkErr != nil {
		problems = append(problems, settledProblem{checkErr})
	}
	return written, errors.Join(problems...)
}

// settledProblem é um problema que não deixa a correção pendente.
type settledProblem struct{ error }

func (p settledProblem) Unwrap() error { return p.error }

// SettledProblems separa, no erro de WriteCorrections, os problemas que não deixam a
// correção pendente: chamar WriteCorrections de novo pode não os informar.
func SettledProblems(err error) []error {
	if p, ok := err.(settledProblem); ok {
		return []error{p}
	}
	var settled []error
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range joined.Unwrap() {
			settled = append(settled, SettledProblems(e)...)
		}
	}
	return settled
}

// correctedFiles monta, com as traduções atuais da revisão, os arquivos que têm
// correção pendente. Exige j.mu.
func (j *Job) correctedFiles() []*extractedFile {
	var files []*extractedFile
	for _, f := range j.originals {
		current := &extractedFile{file: f.file, data: f.data, first: f.first, reviewed: make(map[string]bool), guarded: f.guarded}
		for i, s := range f.segments {
			shown := j.segments[f.first+i]
			current.segments = append(current.segments, s.WithTarget(shown.Target()))
			if waiting, ok := j.corrected[shown.ID()]; ok {
				current.reviewed[s.ID()] = true
				if waiting {
					current.pending = append(current.pending, shown.ID())
				}
			}
		}
		if len(current.pending) > 0 {
			files = append(files, current)
		}
	}
	return files
}

// syncRefused devolve à revisão o texto que ficou no jogo quando a proteção
// pré-injeção recusou a correção, e lista os segmentos em que isso aconteceu.
func (j *Job) syncRefused(files []*extractedFile, injected []*model.Segment) []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	var refused []string
	pos := 0
	for _, f := range files {
		for i, asked := range f.segments {
			got := injected[pos]
			pos++
			if got.Target() == asked.Target() {
				continue
			}
			refused = append(refused, asked.ID())
			// O usuário pode ter corrigido de novo durante a gravação.
			if shown := j.segments[f.first+i]; shown.Target() == asked.Target() {
				j.segments[f.first+i] = shown.WithTarget(got.Target())
				j.segmentsMap[shown.ID()] = j.segments[f.first+i]
			}
		}
	}
	return refused
}

// recordReplaced atualiza o hash dos arquivos trocados por uma gravação que
// parou no meio: com o hash antigo, a próxima execução os tomaria por editados à
// mão e traduziria a tradução.
func recordReplaced(ws *workspace.Workspace, committed []string) {
	meta := metadata.Load(ws.OutputDir())
	if meta == nil {
		return
	}
	for _, path := range committed {
		rel := filepath.ToSlash(path)
		if entry, ok := meta.Files[rel]; ok {
			entry.TranslatedSHA256 = metadata.SHA256File(ws.OutputPath(path))
			meta.Files[rel] = entry
		}
	}
	_, _ = metadata.Save(ws.OutputDir(), meta)
}

// healCorrections repete a verificação pós-tradução nos arquivos regravados:
// refeitos a partir da revisão, eles perdem os trechos que ela tinha revertido.
func (j *Job) healCorrections(ctx context.Context, ws *workspace.Workspace, plan *formats.Plan, det *detector.DetectionResult, backupDir string, rels []string, statuses map[string]string) error {
	reverted, broken, err := j.postCheck(ctx, ws, plan, det, backupDir, rels, statuses)
	if err != nil {
		return i18n.NewError("review_err_unchecked", err)
	}
	if len(reverted) > 0 {
		err = i18n.NewError("review_err_reverted", strings.Join(reverted, ", "))
	}
	return errors.Join(err, broken)
}

// undoWrite devolve ao jogo o conteúdo que os arquivos tinham antes da gravação;
// nil é um arquivo que não existia.
func undoWrite(ws *workspace.Workspace, previous map[string][]byte) error {
	if err := ws.CleanProcess(); err != nil {
		return err
	}
	for rel, data := range previous {
		var err error
		if data == nil {
			err = os.Remove(ws.OutputPath(filepath.FromSlash(rel)))
		} else {
			err = writeProcess(ws, rel, data)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	_, err := ws.Commit()
	return err
}

// keepOriginals guarda o que WriteCorrections precisa para refazer um arquivo:
// sem backup, a tradução in-place apaga do disco o único original.
func (j *Job) keepOriginals(ws *workspace.Workspace, plan *formats.Plan, files []*extractedFile, cached map[uniqueKey]bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.format, j.blocked, j.inPlace = plan.Format, nil, ws.IsInPlace()
	switch {
	case !ws.IsInPlace() && plan.HasContainers():
		// O contêiner é refeito a partir do jogo de entrada: os textos que não
		// foram corrigidos voltariam ao original.
		j.blocked = ErrContainerOutput
	case j.detection.Engine == detector.EngineGodot && len(files) < len(plan.Files):
		// O texto corrigido pode ser também a chave de um arquivo que ficou de fora.
		j.blocked = ErrNeedsFullRun
	default:
		j.cached = cached
		j.originals = slices.DeleteFunc(slices.Clone(files), func(f *extractedFile) bool {
			return f.err != nil || len(f.segments) == 0
		})
	}
}
