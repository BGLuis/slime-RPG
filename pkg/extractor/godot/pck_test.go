package godot

import (
	"bytes"
	"crypto/md5"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
)

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func openTemp(t *testing.T, data []byte) *Pack {
	t.Helper()
	p, err := OpenPack(writeTemp(t, "game.pck", data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func TestRewriteReplacesOnlyTheTranslatedEntry(t *testing.T) {
	texture := bytes.Repeat([]byte{0xAB}, 100)
	original := godottest.Pack(0,
		godottest.File{Path: "data/story.json", Data: []byte(`{"text":"こんにちは"}`)},
		godottest.File{Path: "assets/hero.ctex", Data: texture},
		godottest.File{Path: "old.txt", Flags: fileRemoval},
	)
	p := openTemp(t, original)
	if len(p.Entries) != 2 {
		t.Fatalf("Entries = %d, want 2 (a marca de remoção não é um arquivo)", len(p.Entries))
	}
	textureBefore, _ := p.Lookup("assets/hero.ctex")
	textureOffset := textureBefore.offset

	translated := []byte(`{"text":"Olá, tudo bem? Um texto mais longo que o original."}`)
	var out bytes.Buffer
	if err := p.Rewrite(&out, map[string][]byte{"data/story.json": translated}); err != nil {
		t.Fatal(err)
	}

	q := openTemp(t, out.Bytes())
	story, ok := q.Lookup("data/story.json")
	if !ok {
		t.Fatal("data/story.json sumiu do pacote")
	}
	if got, _ := q.Read(story); !bytes.Equal(got, translated) {
		t.Fatalf("story = %q, want a tradução", got)
	}
	if story.md5 != md5.Sum(translated) {
		t.Fatal("o MD5 da entrada não acompanha o conteúdo novo")
	}
	tex, _ := q.Lookup("assets/hero.ctex")
	if got, _ := q.Read(tex); !bytes.Equal(got, texture) || tex.offset != textureOffset {
		t.Fatal("a entrada não traduzida foi movida ou alterada")
	}
	if len(q.all) != 3 || q.all[2].Path != "old.txt" || q.all[2].flags&fileRemoval == 0 {
		t.Fatal("a marca de remoção precisa continuar no diretório")
	}
	if q.dirOffset%packAlignment != 0 {
		t.Fatalf("dir_offset %d não está alinhado", q.dirOffset)
	}
	// Tudo antes do diretório antigo é copiado como está, exceto o ponteiro
	// do diretório no cabeçalho.
	head := bytes.Clone(out.Bytes()[:p.dirOffset])
	copy(head[dirOffsetField:dirOffsetField+8], original[dirOffsetField:dirOffsetField+8])
	if !bytes.Equal(head, original[:p.dirOffset]) {
		t.Fatal("os dados originais do pacote foram alterados")
	}
}

func TestRewriteRejectsPathOutsideThePack(t *testing.T) {
	p := openTemp(t, godottest.Pack(0, godottest.File{Path: "a.json", Data: []byte("{}")}))
	if err := p.Rewrite(&bytes.Buffer{}, map[string][]byte{"b.json": []byte("{}")}); err == nil {
		t.Fatal("substituir um arquivo que não está no pacote deveria falhar")
	}
}

func TestOpenPackRejectsWhatItCannotRewrite(t *testing.T) {
	valid := godottest.Pack(0, godottest.File{Path: "a.json", Data: []byte("{}")})
	cases := map[string]struct {
		data []byte
		want error
	}{
		"diretório criptografado": {godottest.Pack(1, godottest.File{Path: "a.json", Data: []byte("{}")}), ErrUnsupported},
		"embutido no executável":  {append(bytes.Clone(valid), "rodapé do exe"...), ErrUnsupported},
		"não é pck":               {[]byte("MZ\x90\x00 not a pack at all, just bytes"), ErrNotPack},
	}
	for name, c := range cases {
		if _, err := OpenPack(writeTemp(t, "x.pck", c.data)); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
}
