package job

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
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
	if j.keyTaken(seg.Source(), newTarget) {
		return ErrNameTaken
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

// keyTaken indica se a correção daria a uma chave de algum arquivo o nome de outra.
// Exige j.mu.
func (j *Job) keyTaken(source, target string) bool {
	namer, ok := j.format.(formats.KeyNamer)
	if !ok {
		return false
	}
	current := make(map[string]string)
	for _, s := range j.segments {
		current[s.Source()] = s.Target()
	}
	return slices.ContainsFunc(slices.Concat(j.originals, j.shared), func(f *extractedFile) bool {
		segs := make([]*model.Segment, len(f.segments))
		for i, s := range f.segments {
			segs[i] = s.WithTarget(cmp.Or(current[s.Source()], s.Target()))
		}
		return namer.KeyTaken(f.data, segs, source, target)
	})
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
	if j.onlyFullRun(dir, files) {
		j.blockShared()
		return
	}
	for _, f := range files {
		if entry, ok := meta.Files[f.file.Rel]; ok {
			if _, marked := j.marked[f.file.Rel]; !marked {
				j.marked[f.file.Rel] = entry
			}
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
	if j.onlyFullRun(j.outputDir, files) {
		defer j.mu.Unlock()
		j.blockShared()
		return 0, j.blocked
	}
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
		for _, rel := range plan.Containers() {
			hash, ok := meta.Containers[rel]
			if ok && metadata.SHA256File(filepath.Join(ws.InputDir(), filepath.FromSlash(rel))) != hash {
				// O jogo foi atualizado com a revisão aberta: as cópias soltas são da versão
				// anterior, e refazer o contêiner com elas apagaria a atualização.
				return 0, ErrGameUpdated
			}
		}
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
		j.refreshShared(ws, func(rel string) bool { return slices.Contains(committed, filepath.FromSlash(rel)) })
		j.mu.Lock()
		for _, path := range committed {
			rel := filepath.ToSlash(path)
			if entry, ok := j.marked[rel]; ok {
				entry.TranslatedSHA256 = metadata.SHA256File(ws.OutputPath(path))
				j.marked[rel] = entry
			}
		}
		j.mu.Unlock()
		return 0, i18n.NewError("review_err_commit", err)
	}
	j.recordMetadata(ws, plan, det, backupDir, statuses, nil)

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
				j.recordMetadata(ws, plan, det, backupDir, statuses, nil)
			}
			return 0, ErrWriteCancelled
		}
	}

	j.refreshShared(ws, func(rel string) bool { _, ok := statuses[rel]; return ok })
	j.mu.Lock()
	for rel := range statuses {
		delete(j.marked, rel)
	}
	j.mu.Unlock()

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
	if len(j.shared) == 0 {
		return files
	}
	fixed := make(map[string]string)
	waiting := make(map[string][]string)
	for id, wait := range j.corrected {
		s := j.segmentsMap[id]
		fixed[s.Source()] = s.Target()
		if wait {
			waiting[s.Source()] = append(waiting[s.Source()], id)
		}
	}
	for _, f := range j.shared {
		current := &extractedFile{file: f.file, data: f.data, first: notShown, inGame: f.inGame, reviewed: make(map[string]bool)}
		for _, s := range f.segments {
			if target, ok := fixed[s.Source()]; ok {
				s = s.WithTarget(target)
			}
			current.segments = append(current.segments, s)
			current.reviewed[s.ID()] = true
			current.pending = append(current.pending, waiting[s.Source()]...)
		}
		if len(current.pending) > 0 {
			files = append(files, current)
		}
	}
	return files
}

// notShown é o first de um arquivo cujos segmentos não estão na revisão.
const notShown = -1

