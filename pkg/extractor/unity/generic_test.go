package unity

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

// A maior parte das expressões são chaves: a que não parece chave ("笑顔") continua
// sendo o nome interno de uma expressão, e o campo inteiro fica de fora.
var talkRows = []unitytest.TalkRow{
	{ID: "talk_001", Flags: []byte{1, 2, 3}, Speaker: "リッター", Text: "聖王が彼をここに封印した。", Face: "face_喘ぎ2 ", Motion: "立ち"},
	{ID: "talk_002", Speaker: "イリス", Text: "蜂の巣でエラを探せ！", Face: "face_困り", Motion: "座り"},
	{ID: "talk_003", Flags: []byte{9}, Speaker: "{player}", Text: "どうする？", Face: "笑顔", Motion: "立ち"},
}

const (
	stringsCSV = "key,en,ja,pt\n" +
		"menu_start,Start game,ゲームを始める,Iniciar jogo\n" +
		"menu_quit,\"Quit, really?\",本当に終了しますか？,Sair?\n"
	storyText = "// roteiro do prólogo\n遠い昔、この地にひとりの魔王がいた。\n\n勇者は旅に出た。\n"
	pairsText = "ui.start=冒険を始めますか？\nui.quit=本当にやめますか？\n"
	jsonText  = `{"title":"設定の説明です。","body":"これは読まれない。"}`
)

func textGameObjects() (resources, bundle []unitytest.AssetObject) {
	resources = []unitytest.AssetObject{
		unitytest.TalkData(10, talkRows...),
		unitytest.Trailing(unitytest.TalkData(11, unitytest.TalkRow{ID: "old_001", Speaker: "リッター", Text: "古い形式の行です。"}), 1, 0, 0, 0),
		unitytest.TextAsset(20, "strings", stringsCSV),
		unitytest.TextAsset(21, "story", storyText),
		unitytest.TextAsset(22, "messages", pairsText),
		unitytest.TextAsset(23, "config", jsonText),
	}
	bundle = []unitytest.AssetObject{
		unitytest.TalkData(5, unitytest.TalkRow{ID: "dlc_001", Speaker: "イリス", Text: "追加の物語が始まる。", Face: "face_笑顔", Motion: "立ち"}),
	}
	return resources, bundle
}

func openTextGame(t *testing.T, opts GameOptions, resources, bundle []unitytest.AssetObject) (*Game, string) {
	t.Helper()
	return openGameFiles(t, opts, unitytest.TextGame(resources, bundle))
}

func openGameFiles(t *testing.T, opts GameOptions, files fs.FS) (*Game, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, files); err != nil {
		t.Fatal(err)
	}
	dataDir, ok := FindGameData(root)
	if !ok {
		t.Fatal("a pasta de dados do jogo não foi achada")
	}
	g, err := OpenGame(dataDir, opts)
	if err != nil {
		t.Fatal(err)
	}
	return g, dataDir
}

// sourcesOf extrai o arquivo e devolve o texto de origem de cada segmento, pelo campo.
func sourcesOf(t *testing.T, g *Game, path string) (map[string][]string, []*model.Segment, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := g.Extract(filepath.Base(path), data)
	if err != nil {
		t.Fatal(err)
	}
	byField := make(map[string][]string)
	for _, s := range segs {
		field, _ := s.ContextValue("field")
		byField[field.(string)] = append(byField[field.(string)], s.Source())
	}
	return byField, segs, data
}

func baseNames(paths []string) []string {
	names := make([]string, len(paths))
	for i, p := range paths {
		names[i] = filepath.Base(p)
	}
	return names
}

