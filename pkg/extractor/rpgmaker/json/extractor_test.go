package json_test

import (
	json_std "encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/json"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

func TestMVExtractor_CanHandle(t *testing.T) {
	ext := json.NewMVExtractor()

	valid := []string{"Map001.json", "Map999.json", "CommonEvents.json", "Actors.json", "Items.json", "Skills.json", "System.json"}
	for _, f := range valid {
		if !ext.CanHandle(f) {
			t.Errorf("deveria reconhecer %q", f)
		}
	}

	invalid := []string{"image.png", "script.js", "readme.txt", "Map_invalid.json"}
	for _, f := range invalid {
		if ext.CanHandle(f) {
			t.Errorf("não deveria reconhecer %q", f)
		}
	}
}

func TestMVExtractor_MapRoundtrip(t *testing.T) {
	ext := json.NewMVExtractor()

	mapContent := `{
  "displayName": "Initial Town",
  "events": [
    null,
    {
      "id": 1,
      "name": "Villager",
      "pages": [
        {
          "list": [
            {
              "code": 101,
              "parameters": ["Actor1", 0, 0, 2, "Elder"]
            },
            {
              "code": 401,
              "parameters": ["Welcome, hero!"]
            },
            {
              "code": 102,
              "parameters": [["Yes", "No"], 1, 0, 2, 0]
            },
            {
              "code": 0,
              "parameters": []
            }
          ]
        }
      ]
    }
  ]
}`

	segments, err := ext.Extract("Map001.json", []byte(mapContent))
	if err != nil {
		t.Fatalf("falha ao extrair mapa: %v", err)
	}

	// 1 displayName + 1 speaker (Elder) + 1 dialogue (Welcome) + 2 choices (Yes, No) = 5
	if len(segments) != 5 {
		t.Fatalf("esperava 5 segmentos, obteve %d", len(segments))
	}

	// Traduz os segmentos
	var translatedSegs []*model_test_alias
	for _, s := range segments {
		switch s.Source() {
		case "Initial Town":
			segments = replaceTarget(segments, s.ID(), "Vila Inicial")
		case "Elder":
			segments = replaceTarget(segments, s.ID(), "Ancião")
		case "Welcome, hero!":
			segments = replaceTarget(segments, s.ID(), "Bem-vindo, herói!")
		case "Yes":
			segments = replaceTarget(segments, s.ID(), "Sim")
		case "No":
			segments = replaceTarget(segments, s.ID(), "Não")
		}
	}
	_ = translatedSegs

	injectedBytes, err := ext.Inject("Map001.json", []byte(mapContent), segments)
	if err != nil {
		t.Fatalf("falha ao injetar mapa: %v", err)
	}

	var parsed map[string]any
	if err := json_std.Unmarshal(injectedBytes, &parsed); err != nil {
		t.Fatalf("JSON gerado inválido: %v", err)
	}

	if parsed["displayName"] != "Vila Inicial" {
		t.Errorf("displayName incorreto: %v", parsed["displayName"])
	}

	// Verifica se o JSON injetado pode ser re-extraído e traz as strings traduzidas
	reExtracted, err := ext.Extract("Map001.json", injectedBytes)
	if err != nil {
		t.Fatalf("falha ao re-extrair mapa: %v", err)
	}

	foundHero := false
	for _, s := range reExtracted {
		if s.Source() == "Bem-vindo, herói!" {
			foundHero = true
		}
	}
	if !foundHero {
		t.Errorf("não encontrou 'Bem-vindo, herói!' na re-extração do mapa injetado")
	}
}

func TestMVExtractor_ItemsRoundtrip(t *testing.T) {
	ext := json.NewMVExtractor()

	itemsContent := `[
  null,
  {
    "id": 1,
    "name": "Potion",
    "description": "Restores 500 HP.",
    "message1": "drinks a potion!"
  }
]`

	segments, err := ext.Extract("Items.json", []byte(itemsContent))
	if err != nil {
		t.Fatalf("falha ao extrair itens: %v", err)
	}

	// name, description, message1 = 3
	if len(segments) != 3 {
		t.Fatalf("esperava 3 segmentos, obteve %d", len(segments))
	}

	for _, s := range segments {
		switch s.Source() {
		case "Potion":
			segments = replaceTarget(segments, s.ID(), "Poção")
		case "Restores 500 HP.":
			segments = replaceTarget(segments, s.ID(), "Restaura 500 HP.")
		case "drinks a potion!":
			segments = replaceTarget(segments, s.ID(), "toma uma poção!")
		}
	}

	injectedBytes, err := ext.Inject("Items.json", []byte(itemsContent), segments)
	if err != nil {
		t.Fatalf("falha ao injetar itens: %v", err)
	}

	reExtracted, err := ext.Extract("Items.json", injectedBytes)
	if err != nil {
		t.Fatalf("falha ao re-extrair itens: %v", err)
	}

	foundPotion := false
	for _, s := range reExtracted {
		if s.Source() == "Poção" {
			foundPotion = true
		}
	}
	if !foundPotion {
		t.Errorf("esperava encontrar 'Poção' re-extraída")
	}
}

type model_test_alias = model.Segment

func replaceTarget(segs []*model.Segment, id, target string) []*model.Segment {
	for i, s := range segs {
		if s.ID() == id {
			segs[i] = s.WithTarget(target)
		}
	}
	return segs
}

func extractSources(t *testing.T, file, raw string) []string {
	t.Helper()
	segs, err := json.NewMVExtractor().Extract(file, []byte(raw))
	if err != nil {
		t.Fatalf("Extract(%s): %v", file, err)
	}
	var out []string
	for _, s := range segs {
		out = append(out, s.Source())
	}
	return out
}

func mapWithCommands(commands string) string {
	return `{"events":[null,{"id":1,"pages":[{"list":[` + commands + `,{"code":0,"parameters":[]}]}]}]}`
}

func TestExtractsShowText(t *testing.T) {
	got := extractSources(t, "Map001.json", mapWithCommands(`{"code":401,"parameters":["Olá Mundo!"]}`))
	if !slices.Equal(got, []string{"Olá Mundo!"}) {
		t.Errorf("obteve %v", got)
	}
}

// Comentários (108/408) e labels (118) são diretivas de plugin e alvos de salto:
// traduzi-los quebra mecânicas do jogo.
func TestCommentsAndLabelsAreNotExtracted(t *testing.T) {
	got := extractSources(t, "Map001.json", mapWithCommands(
		`{"code":108,"parameters":["tool_duration : 15"]},{"code":408,"parameters":["tool_position : user"]},`+
			`{"code":118,"parameters":["loop_start"]},{"code":401,"parameters":["Texto de diálogo real"]}`))
	if !slices.Equal(got, []string{"Texto de diálogo real"}) {
		t.Errorf("só o 401 deveria ser extraído, obteve %v", got)
	}
}

func TestMapEventsShapes(t *testing.T) {
	cases := map[string]struct {
		raw  string
		want []string
	}{
		"events false": {`{"displayName":"","events":false,"width":17}`, nil},
		"events null":  {`{"displayName":"","events":null}`, nil},
		"events objeto": {
			`{"events":{"1":{"id":1,"pages":[{"list":[{"code":401,"parameters":["Texto em dict"]}]}]}}}`,
			[]string{"Texto em dict"},
		},
		"pages e list malformados": {
			`{"events":[null,{"id":1,"pages":false},{"id":2,"pages":[{"list":null}]},` +
				`{"id":3,"pages":[{"list":[false,{"code":401,"parameters":["Ok"]}]}]}]}`,
			[]string{"Ok"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := extractSources(t, "Map040.json", c.raw); !slices.Equal(got, c.want) {
				t.Errorf("obteve %v, esperava %v", got, c.want)
			}
		})
	}
}

func TestEventsAsObjectRoundTrip(t *testing.T) {
	raw := `{"events":{"1":{"id":1,"pages":[{"list":[{"code":401,"parameters":["Hi"]}]}]}}}`
	ext := json.NewMVExtractor()
	segs, _ := ext.Extract("Map042.json", []byte(raw))
	out, err := ext.Inject("Map042.json", []byte(raw), []*model.Segment{segs[0].WithTarget("Oi")})
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(raw, `"Hi"`, `"Oi"`, 1); string(out) != want {
		t.Errorf("obteve %s", out)
	}
}

func TestPictureOnlyChoicesAreSkippedAndMixedChoicesKeepTags(t *testing.T) {
	if got := extractSources(t, "Map001.json", mapWithCommands(`{"code":102,"parameters":[["\\picture[yes]","\\picture[no]"],-1,0,2,0]}`)); len(got) != 0 {
		t.Errorf("escolhas só com imagem não têm texto, obteve %v", got)
	}

	raw := mapWithCommands(`{"code":102,"parameters":[["\\picture[yes]","Option Two"],-1,0,2,0]}`)
	ext := json.NewMVExtractor()
	segs, _ := ext.Extract("Map001.json", []byte(raw))
	if len(segs) != 1 || segs[0].Source() != "Option Two" {
		t.Fatalf("só a opção com texto deveria ser extraída: %v", segs)
	}
	out, _ := ext.Inject("Map001.json", []byte(raw), []*model.Segment{segs[0].WithTarget("Opção Dois")})
	if !strings.Contains(string(out), `["\\picture[yes]","Opção Dois"]`) {
		t.Errorf("tag de imagem precisa ser preservada: %s", out)
	}
}

func TestSystemExtractsPlayerFacingFieldsOnly(t *testing.T) {
	raw := `{"gameTitle":"Meu Jogo","currencyUnit":"G","switches":["","Debug Switch","Intro Completed"],` +
		`"variables":["","Gold Count"],"armorTypes":["","Escudo"],"elements":["","Fogo"],` +
		`"terms":{"commands":["Fight","Escape"],"basic":["Level"],"messages":{"victory":"%1 won!"}}}`
	got := extractSources(t, "System.json", raw)
	for _, want := range []string{"Meu Jogo", "G", "Escudo", "Fogo", "Fight", "Escape", "Level", "%1 won!"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q deveria ser extraído; obteve %v", want, got)
		}
	}
	for _, internal := range []string{"Debug Switch", "Intro Completed", "Gold Count"} {
		if slices.Contains(got, internal) {
			t.Errorf("%q é nome interno do editor e não pode ser traduzido", internal)
		}
	}
}

