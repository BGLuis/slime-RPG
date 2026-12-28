package unity

import (
	"bytes"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

const playMakerRel = "Jogo_Data/data.unity3d"

var (
	tableEN = []string{"Start", "Options", "", "The Holy King sealed him here.", "Find Ella in the hive.", "50%"}
	tableJA = []string{"開始", "オプション", "", "聖王が彼をここに封印した。", "蜂の巣でエラを探せ。", "50%"}
	tableZH = []string{"开始游戏", "选项", "", "圣王把他封印在这里。", "在蜂巢找到艾拉。", "50%"}
	names   = []string{`维蕾塔 "圣女"`, `ヴィレッタ "聖女"`, `Viretta "Oracle"`}
	// Os textos que o jogo compara ou usa como nome de recurso.
	internalKeys = [][]string{
		{"Magic_1", "Magic_2", "xulie1"},
		{"1280*720", "1920*1080"},
		{"ON", "OFF"},
		{"I", "II", "III", "IV"},
	}
)

func playMakerGame() []byte {
	keys := make([]unitytest.Fields, len(internalKeys))
	for i, k := range internalKeys {
		keys[i] = unitytest.FsmArray("chaves", k...)
	}
	return unitytest.PlayMakerData(
		unitytest.PlayMakerFSM(10, unitytest.FsmArray("text", tableEN...)),
		unitytest.PlayMakerFSM(11, unitytest.FsmArray("text", tableJA...)),
		unitytest.PlayMakerFSM(12, unitytest.FsmArray("text", tableZH...)),
		unitytest.PlayMakerFSM(13, unitytest.FsmArray("snapshot", names...), unitytest.FsmArray("yuyan", names...)),
		unitytest.PlayMakerFSM(14, keys...),
	)
}

func sources(segs []*model.Segment) []string {
	out := make([]string, len(segs))
	for i, s := range segs {
		out[i] = s.Source()
	}
	return out
}

func TestPlayMakerExtractTakesOnlyTheSourceLanguage(t *testing.T) {
	cases := map[string][]string{
		"en": {"Start", "Options", tableEN[3], tableEN[4], names[2], names[2]},
		// O kanji sem kana da tabela japonesa também é japonês.
		"ja":    {"開始", "オプション", tableJA[3], tableJA[4], names[1], names[1]},
		"zh-CN": {"开始游戏", "选项", tableZH[3], tableZH[4], names[0], names[0]},
		"ko":    {},
		"auto":  {"Start", "Options", tableEN[3], tableEN[4], names[2], names[2]},
	}
	for lang, want := range cases {
		t.Run(lang, func(t *testing.T) {
			segs, err := NewPlayMakerExtractor().Extract(playMakerRel, playMakerGame(), lang)
			if err != nil {
				t.Fatal(err)
			}
			if got := sources(segs); !slices.Equal(got, want) {
				t.Errorf("textos em %s\n got %q\nwant %q", lang, got, want)
			}
		})
	}
}

// Os outros idiomas, as chaves internas e as texturas têm de sair iguais: só o idioma
// de origem dá lugar à tradução.
func TestPlayMakerInjectChangesOnlyTheTranslatedTexts(t *testing.T) {
	data := playMakerGame()
	x := NewPlayMakerExtractor()
	segs, err := x.Extract(playMakerRel, data, "en")
	if err != nil {
		t.Fatal(err)
	}
	translate := func(s string) string { return "Tradução com ação de " + s }
	for i, s := range segs {
		segs[i] = s.WithTarget(translate(s.Source()))
	}
	out, err := x.Inject(playMakerRel, data, segs, "pt")
	if err != nil {
		t.Fatal(err)
	}

	before, after := playMakerObjects(t, data), playMakerObjects(t, out)
	for _, id := range []int64{11, 12, 14} {
		if !bytes.Equal(before[id], after[id]) {
			t.Errorf("o objeto %d não tem texto em inglês e mudou", id)
		}
	}
	replaced := func(values []string, positions ...int) []string {
		values = slices.Clone(values)
		for _, i := range positions {
			values[i] = translate(values[i])
		}
		return values
	}
	want := map[int64]unitytest.AssetObject{
		10: unitytest.PlayMakerFSM(10, unitytest.FsmArray("text", replaced(tableEN, 0, 1, 3, 4)...)),
		13: unitytest.PlayMakerFSM(13, unitytest.FsmArray("snapshot", replaced(names, 2)...), unitytest.FsmArray("yuyan", replaced(names, 2)...)),
	}
	for id, obj := range want {
		if !bytes.Equal(after[id], obj.Data) {
			t.Errorf("objeto %d\n got %q\nwant %q", id, after[id], obj.Data)
		}
	}

	arch, err := ReadUnityFSArchive(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(arch.Entries) != 2 || string(arch.Entries[1].Data) != "bytes de textura" {
		t.Errorf("o arquivo de texturas mudou: %+v", arch.Entries)
	}
}

func TestPlayMakerInjectWithoutTranslationsKeepsTheFile(t *testing.T) {
	data := playMakerGame()
	x := NewPlayMakerExtractor()
	segs, err := x.Extract(playMakerRel, data, "en")
	if err != nil {
		t.Fatal(err)
	}
	out, err := x.Inject(playMakerRel, data, segs, "pt")
	if err != nil || !bytes.Equal(out, data) {
		t.Errorf("o arquivo mudou sem tradução (erro %v)", err)
	}
}

func playMakerObjects(t *testing.T, data []byte) map[int64][]byte {
	t.Helper()
	entries, err := ReadUnityFS(data)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[int64][]byte)
	for _, ent := range entries {
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			t.Fatal(err)
		}
		for _, obj := range sf.Objects {
			if out[obj.PathID], err = obj.RawBytes(); err != nil {
				t.Fatal(err)
			}
		}
	}
	return out
}

