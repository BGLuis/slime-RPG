package unity

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
)

// FuzzExtract troca um arquivo do jogo sintético por uma versão corrompida: a
// extração pode devolver erro, mas não derrubar o processo. Rode com `ulimit -v`
// para que uma alocação exagerada apareça como falha.
func FuzzExtract(f *testing.F) {
	game := unitytest.Game()
	root := f.TempDir()
	if err := os.CopyFS(root, game); err != nil {
		f.Fatal(err)
	}
	names := slices.Sorted(maps.Keys(game))
	for i, name := range names {
		f.Add(byte(i), game[name].Data)
	}
	const stringTable = "localization-string-tables-english_assets_all.bundle"
	f.Add(byte(len(names)), buildSyntheticStringTableBundle(f, "UI_en", "en",
		[]stringTableEntry{{id: 10, localized: "New Game", metaRIDs: []int64{1}}, {id: 20, localized: "Options"}}, nil))

	f.Fuzz(func(t *testing.T, index byte, data []byte) {
		if int(index) >= len(names) {
			ext := NewLocalizationExtractor()
			segs, err := ext.Extract(stringTable, data, "en")
			if err != nil {
				return
			}
			for i, s := range segs {
				segs[i] = s.WithTarget("PT<" + s.Source() + ">")
			}
			_, _ = ext.Inject(stringTable, data, segs, "pt")
			return
		}
		name := names[index]
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		_, _ = ExtractTranslationJSON(filepath.Join(root, "Game_Data"), 4)
		if err := os.WriteFile(path, game[name].Data, 0o644); err != nil {
			t.Fatal(err)
		}
	})
}