func TestTroopsBattleEventsAreExtracted(t *testing.T) {
	raw := `[null,{"id":1,"name":"Slime*2","pages":[{"list":[{"code":401,"parameters":["The slimes attack!"]}]}]}]`
	if got := extractSources(t, "Troops.json", raw); !slices.Equal(got, []string{"The slimes attack!"}) {
		t.Errorf("obteve %v", got)
	}
}

// Reescrever via MarshalIndent transformava um Map minificado de 132 bytes em 360,
// reordenava chaves e escapava <, > e & como \u003c, \u003e e \u0026.
func TestInjectChangesOnlyTranslatedStrings(t *testing.T) {
	raw := "\xef\xbb\xbf" + `{"events":[null,{"id":1,"pages":[{"list":[{"code":401,"indent":0,"parameters":["<b>Hi</b> & bye"]}]}]}],"displayName":"","width":17}`
	ext := json.NewMVExtractor()
	segs, err := ext.Extract("Map001.json", []byte(raw))
	if err != nil {
		t.Fatalf("arquivo com BOM deve ser aceito: %v", err)
	}
	out, err := ext.Inject("Map001.json", []byte(raw), []*model.Segment{segs[0].WithTarget("<b>Oi</b> & tchau")})
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(raw, "<b>Hi</b> & bye", "<b>Oi</b> & tchau", 1); string(out) != want {
		t.Errorf("obteve\n%s\nesperava\n%s", out, want)
	}
}