// Traduzir uma chave interna quebra o jogo: de cada classe só saem os campos de texto,
// e deles só os valores no idioma de origem.
func TestGameExtractsTextsAndLeavesInternalNames(t *testing.T) {
	resources, bundle := textGameObjects()
	g, dataDir := openTextGame(t, GameOptions{}, resources, bundle)

	if g.Lang() != "ja" {
		t.Errorf("idioma de origem = %q, quero ja", g.Lang())
	}
	if got, want := baseNames(g.Files()), []string{"story.bundle", "resources.assets"}; !slices.Equal(got, want) {
		t.Fatalf("arquivos com texto = %v, quero %v", got, want)
	}

	got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
	want := map[string][]string{
		"TalkData.rows[].speaker":  {"リッター", "イリス"},
		"TalkData.rows[].text":     {"聖王が彼をここに封印した。", "蜂の巣でエラを探せ！", "どうする？"},
		"TextAsset.strings.ja":     {"ゲームを始める", "本当に終了しますか？"},
		"TextAsset.story.line":     {"遠い昔、この地にひとりの魔王がいた。", "勇者は旅に出た。"},
		"TextAsset.messages.value": {"冒険を始めますか？", "本当にやめますか？"},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}

	got, _, _ = sourcesOf(t, g, filepath.Join(dataDir, "StreamingAssets", "story.bundle"))
	if want := map[string][]string{"TalkData.rows[].speaker": {"イリス"}, "TalkData.rows[].text": {"追加の物語が始まる。"}}; !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos do bundle:\n got %v\nquero %v", got, want)
	}
}

// Um jogo compilado com IL2CPP não traz as DLLs: as classes vêm de global-metadata.dat
// e do binário nativo, e os textos têm de sair os mesmos da versão com as DLLs.
func TestGameReadsAnIL2CPPBuildLikeTheManagedOne(t *testing.T) {
	resources, bundle := textGameObjects()
	managed, managedDir := openTextGame(t, GameOptions{}, resources, bundle)
	native, nativeDir := openGameFiles(t, GameOptions{}, unitytest.TextGameIL2CPP(resources, bundle))

	if got, want := baseNames(native.Files()), baseNames(managed.Files()); !slices.Equal(got, want) {
		t.Fatalf("arquivos com texto = %v, quero %v", got, want)
	}
	for _, path := range managed.Files() {
		rel, err := filepath.Rel(managedDir, path)
		if err != nil {
			t.Fatal(err)
		}
		want, _, _ := sourcesOf(t, managed, path)
		got, _, _ := sourcesOf(t, native, filepath.Join(nativeDir, rel))
		if len(want["TalkData.rows[].text"]) == 0 {
			t.Fatalf("%s: a versão com as DLLs não leu os campos das classes: %v", rel, want)
		}
		if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
			t.Errorf("%s:\n got %v\nquero %v", rel, got, want)
		}
	}
}

// Metadados que não dão para ler (criptografados, de outra versão) não impedem o jogo
// de abrir: ficam os textos que não dependem das classes.
func TestGameWithUnreadableIL2CPPMetadataKeepsTheTextAssets(t *testing.T) {
	resources, bundle := textGameObjects()
	files := unitytest.TextGameIL2CPP(resources, bundle)
	files["Game_Data/il2cpp_data/Metadata/global-metadata.dat"].Data[0] ^= 0xFF
	g, dataDir := openGameFiles(t, GameOptions{SourceLang: "ja"}, files)

	got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
	want := map[string][]string{
		"TextAsset.strings.ja":     {"ゲームを始める", "本当に終了しますか？"},
		"TextAsset.story.line":     {"遠い昔、この地にひとりの魔王がいた。", "勇者は旅に出た。"},
		"TextAsset.messages.value": {"冒険を始めますか？", "本当にやめますか？"},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}
}

