package job

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/workspace"
)

// extractedFile guarda o resultado da extração de um arquivo.
type extractedFile struct {
	file     formats.File
	data     []byte
	segments []*model.Segment
	err      error

	first    int             // posição do primeiro segmento em Job.segments; notShown num arquivo de Job.shared
	reviewed map[string]bool // segmentos cuja tradução o usuário decidiu na revisão
	guarded  map[string]bool // segmentos que a proteção pré-injeção devolveu ao original
	pending  []string        // ids, em Job.segments, das correções a gravar
	inGame   string          // hash do arquivo no jogo, só em Job.shared
}

// takeUpdatedContainers aponta para dentro do contêiner os arquivos dos que mudaram
// desde a última tradução. A cópia solta deles é a tradução da versão anterior, e
// levada de volta ao contêiner apagaria a atualização.
func takeUpdatedContainers(plan *formats.Plan, outputDir string) {
	meta := metadata.Load(outputDir)
	if meta == nil {
		return
	}
	updated := make(map[string]func() ([]byte, error))
	for _, container := range plan.Containers() {
		known, ok := meta.Containers[container]
		if ok && metadata.SHA256File(filepath.Join(plan.Root, filepath.FromSlash(container))) != known {
			maps.Copy(updated, plan.ReadersOf(container))
		}
	}
	inPlace := filepath.Clean(outputDir) == filepath.Clean(plan.Root)
	for i, f := range plan.Files {
		read, ok := updated[f.Rel]
		if !ok {
			continue
		}
		if f.Read != nil {
			plan.Files[i].Read, plan.Files[i].Updated = read, !inPlace
			continue
		}
		entry := meta.Files[f.Rel]
		loose := metadata.SHA256File(filepath.Join(plan.Root, filepath.FromSlash(f.Rel)))
		if loose != entry.TranslatedSHA256 {
			continue // editado à mão
		}
		data, err := read()
		if inside := fmt.Sprintf("%x", sha256.Sum256(data)); err == nil && inside != loose && inside != entry.SourceSHA256 {
			plan.Files[i].Read, plan.Files[i].Updated = read, true
		}
	}
}

// incrementalFiles devolve só os arquivos cujo estado no metadado exige nova
// tradução (original alterado, novo, parcial ou tradução ausente). Sem metadado,
// processa tudo.
func (j *Job) incrementalFiles(plan *formats.Plan, outputDir, backupDir string) []formats.File {
	metaDir := outputDir
	meta := metadata.Load(metaDir)
	if meta == nil {
		metaDir = plan.Root
		meta = metadata.Load(metaDir)
	}
	if meta == nil {
		j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
			Phase:   event.PhasePrescan,
			Message: i18n.T("job_no_metadata"),
		})
		return plan.Files
	}

	originalDir := ""
	if isDir(backupDir) {
		originalDir = backupDir
	} else if resolved := metadata.ResolveOriginalDir(metaDir, meta); isDir(resolved) {
		originalDir = resolved
	} else if filepath.Clean(outputDir) != filepath.Clean(plan.Root) {
		originalDir = plan.Root
	}

	report, err := metadata.Verify(metaDir, originalDir, plan.Format.Handles)
	if err != nil {
		return plan.Files
	}
	targets := make(map[string]bool)
	for _, r := range report {
		if metadata.NeedsTranslation(r.State) {
			targets[r.File] = true
		}
	}
	var files []formats.File
	for _, f := range plan.Files {
		_, known := meta.Files[f.Rel]
		// Arquivo lido de dentro de um contêiner só chega ao backup depois de
		// traduzido: sem registro no metadado, o Verify não tem como vê-lo.
		if targets[f.Rel] || f.Updated || (f.Read != nil && !known) {
			files = append(files, f)
		}
	}
	return files
}