func TestInjectIgnoresSegmentsFromOtherFiles(t *testing.T) {
	raw := mapWithCommands(`{"code":401,"parameters":["Hello"]}`)
	ext := json.NewMVExtractor()
	segs, _ := ext.Extract("Map001.json", []byte(raw))
	out, _ := ext.Inject("Map002.json", []byte(raw), []*model.Segment{segs[0].WithTarget("Olá")})
	if string(out) != raw {
		t.Errorf("segmento de outro arquivo não pode ser aplicado: %s", out)
	}
}

func TestSkipsNestedControlCodesAndMZTechArgs(t *testing.T) {
	raw := mapWithCommands(
		`{"code":401,"parameters":["\\M[\\V[31]]"]},` +
			`{"code":401,"parameters":["『\\V[19]』\\UTERMS[eventReplay]"]},` +
			`{"code":357,"parameters":["UskPlugin","cmd","desc",{"armorIds":"[\"82\",\"106\"]","name":"voice/redlight/system_5","label":"Texto visível"}]}`)
	got := extractSources(t, "Map001.json", raw)
	if !slices.Equal(got, []string{"Texto visível"}) {
		t.Errorf("esperava apenas [Texto visível], obteve %v", got)
	}
}

func TestExtractsEventNoticeCommentTagAndStrScripts(t *testing.T) {
	raw := mapWithCommands(
		`{"code":108,"parameters":["<eventType:good><eventTier:1 2>"]},` +
			`{"code":408,"parameters":["<eventNotice:水の流れる音がする……>"]},` +
			`{"code":355,"parameters":["let str = \"泉が凍っている\";"]},` +
			`{"code":655,"parameters":["str = str + \"匂いもしない\";"]}`)
	got := extractSources(t, "Map001.json", raw)
	want := []string{"水の流れる音がする……", "泉が凍っている", "匂いもしない"}
	if !slices.Equal(got, want) {
		t.Errorf("esperava %v, obteve %v", want, got)
	}
}

