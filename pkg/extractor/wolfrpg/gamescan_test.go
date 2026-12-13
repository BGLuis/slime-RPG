package wolfrpg

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

const (
	condEquals   = 0x00186a05
	condContains = 0x20186a05
)

// gameWithMap grava um jogo de um mapa só e devolve o extrator apontado para ele,
// com o conteúdo do mapa.
func gameWithMap(t *testing.T, cmds ...*WolfCommand) (*Extractor, []byte) {
	t.Helper()
	dir := t.TempDir()
	raw := mapWithCommands(cmds...)
	if err := os.WriteFile(filepath.Join(dir, "Map001.mps"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	ext := NewExtractor()
	ext.Dir = dir
	return ext, raw
}

func sourcesOf(t *testing.T, ext *Extractor, raw []byte) []string {
	t.Helper()
	segs, err := ext.Extract("Map001.mps", raw, "ja")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range segs {
		out = append(out, s.Source())
	}
	return out
}

// Em jogos WOLF os eventos comuns recebem opções como texto ("なし", "ドア,向8") e
// decidem o que fazer comparando esse texto. A condição não é traduzida; se o
// argumento for, a comparação falha e o evento toma o outro caminho.
func TestKeywordsComparedByStringConditionsAreNotTranslated(t *testing.T) {
	ext, raw := gameWithMap(t,
		&WolfCommand{CID: CodeStringCondition, Args: []uint32{2, condEquals, condContains}, StringArgs: []string{"なし", "向", "", ""}},
		&WolfCommand{CID: CodeStringCondition, Args: []uint32{1, condContains}, StringArgs: []string{"ドア", "", "", ""}},
		&WolfCommand{CID: CodeCallCommonByName, Args: []uint32{0}, StringArgs: []string{"イベント配置", "なし"}},
		&WolfCommand{CID: CodeCallCommonByName, Args: []uint32{0}, StringArgs: []string{"イベント配置", "鉄ドア,向8"}},
		&WolfCommand{CID: CodeCallCommonByName, Args: []uint32{0}, StringArgs: []string{"エラー表示", "向きの指定がありません"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"なし"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"向こうへ行こう"}},
		&WolfCommand{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"なし"}},
	)
	got := sourcesOf(t, ext, raw)
	want := []string{"向きの指定がありません", "向こうへ行こう", "なし"}
	if !slices.Equal(got, want) {
		t.Errorf("extraiu %q, esperava %q", got, want)
	}
}

// Uma condição que compara duas variáveis não usa o texto do caso: ele não pode
// tirar da tradução uma fala igual.
func TestVariableComparisonsDoNotDefineKeywords(t *testing.T) {
	ext, raw := gameWithMap(t,
		&WolfCommand{CID: CodeStringCondition, Args: []uint32{1, condEquals | 0x01000000, 0x00186a06}, StringArgs: []string{"はい", "", "", ""}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"はい"}},
	)
	if got := sourcesOf(t, ext, raw); !slices.Equal(got, []string{"はい"}) {
		t.Errorf("extraiu %q", got)
	}
}

// A injeção percorre os mesmos comandos: uma palavra-chave pulada na extração não
// pode deslocar a tradução para o comando errado.
func TestSkippedKeywordsKeepInjectionAligned(t *testing.T) {
	ext, raw := gameWithMap(t,
		&WolfCommand{CID: CodeStringCondition, Args: []uint32{1, condEquals}, StringArgs: []string{"なし", "", "", ""}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"なし"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"こんにちは"}},
	)
	segs, err := ext.Extract("Map001.mps", raw, "ja")
	if err != nil || len(segs) != 1 {
		t.Fatalf("segmentos = %v, %v", segs, err)
	}
	out, err := ext.Inject("Map001.mps", raw, []*model.Segment{segs[0].WithTarget("Olá")}, "pt")
	if err != nil {
		t.Fatal(err)
	}
	m, err := LoadWolfMap(out)
	if err != nil {
		t.Fatal(err)
	}
	cmds := m.Events[0].Pages[0].Commands
	if cmds[1].StringArgs[0] != "なし" || cmds[2].StringArgs[0] != "Olá" {
		t.Errorf("após injeção: %q e %q", cmds[1].StringArgs, cmds[2].StringArgs)
	}
}

