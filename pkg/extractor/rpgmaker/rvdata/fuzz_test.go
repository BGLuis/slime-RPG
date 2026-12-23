package rvdata

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzExtract corrompe arquivos do jogo: ler, traduzir e gravar podem devolver
// erro, mas não derrubar o processo. Rode com `ulimit -v` para que uma alocação
// exagerada apareça como falha.
func FuzzExtract(f *testing.F) {
	for _, name := range []string{"Map001.rvdata2", "Items.rvdata2"} {
		data, err := os.ReadFile(filepath.Join("testdata", "parity", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		ext := NewExtractor()
		segs, err := ext.Extract("Map001.rvdata2", data, "ja")
		if err != nil {
			return
		}
		for i, s := range segs {
			segs[i] = s.WithTarget("PT<" + s.Source() + ">")
		}
		_, _ = ext.Inject("Map001.rvdata2", data, segs, "pt")
	})
}