// A tradução troca só os textos: o resto de cada objeto, os objetos que não foram lidos
// por inteiro e os outros assets ficam byte a byte como estavam.
func TestGameInjectReplacesOnlyTheTranslatedTexts(t *testing.T) {
	resources, bundle := textGameObjects()
	g, dataDir := openTextGame(t, GameOptions{}, resources, bundle)

	translate := func(s string) string { return `PT "` + s + `", fim` }
	_, segs, data := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
	for i, s := range segs {
		segs[i] = s.WithTarget(translate(s.Source()))
	}
	out, err := g.Inject("resources.assets", data, segs)
	if err != nil {
		t.Fatal(err)
	}

	translated := make([]unitytest.TalkRow, len(talkRows))
	for i, r := range talkRows {
		r.Text = translate(r.Text)
		if r.Speaker != "{player}" {
			r.Speaker = translate(r.Speaker)
		}
		translated[i] = r
	}
	// Num CSV as aspas da tradução são dobradas; fora dele a célula vai como está.
	quoted := func(s string) string { return `"PT ""` + s + `"", fim"` }
	want := map[int64][]byte{
		10: unitytest.TalkData(10, translated...).Data,
		11: resources[1].Data,
		20: unitytest.TextAsset(20, "strings", "key,en,ja,pt\n"+
			"menu_start,Start game,"+quoted("ゲームを始める")+",Iniciar jogo\n"+
			"menu_quit,\"Quit, really?\","+quoted("本当に終了しますか？")+",Sair?\n").Data,
		21: unitytest.TextAsset(21, "story", "// roteiro do prólogo\n"+translate("遠い昔、この地にひとりの魔王がいた。")+"\n\n"+translate("勇者は旅に出た。")+"\n").Data,
		22: unitytest.TextAsset(22, "messages", "ui.start="+translate("冒険を始めますか？")+"\nui.quit="+translate("本当にやめますか？")+"\n").Data,
		23: resources[5].Data,
	}
	checkObjects(t, "resources.assets", out, want)

	_, segs, data = sourcesOf(t, g, filepath.Join(dataDir, "StreamingAssets", "story.bundle"))
	for i, s := range segs {
		segs[i] = s.WithTarget(translate(s.Source()))
	}
	out, err = g.Inject("story.bundle", data, segs)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ReadUnityFS(out)
	if err != nil || len(entries) != 1 {
		t.Fatalf("bundle traduzido: %d arquivos, %v", len(entries), err)
	}
	checkObjects(t, entries[0].Path, entries[0].Data, map[int64][]byte{
		5: unitytest.TalkData(5, unitytest.TalkRow{
			ID: "dlc_001", Speaker: translate("イリス"), Text: translate("追加の物語が始まる。"), Face: "face_笑顔", Motion: "立ち",
		}).Data,
	})
}

func checkObjects(t *testing.T, name string, data []byte, want map[int64][]byte) {
	t.Helper()
	sf, err := ParseSerializedFile(name, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(sf.Objects) != len(want) {
		t.Errorf("%s: %d objetos, quero %d", name, len(sf.Objects), len(want))
	}
	for _, obj := range sf.Objects {
		raw, err := obj.RawBytes()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, want[obj.PathID]) {
			t.Errorf("%s: objeto %d\n got %q\nquero %q", name, obj.PathID, raw, want[obj.PathID])
		}
	}
}

// O autor do jogo conhece os campos melhor que as regras: as opções têm a última palavra.
func TestGameOptionsOverrideTheFieldRules(t *testing.T) {
	resources, _ := textGameObjects()
	g, dataDir := openTextGame(t, GameOptions{Include: []string{"TalkData.rows[].motion"}, Exclude: []string{"speaker", "TextAsset"}}, resources, nil)

	got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
	want := map[string][]string{
		"TalkData.rows[].text":   {"聖王が彼をここに封印した。", "蜂の巣でエラを探せ！", "どうする？"},
		"TalkData.rows[].motion": {"立ち", "座り", "立ち"},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}
}

// Num jogo com tabela de tradução o idioma pedido escolhe a coluna, e as colunas dos
// outros idiomas não são tocadas.
func TestGameSourceLangPicksTheTableColumn(t *testing.T) {
	resources := []unitytest.AssetObject{unitytest.TextAsset(20, "strings", stringsCSV)}
	for lang, want := range map[string][]string{
		"":   {"Start game", "Quit, really?"},
		"ja": {"ゲームを始める", "本当に終了しますか？"},
		"pt": {"Iniciar jogo", "Sair?"},
	} {
		g, dataDir := openTextGame(t, GameOptions{SourceLang: lang}, resources, nil)
		got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
		if !maps.EqualFunc(got, map[string][]string{"TextAsset.strings." + g.Lang(): want}, slices.Equal[[]string]) {
			t.Errorf("origem %q: got %v, quero a coluna com %v", lang, got, want)
		}
	}
}

var (
	i2Languages = [][2]string{{"English", "en"}, {"Japanese", "ja"}}
	i2Terms     = []unitytest.I2Term{
		{Name: "menu/start", Values: []string{"Start game", "ゲームを始める"}},
		{Name: "font/main", Type: 2, Values: []string{"Arial Bold", "Noto Sans"}},
		{Name: "story/intro", Values: []string{"The Holy King sealed him here.", "聖王が彼をここに封印した。"}},
	}
)

