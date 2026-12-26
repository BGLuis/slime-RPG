package job

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/validator"
)

func TestJob_HendrixLocalizationEndToEnd(t *testing.T) {
	root := filepath.Join(t.TempDir(), "HendrixGame")
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	origActors := `[null,{"id":1,"name":"莉絲緹亞","nickname":"","profile":""}]`
	origCSV := `,Change,Excluded,Original,tw,cn,jp,en,kr,"""女主""情緒類型",
,NEW,,\T[text_1000],"\ac[0]因為莉絲緹亞沒有及時治療，
\ac[0]被詛咒完全侵蝕。","\ac[0]因为莉丝缇亚没有及时治疗，
\ac[0]被诅咒完全侵蚀。","\ac[0]リシテアは侵蝕された。","\ac[0]Lysithea was not treated in time,
\ac[0]so she was consumed by the curse.","\ac[0]리스티아가 잠식당했다.",,
,NEW,,\T[text_1001],%1獲得了%2%3！,%1获得了%2%3！,%1は%2%3を得た！,%1 gained %2%3!,%1이 %2%3를 얻었다!,,
,NEW,,\T[text_1002],提示{{LINEBREAK}}無法開啟。,提示{{LINEBREAK}}无法开启。,ヒント{{LINEBREAK}}開けない。,Tip{{LINEBREAK}}Cannot open.,팁{{LINEBREAK}}열 수 없다.,,
,NEW,,\T[text_4806],\v[182],\v[182],\v[182],\v[182],\v[182],,
,,,"
[Actors]
",tw_8235,cn_8235,jp_8235,en_8235,kr_8235,,
,,,cover_1600X900.png,cover_1600X900.png,cover_1600X900.png,cover_1600X900.png,cover_1600X900.png,cover_1600X900.png,,
,,,莉絲緹亞,莉絲緹亞,莉丝缇亚,リシテア,Lysithea,리스티아,,
`
	origPlugins := `var $plugins =
[
{"name":"PluginsV5/Hendrix_Localization","status":true,"description":"Localization","parameters":{"Languages":"[\"{\\\"Name\\\":\\\"繁體中文\\\",\\\"Symbol\\\":\\\"tw\\\",\\\"Font\\\":\\\"\\\",\\\"FontSize\\\":\\\"26\\\"}\",\"{\\\"Name\\\":\\\"日本語\\\",\\\"Symbol\\\":\\\"jp\\\",\\\"Font\\\":\\\"\\\",\\\"FontSize\\\":\\\"26\\\"}\",\"{\\\"Name\\\":\\\"English\\\",\\\"Symbol\\\":\\\"en\\\",\\\"Font\\\":\\\"\\\",\\\"FontSize\\\":\\\"26\\\"}\"]","Default Language":"jp"}},
{"name":"SONG_InfoBook","status":true,"description":"InfoBook","parameters":{"hideSwitch":"191"}}
];
`

	write("index.html", "<html></html>")
	write("package.json", `{"name":"hendrix-game"}`)
	write("js/rmmz_core.js", "// rmmz")
	write("data/System.json", `{"gameTitle":"姬騎士 莉絲緹亞"}`)
	write("data/Actors.json", origActors)
	write("js/plugins.js", origPlugins)
	write("game_messages.csv", origCSV)
	write("img/pictures/maps/en/A_map_001.png", "MAP_EN")
	write("img/pictures/CG/Intro/en/Bar_Work_UI.png", "UI_EN")

	prov := &countingStubProvider{}
	bus := event.NewBus()
	defer bus.Close()

	cfg := Config{
		GamePath:      root,
		ProviderName:  "stub",
		SourceLang:    "en",
		TargetLang:    "pt",
		BackupEnabled: true,
		Incremental:   true,
	}

	// Estimate (dry-run) deve contar apenas os 4 segmentos traduzíveis do CSV e não criar backup.
	jEst := NewJob(cfg, bus, nil, prov)
	est, err := jEst.Estimate(context.Background())
	if err != nil {
		t.Fatalf("Estimate falhou: %v", err)
	}
	if est.FilesTotal != 2 || est.SegmentsTotal != 4 {
		t.Fatalf("Estimate inesperado: %+v", est)
	}
	if _, err := os.Stat(root + "-en"); !os.IsNotExist(err) {
		t.Fatal("Estimate não deveria ter criado pasta de backup no disco")
	}

	// Execução completa.
	j := NewJob(cfg, bus, nil, prov)
	if err := j.Run(context.Background()); err != nil {
		t.Fatalf("Job.Run falhou: %v", err)
	}
	if prov.calls.Load() == 0 {
		t.Fatal("provedor deveria ter sido chamado na primeira execução")
	}

	// 1. game_messages.csv contém coluna pt com traduções e placeholders intactos.
	csvRaw, err := os.ReadFile(filepath.Join(root, "game_messages.csv"))
	if err != nil {
		t.Fatalf("falha ao ler game_messages.csv: %v", err)
	}
	r := csv.NewReader(strings.NewReader(string(csvRaw)))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("game_messages.csv inválido: %v", err)
	}
	header := rows[0]
	colIdx := func(name string) int {
		for i, h := range header {
			if h == name {
				return i
			}
		}
		return -1
	}
	origCol, enCol, ptCol := colIdx("Original"), colIdx("en"), colIdx("pt")
	if origCol < 0 || enCol < 0 || ptCol < 0 {
		t.Fatalf("colunas esperadas ausentes no cabeçalho: %q", header)
	}
	byOrig := make(map[string][]string)
	for _, row := range rows[1:] {
		byOrig[strings.TrimSpace(row[origCol])] = row
	}
	if got := byOrig[`\T[text_1001]`][ptCol]; got != "[PT] %1 gained %2%3!" {
		t.Errorf("text_1001 pt = %q", got)
	}
	if got := byOrig[`\T[text_1002]`][ptCol]; got != "[PT] Tip{{LINEBREAK}}Cannot open." {
		t.Errorf("text_1002 pt = %q", got)
	}
	if got := byOrig[`莉絲緹亞`][ptCol]; got != "[PT] Lysithea" {
		t.Errorf("actor pt = %q", got)
	}
	if got := byOrig[`\T[text_4806]`][ptCol]; got != `\v[182]` {
		t.Errorf("token puro pt = %q, want \\v[182]", got)
	}
	if got := byOrig[`[Actors]`][ptCol]; got != "" {
		t.Errorf("seção [Actors] pt = %q, want vazio", got)
	}
	if got := byOrig[`\T[text_1001]`][enCol]; got != "%1 gained %2%3!" {
		t.Errorf("coluna en original alterada: %q", got)
	}

	// 2. data/Actors.json não pode ter sido modificado.
	gotActors, _ := os.ReadFile(filepath.Join(root, "data/Actors.json"))
	if string(gotActors) != origActors {
		t.Error("data/Actors.json não deveria ter sido modificado")
	}

	// 3. js/plugins.js registra pt em PluginsV5/Hendrix_Localization.
	gotPlugins, _ := os.ReadFile(filepath.Join(root, "js/plugins.js"))
	if !strings.Contains(string(gotPlugins), `\\\"Symbol\\\":\\\"pt\\\"`) ||
		!strings.Contains(string(gotPlugins), `\\\"Name\\\":\\\"Português (BR)\\\"`) ||
		!strings.Contains(string(gotPlugins), `"hideSwitch":"191"`) {
		t.Fatalf("js/plugins.js inesperado:\n%s", gotPlugins)
	}

	// 4. Imagens localizadas clonadas de en para pt.
	gotMap, err := os.ReadFile(filepath.Join(root, "img/pictures/maps/pt/A_map_001.png"))
	if err != nil || string(gotMap) != "MAP_EN" {
		t.Fatalf("A_map_001 pt = (%q, %v), want MAP_EN", gotMap, err)
	}
	gotUI, err := os.ReadFile(filepath.Join(root, "img/pictures/CG/Intro/pt/Bar_Work_UI.png"))
	if err != nil || string(gotUI) != "UI_EN" {
		t.Fatalf("Bar_Work_UI pt = (%q, %v), want UI_EN", gotUI, err)
	}

	// 5. Validação estática contra o backup original deve passar sem erros.
	rep, err := validator.ValidateStatic(context.Background(), root, root+"-en")
	if err != nil || rep.HasErrors() {
		t.Fatalf("ValidateStatic encontrou erros: err=%v issues=%+v", err, rep.Issues)
	}

	// 6. Segunda execução incremental não deve retraduzir nada.
	callsBefore := prov.calls.Load()
	j2 := NewJob(cfg, bus, nil, prov)
	if err := j2.Run(context.Background()); err != nil {
		t.Fatalf("segunda execução incremental falhou: %v", err)
	}
	if prov.calls.Load() != callsBefore {
		t.Errorf("segunda execução incremental não deveria chamar o provedor (antes=%d depois=%d)", callsBefore, prov.calls.Load())
	}
}