// skippedWithSameText devolve, com a tradução que está no jogo, os arquivos Godot
// que a execução incremental pulou e que têm algum texto de done: o código do jogo
// compara textos entre arquivos, e uma correção precisa mudar todos juntos.
//
// A tradução vem da memória, e todo arquivo pulado que foi traduzido, com ou sem
// texto em comum, precisa ser refeito igual ao do jogo, byte a byte. Sem essa prova
// (memória ou opções mudadas, original ausente, arquivo editado), não dá para saber
// que textos ele tem, e o erro é ErrNeedsFullRun.
func (j *Job) skippedWithSameText(ctx context.Context, ws *workspace.Workspace, plan *formats.Plan, backupDir string, done []*extractedFile) ([]*extractedFile, error) {
	if j.detection.Engine != detector.EngineGodot || !ws.IsInPlace() || len(done) == len(plan.Files) {
		return nil, nil
	}
	processed := make(map[string]bool)
	for _, f := range done {
		processed[f.file.Rel] = true
	}
	texts := make(map[string]string)
	j.mu.Lock()
	for _, s := range j.segments {
		texts[s.Source()] = s.Target()
	}
	j.mu.Unlock()
	if len(texts) == 0 {
		return nil, nil
	}
	meta := metadata.Load(ws.OutputDir())
	if meta == nil {
		return nil, ErrNeedsFullRun
	}
	skipped := slices.DeleteFunc(slices.Clone(plan.Files), func(f formats.File) bool { return processed[f.Rel] })
	found := make([]*extractedFile, len(skipped))
	inOriginals := make([]map[string]bool, len(skipped))
	var refused atomic.Bool
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, f := range skipped {
		sem <- struct{}{}
		if refused.Load() || ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-sem }()
			data, err := skippedOriginal(backupDir, f, meta.Files[f.Rel])
			if err != nil {
				refused.Store(true)
				return
			}
			var ok bool
			if found[i], ok = j.rebuildSkipped(ctx, ws, f, data, meta.Files[f.Rel].Status, texts); !ok {
				refused.Store(true)
				return
			}
			inOriginals[i] = translatedIn(f.Rel, data, texts)
		})
	}
	wg.Wait()
	if refused.Load() || ctx.Err() != nil {
		return nil, ErrNeedsFullRun
	}
	j.mu.Lock()
	for _, sources := range inOriginals {
		maps.Copy(j.hidden, sources)
	}
	j.mu.Unlock()
	return slices.DeleteFunc(found, func(f *extractedFile) bool { return f == nil }), nil
}

// translatedIn devolve os textos cuja tradução já está em data, que deveria ser um
// original. Um backup feito depois de uma tradução sem backup guarda a tradução, no
// todo ou em parte: o texto não aparece mais nele, e o arquivo do jogo o tem.
func translatedIn(rel string, data []byte, texts map[string]string) map[string]bool {
	inFile := make(map[string]bool)
	for _, s := range godot.Strings(rel, data) {
		inFile[s] = true
	}
	found := make(map[string]bool)
	for source, target := range texts {
		if target != source && inFile[target] {
			found[source] = true
		}
	}
	return found
}

// rebuildSkipped faz, para um arquivo, o trabalho de skippedWithSameText. Devolve
// nil se ele não tem nenhum dos textos, e false se falta a prova.
func (j *Job) rebuildSkipped(ctx context.Context, ws *workspace.Workspace, f formats.File, data []byte, status string, texts map[string]string) (*extractedFile, bool) {
	segments, err := f.Format.Extract(f.Rel, data, j.cfg.SourceLang, j.cfg.TargetLang)
	if err != nil {
		return nil, false
	}
	shares := slices.ContainsFunc(segments, func(s *model.Segment) bool { _, ok := texts[s.Source()]; return ok })
	if status == metadata.StatusUnchanged {
		return nil, !shares
	}
	sources := make([]string, len(segments))
	for i, s := range segments {
		sources[i] = s.Source()
	}
	hits := j.lookup(ctx, sources)
	allKnown := len(segments) > 0
	for i, s := range segments {
		allKnown = allKnown && hits[s.Source()] != ""
		segments[i] = s.WithTarget(cmp.Or(hits[s.Source()], s.Source()))
	}
	rebuilt, err := f.Format.Inject(f.Rel, data, segments, j.cfg.SourceLang, j.cfg.TargetLang)
	if err != nil {
		return nil, false
	}
	inGame, err := os.ReadFile(ws.OutputPath(filepath.FromSlash(f.Rel)))
	if err != nil || !bytes.Equal(rebuilt, inGame) {
		return nil, false
	}
	// Um original igual ao jogo ou é a tradução guardada no lugar dele, e não prova
	// nada, ou tem só textos que a memória manda deixar como estão.
	if bytes.Equal(data, inGame) && !allKnown {
		return nil, false
	}
	if !shares {
		return nil, true
	}
	return &extractedFile{file: f, data: data, segments: segments, inGame: fmt.Sprintf("%x", sha256.Sum256(inGame))}, true
}

