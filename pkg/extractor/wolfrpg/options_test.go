package wolfrpg

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

func gameDat(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "parity", "Game.dat"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestApplyOptionsFollowsPythonParsing(t *testing.T) {
	x := NewExtractor()
	x.PreserveTitle = true
	x.ApplyOptions(map[string]string{
		"preserve_title": "Não, traduzir o título do jogo",
		"target_font":    "Tahoma",
		"repack_mode":    "Empacotar arquivo Data.wolf (.wolf repack)",
	})
	if x.PreserveTitle || x.TargetFont != "Tahoma" || !x.RepackMode {
		t.Errorf("opções = %+v", x)
	}

	y := NewExtractor()
	y.ApplyOptions(map[string]string{
		"preserve_title": "(Recomendado) Sim, manter título original (evita invalidar saves existentes)",
		"target_font":    "(Recomendado) Manter padrão do jogo",
		"repack_mode":    "(Recomendado) Arquivos descompactados na pasta Data/ (Carregamento nativo prioritário)",
	})
	if !y.PreserveTitle || y.TargetFont != "" || y.RepackMode {
		t.Errorf("as respostas recomendadas deveriam manter os padrões: %+v", y)
	}
}

func TestPreserveTitleControlsGameDatExtraction(t *testing.T) {
	data := gameDat(t)
	x := NewExtractor()
	x.PreserveTitle = true
	if segs, _ := x.Extract("Game.dat", data, "ja"); len(segs) != 0 {
		t.Errorf("com PreserveTitle o título não pode ser extraído: %d segmentos", len(segs))
	}
	x.PreserveTitle = false
	segs, _ := x.Extract("Game.dat", data, "ja")
	if len(segs) != 1 || segs[0].Source() != "勇者の旅" {
		t.Fatalf("segmentos = %v", segs)
	}
	out, err := x.Inject("Game.dat", data, []*model.Segment{segs[0].WithTarget("Jornada")}, "pt")
	if err != nil {
		t.Fatal(err)
	}
	g, err := LoadWolfGameDat(out)
	if err != nil || g.Title != "Jornada" {
		t.Errorf("título gravado = %q, %v", g.Title, err)
	}
}

func TestTargetFontReplacesGameFontWithOrWithoutTitle(t *testing.T) {
	data := gameDat(t)
	orig, _ := LoadWolfGameDat(data)

	x := NewExtractor()
	x.PreserveTitle = true
	if out, changed, err := x.Rewrite("Data/BasicData/Game.dat", data); err != nil || changed || !bytes.Equal(out, data) {
		t.Fatal("sem TargetFont o Game.dat não pode mudar")
	}

	x.TargetFont = "Tahoma"
	out, changed, err := x.Rewrite("Data/BasicData/Game.dat", data)
	if err != nil || !changed {
		t.Fatalf("Rewrite: changed=%v err=%v", changed, err)
	}
	g, err := LoadWolfGameDat(out)
	if err != nil || g.Font != "Tahoma" || g.Title != orig.Title {
		t.Errorf("fonte=%q título=%q (original %q) %v", g.Font, g.Title, orig.Title, err)
	}
	if _, changed, _ := x.Rewrite("Data/MapData/Map001.mps", data); changed {
		t.Error("só o Game.dat recebe a fonte")
	}

	// Com o título traduzido, a fonte também é aplicada.
	x.PreserveTitle = false
	segs, _ := x.Extract("Game.dat", data, "ja")
	out, err = x.Inject("Game.dat", data, []*model.Segment{segs[0].WithTarget("Jornada")}, "pt")
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := LoadWolfGameDat(out); g.Font != "Tahoma" || g.Title != "Jornada" {
		t.Errorf("fonte=%q título=%q", g.Font, g.Title)
	}
}

func TestPackedProjectIsReadFromTheArchive(t *testing.T) {
	root := t.TempDir()
	dbData, _ := os.ReadFile(filepath.Join("testdata", "parity", "DataBase.dat"))
	project, _ := os.ReadFile(filepath.Join("testdata", "parity", "DataBase.project"))
	write := func(name string, files map[string][]byte) {
		var list []dxa.File
		for p, d := range files {
			list = append(list, dxa.File{Path: p, Read: func() ([]byte, error) { return d, nil }})
		}
		path := filepath.Join(root, "Data", name)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		f, _ := os.Create(path)
		defer f.Close()
		if err := dxa.Write(f, list); err != nil {
			t.Fatal(err)
		}
	}
	write("BasicData.wolf", map[string][]byte{"DataBase.dat": dbData, "DataBase.project": project})

	packed, err := OpenPacked(root, []string{filepath.Join(root, "Data")})
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()
	x := NewExtractor()
	x.Dir, x.Packed = root, packed
	if got := x.project("Data/BasicData/DataBase.dat"); !bytes.Equal(got, project) {
		t.Errorf("o .project deveria vir do contêiner (%d bytes)", len(got))
	}
}

func TestRepackMergesArchiveLooseAndTranslatedFiles(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "Data")
	var list []dxa.File
	for p, d := range map[string]string{"CommonEvent.dat": "original", "Game.dat": "game"} {
		list = append(list, dxa.File{Path: p, Read: func() ([]byte, error) { return []byte(d), nil }})
	}
	_ = os.MkdirAll(data, 0o755)
	f, _ := os.Create(filepath.Join(data, "BasicData.wolf"))
	if err := dxa.Write(f, list); err != nil {
		t.Fatal(err)
	}
	f.Close()
	_ = os.MkdirAll(filepath.Join(data, "MapData"), 0o755)
	_ = os.WriteFile(filepath.Join(data, "MapData", "Map001.mps"), []byte("solto"), 0o644)
	_ = os.WriteFile(filepath.Join(data, "BasicData.wolf.bak"), []byte("lixo"), 0o644)

	overlay := t.TempDir()
	_ = os.MkdirAll(filepath.Join(overlay, "Data", "BasicData"), 0o755)
	_ = os.WriteFile(filepath.Join(overlay, "Data", "BasicData", "CommonEvent.dat"), []byte("traduzido"), 0o644)

	packed, err := OpenPacked(root, []string{data})
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()
	out := filepath.Join(overlay, "Data", "Data.wolf")
	if err := packed.Repack("Data", overlay, root, out); err != nil {
		t.Fatal(err)
	}

	a, err := dxa.Open(out, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got := map[string]string{}
	for _, e := range a.Entries {
		b, err := a.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		got[e.Path] = string(b)
	}
	want := map[string]string{
		"BasicData/CommonEvent.dat": "traduzido", // o traduzido vence o do contêiner
		"BasicData/Game.dat":        "game",      // intocado, vem do contêiner
		"MapData/Map001.mps":        "solto",
	}
	if len(got) != len(want) {
		t.Fatalf("entradas = %v, esperava %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, esperava %q", k, got[k], v)
		}
	}
}

