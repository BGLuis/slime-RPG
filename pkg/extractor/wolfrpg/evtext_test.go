package wolfrpg

import (
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

// Arquivo de falas com um bloco por idioma, como o jogo grava: UTF-8 com BOM e CRLF.
const multilingualText = "\ufeff[JP]\r\n" +
	"あれがお父様が\r\n" +
	"おっしゃっていた･･････。\r\n" +
	"\r\n" +
	"[ENG]\r\n" +
	"So that is what Father spoke of…\r\n" +
	"\r\n" +
	"[CN]\r\n" +
	"那就是父亲所说的……\r\n" +
	"\r\n" +
	"[KR]\r\n" +
	"저것이 아버님이 말씀하셨던･･････.\r\n" +
	"\r\n" +
	"[JP]\r\n" +
	"攻撃を回避できます。\r\n" +
	"\r\n" +
	"回避中は無敵です。\r\n" +
	"\r\n" +
	"[ENG]\r\n" +
	"You can evade attacks.\r\n" +
	"\r\n" +
	"You are invincible while evading.\r\n"

func textSources(t *testing.T, srcLang string) []string {
	t.Helper()
	segs, err := NewExtractor().Extract("Data/Text/001_OP.txt", []byte(multilingualText), srcLang)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range segs {
		out = append(out, s.Source())
	}
	return out
}

// O jogo acha a fala pelo marcador ([JP], [ENG]...): traduzido, o bloco some. E só
// o idioma de origem vai ao tradutor, com a fala inteira num segmento, porque uma
// frase quebrada em duas linhas não se traduz linha a linha.
func TestMultilingualTextExtractsOnlyTheSourceLanguageBlocks(t *testing.T) {
	cases := map[string][]string{
		"ja":    {"あれがお父様が\nおっしゃっていた･･････。", "攻撃を回避できます。\n\n回避中は無敵です。"},
		"en":    {"So that is what Father spoke of…", "You can evade attacks.\n\nYou are invincible while evading."},
		"zh-CN": {"那就是父亲所说的……"},
		"ko":    {"저것이 아버님이 말씀하셨던･･････."},
	}
	for lang, want := range cases {
		if got := textSources(t, lang); !slices.Equal(got, want) {
			t.Errorf("origem %s: extraiu %q, esperava %q", lang, got, want)
		}
	}
	// Sem bloco do idioma de origem não há como escolher pelo marcador: sobram os
	// blocos escritos no alfabeto dele, e os marcadores continuam de fora.
	want := []string{"So that is what Father spoke of…", "You can evade attacks.\n\nYou are invincible while evading."}
	if got := textSources(t, "pt"); !slices.Equal(got, want) {
		t.Errorf("sem idioma de origem no arquivo: extraiu %q, esperava %q", got, want)
	}
}

// A tradução entra no bloco de origem, com quantas linhas tiver; marcadores, BOM,
// quebras CRLF e os blocos dos outros idiomas ficam byte a byte como estavam.
func TestMultilingualTextInjectionTouchesOnlyTheTranslatedBlock(t *testing.T) {
	ext := NewExtractor()
	segs, err := ext.Extract("Data/Text/001_OP.txt", []byte(multilingualText), "ja")
	if err != nil || len(segs) != 2 {
		t.Fatalf("segmentos = %v, %v", segs, err)
	}
	resolved := []*model.Segment{
		segs[0].WithTarget("Então era disso que o papai falava..."),
		segs[1].WithTarget("Você pode desviar\nde ataques.\n\nFica invencível ao desviar."),
	}
	out, err := ext.Inject("Data/Text/001_OP.txt", []byte(multilingualText), resolved, "pt")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"あれがお父様が\r\nおっしゃっていた･･････。\r\n", "Então era disso que o papai falava...\r\n",
		"攻撃を回避できます。\r\n\r\n回避中は無敵です。\r\n", "Você pode desviar\r\nde ataques.\r\n\r\nFica invencível ao desviar.\r\n",
	).Replace(multilingualText)
	if string(out) != want {
		t.Errorf("arquivo injetado:\n%q\nesperado:\n%q", out, want)
	}
}
