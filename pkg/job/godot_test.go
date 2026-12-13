package job

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
)

// Uma pasta traduzida antes de o slime ler os scripts tem metadado e backup
// só dos JSON: os .gdc continuam apenas dentro do .pck. A rodada incremental
// precisa tratá-los como novos, e não deixá-los de fora por não estarem no
// backup.
func TestIncrementalRunTranslatesScriptsMissingFromAnEarlierRun(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	if err := os.MkdirAll(game, 0o755); err != nil {
		t.Fatal(err)
	}
	pck := godottest.Pack(0,
		godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔。"}`)},
		godottest.File{Path: "scripts/hub.gdc", Data: godottest.Script("所持メダル")},
	)
	if err := os.WriteFile(filepath.Join(game, "Game.pck"), pck, 0o644); err != nil {
		t.Fatal(err)
	}
	mem := newMemory(t)
	if _, err := runJob(t, baseConfig(game), mem, &fakeProvider{}); err != nil {
		t.Fatal(err)
	}

	// O estado que a versão anterior deixava: nada do script fora do pacote.
	meta := metadata.Load(game)
	if meta == nil {
		t.Fatal("primeira rodada sem metadado")
	}
	delete(meta.Files, "scripts/hub.gdc")
	if _, err := metadata.Save(game, meta); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{game, game + "-ja"} {
		_ = os.Remove(filepath.Join(dir, "scripts", "hub.gdc"))
	}
	if err := os.WriteFile(filepath.Join(game, "Game.pck"), pck, 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := baseConfig(game)
	cfg.Incremental = true
	prov := &fakeProvider{}
	if _, err := runJob(t, cfg, mem, prov); err != nil {
		t.Fatal(err)
	}
	p, err := godot.OpenPack(filepath.Join(game, "Game.pck"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	e, ok := p.Lookup("scripts/hub.gdc")
	if !ok {
		t.Fatal("script sumiu do pacote")
	}
	data, err := p.Read(e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := godot.ScriptStrings(e.Path, data)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"PT[所持メダル]"}) {
		t.Fatalf("script no pacote = %q", got)
	}
}