// Game.dat sem a assinatura conhecida (formato antigo ou cifrado, como o do Holy
// Sword Cecilia) não tem texto a traduzir e fica intacto, como na versão Python.
// Só é erro quando se pede para trocar a fonte, que não teria como ser gravada.
func TestUnrecognizedGameDatIsSkippedUnlessFontIsRequested(t *testing.T) {
	data := []byte{0x2c, 0x68, 0x1c, 0x00, 0x00, 0x36, 0xc2, 0x16, 0x69, 0x65}
	x := NewExtractor()
	segs, err := x.Extract("Data/BasicData/Game.dat", data, "ja")
	if err != nil || len(segs) != 0 {
		t.Fatalf("Extract = %d segmentos, %v", len(segs), err)
	}
	out, err := x.Inject("Data/BasicData/Game.dat", data, nil, "pt")
	if err != nil || !bytes.Equal(out, data) {
		t.Fatalf("Inject alterou o arquivo: %v", err)
	}

	x.TargetFont = "Tahoma"
	if _, _, err := x.Rewrite("Data/BasicData/Game.dat", data); !errors.Is(err, ErrInvalidDatabase) {
		t.Errorf("trocar a fonte de um Game.dat não reconhecido deveria falhar, err = %v", err)
	}
}

func TestProKeyFileIsNotOpenedAsAContainer(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "Data")
	_ = os.MkdirAll(data, 0o755)
	f, _ := os.Create(filepath.Join(data, "MapData.wolf"))
	err := dxa.Write(f, []dxa.File{{Path: "Map001.mps", Read: func() ([]byte, error) { return []byte("mapa"), nil }}})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	// O editor Pro guarda a chave dos contêineres em Data/Game.wolf.
	if err := os.WriteFile(filepath.Join(data, "Game.wolf"), bytes.Repeat([]byte{0xA2, 0x17}, 200), 0o644); err != nil {
		t.Fatal(err)
	}

	packed, err := OpenPacked(root, []string{data})
	if err != nil {
		t.Fatalf("o arquivo de chave não é um contêiner e não pode impedir a abertura do jogo: %v", err)
	}
	defer packed.Close()
	if got := packed.Pending(); !slices.Equal(got, []string{"Data/MapData/Map001.mps"}) {
		t.Errorf("arquivos = %v", got)
	}
}

