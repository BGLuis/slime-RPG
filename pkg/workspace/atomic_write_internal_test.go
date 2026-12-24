package workspace

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicWriteInterruptedMidway(t *testing.T) {
	errInterrupted := errors.New("cópia interrompida")
	half := func(out io.Writer) error {
		if _, err := out.Write([]byte("meta")); err != nil {
			t.Fatal(err)
		}
		return errInterrupted
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "Map001.json")

	if err := atomicWrite(dst, 0o644, half); !errors.Is(err, errInterrupted) {
		t.Fatalf("erro = %v, esperava o da escrita", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("a escrita interrompida deixou %v (%v)", entries, err)
	}

	if err := AtomicWriteFile(dst, []byte("completo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(dst, 0o644, half); !errors.Is(err, errInterrupted) {
		t.Fatalf("erro = %v, esperava o da escrita", err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "completo" {
		t.Errorf("destino = %q (%v), esperava o conteúdo anterior", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("sobrou um temporário: %v (%v)", entries, err)
	}
}
