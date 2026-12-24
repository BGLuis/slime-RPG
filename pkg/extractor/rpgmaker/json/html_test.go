package json

import (
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

const sampleMenuHTML = "\ufeff<!-- Main Menu -->\r\n" + `<template id="dom-menu-main">
  <style>.menu > .Item { color: Red }</style>
  <script>if (a < b) label = "Save Game";</script>
  <div class="menu-btn" data-index="0" title="Save">
    <span class="no">01</span>
    <span class='text'>Save &amp; Quit</span>
    <span>
      Return to
      title
    </span>
    <p>{{profileHtml}}</p>
    <p>Welcome back, {{a && name}}!</p>
    <img src="Logo.png" alt="Logo"> ×
  </div>
</template>`

func translateHTML(t *testing.T, translate func(string) string) string {
	t.Helper()
	x := NewMVExtractor()
	segs, err := x.Extract("DomMenu.html", []byte(sampleMenuHTML))
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range segs {
		segs[i] = s.WithTarget(translate(s.Source()))
	}
	out, err := x.Inject("DomMenu.html", []byte(sampleMenuHTML), segs)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestHTMLExtractsOnlyVisibleText(t *testing.T) {
	x := NewMVExtractor()
	if !x.CanHandle("www/data/DomMenu.html") {
		t.Fatal("DomMenu.html deveria ser aceito")
	}
	segs, err := x.Extract("DomMenu.html", []byte(sampleMenuHTML))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range segs {
		got = append(got, s.Source())
		if s.Kind() != model.KindMenu {
			t.Errorf("%q: kind = %s", s.Source(), s.Kind())
		}
	}
	want := []string{"Save & Quit", "Return to title", "Welcome back, {{a && name}}!"}
	if !slices.Equal(got, want) {
		t.Errorf("textos = %q; want %q", got, want)
	}
}

func TestHTMLInjectChangesOnlyTheTranslatedText(t *testing.T) {
	got := translateHTML(t, func(s string) string {
		return map[string]string{
			"Save & Quit":                  "Salvar & <Sair>",
			"Welcome back, {{a && name}}!": "Olá de novo, {{a && name}}!",
		}[s]
	})
	want := strings.NewReplacer(
		"Save &amp; Quit", "Salvar &amp; &lt;Sair&gt;",
		"Welcome back, {{a && name}}!", "Olá de novo, {{a && name}}!",
	).Replace(sampleMenuHTML)
	if got != want {
		t.Errorf("html = %q\nwant %q", got, want)
	}

	if same := translateHTML(t, func(s string) string { return s }); same != sampleMenuHTML {
		t.Error("sem tradução, o arquivo deveria ficar idêntico")
	}
}

// O plugin troca {{...}} pelo nome exato: traduzi-lo deixaria o marcador na tela.
func TestHTMLTemplateMarkersAreMasked(t *testing.T) {
	masked, tokens := masking.NewMaskerWith(rpgtext.MaskMatchers()...).Mask("Welcome back, {{playerName}}!")
	if strings.Contains(masked, "playerName") || len(tokens) != 1 {
		t.Errorf("mascarado = %q, tokens = %v", masked, tokens)
	}
}