// Com o I2 Localization o jogo lê os textos das tabelas dele: traduz-se a coluna do
// idioma de origem, e nem os termos de fonte e sprite nem os campos soltos entram.
func TestGameWithI2TranslatesOnlyTheSourceLanguageColumn(t *testing.T) {
	resources := []unitytest.AssetObject{
		unitytest.I2Source(30, i2Languages, i2Terms...),
		unitytest.TalkData(10, talkRows...),
	}
	for lang, column := range map[string]int{"": 0, "ja": 1} {
		g, dataDir := openTextGame(t, GameOptions{SourceLang: lang}, resources, nil)
		if want := i2Languages[column][1]; g.Lang() != want {
			t.Errorf("origem %q: idioma %q, quero %q", lang, g.Lang(), want)
		}
		got, segs, data := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
		want := map[string][]string{
			"I2.menu/start":  {i2Terms[0].Values[column]},
			"I2.story/intro": {i2Terms[2].Values[column]},
		}
		if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
			t.Fatalf("origem %q: got %v, quero %v", lang, got, want)
		}

		for i, s := range segs {
			segs[i] = s.WithTarget("PT " + s.Source())
		}
		out, err := g.Inject("resources.assets", data, segs)
		if err != nil {
			t.Fatal(err)
		}
		translated := make([]unitytest.I2Term, len(i2Terms))
		for i, term := range i2Terms {
			term.Values = slices.Clone(term.Values)
			if term.Type == 0 {
				term.Values[column] = "PT " + term.Values[column]
			}
			translated[i] = term
		}
		checkObjects(t, "resources.assets", out, map[int64][]byte{
			30: unitytest.I2Source(30, i2Languages, translated...).Data,
			10: resources[1].Data,
		})
	}
}

func TestGameWithI2RejectsALanguageTheTablesDoNotHave(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, unitytest.TextGame([]unitytest.AssetObject{unitytest.I2Source(30, i2Languages, i2Terms...)}, nil)); err != nil {
		t.Fatal(err)
	}
	dataDir, _ := FindGameData(root)
	if _, err := OpenGame(dataDir, GameOptions{SourceLang: "ko"}); err == nil || !strings.Contains(err.Error(), "ko") {
		t.Errorf("OpenGame com um idioma que o I2 não tem: %v", err)
	}
}

// Um jogo só com nomes internos não tem o que traduzir: abri-lo como traduzível
// levaria a um job vazio.
func TestGameWithoutTextsHasNoFiles(t *testing.T) {
	g, _ := openTextGame(t, GameOptions{}, []unitytest.AssetObject{
		unitytest.TalkData(10, unitytest.TalkRow{ID: "talk_001", Face: "face_笑顔", Motion: "立ち"}),
		unitytest.TextAsset(23, "config", jsonText),
	}, nil)
	if len(g.Files()) != 0 {
		t.Errorf("arquivos com texto = %v, quero nenhum", g.Files())
	}
}

// translateAll extrai o arquivo, traduz cada texto com translate e devolve os campos
// extraídos e o arquivo com as traduções.
func translateAll(t *testing.T, g *Game, path string, translate func(string) string) (map[string][]string, []byte) {
	t.Helper()
	byField, segs, data := sourcesOf(t, g, path)
	for i, s := range segs {
		segs[i] = s.WithTarget(translate(s.Source()))
	}
	out, err := g.Inject(filepath.Base(path), data, segs)
	if err != nil {
		t.Fatal(err)
	}
	return byField, out
}

const (
	resxText = "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<root>\n" +
		"  <!-- <data name=\"old\"><value>This old line is commented out.</value></data> -->\n" +
		"  <resheader name=\"reader\"><value>System.Resources.ResXResourceReader, System.Windows.Forms</value></resheader>\n" +
		"  <data name=\"menu_start\" xml:space=\"preserve\"><value hint=\"a > b\">Start the game &amp; play</value></data>\n" +
		"  <data name=\"menu_quit\"><value>\n    Do you really want to quit?\n  </value><comment>Shown when the player leaves.</comment></data>\n" +
		"  <data name=\"icon\"><value>menu_icon</value></data>\n" +
		"  <data name=\"empty\"><value></value><mark/></data>\n</root>\n"
	spanishXML = "<resources>\n" +
		"  <string name=\"save\">No se puede guardar la partida en este momento.</string>\n" +
		"  <string name=\"door\">El jugador no tiene las llaves para abrir la puerta de la torre.</string>\n" +
		"  <string name=\"castle\">Los enemigos que están en el castillo no te dejan pasar por el puente.</string>\n" +
		"</resources>\n"
	// Um roteiro com comandos entre < e > começa como um XML e não é um: os marcadores
	// ficam abertos, ou fecham outro.
	taggedScript  = "<bgimage dark 0.5>\n<voice REG_0082.wav>\nYou should not be here at this hour.\n<b>Leave now.</b>\n"
	crossedScript = "<bgimage dark>\nYou should not be here at this hour.\n</line>\n"
)