// sharedEdited diz se algum arquivo de files que veio de Job.shared mudou no jogo
// desde que foi conferido.
func sharedEdited(dir string, files []*extractedFile) bool {
	return slices.ContainsFunc(files, func(f *extractedFile) bool {
		return f.first == notShown && metadata.SHA256File(filepath.Join(dir, filepath.FromSlash(f.file.Rel))) != f.inGame
	})
}

// onlyFullRun diz se as correções de files só podem chegar ao jogo por uma tradução
// completa. Exige j.mu.
func (j *Job) onlyFullRun(dir string, files []*extractedFile) bool {
	return sharedEdited(dir, files) || slices.ContainsFunc(files, func(f *extractedFile) bool {
		return slices.ContainsFunc(f.pending, func(id string) bool { return j.hidden[j.segmentsMap[id].Source()] })
	})
}

// refreshShared guarda como está no jogo cada arquivo de Job.shared que foi gravado.
func (j *Job) refreshShared(ws *workspace.Workspace, written func(rel string) bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, f := range j.shared {
		if written(f.file.Rel) {
			f.inGame = metadata.SHA256File(ws.OutputPath(filepath.FromSlash(f.file.Rel)))
		}
	}
}

// skippedOriginal lê o original de um arquivo que a execução incremental pulou. Sem
// backup, um arquivo solto já traduzido não tem mais original.
func skippedOriginal(backupDir string, f formats.File, entry metadata.File) ([]byte, error) {
	if backupDir != "" {
		if path := metadata.OriginalPath(backupDir, f.Rel, entry); path != "" {
			return os.ReadFile(path)
		}
	}
	if f.Read != nil {
		return f.Read()
	}
	return nil, os.ErrNotExist
}

// keepShared guarda o resultado de skippedWithSameText. Um impedimento de
// keepOriginals, que independe dos arquivos pulados, vence.
func (j *Job) keepShared(shared []*extractedFile, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.blocked != nil {
		return
	}
	if err != nil {
		j.blockShared()
		return
	}
	j.shared = shared
}

// blockShared deixa as correções só na memória. Exige j.mu.
func (j *Job) blockShared() {
	// Marcado por markPending, só o arquivo da correção seria refeito na próxima
	// execução incremental, e o texto deixaria de casar com o dos pulados. Um arquivo
	// que já estava parcial é refeito mesmo assim.
	j.originals, j.shared, j.blocked = nil, nil, ErrNeedsFullRun
	meta := metadata.Load(j.outputDir)
	if len(j.marked) == 0 || meta == nil {
		return
	}
	maps.Copy(meta.Files, j.marked)
	clear(j.marked)
	_, _ = metadata.Save(j.outputDir, meta)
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
			if f.first == notShown {
				continue
			}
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
		if _, ok := meta.Containers[rel]; ok {
			meta.Containers[rel] = metadata.SHA256File(ws.OutputPath(path))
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
	j.format, j.blocked, j.inPlace, j.outputDir = plan.Format, nil, ws.IsInPlace(), ws.OutputDir()
	switch {
	case !ws.IsInPlace() && plan.HasContainers():
		// O contêiner é refeito a partir do jogo de entrada: os textos que não
		// foram corrigidos voltariam ao original.
		j.blocked = ErrContainerOutput
	default:
		j.cached = cached
		j.originals = slices.DeleteFunc(slices.Clone(files), func(f *extractedFile) bool {
			return f.err != nil || len(f.segments) == 0
		})
	}
}