// O motor lê do contêiner e ignora o arquivo solto ao lado, e o do editor Pro
// nem sem o contêiner aceita os dados soltos: a tradução precisa voltar para
// dentro do contêiner de onde o arquivo saiu, e só dele.
func TestRebuildPutsTranslatedFilesBackInsideTheirProContainer(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "Data")
	_ = os.MkdirAll(data, 0o755)
	fixture := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", "pro35", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for name, content := range map[string][]byte{
		"Game.wolf":      fixture("Game.wolf"),
		"BasicData.wolf": fixture("BasicData.wolf"),
		"Outros.wolf":    fixture("BasicData.wolf"),
	} {
		if err := os.WriteFile(filepath.Join(data, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := os.Create(filepath.Join(data, "MapData.wolf"))
	err := dxa.Write(f, []dxa.File{{Path: "Map001.mps", Read: func() ([]byte, error) { return []byte("mapa"), nil }}})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	packed, err := OpenPacked(root, []string{data})
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()
	original, err := packed.Read("Data/BasicData/Game.dat")
	if err != nil {
		t.Fatal(err)
	}

	overlay := t.TempDir()
	// Na pasta do jogo ficam os soltos de uma tradução anterior: os eventos que
	// esta tradução refez, o banco que o contêiner ainda não tem e, em Outros,
	// um arquivo igual ao de dentro.
	for path, content := range map[string][]byte{
		filepath.Join(overlay, "Data", "BasicData", "CommonEvent.dat"): []byte("eventos traduzidos"),
		filepath.Join(overlay, "Data", "MapData", "Map001.mps"):        []byte("mapa traduzido"),
		filepath.Join(root, "Data", "BasicData", "CommonEvent.dat"):    []byte("eventos traduzidos antes"),
		filepath.Join(root, "Data", "BasicData", "DataBase.dat"):       []byte("banco traduzido antes"),
		filepath.Join(root, "Data", "Outros", "Game.dat"):              original,
	} {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := packed.Rebuild(overlay, root); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(overlay, "Data", "Game.wolf"), fixture("Game.wolf"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := dxa.Open(filepath.Join(overlay, "Data", "BasicData.wolf"), nil)
	if err != nil {
		t.Fatalf("o contêiner com arquivo traduzido deveria ter sido regravado: %v", err)
	}
	defer a.Close()
	got := map[string][]byte{}
	for _, e := range a.Entries {
		got[e.Path], _ = a.Read(e)
	}
	if string(got["CommonEvent.dat"]) != "eventos traduzidos" {
		t.Errorf("CommonEvent.dat no contêiner = %q", got["CommonEvent.dat"])
	}
	if string(got["DataBase.dat"]) != "banco traduzido antes" {
		t.Errorf("o solto que já estava na pasta do jogo deveria entrar no contêiner: %q", got["DataBase.dat"])
	}
	if !bytes.Equal(got["Game.dat"], original) || len(got) != 4 {
		t.Errorf("os arquivos sem tradução deveriam continuar iguais (%d entradas)", len(got))
	}
	for _, untouched := range []string{"Outros.wolf", "MapData.wolf"} {
		if _, err := os.Stat(filepath.Join(overlay, "Data", untouched)); err == nil {
			t.Errorf("%s não deveria ser regravado: já igual aos soltos ou em formato que o motor não foi visto aceitar", untouched)
		}
	}

	// Numa saída separada, a tradução anterior está nela, e não na pasta do jogo.
	output, overlay := t.TempDir(), t.TempDir()
	for path, content := range map[string][]byte{
		filepath.Join(output, "Data", "BasicData", "DataBase.dat"): []byte("banco na saída"),
		filepath.Join(overlay, "Data", "Game.wolf"):                fixture("Game.wolf"),
	} {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := packed.Rebuild(overlay, output); err != nil {
		t.Fatal(err)
	}
	b, err := dxa.Open(filepath.Join(overlay, "Data", "BasicData.wolf"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, e := range b.Entries {
		if data, _ := b.Read(e); e.Path == "DataBase.dat" && string(data) != "banco na saída" {
			t.Errorf("a tradução que já estava na saída deveria entrar no contêiner: %q", data)
		}
	}
}
