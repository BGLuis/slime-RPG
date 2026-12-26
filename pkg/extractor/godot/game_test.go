package godot

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
)

// tiles é um JSON sem texto maior que a amostra de SampleText nos testes.
var tiles = []byte(`{"w":16,"cells":"` + strings.Repeat("0", 4096) + `"}`)

func newGame(t *testing.T) (root string, g *Game) {
	t.Helper()
	root = t.TempDir()
	script := gdsc(t, true, variant(variantString, vstr("拘束")))
	pck := godottest.Pack(0,
		godottest.File{Path: "assets/tiles/cave.json", Data: tiles},
		godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔。"}`)},
		godottest.File{Path: ".godot/imported/x.json", Data: []byte(`{}`)},
		godottest.File{Path: "scripts/main.gdc", Data: script},
		godottest.File{Path: "data/enemies.json", Data: []byte(`[{"name":"スライム","tags":["発情:媚薬"]}]`)},
		godottest.File{Path: "scripts/tool.gd", Data: []byte(`func f(c): return c == "羞恥心"`)},
		godottest.File{Path: "scripts/new.gdc", Data: []byte("GDSC\x66\x00\x00\x00…媚薬…")},
	)
	if err := os.WriteFile(filepath.Join(root, "Game.pck"), pck, 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := OpenGame(root, NewExtractor(nil).CanHandle)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	return root, g
}

func TestGameListsDataFilesAndScripts(t *testing.T) {
	_, g := newGame(t)
	want := []string{"assets/tiles/cave.json", "data/enemies.json", "data/story.json", "scripts/main.gdc", "scripts/new.gdc"}
	if got := g.Files(); !slices.Equal(got, want) {
		t.Fatalf("Files = %q", got)
	}
}

func TestGameReservesWhatStaysUntranslatedSomewhere(t *testing.T) {
	_, g := newGame(t)
	reserved := g.Reserved()
	// Tag e categoria da tag de um JSON, literal de um .gd (não é traduzido) e
	// trecho de um .gdc que não dá para ler.
	for _, s := range []string{"発情:媚薬", "発情", "羞恥心", "媚薬"} {
		if !reserved(s) {
			t.Errorf("%q deveria ficar reservado", s)
		}
	}
	// O literal de um .gdc legível é traduzido junto com o JSON que o repete.
	for _, s := range []string{"拘束", "遠い昔。", "スライム"} {
		if reserved(s) {
			t.Errorf("%q não deveria ficar reservado", s)
		}
	}
}

func TestGameRebuildWritesTranslatedPackToOverlay(t *testing.T) {
	root, g := newGame(t)
	overlay := t.TempDir()
	original, err := os.ReadFile(filepath.Join(root, "Game.pck"))
	if err != nil {
		t.Fatal(err)
	}

	if err := g.Rebuild(overlay, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(overlay, "Game.pck")); !os.IsNotExist(err) {
		t.Fatal("sem tradução o pacote não deveria ser regravado")
	}

	translated := []byte(`{"text":"Há muito tempo."}`)
	if err := os.MkdirAll(filepath.Join(overlay, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overlay, "data", "story.json"), translated, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := g.Rebuild(overlay, root); err != nil {
		t.Fatal(err)
	}

	rebuilt, err := OpenPack(filepath.Join(overlay, "Game.pck"))
	if err != nil {
		t.Fatal(err)
	}
	defer rebuilt.Close()
	e, _ := rebuilt.Lookup("data/story.json")
	if got, _ := rebuilt.Read(e); !bytes.Equal(got, translated) {
		t.Fatalf("story.json no pacote = %q", got)
	}
	cave, _ := rebuilt.Lookup("assets/tiles/cave.json")
	if got, _ := rebuilt.Read(cave); !bytes.Equal(got, tiles) {
		t.Fatal("arquivo não traduzido mudou")
	}
	if now, _ := os.ReadFile(filepath.Join(root, "Game.pck")); !bytes.Equal(now, original) {
		t.Fatal("o pacote original não pode ser tocado")
	}
}

func TestSampleTextTakesEveryFile(t *testing.T) {
	root, _ := newGame(t)
	if s := SampleText(root, 1<<10); !bytes.Contains([]byte(s), []byte("遠い昔")) {
		t.Fatalf("a amostra precisa chegar aos arquivos de texto, não só aos de tiles: %q", s)
	}
}

// O caminho de cada entrada vira o destino da tradução e do backup: um pacote
// malicioso não pode escolher um arquivo fora do jogo.
func TestOpenGameRefusesEntriesOutsideTheGame(t *testing.T) {
	open := func(path string) error {
		root := t.TempDir()
		pck := godottest.Pack(0,
			godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔。"}`)},
			godottest.File{Path: path, Data: []byte(`{"text":"遠い昔。"}`)},
		)
		if err := os.WriteFile(filepath.Join(root, "Game.pck"), pck, 0o644); err != nil {
			t.Fatal(err)
		}
		g, err := OpenGame(root, NewExtractor(nil).CanHandle)
		if err == nil {
			g.Close()
		}
		return err
	}
	for _, path := range []string{"../x.json", "res://../../x.json", "data/../../x.json", "../x.gdc", "/x.json"} {
		if err := open(path); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: err = %v, esperava ErrUnsupported", path, err)
		}
	}
	for _, path := range []string{"res://data/x.json", "data/..x.json", "data/a..b.json", "data/../x.json", "../icon.ctex"} {
		if err := open(path); err != nil {
			t.Errorf("%s: err = %v, o jogo deveria abrir", path, err)
		}
	}
}
