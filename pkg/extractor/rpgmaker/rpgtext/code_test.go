package rpgtext

import (
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

// O tradutor não pode receber JavaScript embutido na fala: ".members()" virando
// ".membros()" quebra o jogo em execução. Os casos vêm de jogos reais.
func TestMaskHidesEmbeddedJavaScriptFromTranslator(t *testing.T) {
	m := masking.NewMaskerWith(MaskMatchers()...)
	cases := []struct {
		in    string
		want  string
		leaks []string
	}{
		{in: `\js<$gameTroop.members()[v[42]].name()> morphed!!`, want: "__XTOK_0__ morphed!!"},
		{in: "[Relationship: ${$gameVariables.value(217)}]", want: "[Relationship: __XTOK_0__]"},
		{in: "${this.name()} resists ${$dataStates[stateId].name}!!", want: "__XTOK_0__ resists __XTOK_1__!!"},
		{in: `Edgar crafted \itemN<$dataFormulas[%1].targetItemId, $dataFormulas[%1].quantity> at Alchemist!`, want: "Edgar crafted __XTOK_0__ at Alchemist!"},
		{in: `Available: \c[2]\js<$gameSwitches.value(23) ? "NO" : "YES">\c[0]`, leaks: []string{"value", "NO", "YES", "?"}},
		{in: `Next delivery: \js<$dataItems[v[30]].name > x 1`, leaks: []string{"$dataItems", "name"}},
	}
	for _, c := range cases {
		masked, mapping := m.Mask(c.in)
		if c.want != "" && masked != c.want {
			t.Errorf("Mask(%q) = %q, want %q", c.in, masked, c.want)
		}
		for _, leak := range c.leaks {
			if strings.Contains(masked, leak) {
				t.Errorf("Mask(%q) = %q expõe %q ao tradutor", c.in, masked, leak)
			}
		}
		if restored, err := m.Unmask(masked, mapping); err != nil || restored != c.in {
			t.Errorf("Unmask(%q) = (%q, %v), want %q", masked, restored, err, c.in)
		}
	}

	// \n<Nome> do YEP Message Core é a caixa de nome: o nome continua traduzível.
	if masked, _ := m.Mask(`\n<ハロルド>こんにちは`); !strings.Contains(masked, "ハロルド") {
		t.Errorf("nome do locutor foi escondido do tradutor: %q", masked)
	}
}

func TestInlineJavaScriptDoesNotTurnDialogueIntoCode(t *testing.T) {
	prose := `残り\js<$gameVariables.value(1) < 3 && $gameSwitches.value(2) ? 1 : 2>日です`
	if IsTechnicalOrCode(prose, Dialogue) {
		t.Error("fala com \\js<...> deve ser traduzida; o código embutido é mascarado")
	}
	for _, code := range []string{`\js<$gameParty.gold()>`, `${$gameVariables.value(1)}`, `$gameVariables.value(1) > 3 && $gameSwitches.value(2)`} {
		if !IsTechnicalOrCode(code, Dialogue) {
			t.Errorf("%q é só código e não deve ser traduzido", code)
		}
	}
}

func spanSources(spans []Span) []string {
	var out []string
	for _, sp := range spans {
		out = append(out, sp.Source)
	}
	return out
}

// As condições if(...)/en(...) do MPP_ChoiceEX ficam coladas ao fim da escolha.
// Se forem enviadas junto, o tradutor as apaga ou traduz e a escolha perde a condição.
func TestChoiceTrailingConditionsStayOutOfTheText(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`\c[23]チートコマンドen(!s[517])`, []string{`\c[23]チートコマンド`}},
		{`☆大聖堂if(s[3016])en(true)`, []string{"☆大聖堂"}},
		{`Cheat commanden(!s[517])`, []string{"Cheat command"}},
		{`Underground shelter if(s[322])en(!s[4982])`, []string{"Underground shelter"}},
		{`show_if(v[1]>0) Yes if(s[2])`, []string{"Yes"}},
		{`Garden (north)`, []string{"Garden (north)"}},
		{`Go to the garden(now)`, []string{"Go to the garden(now)"}},
		{`What if(you stay)`, []string{"What if(you stay)"}},
		{`freemode00|144|48if(!s[301])`, nil},
		{`if(s[1])en(v[2]>0)`, nil},
	}
	for _, c := range cases {
		spans := ChoiceSpans(c.in)
		if got := spanSources(spans); !slices.Equal(got, c.want) {
			t.Errorf("ChoiceSpans(%q) = %q, want %q", c.in, got, c.want)
		}
		if sp, ok := ChoiceSpan(c.in); ok != (len(c.want) == 1) || (ok && sp.Source != c.want[0]) {
			t.Errorf("ChoiceSpan(%q) = (%q, %v), want %q", c.in, sp.Source, ok, c.want)
		}
	}

	in := `Cheat commanden(!s[517])`
	sp := ChoiceSpans(in)[0]
	if got := in[:sp.Start] + sp.Encode("Comando de trapaça") + in[sp.End:]; got != `Comando de trapaçaen(!s[517])` {
		t.Errorf("a condição precisa sobreviver à injeção: %q", got)
	}
}

