package godot

import (
	"encoding/binary"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

func sources(segs []*model.Segment) []string {
	var out []string
	for _, s := range segs {
		out = append(out, s.Source())
	}
	return out
}

const gameJSON = `{
  "_note": "開発メモ：表示しない",
  "events": [
    {"id": "st_opening", "bg": "dungeon_dark", "speaker": "イリア", "text": "遠い昔。"}
  ],
  "families": [
    {"name": "粘液族", "glyph": "粘", "tags": ["拘束:捕食"], "pool_tags": ["苗床"]},
    {"name": "触手族"}
  ],
  "meta": {"_internal": {"desc": "内部の説明"}}
}`

func reserved(s string) bool { return s == "粘液族" }

func TestExtractJapaneseTakesSourceTextFromAnyKey(t *testing.T) {
	x := NewExtractor(nil)
	x.Reserved = reserved
	segs, err := x.Extract("data/story.json", []byte(gameJSON), "ja")
	if err != nil {
		t.Fatal(err)
	}
	// Ficam de fora: ids em ASCII, valores sob chaves "_", chaves de
	// referência (tags) e de símbolo (glyph) e o texto reservado.
	want := []string{"イリア", "遠い昔。", "触手族"}
	if got := sources(segs); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestExtractCustomKeysRestrictJapaneseToo(t *testing.T) {
	segs, err := NewExtractor([]string{"text"}).Extract("data/story.json", []byte(gameJSON), "ja")
	if err != nil {
		t.Fatal(err)
	}
	if got := sources(segs); !slices.Equal(got, []string{"遠い昔。"}) {
		t.Fatalf("got %q", got)
	}
}

func TestExtractLatinSourceFallsBackToKnownKeys(t *testing.T) {
	data := `{"id": "hero_01", "bg": "forest", "text": "Hello there", "name": "Iria"}`
	segs, err := NewExtractor(nil).Extract("data/story.json", []byte(data), "en")
	if err != nil {
		t.Fatal(err)
	}
	if got := sources(segs); !slices.Equal(got, []string{"Hello there", "Iria"}) {
		t.Fatalf("got %q: sem escrita própria, ids como hero_01 só ficam de fora pela lista de chaves", got)
	}
}

func TestInjectReplacesOnlyTranslatedStrings(t *testing.T) {
	x := NewExtractor(nil)
	x.Reserved = reserved
	segs, err := x.Extract("data/story.json", []byte(gameJSON), "ja")
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range segs {
		segs[i] = s.WithTarget("PT:" + s.Source())
	}
	out, err := x.Inject("data/story.json", []byte(gameJSON), segs, "pt")
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{`"PT:遠い昔。"`, `"PT:イリア"`, `"dungeon_dark"`, `"拘束:捕食"`, `"粘液族"`, `"開発メモ：表示しない"`} {
		if !strings.Contains(got, want) {
			t.Errorf("saída sem %s:\n%s", want, got)
		}
	}
}

func TestReservedValuesIncludeTagCategoriesAndGlyphs(t *testing.T) {
	data := `{"enemies":[{"enemy_id":"slime","name":"スライム","glyph":"粘","tags":["拘束:捕食"],"pool_tags":["苗床"]}],"_note":{"tag":"メモ"}}`
	got := ReservedValues([]byte(data))
	slices.Sort(got)
	want := []string{"slime", "拘束", "拘束:捕食", "粘", "苗床"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

const facilitiesJSON = `{"facilities":[{"name":"鍛冶屋","page":"祝福"},{"name":"雑貨屋","page":"旅支度"}],` +
	`"page_descs":{"祝福":"神からの祝福","旅支度":"探索へ備える"}}`

func TestObjectKeysAreTranslatedLikeTheValuesThatPointToThem(t *testing.T) {
	x := NewExtractor(nil)
	segs, err := x.Extract("data/facilities.json", []byte(facilitiesJSON), "ja")
	if err != nil {
		t.Fatal(err)
	}
	tr := map[string]string{"鍛冶屋": "Ferreiro", "雑貨屋": "Armazém", "祝福": "Bênção", "旅支度": "Preparativos",
		"神からの祝福": "Bênção divina", "探索へ備える": "Prepare-se"}
	for i, s := range segs {
		segs[i] = s.WithTarget(tr[s.Source()])
	}
	out, err := x.Inject("data/facilities.json", []byte(facilitiesJSON), segs, "pt")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Facilities []struct{ Page string }
		PageDescs  map[string]string `json:"page_descs"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, f := range doc.Facilities {
		if doc.PageDescs[f.Page] == "" {
			t.Fatalf("page %q não acha a descrição em %v", f.Page, doc.PageDescs)
		}
	}
	if doc.PageDescs["Bênção"] != "Bênção divina" {
		t.Fatalf("page_descs = %v", doc.PageDescs)
	}
}

func TestObjectKeysKeepTheirNameWhenTwoWouldCollide(t *testing.T) {
	x := NewExtractor(nil)
	data := `{"descs":{"祝福":"一","加護":"二"}}`
	segs, err := x.Extract("data/f.json", []byte(data), "ja")
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range segs {
		target := "PT:" + s.Source()
		if s.Source() == "祝福" || s.Source() == "加護" {
			target = "Bênção"
		}
		segs[i] = s.WithTarget(target)
	}
	out, err := x.Inject("data/f.json", []byte(data), segs, "pt")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"descs":{"祝福":"PT:一","加護":"PT:二"}}`; string(out) != want {
		t.Fatalf("got %s, want %s", out, want)
	}
}

func TestObjectKeysStayWithCustomKeysOrReserved(t *testing.T) {
	segs, err := NewExtractor([]string{"page"}).Extract("data/facilities.json", []byte(facilitiesJSON), "ja")
	if err != nil {
		t.Fatal(err)
	}
	if got := sources(segs); !slices.Equal(got, []string{"祝福", "旅支度"}) {
		t.Fatalf("com lista de chaves só os valores dela: got %q", got)
	}
	x := NewExtractor(nil)
	x.Reserved = func(s string) bool { return s == "祝福" }
	segs, err = x.Extract("data/facilities.json", []byte(facilitiesJSON), "ja")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(sources(segs), "祝福") {
		t.Fatalf("texto reservado não pode sair nem como valor nem como chave: %q", sources(segs))
	}
}

func TestScriptConstantsAreExtractedAndInjected(t *testing.T) {
	u32 := func(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
	script := gdsc(t, true,
		variant(variantString, vstr("res://data/items.json")),
		variant(variantString, vstr("所持メダル")),
		variant(variantStringName, vstr("決定")),
		variant(variantInt, u32(3)),
		variant(variantString, vstr("拘束")),
		variant(variantString, vstr("%d階ごとのボス階")),
	)
	x := NewExtractor(nil)
	x.Reserved = func(s string) bool { return s == "拘束" }
	if !x.CanHandle("scripts/hub.gdc") {
		t.Fatal("CanHandle precisa aceitar os scripts compilados")
	}
	segs, err := x.Extract("scripts/hub.gdc", script, "ja")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sources(segs), []string{"所持メダル", "%d階ごとのボス階"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	segs[0] = segs[0].WithTarget("Medalhas")
	segs[1] = segs[1].WithTarget("Chefe a cada %s andares") // %d virou %s: o código passa um int
	out, err := x.Inject("scripts/hub.gdc", script, segs, "pt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ScriptStrings("scripts/hub.gdc", out)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"res://data/items.json", "Medalhas", "決定", "拘束", "%d階ごとのボス階"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if segs, _ := x.Extract("scripts/hub.gdc", script, "en"); len(segs) != 0 {
		t.Fatalf("sem escrita própria não há como separar texto de identificador: %q", sources(segs))
	}
}

func TestMaskProtectsGodotBBCode(t *testing.T) {
	masked, tokens := masking.NewMaskerWith(MaskMatchers()...).Mask("[color=red]%d[/color]ターン眠らせる")
	for _, protected := range []string{"[color=red]", "%d", "[/color]"} {
		if strings.Contains(masked, protected) {
			t.Fatalf("%q ficou exposto ao tradutor: %q (tokens %v)", protected, masked, tokens)
		}
	}
	if !strings.Contains(masked, "ターン眠らせる") {
		t.Fatalf("o texto em si foi mascarado: %q", masked)
	}
}

func TestCanHandleSkipsEditorImports(t *testing.T) {
	x := NewExtractor(nil)
	if !x.CanHandle("data/defeat/DET-01.json") || x.CanHandle(".godot/imported/x.json") || x.CanHandle("scripts/main.gd") {
		t.Fatal("CanHandle deveria aceitar só os JSON e os scripts compilados do jogo")
	}
}