// Num XML os textos são o conteúdo dos elementos: os marcadores, os atributos, os
// comentários e o cabeçalho do formato ficam como estão, e os caracteres que o XML
// reserva voltam escapados.
func TestGameTranslatesTheTextElementsOfAnXML(t *testing.T) {
	resources := []unitytest.AssetObject{
		unitytest.TextAsset(30, "Language.en-US", resxText),
		unitytest.TextAsset(31, "strings_es", spanishXML),
		unitytest.TextAsset(32, "scene01", taggedScript),
		unitytest.TextAsset(33, "scene02", crossedScript),
	}
	g, dataDir := openTextGame(t, GameOptions{SourceLang: "en"}, resources, nil)

	got, out := translateAll(t, g, filepath.Join(dataDir, "resources.assets"), func(s string) string { return "PT <" + s + "> & fim" })
	want := map[string][]string{"TextAsset.Language.en-US.value": {"Start the game & play", "Do you really want to quit?"}}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}
	translated := strings.NewReplacer(
		"Start the game &amp; play", "PT &lt;Start the game &amp; play&gt; &amp; fim",
		"\n    Do you really want to quit?\n  ", "\n    PT &lt;Do you really want to quit?&gt; &amp; fim\n  ",
	).Replace(resxText)
	checkObjects(t, "resources.assets", out, map[int64][]byte{
		30: unitytest.TextAsset(30, "Language.en-US", translated).Data,
		31: resources[1].Data,
		32: resources[2].Data,
		33: resources[3].Data,
	})
}

// Um arquivo .strings ("chave" = "valor";) traz o texto entre aspas, com as linhas
// separadas até por um CR sozinho: a tradução entra no lugar com as aspas e as quebras
// de linha dela escapadas.
func TestGameTranslatesTheValuesOfAStringsFile(t *testing.T) {
	const source = "// English strings\r" +
		"\"IG_Title\" = \"Start the outbreak now\";\r" +
		"\"DNA Points\" = \"You have no points to spend\";\r" +
		"\"IG_Icon\" = \"icon_dna_large\";\r"
	resources := []unitytest.AssetObject{unitytest.TextAsset(30, "en", source)}
	g, dataDir := openTextGame(t, GameOptions{SourceLang: "en"}, resources, nil)

	got, out := translateAll(t, g, filepath.Join(dataDir, "resources.assets"), func(s string) string { return "Diga \"" + s + "\"\nfim" })
	want := map[string][]string{"TextAsset.en.value": {"Start the outbreak now", "You have no points to spend"}}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}
	translated := strings.NewReplacer(
		"Start the outbreak now", `Diga \"Start the outbreak now\"\nfim`,
		"You have no points to spend", `Diga \"You have no points to spend\"\nfim`,
	).Replace(source)
	checkObjects(t, "resources.assets", out, map[int64][]byte{30: unitytest.TextAsset(30, "en", translated).Data})
}

// As planilhas exportam umas linhas com o separador no fim e outras sem: a tabela
// continua sendo uma tabela, e a coluna de texto sai pelo nome.
func TestGameReadsATableWithATrailingSeparatorOnSomeRows(t *testing.T) {
	const scene = "id,speaker,text,\n" +
		"line_1,rita,The king sealed him in this place.\n" +
		"line_2,iris,Look for Ella inside the hive!,\n" +
		"line_3,rita,What are you going to do now?\n" +
		"line_4,iris,We have to leave before the night.,\n"
	g, dataDir := openTextGame(t, GameOptions{SourceLang: "en"}, []unitytest.AssetObject{unitytest.TextAsset(30, "scene", scene)}, nil)

	got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
	want := map[string][]string{
		"TextAsset.scene.speaker": {"rita", "iris", "rita", "iris"},
		"TextAsset.scene.text": {
			"The king sealed him in this place.", "Look for Ella inside the hive!", "What are you going to do now?", "We have to leave before the night.",
		},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}
}