func TestKRDExternalFilesAndInlineLangRoundtrip(t *testing.T) {
	ext := json.NewMVExtractor()
	for _, f := range []string{"data/msg_0.json", "data/msg_1.json", "data/db_1.json", "data/word_1.json"} {
		if !ext.CanHandle(f) {
			t.Errorf("CanHandle(%q) deveria ser true", f)
		}
	}
	if ext.CanHandle("CommonEvents - コピー.json") {
		t.Error("não deveria tratar cópia de editor")
	}

	// msg_0.json preservando \\n literal e entradas vazias
	msgRaw := `{
  "S0005_01": "",
  "S0008_01": "今日はもう終わりにする？",
  "S0031_01": "回想を全オープン\\n（※戻せません）\\n"
}`
	msgSegs, err := ext.Extract("data/msg_0.json", []byte(msgRaw))
	if err != nil {
		t.Fatalf("Extract msg_0: %v", err)
	}
	if len(msgSegs) != 2 {
		t.Fatalf("esperava 2 segmentos em msg_0, obteve %d", len(msgSegs))
	}
	msgSegs = replaceTarget(msgSegs, msgSegs[0].ID(), "Terminar por hoje?")
	msgSegs = replaceTarget(msgSegs, msgSegs[1].ID(), `Abrir tudo\n(*Irreversível)\n`)
	msgOut, err := ext.Inject("data/msg_0.json", []byte(msgRaw), msgSegs)
	if err != nil {
		t.Fatalf("Inject msg_0: %v", err)
	}
	var msgParsed map[string]string
	if err := json_std.Unmarshal(msgOut, &msgParsed); err != nil {
		t.Fatalf("msg_0 JSON inválido: %v", err)
	}
	if msgParsed["S0008_01"] != "Terminar por hoje?" || msgParsed["S0031_01"] != `Abrir tudo\n(*Irreversível)\n` {
		t.Errorf("msg_0 injetado incorreto: %v", msgParsed)
	}

	// db_1.json
	dbRaw := `{"actor":[{"id":1,"name":"Hero","nickname":"Brave","profile_1st":"Line 1","profile_2nd":"Line 2"}],"item":[{"id":1,"name":"Potion","description_1st":"Heals HP"}]}`
	dbSegs, err := ext.Extract("data/db_1.json", []byte(dbRaw))
	if err != nil || len(dbSegs) != 6 {
		t.Fatalf("Extract db_1 = (%d segs, %v)", len(dbSegs), err)
	}
	for _, s := range dbSegs {
		dbSegs = replaceTarget(dbSegs, s.ID(), "PT_"+s.Source())
	}
	dbOut, err := ext.Inject("data/db_1.json", []byte(dbRaw), dbSegs)
	if err != nil || !strings.Contains(string(dbOut), `"PT_Hero"`) || !strings.Contains(string(dbOut), `"PT_Heals HP"`) {
		t.Errorf("Inject db_1 = %s (%v)", dbOut, err)
	}

	// word_1.json
	wordRaw := `{"gameTitle":"Title EN","terms":{"commands":["Fight","Cancel"]}}`
	wordSegs, err := ext.Extract("data/word_1.json", []byte(wordRaw))
	if err != nil || len(wordSegs) != 3 {
		t.Fatalf("Extract word_1 = (%d segs, %v)", len(wordSegs), err)
	}

	// CommonEvents.json com \LANGF e escolhas \LANG
	ceRaw := `[null,{"id":8,"list":[` +
		`{"code":401,"parameters":["\\LANGF[S0005_01]\\LANGFEND"]},` +
		`{"code":401,"parameters":["\\LANGF[S0008_01]今日は終わり？\\LANGFEND"]},` +
		`{"code":102,"parameters":[["\\LANG[0]はい\\LANGEND\\LANG[1]Yes\\LANGEND"],1,0,2,2]},` +
		`{"code":402,"parameters":[0,"\\LANG[0]はい\\LANGEND\\LANG[1]Yes\\LANGEND"]}` +
		`]}]`
	ceSegs, err := ext.Extract("data/CommonEvents.json", []byte(ceRaw))
	if err != nil {
		t.Fatalf("Extract CommonEvents: %v", err)
	}
	var ceSources []string
	for i, s := range ceSegs {
		ceSources = append(ceSources, s.Source())
		switch s.Source() {
		case "今日は終わり？":
			ceSegs[i] = s.WithTarget("Terminar por hoje?")
		case "はい", "Yes":
			ceSegs[i] = s.WithTarget("Sim")
		}
	}
	wantCE := []string{"今日は終わり？", "はい", "Yes", "はい", "Yes"}
	if !slices.Equal(ceSources, wantCE) {
		t.Fatalf("CommonEvents sources = %v, want %v", ceSources, wantCE)
	}
	ceOut, err := ext.Inject("data/CommonEvents.json", []byte(ceRaw), ceSegs)
	if err != nil {
		t.Fatalf("Inject CommonEvents: %v", err)
	}
	wantOut := strings.NewReplacer("今日は終わり？", "Terminar por hoje?", "はい", "Sim", "Yes", "Sim").Replace(ceRaw)
	if string(ceOut) != wantOut {
		t.Errorf("CommonEvents inject:\n got: %s\nwant: %s", ceOut, wantOut)
	}
}