// extractAll lê e extrai os arquivos em paralelo.
func (j *Job) extractAll(ctx context.Context, inputDir, backupDir string, files []formats.File) []*extractedFile {
	meta := metadata.Load(inputDir)
	out := make([]*extractedFile, len(files))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, f := range files {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ef := &extractedFile{file: f}
			out[i] = ef
			j.updateFile(f.Rel, event.StatusProcessing, i18n.T("job_extracting"), 0, 0)
			if f.Read != nil {
				ef.data, ef.err = f.Read()
				if f.Unread != nil {
					j.setUnread(f.Rel, f.Unread())
				}
				if ef.err == nil {
					ef.err = preserveOriginal(backupDir, f.Rel, ef.data)
				}
			} else {
				ef.data, ef.err = os.ReadFile(sourcePath(inputDir, backupDir, f.Rel, meta))
				if ef.err != nil {
					ef.data = nil // uma leitura interrompida devolve parte do arquivo
				}
			}
			if ef.err == nil {
				ef.segments, ef.err = f.Format.Extract(f.Rel, ef.data, j.cfg.SourceLang, j.cfg.TargetLang)
			}
			if ef.err != nil {
				j.updateFile(f.Rel, event.StatusError, i18n.T("job_file_extract_fail", ef.err), 0, 0)
			} else {
				j.updateFile(f.Rel, event.StatusWaiting, i18n.T("job_file_extracted", len(ef.segments)), 0, len(ef.segments))
			}
		}()
	}
	wg.Wait()

	var done []*extractedFile
	for _, ef := range out {
		if ef != nil {
			done = append(done, ef)
		}
	}
	return done
}

// preserveOriginal guarda no backup um arquivo que só existia dentro de um
// contêiner, para que o original continue disponível depois que a tradução
// solta o substituir. Nunca sobrescreve um arquivo já presente.
func preserveOriginal(backupDir, rel string, data []byte) error {
	if backupDir == "" || !isDir(backupDir) {
		return nil
	}
	path := filepath.Join(backupDir, filepath.FromSlash(rel))
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := workspace.AtomicWriteFile(path, data, 0o644); err != nil {
		return i18n.NewError("err_keep_original", err)
	}
	return nil
}

// sourcePath escolhe de onde ler o texto original. Numa tradução in-place
// repetida a entrada já contém a tradução anterior: se ela é exatamente o que o
// último job gravou, o original é lido do backup. Qualquer outra mudança
// (atualização do jogo, edição manual) é lida da própria entrada.
func sourcePath(inputDir, backupDir, rel string, meta *metadata.Meta) string {
	input := filepath.Join(inputDir, filepath.FromSlash(rel))
	if backupDir == "" || meta == nil {
		return input
	}
	entry, ok := meta.Files[rel]
	if !ok || entry.Status == metadata.StatusUnchanged || entry.TranslatedSHA256 == "" {
		return input
	}
	if metadata.SHA256File(input) != entry.TranslatedSHA256 {
		return input
	}
	return cmp.Or(metadata.OriginalPath(backupDir, rel, entry), input)
}

// keepSources guarda no backup o texto que esta execução leu do próprio jogo e vai
// substituir pela tradução, quando ele não é o original que já está lá. Devolve o
// hash do que foi traduzido em cada arquivo, menos nos que partiram de uma tradução
// anterior nossa: neles vale o que já estava registrado.
func keepSources(ws *workspace.Workspace, backupDir string, files []*extractedFile, statuses map[string]string) (map[string]string, error) {
	sources := make(map[string]string)
	if !ws.IsInPlace() {
		return sources, nil
	}
	previous := metadata.Load(ws.OutputDir())
	for _, f := range files {
		rel := f.file.Rel
		if f.data == nil || statuses[rel] == "" || (statuses[rel] == metadata.StatusUnchanged && !f.file.Updated) {
			continue
		}
		read := fmt.Sprintf("%x", sha256.Sum256(f.data))
		if previous != nil {
			// O hash de um arquivo sem tradução é o do jogo, e não o dela.
			if entry := previous.Files[rel]; entry.Status != metadata.StatusUnchanged && entry.TranslatedSHA256 == read {
				continue
			}
		}
		sources[rel] = read
		if !isDir(backupDir) {
			continue
		}
		updated := metadata.UpdatedPath(backupDir, rel)
		if metadata.SHA256File(filepath.Join(backupDir, filepath.FromSlash(rel))) == read || metadata.SHA256File(updated) == read {
			continue
		}
		if err := workspace.AtomicWriteFile(updated, f.data, 0o644); err != nil {
			return nil, err
		}
	}
	return sources, nil
}
