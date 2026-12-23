package job

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
)

// Sem o original guardado, a tradução solta seria a única versão do arquivo
// fora do contêiner: ele fica com erro e sem tradução, e os outros seguem.
func TestRunMarksErrorWhenTheOriginalCannotBePreserved(t *testing.T) {
	original := parity(t, "CommonEvent.dat")
	game := filepath.Join(t.TempDir(), "Lecia")
	archive := filepath.Join(game, "Data", "BasicData.wolf")
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	readOriginal := func() ([]byte, error) { return original, nil }
	err = dxa.Write(f, []dxa.File{
		{Path: "CommonEvent.dat", Read: readOriginal},
		{Path: "Extra/CommonEvent.dat", Read: readOriginal},
	})
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	before := hashFile(t, archive)

	// Um arquivo no lugar da pasta impede a gravação em qualquer sistema.
	blocker := filepath.Join(game+"-ja", "Data", "BasicData", "Extra")
	if err := os.MkdirAll(filepath.Dir(blocker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	j, err := runJob(t, baseConfig(game), newMemory(t), &fakeProvider{})
	if err != nil {
		t.Fatalf("a falha em um arquivo não deveria parar o job: %v", err)
	}

	const failed, fine = "Data/BasicData/Extra/CommonEvent.dat", "Data/BasicData/CommonEvent.dat"
	status := map[string]event.StatusType{}
	for _, p := range j.Snapshot().Files {
		status[p.Path] = p.Status
	}
	if status[failed] != event.StatusError {
		t.Errorf("status de %s = %q, esperava %q", failed, status[failed], event.StatusError)
	}
	if status[fine] != event.StatusSuccess {
		t.Errorf("status de %s = %q, esperava %q", fine, status[fine], event.StatusSuccess)
	}

	if _, err := os.Stat(filepath.Join(game, filepath.FromSlash(failed))); !os.IsNotExist(err) {
		t.Errorf("o arquivo sem original no backup não deveria ter sido gravado no jogo (%v)", err)
	}
	if hashFile(t, archive) != before {
		t.Error("o contêiner do jogo não pode ser alterado")
	}
	if translated, err := os.ReadFile(filepath.Join(game, filepath.FromSlash(fine))); err != nil || bytes.Equal(translated, original) {
		t.Errorf("o outro arquivo deveria estar traduzido (%v)", err)
	}
	if meta := metadata.Load(game); meta == nil || meta.Files[failed].Status != "" {
		t.Errorf("o metadado não deveria registrar o arquivo com erro: %+v", meta)
	}
}

func TestPreserveOriginalNeverOverwritesAndLeavesNoTemporary(t *testing.T) {
	backup := t.TempDir()
	const rel = "Data/BasicData/CommonEvent.dat"
	for _, data := range []string{"original", "traduzido"} {
		if err := preserveOriginal(backup, rel, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(backup, filepath.FromSlash(rel))
	if got := read(t, path); got != "original" {
		t.Errorf("backup = %q, esperava o original", got)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("sobrou um temporário no backup: %v", entries)
	}
}

// O rename troca o link pelo arquivo do backup; uma escrita direta no destino
// gravaria através dele e poderia ficar pela metade.
func TestPreserveOriginalReplacesTheTargetInsteadOfWritingThroughIt(t *testing.T) {
	backup := t.TempDir()
	outside := filepath.Join(t.TempDir(), "fora.dat")
	target := filepath.Join(backup, "a.dat")
	if err := os.Symlink(outside, target); err != nil {
		t.Skipf("o sistema não permite criar links simbólicos: %v", err)
	}

	if err := preserveOriginal(backup, "a.dat", []byte("original")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(outside); !os.IsNotExist(err) {
		t.Errorf("o original foi gravado direto no destino, através do link (%v)", err)
	}
	if got := read(t, target); got != "original" {
		t.Errorf("backup = %q, esperava o original", got)
	}
}
