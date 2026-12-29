package detector

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rvdata"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

func parityFile(t *testing.T, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "extractor", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// inEnglish devolve o arquivo com todos os textos em inglês, menos o primeiro: as
// traduções sempre deixam algum texto no idioma original.
func inEnglish(t *testing.T, name string, data []byte,
	extract extractFunc, inject func(string, []byte, []*model.Segment, string) ([]byte, error)) []byte {
	t.Helper()
	segments, err := extract(name, data)
	if err != nil || len(segments) < 2 {
		t.Fatalf("%s: %d textos, err=%v", name, len(segments), err)
	}
	for i := 1; i < len(segments); i++ {
		segments[i] = segments[i].WithTarget("The shopkeeper opened the window before breakfast.")
	}
	out, err := inject(name, data, segments, "en")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkLang(t *testing.T, root, want string) {
	t.Helper()
	res, err := Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	if res.ProbableLang != want {
		t.Errorf("%s: ProbableLang = %q (%d%%), esperava %q", res.Engine, res.ProbableLang, res.LangDetectionConfidence, want)
	}
}

// Muitos jogos dessas engines circulam já traduzidos para o inglês: a engine não diz
// o idioma.
func TestDetect_LanguageComesFromTheTextNotTheEngine(t *testing.T) {
	wolf := wolfrpg.NewExtractor()
	events := parityFile(t, "wolfrpg/testdata/parity/CommonEvent.dat")
	eventsEN := inEnglish(t, "CommonEvent.dat", events, wolfTexts(wolf), wolf.Inject)

	rv := rvdata.NewExtractor()
	rvTexts := func(name string, data []byte) ([]*model.Segment, error) { return rv.Extract(name, data, "") }
	rvMap := parityFile(t, "rpgmaker/rvdata/testdata/parity/Map001.rvdata2")
	rvMapEN := inEnglish(t, "Map001.rvdata2", rvMap, rvTexts, rv.Inject)

	manual := []byte(strings.Repeat("このプラグインの使い方を説明します。\n", 200))
	cases := map[string]struct {
		files map[string][]byte
		want  string
	}{
		"WOLF em japonês":    {map[string][]byte{"Data/BasicData/CommonEvent.dat": events}, "ja"},
		"WOLF em inglês":     {map[string][]byte{"Data/BasicData/CommonEvent.dat": eventsEN, "Data/BasicData/manual.txt": manual}, "en"},
		"VX Ace em japonês":  {map[string][]byte{"Data/Map001.rvdata2": rvMap}, "ja"},
		"VX Ace em inglês":   {map[string][]byte{"Data/Map001.rvdata2": rvMapEN}, "en"},
		"XP em inglês":       {map[string][]byte{"Data/Map001.rxdata": rvMapEN}, "en"},
		"CSV em japonês":     {map[string][]byte{"falas.csv": []byte("key,text\na,こんにちは、冒険を始めましょう！\n")}, "ja"},
		"JSON em japonês":    {map[string][]byte{"falas.json": []byte(`{"text":"こんにちは、冒険を始めましょう！"}`)}, "ja"},
		"CSV multilíngue":    {map[string][]byte{"falas.csv": []byte("key,ja,en\na,こんにちは、冒険を始めましょう！,Hello\n")}, "en"},
		"um JSON por idioma": {map[string][]byte{"en.json": []byte(`{"text":"Hello"}`), "ja.json": []byte(`{"text":"こんにちは、冒険を始めましょう！"}`)}, "en"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { checkLang(t, writeGame(t, tc.files), tc.want) })
	}
}

// O começo do arquivo é o sistema base da engine, que fica em japonês; a história vem depois.
func TestSampleLanguage_CoversTheWholeFile(t *testing.T) {
	var segments []*model.Segment
	add := func(n int, text string) {
		for range n {
			s, err := model.NewSegment("id", text, model.KindDialogue, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			segments = append(segments, s)
		}
	}
	add(400, "メニュー画面を表示する処理です")
	add(9000, "The shopkeeper opened the window before breakfast.")
	file := textFile{"CommonEvent.dat", func() ([]byte, error) { return nil, nil }}
	lang, _ := sampleLanguage([]textFile{file}, func(string, []byte) ([]*model.Segment, error) { return segments, nil }, "ja")
	if lang != "en" {
		t.Errorf("idioma = %q, esperava en", lang)
	}
}

func TestLanguageOf_LeftoversDoNotDecide(t *testing.T) {
	cases := map[string]struct{ sample, want string }{
		"chinês com restos em japonês":  {strings.Repeat("他们聚集在旅店一层的就餐区点了饭菜", 5) + "こんにちは", "zh-CN"},
		"coreano com restos em japonês": {strings.Repeat("모험가 여러분 안녕하세요", 5) + "こんにちは", "ko"},
		"japonês com muitos kanji":      {"東通り大防衛戦開始、全員配置につけ", "ja"},
		"russo":                         {"Добро пожаловать в нашу гостиницу", "ru"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got, _ := languageOf(tc.sample); got != tc.want {
				t.Errorf("idioma = %q, esperava %q", got, tc.want)
			}
		})
	}
}

// Depois da tradução os arquivos estão no idioma de destino. O metadado é gravado pelo
// pacote que o job usa, para que uma mudança nas chaves dele apareça aqui.
func TestDetect_KeepsTheSourceLanguageOfThePreviousTranslation(t *testing.T) {
	translated := map[string][]byte{"data/System.json": []byte(`{"gameTitle":"A grande aventura do slime"}`)}
	for source, want := range map[string]string{"ja": "ja", "zh-CN": "zh-CN", "auto": "en"} {
		t.Run(source, func(t *testing.T) {
			root := writeGame(t, translated)
			meta := metadata.Build(root, "", metadata.BuildOptions{Origin: metadata.OriginJob, LangSource: source, LangTarget: "pt"})
			if _, err := metadata.Save(root, meta); err != nil {
				t.Fatal(err)
			}
			checkLang(t, root, want)
		})
	}
}