func TestPlayMakerSourceLangPrefersEnglish(t *testing.T) {
	fsm := func(tables ...[]string) []byte {
		var objs []unitytest.AssetObject
		for i, table := range tables {
			objs = append(objs, unitytest.PlayMakerFSM(int64(i+1), unitytest.FsmArray("text", table...)))
		}
		return unitytest.PlayMakerData(objs...)
	}
	cases := map[string]struct {
		data []byte
		want string
	}{
		"todos":            {fsm(tableZH, tableJA, tableEN), "en"},
		"sem inglês":       {fsm(tableZH, tableJA), "ja"},
		"só chinês":        {fsm(tableZH), "zh-CN"},
		"só chaves":        {fsm(internalKeys...), ""},
		"arquivo inválido": {[]byte("não é um bundle"), ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got, ok := PlayMakerSourceLang(tc.data); got != tc.want || ok != (tc.want != "") {
				t.Errorf("PlayMakerSourceLang = %q, %v; want %q", got, ok, tc.want)
			}
		})
	}
}

// Uma contagem ou um tamanho corrompido faz a lista ser ignorada, e não o processo cair.
func TestPlayMakerIgnoresDamagedArrays(t *testing.T) {
	good := unitytest.PlayMakerFSM(1, unitytest.FsmArray("text", tableEN...)).Data
	arrays := findFsmStringArrays(good, true)
	if len(arrays) != 1 || !slices.Equal(arrays[0].values, tableEN) {
		t.Fatalf("lista íntegra lida como %+v", arrays)
	}
	start := arrays[0].start
	for name, damage := range map[string]func([]byte) []byte{
		"contagem enorme":    func(b []byte) []byte { b[start+3] = 0x7F; return b },
		"contagem negativa":  func(b []byte) []byte { b[start+3] = 0xFF; return b },
		"texto além do fim":  func(b []byte) []byte { b[start+4+3] = 0x7F; return b },
		"contagem menor":     func(b []byte) []byte { b[start]--; return b },
		"cortado nos textos": func(b []byte) []byte { return b[:start+20] },
		"cortado no início":  func(b []byte) []byte { return b[:start] },
	} {
		if got := findFsmStringArrays(damage(bytes.Clone(good)), true); len(got) != 0 {
			t.Errorf("%s: lida como %+v", name, got)
		}
	}
}

func TestPlayMakerDamagedBundleIsAnError(t *testing.T) {
	data := unitytest.Bundle(unitytest.BundleFile{Path: "level0", Data: []byte("danificado")})
	if _, err := NewPlayMakerExtractor().Extract(playMakerRel, data, "en"); err == nil {
		t.Error("um jogo sem nenhum arquivo legível deveria falhar, e não parecer um jogo sem textos")
	}
}

func TestRealPlayMakerRoundTrip(t *testing.T) {
	gameDir := os.Getenv("SLIME_PLAYMAKER_GAME")
	if gameDir == "" {
		t.Skip("defina SLIME_PLAYMAKER_GAME")
	}
	dataFile, ok := IsPlayMakerGame(gameDir)
	if !ok {
		t.Fatal("jogo não reconhecido")
	}
	data, err := os.ReadFile(dataFile)
	if err != nil {
		t.Fatal(err)
	}
	x := NewPlayMakerExtractor()
	segs, err := x.Extract(playMakerRel, data, "en")
	if err != nil || len(segs) == 0 {
		t.Fatalf("%d textos, erro %v", len(segs), err)
	}
	want := make(map[string]string, len(segs))
	touched := make(map[string]bool)
	objectOf := func(segID string) string { return strings.Join(strings.Split(segID, "#")[:2], "#") }
	for i, s := range segs {
		segs[i] = s.WithTarget("The ação " + s.Source())
		want[s.ID()] = segs[i].Target()
		touched[objectOf(s.ID())] = true
	}
	out, err := x.Inject(playMakerRel, data, segs, "pt")
	if err != nil {
		t.Fatal(err)
	}

	again, err := x.Extract(playMakerRel, out, "en")
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string, len(again))
	for _, s := range again {
		got[s.ID()] = s.Source()
	}
	if !maps.Equal(got, want) {
		t.Errorf("releitura com %d textos, esperava os %d gravados", len(got), len(want))
	}

	before, err := ReadUnityFSArchive(data)
	if err != nil {
		t.Fatal(err)
	}
	after, err := ReadUnityFSArchive(out)
	if err != nil {
		t.Fatal(err)
	}
	objects := 0
	for i, ent := range before.Entries {
		if isResourceEntry(ent.Path) {
			if !bytes.Equal(ent.Data, after.Entries[i].Data) {
				t.Errorf("%s mudou", ent.Path)
			}
			continue
		}
		a, errA := ParseSerializedFile(ent.Path, ent.Data)
		b, errB := ParseSerializedFile(ent.Path, after.Entries[i].Data)
		if errA != nil || errB != nil || len(a.Objects) != len(b.Objects) {
			t.Fatalf("%s: %v, %v", ent.Path, errA, errB)
		}
		for _, obj := range a.Objects {
			objects++
			rawA, _ := obj.RawBytes()
			rawB, _ := b.ObjectByPathID[obj.PathID].RawBytes()
			id := objectOf(fsmSegmentID(ent.Path, obj.PathID, 0, 0))
			if bytes.Equal(rawA, rawB) == touched[id] {
				t.Errorf("%s: mudou = %v, com tradução = %v", id, !touched[id], touched[id])
			}
		}
	}
	t.Logf("%d textos em %d objetos; %d objetos conferidos", len(segs), len(touched), objects)
}