// Numa concatenação cada literal é traduzido sozinho; tratá-la como um literal
// único transformava "' + $gameVariables.value(701) + '" em texto exibido ao jogador.
func TestControlVarConcatenationTranslatesEachLiteral(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`'Shizuku' + $gameVariables.value(701) + 'is lost in thought...'`, []string{"is lost in thought..."}},
		{`'今日は' + $gameVariables.value(1) + '日目'`, []string{"今日は", "日目"}},
		{`"\\v[625] IN \\v[36]" + ($gameVariables.value(625) > 1 ? " DAYS" : " DAY")`, []string{`\\v[625] IN \\v[36]`, "DAYS", "DAY"}},
		{"`[Relationship: ${$gameVariables.value(217)}]`", []string{"[Relationship: ${$gameVariables.value(217)}]"}},
		{`'これは一つの文です'`, []string{"これは一つの文です"}},
		{`"It's a 'quoted' word";`, []string{"It's a 'quoted' word"}},
		{`$gameVariables.value(3).includes('秘密 の 鍵') ? 1 : 0`, nil},
		{`$dataSystem['ゲーム タイトル']`, nil},
		{`'Normal'`, nil},
		{`$gameVariables.value(1) + 1`, nil},
	}
	for _, c := range cases {
		if got := spanSources(ControlVarSpans(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("ControlVarSpans(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	in := `'Shizuku' + $gameVariables.value(701) + 'is lost in thought...'`
	sp := ControlVarSpans(in)[0]
	want := `'Shizuku' + $gameVariables.value(701) + 'está perdida, e "não" é a\'qui...'`
	if got := in[:sp.Start] + sp.Encode(`está perdida, e "não" é a'qui...`) + in[sp.End:]; got != want {
		t.Errorf("injeção deve manter a expressão válida:\n got: %s\nwant: %s", got, want)
	}
}

func TestPluginMVSpansAndSafeEncoding(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`RV_ADD "ショップ" 1 UI_SENTAKUSI2`, []string{"ショップ"}},
		{`RV_ADD "0章:エナジーを奪う敵。" 1 UI_SENTAKUSI `, []string{"0章:エナジーを奪う敵。"}},
		{`LogMessage <yellow>「ふぅ……ふっ……」</yellow>`, []string{`<yellow>「ふぅ……ふっ……」</yellow>`}},
		{`logmessage <#00ffcc>特殊な色！</color>`, []string{`<#00ffcc>特殊な色！</color>`}},
		{`Result_AddEx クリア時間　\V[44].s 870 70 25 1 none`, []string{`クリア時間　\V[44].s`}},
		{`Result_AddMsg 手に入れたカード 310 300 40 4 fade`, []string{"手に入れたカード"}},
		{`LL_GalgeChoiceWindowMV setChoices イージー,ノーマル,ハード`, []string{"イージー", "ノーマル", "ハード"}},
		{`LL_GalgeChoiceWindowMV setMessageText 難易度を選択`, []string{"難易度を選択"}},
		// Comandos técnicos não podem ser extraídos
		{`PA_INIT 6 4 連番 0`, nil},
		{`RV_CLEAR`, nil},
		{`RV_SETUP UI_SENTAKUSI 600 320 23 4 21 20`, nil},
		{`PicButtonAdd 65 25 UI_MENU_B1A idou1 idou1 1.02 pointer`, nil},
		{`LL_GalgeChoiceWindowMV setItemHeight 30`, nil},
	}
	for _, c := range cases {
		if got := spanSources(PluginMVSpans(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("PluginMVSpans(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	// RV_ADD não pode quebrar o delimitador de aspas no parseArgs
	rv := `RV_ADD "ショップ" 1 UI_SENTAKUSI2`
	rvSp := PluginMVSpans(rv)[0]
	if got := rv[:rvSp.Start] + rvSp.Encode(`Loja "especial"`) + rv[rvSp.End:]; got != `RV_ADD "Loja 'especial'" 1 UI_SENTAKUSI2` {
		t.Errorf("RV_ADD encode = %q", got)
	}

	// Result_AddMsg não pode introduzir espaço ASCII (MV faz split(" "))
	res := `Result_AddMsg 手に入れたカード 310 300 40 4 fade`
	resSp := PluginMVSpans(res)[0]
	gotRes := res[:resSp.Start] + resSp.Encode("Cartas obtidas") + res[resSp.End:]
	if gotRes != "Result_AddMsg Cartas\u00A0obtidas 310 300 40 4 fade" {
		t.Errorf("Result_AddMsg encode = %q", gotRes)
	}
	if fields := strings.Split(gotRes, " "); len(fields) != 7 || fields[2] != "310" {
		t.Errorf("Result_AddMsg split(\" \") quebrou argumentos: %q", fields)
	}

	// LL_GalgeChoiceWindowMV setChoices protege tanto espaço ASCII quanto vírgula
	ch := `LL_GalgeChoiceWindowMV setChoices お願いします,先に簡単にあらすじを教えて`
	chSpans := PluginMVSpans(ch)
	if len(chSpans) != 2 {
		t.Fatalf("esperava 2 spans, obteve %v", chSpans)
	}
	gotCh := ch
	gotCh = gotCh[:chSpans[1].Start] + chSpans[1].Encode("Primeiro, conte o resumo") + gotCh[chSpans[1].End:]
	gotCh = gotCh[:chSpans[0].Start] + chSpans[0].Encode("Por favor") + gotCh[chSpans[0].End:]
	parts := strings.Split(gotCh, " ")
	if len(parts) != 3 {
		t.Fatalf("setChoices split(\" \") quebrou args: %q", parts)
	}
	if opts := strings.Split(parts[2], ","); len(opts) != 2 || opts[0] != "Por\u00A0favor" || opts[1] != "Primeiro，\u00A0conte\u00A0o\u00A0resumo" {
		t.Errorf("setChoices split(\",\") incorreto: %q", opts)
	}
}

func TestMaskPreservesHexColorTags(t *testing.T) {
	m := masking.NewMaskerWith(MaskMatchers()...)
	in := `<#00ffcc>特殊な色！</color> e <yellow>「ふぅ」</yellow>`
	masked, mapping := m.Mask(in)
	if strings.Contains(masked, "#00ffcc") || strings.Contains(masked, "yellow") || strings.Contains(masked, "/color") {
		t.Errorf("tags de cor vazaram para o tradutor: %q", masked)
	}
	if restored, err := m.Unmask(masked, mapping); err != nil || restored != in {
		t.Errorf("Unmask(%q) = (%q, %v), want %q", masked, restored, err, in)
	}
}

func TestScriptSpansGameVariablesSetValue(t *testing.T) {
	block := strings.Join([]string{
		`$gameVariables.setValue(20,`,
		`    "エナジー：" + $gameVariables.value(31) + "\n" + // 既定`,
		`    "体力　　：" + $gameVariables.value(33) + "% \n" +`,
		`    ($gameVariables.value(5) === "flag_ok" ? "絶頂回数：" : "通常")`,
		`);`,
		`b.labelMode = "cur/max"; // "cur/max" または "cur"`,
		`$gameVariables.setValue(1, "normal");`,
		`$gameVariables.setValue(5, text + (text ? "\n" : "") + "被虐思想");`,
	}, "\n")

	want := []string{"エナジー：", "体力\u3000\u3000：", "絶頂回数：", "通常", "被虐思想"}
	if got := spanSources(ScriptSpans(block)); !slices.Equal(got, want) {
		t.Errorf("ScriptSpans(block) = %q, want %q", got, want)
	}
}

// Um argumento de som guarda o nome de um arquivo de áudio: traduzi-lo tira o som do
// jogo. Já "name" ou "theme" só terminam com as mesmas letras e guardam texto.
func TestMZSoundEffectKeysMatchOnlyAsAWord(t *testing.T) {
	for _, key := range []string{
		"se", "me", "SE", "ME", "Se", "Me", " se ",
		"battleSe", "battleSE", "victoryMe", "victoryME", "bgmSE", "playBGMSe",
		"battle_se", "battle_SE", "BATTLE_SE", "victory-me", "cursor se", "決定SE", "勝利me",
	} {
		if !IsTechnicalMZKey(key) {
			t.Errorf("%q é um argumento de som e não deve ser traduzido", key)
		}
	}
	for _, key := range []string{
		"name", "Name", "NAME", "speakerName", "displayName", "speaker_name", "SPEAKER_NAME", "nickname",
		"theme", "Theme", "THEME", "response", "Response", "RESPONSE", "phrase",
	} {
		if IsTechnicalMZKey(key) {
			t.Errorf("%q guarda texto visível e não deve ser descartado", key)
		}
	}
}

// O jogo para com erro quando não acha um arquivo: o nome dele não pode ser traduzido,
// mesmo com espaços e mesmo em um argumento de texto como "name".
func TestMZPluginArgumentsKeepAssetNames(t *testing.T) {
	for key, val := range map[string]string{
		"pictureName":  "Hero Face",
		"faceName":     "Hero Face",
		"parallaxName": "Blue Sky",
		"fontName":     "M+ 1m, sans",
		"bgmName":      "Battle Theme 1",
		"bgsName":      "Heavy Rain",
		"seName":       "Door Open",
		"meName":       "Victory Fanfare 1",
		"name":         "door.ogg",
		"theme":        "img/pictures/My Hero.png",
		"text":         "勇者.PNG",
	} {
		if got := MZPluginTextKeys(map[string]any{key: val}); len(got) != 0 {
			t.Errorf("%s = %q é um arquivo do jogo e não deve ser traduzido", key, val)
		}
	}
	for key, val := range map[string]string{
		"houseName": "Old Mill House",
		"gameName":  "Tower of Trials",
		"name":      "Dr. Ogg",
	} {
		if got := MZPluginTextKeys(map[string]any{key: val}); len(got) != 1 {
			t.Errorf("%s = %q é texto visível e deve ser traduzido", key, val)
		}
	}
}
