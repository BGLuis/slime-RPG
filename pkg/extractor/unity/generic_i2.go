package unity

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
)

// isI2Source indica as classes em que o I2 Localization guarda as tabelas de texto.
func isI2Source(class string) bool {
	return class == "I2.Loc.LanguageSourceAsset" || class == "I2.Loc.LanguageSource"
}

// i2Table são os idiomas e os termos de uma tabela do I2. Cada termo tem um valor por
// idioma, na ordem de langs.
type i2Table struct {
	prefix string // "mSource." nas versões em que a tabela é um campo do objeto
	langs  []string
	terms  []i2Term
}

type i2Term struct {
	name string
	text bool // os demais termos guardam nomes de fontes, sprites e sons
}

type i2Text struct {
	path, value, term string
	lang              int
}

// i2LangKey normaliza o código ou o nome de um idioma para comparação.
func i2LangKey(s string) string {
	return cmp.Or(canonicalLocale(s), strings.ToLower(strings.TrimSpace(s)))
}

func readI2Table(root *TypeNode, obj *ObjectEntry) (*i2Table, bool) {
	val, err := readWith(root, obj)
	if err != nil {
		return nil, false
	}
	m := asMap(val)
	t := &i2Table{}
	if source := asMap(m["mSource"]); source != nil {
		m, t.prefix = source, "mSource."
	}
	for _, l := range asSlice(m["mLanguages"]) {
		lm := asMap(l)
		t.langs = append(t.langs, i2LangKey(cmp.Or(asString(lm["Code"]), asString(lm["Name"]))))
	}
	for _, v := range asSlice(m["mTerms"]) {
		tm := asMap(v)
		typ, _ := toInt32(tm["TermType"])
		t.terms = append(t.terms, i2Term{name: asString(tm["Term"]), text: typ == 0})
	}
	return t, len(t.langs) > 0
}

// texts devolve, dos textos do objeto, os valores dos termos de texto.
func (t *i2Table) texts(spans []textSpan) []i2Text {
	var out []i2Text
	for _, sp := range spans {
		var term, lang int
		if n, _ := fmt.Sscanf(sp.path, t.prefix+"mTerms[%d].Languages[%d]", &term, &lang); n != 2 {
			continue
		}
		if sp.path != fmt.Sprintf("%smTerms[%d].Languages[%d]", t.prefix, term, lang) {
			continue
		}
		if term >= len(t.terms) || lang >= len(t.langs) || !t.terms[term].text {
			continue
		}
		out = append(out, i2Text{path: sp.path, value: sp.value, term: t.terms[term].name, lang: lang})
	}
	return out
}

func (sc *gameScan) scanI2(root *TypeNode, obj *ObjectEntry, spans []textSpan, counts map[string]int) {
	table, ok := readI2Table(root, obj)
	if !ok {
		return
	}
	for _, lang := range table.langs {
		if !slices.Contains(sc.i2Lang, lang) {
			sc.i2Lang = append(sc.i2Lang, lang)
		}
	}
	for _, t := range table.texts(spans) {
		counts[table.langs[t.lang]]++
	}
}

// chooseI2 decide o idioma de origem de um jogo com I2 Localization. Nele os textos
// do jogo estão nas tabelas, e os demais campos guardam as chaves delas: só as
// tabelas são traduzidas, e a tradução ocupa o lugar do idioma de origem.
func (g *Game) chooseI2(sc *gameScan) error {
	totals := make(map[string]int)
	for _, counts := range sc.i2 {
		for lang, n := range counts {
			totals[lang] += n
		}
	}
	requested := strings.TrimSpace(g.opts.SourceLang)
	key := i2LangKey(requested)
	if requested == "" || strings.EqualFold(requested, "auto") {
		key = "en"
		if totals[key] == 0 {
			key = slices.MaxFunc(sc.i2Lang, func(a, b string) int { return cmp.Compare(totals[a], totals[b]) })
		}
	} else if totals[key] == 0 {
		return i18n.NewError("err_unity_source_lang", requested, strings.Join(sc.i2Lang, ", "))
	}
	g.i2, g.i2Lang = true, key
	g.lang = cmp.Or(canonicalToSlimeLang[key], key)
	for path, counts := range sc.i2 {
		if counts[key] > 0 {
			g.files = append(g.files, path)
		}
	}
	slices.Sort(g.files)
	return nil
}

// i2Texts devolve os textos do idioma de origem de uma tabela do I2.
func (g *Game) i2Texts(root *TypeNode, obj *ObjectEntry, spans []textSpan) []i2Text {
	table, ok := readI2Table(root, obj)
	if !ok {
		return nil
	}
	col := slices.Index(table.langs, g.i2Lang)
	if col < 0 {
		return nil
	}
	all := table.texts(spans)
	out := all[:0]
	for _, t := range all {
		if t.lang == col {
			out = append(out, t)
		}
	}
	return out
}
