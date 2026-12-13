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