// Sem texto no idioma pedido, o job para antes de alterar o jogo e a mensagem diz
// quais colunas servem.
func TestJob_HendrixRefusesAnotherSourceLanguage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "HendrixGame")
	files := map[string]string{
		"index.html":        "<html></html>",
		"js/rmmz_core.js":   "// rmmz",
		"data/System.json":  `{"gameTitle":"x"}`,
		"js/plugins.js":     `var $plugins = [{"name":"Hendrix_Localization","status":true,"parameters":{"Languages":"[\"{\\\"Name\\\":\\\"English\\\",\\\"Symbol\\\":\\\"en\\\"}\"]","Default Language":"en"}}];`,
		"game_messages.csv": "Original,jp,en\n\\T[1],,Sword tale\n\\T[2],,Potion tale\n",
	}
	for rel, body := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bus := event.NewBus()
	defer bus.Close()
	prov := &countingStubProvider{}
	err := NewJob(Config{GamePath: root, ProviderName: "stub", SourceLang: "ja", TargetLang: "pt", BackupEnabled: true}, bus, nil, prov).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "ja") || !strings.Contains(err.Error(), "en") {
		t.Fatalf("erro = %v, deveria citar o idioma pedido e as colunas com texto", err)
	}
	if prov.calls.Load() != 0 {
		t.Error("o provedor não deveria ser chamado")
	}
	for rel, want := range files {
		if got, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))); string(got) != want {
			t.Errorf("%s foi alterado", rel)
		}
	}
}