// Um argumento struct/lista de comando de plugin MZ é JSON dentro de uma string.
// O tradutor recebe só o texto de dentro; mandar o JSON inteiro traduzia chaves
// como "label" e quebrava as aspas escapadas.
func TestMZPluginCommandNestedJSONRoundtrip(t *testing.T) {
	item := `{"label":"治療を受ける","switchId":"12","resultNumber":"0"}`
	list, _ := json_std.Marshal([]string{item})
	cmd, _ := json_std.Marshal(map[string]any{"code": 357, "parameters": []any{"ChoicePlugin", "show", "", map[string]any{
		"choices": string(list),
		"title":   "どうする？",
	}}})
	raw := mapWithCommands(string(cmd))

	ext := json.NewMVExtractor()
	segs, err := ext.Extract("Map001.json", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	for i, s := range segs {
		sources = append(sources, s.Source())
		segs[i] = s.WithTarget(map[string]string{"治療を受ける": `Receber "tratamento"`, "どうする？": "O que fazer?"}[s.Source()])
	}
	slices.Sort(sources)
	if !slices.Equal(sources, []string{"どうする？", "治療を受ける"}) {
		t.Fatalf("só o texto visível deveria ser extraído, obteve %q", sources)
	}

	out, err := ext.Inject("Map001.json", []byte(raw), segs)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Events []struct {
			Pages []struct {
				List []struct {
					Parameters []json_std.RawMessage `json:"parameters"`
				} `json:"list"`
			} `json:"pages"`
		} `json:"events"`
	}
	if err := json_std.Unmarshal(out, &doc); err != nil {
		t.Fatalf("arquivo injetado não é JSON válido: %v", err)
	}
	var args map[string]string
	if err := json_std.Unmarshal(doc.Events[1].Pages[0].List[0].Parameters[3], &args); err != nil {
		t.Fatal(err)
	}
	if args["title"] != "O que fazer?" {
		t.Errorf("title = %q", args["title"])
	}
	var items []string
	if err := json_std.Unmarshal([]byte(args["choices"]), &items); err != nil || len(items) != 1 {
		t.Fatalf("lista aninhada corrompida: %v %q", err, args["choices"])
	}
	var got map[string]string
	if err := json_std.Unmarshal([]byte(items[0]), &got); err != nil {
		t.Fatalf("struct aninhado corrompido: %v %q", err, items[0])
	}
	want := map[string]string{"label": `Receber "tratamento"`, "switchId": "12", "resultNumber": "0"}
	if len(got) != len(want) || got["label"] != want["label"] || got["switchId"] != "12" || got["resultNumber"] != "0" {
		t.Errorf("struct aninhado = %v, want %v", got, want)
	}
}