// Rótulos curtos de interface coincidem com palavras comuns de outros idiomas ("SE",
// "No", "A"), e um nome próprio traz umas poucas: eles não bastam para dizer que o
// campo está noutro idioma.
func TestGameShortLabelsDoNotDecideTheLanguage(t *testing.T) {
	labels := []string{"SE", "No", "A", "O", "De", "La", "Un", "Se", "No", "El", "Que", "En", "Casa de la Rosa del Sur"}
	table := "key,text\n"
	for i, label := range labels {
		table += "label_" + string(rune('a'+i)) + "," + label + "\n"
	}
	g, dataDir := openTextGame(t, GameOptions{SourceLang: "en"}, []unitytest.AssetObject{unitytest.TextAsset(30, "ui", table)}, nil)

	got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
	if want := map[string][]string{"TextAsset.ui.text": labels}; !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}
}

// No roteiro do Utage o nome do personagem, o rótulo de salto e o nome do fundo ficam
// em células ao lado da fala e são chaves, mesmo escritos como frases: só as colunas
// de texto são traduzidas.
func TestGameWithUtageTranslatesOnlyTheTextColumns(t *testing.T) {
	sheet := [][]string{
		{"Command", "Arg1", "Arg2", "Text", "Voice"},
		{"", "リッター", "", "聖王が彼をここに封印した。", "v_0001"},
		{"Bg", "教室 夕方", "", "", ""},
		{},
		{"Selection", "*右の 道", "", "右へ行く", ""},
	}
	characters := [][]string{
		{"CharacterName", "NameText", "FileName"},
		{"リッター", "騎士 リッター", "ritter.png"},
	}
	resources := []unitytest.AssetObject{unitytest.UtageBook(40, sheet, characters)}
	g, dataDir := openTextGame(t, GameOptions{}, resources, nil)

	translate := func(s string) string { return "PT " + s }
	got, out := translateAll(t, g, filepath.Join(dataDir, "resources.assets"), translate)
	want := map[string][]string{
		"Utage.AdvImportBook.importGridList[].rows[].strings[].Text":     {"聖王が彼をここに封印した。", "右へ行く"},
		"Utage.AdvImportBook.importGridList[].rows[].strings[].NameText": {"騎士 リッター"},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("textos extraídos:\n got %v\nquero %v", got, want)
	}
	sheet[1][3], sheet[4][3], characters[1][1] = translate(sheet[1][3]), translate(sheet[4][3]), translate(characters[1][1])
	checkObjects(t, "resources.assets", out, map[int64][]byte{40: unitytest.UtageBook(40, sheet, characters).Data})
}

