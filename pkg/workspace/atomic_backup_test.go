package workspace_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func atomicBackupJSON(rel string) bool { return filepath.Ext(rel) == ".json" }

func atomicBackupNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// Um link para uma pasta abre normalmente e só falha na leitura: é uma cópia
// que quebra depois de o destino já ter sido criado, sem precisar de disco cheio.
func TestEnsureBackupLeavesNothingWhenTheCopyFails(t *testing.T) {
	input := t.TempDir()
	source := filepath.Join(input, "Map001.json")
	if err := os.Symlink(t.TempDir(), source); err != nil {
		t.Skipf("o sistema não permite criar links simbólicos: %v", err)
	}
	backup := filepath.Join(t.TempDir(), "backup")

	if _, err := newWorkspace(t, input, "").EnsureBackup(backup, atomicBackupJSON); err == nil {
		t.Fatal("a cópia que falhou deveria devolver erro")
	}
	if left := atomicBackupNames(t, backup); len(left) != 0 {
		t.Fatalf("a cópia que falhou deixou arquivos no backup: %v", left)
	}

	// Sem resto no destino, a próxima execução guarda o original completo.
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	writeFile(t, source, "original")
	if _, err := newWorkspace(t, input, "").EnsureBackup(backup, atomicBackupJSON); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(backup, "Map001.json")); got != "original" {
		t.Errorf("backup = %q, esperava o original completo", got)
	}
}

// O arquivo copiado para o backup continua sendo o original depois que a
// tradução substitui o do jogo.
func TestEnsureBackupKeepsACompleteCopyOnTheSecondRun(t *testing.T) {
	input := t.TempDir()
	source := filepath.Join(input, "Map001.json")
	writeFile(t, source, "original")
	backup := filepath.Join(t.TempDir(), "backup")
	if _, err := newWorkspace(t, input, "").EnsureBackup(backup, atomicBackupJSON); err != nil {
		t.Fatal(err)
	}

	writeFile(t, source, "traduzido")
	created, err := newWorkspace(t, input, "").EnsureBackup(backup, atomicBackupJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 0 {
		t.Errorf("nenhum arquivo novo deveria entrar no backup: %v", created)
	}
	if got := readFile(t, filepath.Join(backup, "Map001.json")); got != "original" {
		t.Errorf("a cópia completa do backup foi sobrescrita: %q", got)
	}
}

// Um processo morto no meio da cópia não consegue apagar o temporário: a
// execução seguinte não pode tomá-lo pelo original.
func TestEnsureBackupIgnoresATemporaryLeftByAKilledProcess(t *testing.T) {
	input := t.TempDir()
	writeFile(t, filepath.Join(input, "Map001.json"), "original")
	backup := filepath.Join(t.TempDir(), "backup")
	writeFile(t, filepath.Join(backup, ".slime-123.tmp"), "orig")

	if _, err := newWorkspace(t, input, "").EnsureBackup(backup, atomicBackupJSON); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(backup, "Map001.json")); got != "original" {
		t.Errorf("backup = %q, esperava o original completo", got)
	}
}

func TestEnsureBackupKeepsFilePermissions(t *testing.T) {
	input := t.TempDir()
	source := filepath.Join(input, "Map001.json")
	writeFile(t, source, "original")
	if err := os.Chmod(source, 0o444); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "backup")
	if _, err := newWorkspace(t, input, "").EnsureBackup(backup, atomicBackupJSON); err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(filepath.Join(backup, "Map001.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode().Perm() != want.Mode().Perm() {
		t.Errorf("permissões no backup = %v, esperava %v", got.Mode().Perm(), want.Mode().Perm())
	}
}

// O nome do temporário não pode ultrapassar o limite do sistema de arquivos
// quando o nome do original já está perto dele.
func TestEnsureBackupCopiesFilesWithLongNames(t *testing.T) {
	input := t.TempDir()
	name := strings.Repeat("a", 245) + ".json"
	writeFile(t, filepath.Join(input, name), "original")
	backup := filepath.Join(t.TempDir(), "backup")
	if _, err := newWorkspace(t, input, "").EnsureBackup(backup, atomicBackupJSON); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(backup, name)); got != "original" {
		t.Errorf("backup = %q, esperava o original", got)
	}
}