// Nomes de argumento que terminam em "se" ou "me" sem serem sons guardam falas e
// nomes: o texto precisa chegar ao tradutor e voltar ao mesmo argumento, enquanto o
// áudio do mesmo comando fica intacto.
func TestMZPluginArgumentNamesEndingInSeOrMeRoundtrip(t *testing.T) {
	const source, target = "Good morning, old friend.", `Bom dia, "velho" amigo.`
	keys := []string{"name", "Name", "speakerName", "displayName", "nickname", "theme", "response"}
	shapes := map[string]func(text string) string{
		"plain": func(text string) string { return text },
		"struct": func(text string) string {
			b, _ := json_std.Marshal(map[string]string{"text": text, "switchId": "12"})
			return string(b)
		},
	}
	for shape, value := range shapes {
		for _, key := range keys {
			t.Run(shape+"/"+key, func(t *testing.T) {
				command := func(text string) string {
					b, _ := json_std.Marshal(map[string]any{"code": 357, "parameters": []any{"Plugin", "show", "", map[string]string{
						key:        value(text),
						"battleSe": value("Battle Cry 1"),
					}}})
					return mapWithCommands(string(b))
				}
				raw := command(source)
				if got := extractSources(t, "Map001.json", raw); !slices.Equal(got, []string{source}) {
					t.Fatalf("esperava apenas %q, obteve %q", source, got)
				}

				ext := json.NewMVExtractor()
				segs, err := ext.Extract("Map001.json", []byte(raw))
				if err != nil {
					t.Fatal(err)
				}
				out, err := ext.Inject("Map001.json", []byte(raw), []*model.Segment{segs[0].WithTarget(target)})
				if err != nil {
					t.Fatal(err)
				}
				var got, want any
				if err := json_std.Unmarshal(out, &got); err != nil {
					t.Fatalf("arquivo injetado não é JSON válido: %v", err)
				}
				if err := json_std.Unmarshal([]byte(command(target)), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("injeção:\n got: %s\nwant: %s", out, command(target))
				}
			})
		}
	}
}

func TestControlVariableConcatenationRoundtrip(t *testing.T) {
	raw := mapWithCommands(`{"code":122,"parameters":[5,5,0,4,"'今日は' + $gameVariables.value(1) + '日目'"]}`)
	ext := json.NewMVExtractor()
	segs, _ := ext.Extract("Map001.json", []byte(raw))
	if len(segs) != 2 {
		t.Fatalf("esperava os dois literais, obteve %v", segs)
	}
	segs[0] = segs[0].WithTarget("Hoje é o dia ")
	segs[1] = segs[1].WithTarget(" de jogo")
	out, _ := ext.Inject("Map001.json", []byte(raw), segs)
	if want := `"'Hoje é o dia' + $gameVariables.value(1) + 'de jogo'"`; !strings.Contains(string(out), want) {
		t.Errorf("expressão deveria continuar concatenando a variável: %s", out)
	}
}