// Colunas como "擬音名" guardam o nome com que o evento monta "Picture/"+nome+".png".
// Os arquivos de mídia ficam em contêineres que o extrator nunca abre para ler
// texto, mas a lista de nomes deles é o que denuncia a coluna.
func TestDatabaseColumnsHoldingAssetNamesAreNotTranslated(t *testing.T) {
	dir := t.TempDir()
	names := []string{"むに", "ドプッ", "ドプッ2", "ぴくん", "ビューッ"}
	var packed []dxa.File
	for _, n := range names[:3] {
		packed = append(packed, dxa.File{Path: "擬音/" + n + ".png", Read: func() ([]byte, error) { return []byte{0}, nil }})
	}
	f, err := os.Create(filepath.Join(dir, "Picture.wolf"))
	if err != nil {
		t.Fatal(err)
	}
	if err := dxa.Write(f, packed); err != nil {
		t.Fatal(err)
	}
	f.Close()
	for _, n := range names[3:] {
		if err := os.WriteFile(filepath.Join(dir, n+".OGG"), []byte{0}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ext := NewExtractor()
	ext.Dir = dir
	assets := ext.scanGame().assets

	typ := &WolfDatabaseType{}
	for i, n := range names {
		shown := []string{"薬草", "むに", "毒消し", "ぴくん", "聖水"}[i]
		typ.Data = append(typ.Data, &WolfDatabaseData{StringValues: []string{n, shown, "ドプッ"}})
	}
	cols := assetColumns(typ, assets)
	if !cols[0] {
		t.Error("coluna em que todo valor é nome de arquivo deveria ficar fora da tradução")
	}
	if cols[1] {
		t.Error("coluna com texto que só às vezes coincide com um arquivo deve ser traduzida")
	}
	if cols[2] {
		t.Error("um único nome repetido é pouco para tratar a coluna como chave de arquivo")
	}
}

// Eventos comuns genéricos recebem o nome de outro evento comum e o executam pelo
// nome ("■騎馬戦メイン制御"). O nome do evento não é traduzido; se o argumento for,
// a chamada não encontra mais o evento.
func TestCallArgumentsNamingACommonEventAreNotTranslated(t *testing.T) {
	ext, raw := gameWithMap(t,
		&WolfCommand{CID: CodeCallCommonByName, Args: []uint32{0}, StringArgs: []string{"並列起動", "■騎馬戦メイン制御"}},
		&WolfCommand{CID: CodeCallCommonByName, Args: []uint32{0}, StringArgs: []string{"エラー表示", "騎馬戦が始まらない"}},
		&WolfCommand{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"■騎馬戦メイン制御"}},
	)
	data, err := os.ReadFile(filepath.Join("testdata", "parity", "CommonEvent.dat"))
	if err != nil {
		t.Fatal(err)
	}
	ce, err := LoadWolfCommonEvents(data)
	if err != nil {
		t.Fatal(err)
	}
	ce.Events[0].Name = "■騎馬戦メイン制御"
	if err := os.WriteFile(filepath.Join(ext.Dir, "CommonEvent.dat"), ce.Save(), 0o644); err != nil {
		t.Fatal(err)
	}

	got := sourcesOf(t, ext, raw)
	want := []string{"騎馬戦が始まらない", "■騎馬戦メイン制御"}
	if !slices.Equal(got, want) {
		t.Errorf("extraiu %q, esperava %q", got, want)
	}
}

// Eventos montam nomes de arquivo juntando pedaços ("Text/" + "MainStory" +
// "/Chapter" + número + ...). A pasta não muda de nome com a tradução: se o
// pedaço for traduzido, o jogo procura um arquivo que não existe.
func TestStringsNamingGameFoldersAreNotTranslated(t *testing.T) {
	ext, raw := gameWithMap(t,
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"MainStory"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{`/Chapter\cself[21]/\cself[6]_`}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"Save/tmp"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"Movie/op"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"BGM"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"Yes/No"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"Main Story"}},
		&WolfCommand{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"BGM"}},
	)
	text, err := os.Create(filepath.Join(ext.Dir, "Text.wolf"))
	if err != nil {
		t.Fatal(err)
	}
	entry := dxa.File{Path: "MainStory/Chapter0/001_OP.txt", Read: func() ([]byte, error) { return []byte("x"), nil }}
	if err := dxa.Write(text, []dxa.File{entry}); err != nil {
		t.Fatal(err)
	}
	text.Close()
	bgm, err := os.Create(filepath.Join(ext.Dir, "BGM.wolf"))
	if err != nil {
		t.Fatal(err)
	}
	if err := dxa.Write(bgm, []dxa.File{{Path: "title.ogg", Read: entry.Read}}); err != nil {
		t.Fatal(err)
	}
	bgm.Close()
	if err := os.Mkdir(filepath.Join(ext.Dir, "Movie"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := sourcesOf(t, ext, raw)
	want := []string{"Yes/No", "Main Story", "BGM"}
	if !slices.Equal(got, want) {
		t.Errorf("extraiu %q, esperava %q", got, want)
	}
}

// Jogos com vários idiomas guardam todos lado a lado. Japonês enviado ao tradutor
// como se fosse inglês volta corrompido e é gravado por cima do original.
func TestTextInAnotherScriptIsNotSentAsTheSourceLanguage(t *testing.T) {
	cmds := []*WolfCommand{
		{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"Hello there"}},
		{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"こんにちは"}},
		{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{`\font[3]按摩师 拓摩`}},
		{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"あ･･････Iカップ･･････です"}},
		{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{`\font[2]두목 남자`}},
		{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"Aika (藍華) arrives"}},
	}
	raw := mapWithCommands(cmds...)
	cases := map[string][]string{
		"en": {"Hello there", "Aika (藍華) arrives"},
		// Japonês usa kanji, kana e também termos em alfabeto latino.
		"ja": {"Hello there", "こんにちは", `\font[3]按摩师 拓摩`, "あ･･････Iカップ･･････です", "Aika (藍華) arrives"},
		"ko": {"Hello there", `\font[2]두목 남자`, "Aika (藍華) arrives"},
	}
	for lang, want := range cases {
		segs, err := NewExtractor().Extract("Map001.mps", raw, lang)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range segs {
			got = append(got, s.Source())
		}
		if !slices.Equal(got, want) {
			t.Errorf("origem %s: extraiu %q, esperava %q", lang, got, want)
		}
	}
}