// Um jogo traz o mesmo texto em vários idiomas de alfabeto latino, um por arquivo: só o
// de origem é traduzido, ou a tradução sairia de um idioma que não é o pedido.
func TestGameKeepsOnlyTheSourceAmongLatinLanguages(t *testing.T) {
	stories := []struct{ lang, text string }{
		{"en", "The king is in the castle and you are with the queen.\nThis is your sword for the fight.\nIt is said that the door of the tower is closed."},
		{"es", "El rey está en el castillo y los soldados no se van.\nLas puertas de la torre que ves son para una reina.\nNo se puede salir del pueblo por la noche con el caballo."},
		{"pt", "O rei está em um castelo e os soldados não se movem.\nAs portas da torre são para uma rainha.\nVocê não pode sair do povoado com o cavalo que é do rei."},
		{"fr", "Le roi est dans le château et les soldats ne sont pas là.\nVous avez une clé pour les portes de la tour.\nCe que vous cherchez est à côté du pont."},
		{"de", "Der König ist nicht auf der Burg und die Soldaten sind müde.\nIch gehe mit den Rittern zu einem Turm.\nDu hast das Schwert und sie hat eine Krone."},
		{"it", "Il re non è nel castello e i soldati sono stanchi.\nLa porta della torre è chiusa per gli stranieri.\nChe cosa fai con una spada del genere?"},
		{"pl", "Król jest w zamku i nie chce się z nikim widzieć.\nŻołnierze idą do wieży na wzgórzu.\nTo jest miecz, który po bitwie został za murem."},
		{"tr", "Kral bu kalede yaşıyor ve çok yorgun.\nAskerler kule için bir kapı daha açtı ama anahtar değil.\nHer gece bir asker gibi nöbet tutar ve bu yol ile gider."},
		{"nl", "De koning is niet in het kasteel en de soldaten zijn moe.\nIk ga met een ridder naar de toren van de stad.\nJe weet dat het zwaard op de tafel ligt voor de strijd."},
		{"sv", "Kungen är inte på slottet och soldaterna har det svårt.\nJag går med en riddare till tornet som ligger vid sjön.\nDet är svärdet för den som vinner av oss."},
		{"no", "Kongen er ikke på slottet og soldatene har det vanskelig.\nJeg går med en ridder til tårnet som ligger ved sjøen.\nDet er sverdet for den som vinner av oss, og det er et tegn å følge."},
		{"fi", "Kuningas ei ole linnassa ja sotilaat ovat väsyneitä.\nHän sanoi että tämä miekka oli kallis mutta hyvä.\nMitä sinä teet kun portti on niin korkea ja myös lukittu?"},
		{"hu", "A király nem volt a várban és a katonák már fáradtak.\nEz egy kard, hogy meg tudd védeni a tornyot.\nCsak az megy be, aki még nem fél, vagy ha van kulcsa."},
		{"cs", "Král je na hradě a vojáci jsou unavení.\nŘekl, že by si vzal meč, ale byl tak těžký.\nKdyž jsem šel ve tmě pro klíč, brána byla zavřená."},
		{"ro", "Regele nu este în castel și soldații sunt obosiți.\nSabia pe care o cauți este pentru cei mai buni din oraș.\nCe să fac cu o cheie care nu se potrivește?"},
		{"id", "Raja tidak ada di istana dan para prajurit itu lelah.\nPedang yang ini untuk anda, dari menara dengan pintu besar.\nSaya juga akan pergi ke kota pada malam hari dalam hujan."},
		{"vi", "Nhà vua không có ở trong lâu đài và những người lính đã mệt.\nThanh kiếm này là của một hiệp sĩ được chọn cho trận chiến.\nCác cánh cổng với khóa lớn đã đóng."},
	}
	resources := make([]unitytest.AssetObject, len(stories))
	for i, s := range stories {
		resources[i] = unitytest.TextAsset(int64(30+i), fmt.Sprintf("story%02d", i), s.text+"\n")
	}
	// Tailandês, grego e árabe com nomes em alfabeto latino no meio não são de nenhum deles.
	resources = append(resources, unitytest.TextAsset(90, "others", "id,text\n"+
		"th_1,{0} ได้กลับมาร่วมกับ Ranch Hands ของคุณแล้ว!\n"+
		"th_2,สถานที่สำหรับการศึกษาและฝึกอบรม มอบบัฟ XP ให้\n"+
		"el_1,KINETIC GAMES LIMITED - ΣΥΜΦΩΝΙΑ ΑΔΕΙΑΣ ΧΡΗΣΗΣ ΤΕΛΙΚΟΥ ΧΡΗΣΤΗ\n"+
		"ar_1,KINETIC GAMES LIMITED - اتفاقية ترخيص المستخدم النهائي\n"))
	for i, s := range stories {
		g, dataDir := openTextGame(t, GameOptions{SourceLang: s.lang}, resources, nil)
		got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets"))
		want := map[string][]string{fmt.Sprintf("TextAsset.story%02d.line", i): strings.Split(s.text, "\n")}
		if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
			t.Errorf("origem %s:\n got %v\nquero %v", s.lang, got, want)
		}
	}
}

// Um comando do roteiro ("#skip") e um hash não são texto, nem numa coluna com nome de
// texto: traduzidos, o roteiro deixa de obedecer.
func TestGameLeavesCommandsAndHashesAlone(t *testing.T) {
	const scene = "id,text,title\n" +
		"1,#skip,7bb5d5a1ed6e14221c45e9407a889e22eaa416d68a7b12b94c2dff1b5fb8aa11\n" +
		"2,#wait,5ce04881312e770bda5dbdf66b96f4d1b0d7d1eaff39d099f40aef60b2521f3c\n" +
		"3,@jump,4d05c9eb6ce0dc930cc6572f7573552d6078ac40ad0afee0fc88607b01eb9d02\n" +
		"4,Leave now.,\n"
	g, dataDir := openTextGame(t, GameOptions{SourceLang: "en"}, []unitytest.AssetObject{unitytest.TextAsset(30, "scene", scene)}, nil)

	if got, _, _ := sourcesOf(t, g, filepath.Join(dataDir, "resources.assets")); len(got) != 0 {
		t.Errorf("textos extraídos: %v", got)
	}
}