func TestMVPluginCommandsExtendedRoundtrip(t *testing.T) {
	raw := mapWithCommands(
		`{"code":356,"parameters":["RV_ADD \"ショップ\" 1 UI_SENTAKUSI2"]},` +
			`{"code":356,"parameters":["LogMessage <yellow>「ふぅ……」</yellow>"]},` +
			`{"code":356,"parameters":["Result_AddMsg 手に入れたカード 310 300 40 4 fade"]},` +
			`{"code":356,"parameters":["LL_GalgeChoiceWindowMV setChoices イージー,ノーマル,ハード"]},` +
			`{"code":356,"parameters":["PA_INIT 6 4 連番 0"]}`)

	ext := json.NewMVExtractor()
	segs, err := ext.Extract("Map001.json", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	wantSources := []string{"ショップ", `<yellow>「ふぅ……」</yellow>`, "手に入れたカード", "イージー", "ノーマル", "ハード"}
	var gotSources []string
	for _, s := range segs {
		gotSources = append(gotSources, s.Source())
	}
	if !slices.Equal(gotSources, wantSources) {
		t.Fatalf("Extract = %q, want %q", gotSources, wantSources)
	}

	tr := map[string]string{
		"ショップ":                    `Loja "Principal"`,
		`<yellow>「ふぅ……」</yellow>`: `<yellow>"Ufa..."</yellow>`,
		"手に入れたカード":                "Cartas obtidas",
		"イージー":                    "Modo Fácil",
		"ノーマル":                    "Normal, Padrão",
		"ハード":                     "Difícil",
	}
	for i, s := range segs {
		segs[i] = s.WithTarget(tr[s.Source()])
	}
	out, err := ext.Inject("Map001.json", []byte(raw), segs)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json_std.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("JSON inválido após inject: %v", err)
	}
	sOut := string(out)
	for _, expect := range []string{
		`RV_ADD \"Loja 'Principal'\" 1 UI_SENTAKUSI2`,
		`LogMessage <yellow>\"Ufa...\"</yellow>`,
		"Result_AddMsg Cartas\u00A0obtidas 310 300 40 4 fade",
		"LL_GalgeChoiceWindowMV setChoices Modo\u00A0Fácil,Normal，\u00A0Padrão,Difícil",
		`PA_INIT 6 4 連番 0`,
	} {
		if !strings.Contains(sOut, expect) {
			t.Errorf("esperava conter %q em:\n%s", expect, sOut)
		}
	}
}

func TestMultilineScriptSetValueRoundtrip(t *testing.T) {
	raw := mapWithCommands(
		`{"code":355,"parameters":["$gameVariables.setValue(20,"]},` +
			`{"code":655,"parameters":["    \"エナジー：\" + $gameVariables.value(31) + \"\\n\" +"]},` +
			`{"code":655,"parameters":["    \"体力　　：\" + $gameVariables.value(33) + \"% \\n\""]},` +
			`{"code":655,"parameters":[");"]},` +
			`{"code":355,"parameters":["b.labelMode = \"cur/max\"; // \"cur/max\" または \"cur\""]}`)

	ext := json.NewMVExtractor()
	segs, err := ext.Extract("Map001.json", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var gotSources []string
	for _, s := range segs {
		gotSources = append(gotSources, s.Source())
	}
	want := []string{"エナジー：", "体力\u3000\u3000："}
	if !slices.Equal(gotSources, want) {
		t.Fatalf("Extract = %q, want %q", gotSources, want)
	}
	segs[0] = segs[0].WithTarget("Energia:")
	segs[1] = segs[1].WithTarget("HP:")
	out, err := ext.Inject("Map001.json", []byte(raw), segs)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json_std.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("JSON inválido após inject: %v", err)
	}
	sOut := string(out)
	if !strings.Contains(sOut, `\"Energia:\" + $gameVariables.value(31) + \"\\n\" +`) {
		t.Errorf("primeira linha 655 inesperada:\n%s", sOut)
	}
	if !strings.Contains(sOut, `\"HP:\" + $gameVariables.value(33) + \"% \\n\"`) {
		t.Errorf("segunda linha 655 inesperada:\n%s", sOut)
	}
	if !strings.Contains(sOut, `\"cur/max\" または \"cur\"`) {
		t.Errorf("comentário JS foi alterado indevidamente:\n%s", sOut)
	}
}
