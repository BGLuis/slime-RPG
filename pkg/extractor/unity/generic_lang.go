package unity

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// sourceLang é o idioma de origem: a escrita e, em alfabeto latino, o idioma.
type sourceLang struct {
	script textScript
	latin  int    // posição em latinLangs, ou -1 quando o idioma não é um deles
	base   string // código de duas letras, como dá nome a uma coluna de tradução
}

// latinLangs são os idiomas de alfabeto latino que o conteúdo de um campo distingue.
var latinLangs = [...]string{"en", "es", "pt", "fr", "de", "it", "pl", "tr", "nl", "sv", "no", "fi", "hu", "cs", "ro", "id", "vi"}

// stopWords são palavras muito comuns de cada idioma de latinLangs, na mesma ordem.
// Várias servem a mais de um idioma: o idioma do campo é o que soma mais.
var stopWords = wordLangs(
	"the and you is of to in that it with for this your are",
	"el los las que y en de un una es para con por no se del",
	"o os as que e em de um uma é para com não se do da você",
	"le les des et est un une que dans pour vous pas du ce à",
	"der die das und ist nicht ein eine zu mit den du sie ich auf",
	"il di che e la per non un una è del della con sono gli",
	"w i z na się nie do to jest że o jak po za",
	"bir ve bu için ile ne çok daha gibi değil olarak ama kadar her",
	"de het een en van ik je dat niet op te zijn voor met",
	"och att det som en på är av för med till den har inte jag",
	"og det er en på som av for med til har ikke jeg å et",
	"ja ei että oli hän mutta kun niin olen sinä mitä tämä ole myös",
	"az és hogy nem egy meg ez van volt csak már még mint vagy ha",
	// O eslovaco conta como tcheco: os dois ficam de fora de um jogo noutro idioma.
	"je že jsem ale by si ve pro tak jsou byl když sa som sú",
	"și şi în nu este să pe cu ce mai sunt din care pentru",
	"yang dan di itu dengan untuk tidak ini dari dalam akan pada juga saya anda",
	"và của là không có cho một được trong này người với các đã",
)

func wordLangs(lists ...string) map[string][]int {
	words := make(map[string][]int)
	for lang, list := range lists {
		for _, w := range strings.Fields(list) {
			words[w] = append(words[w], lang)
		}
	}
	return words
}

// minStopWords é o mínimo de palavras comuns do idioma que soma mais para o idioma de
// um campo ser decidido.
const minStopWords = 8

// minSentenceWords é o mínimo de palavras para um valor contar na decisão do idioma: um
// rótulo curto de interface ("SE", "No", "A") coincide com palavras comuns de outros.
const minSentenceWords = 4

func countStopWords(value string, counts *[len(latinLangs)]int) {
	words := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) < minSentenceWords {
		return
	}
	for _, w := range words {
		for _, lang := range stopWords[w] {
			counts[lang]++
		}
	}
}

// latin devolve a posição, em latinLangs, do idioma dos valores em alfabeto latino do
// campo, ou -1 se há texto de menos para decidir.
func (st *fieldStat) latin() int {
	best := 0
	for lang, n := range st.stops {
		if n > st.stops[best] {
			best = lang
		}
	}
	if st.stops[best] < minStopWords {
		return -1
	}
	return best
}

// speaks indica se os valores do campo podem estar no idioma de origem: só um campo
// claramente escrito noutro idioma de alfabeto latino fica de fora.
func (st *fieldStat) speaks(src sourceLang) bool {
	if src.script != scriptLatin || src.latin < 0 {
		return true
	}
	lang := st.latin()
	return lang < 0 || lang == src.latin
}

// sourceScript devolve a escrita do texto para a escolha do que traduzir. Um texto em
// tailandês, árabe ou grego não é de alfabeto latino por trazer um nome ou uma sigla:
// com mais letras de uma escrita que nenhum idioma de origem usa, ele fica de fora.
func sourceScript(s string) textScript {
	script := scriptOfText(s)
	if script != scriptLatin {
		return script
	}
	latin, other := 0, 0
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Latin, r):
			latin++
		case unicode.In(r, unicode.Thai, unicode.Arabic, unicode.Greek, unicode.Hebrew, unicode.Devanagari):
			other++
		}
	}
	if other > latin {
		return scriptNone
	}
	return script
}

func sourceOf(lang string) sourceLang {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-")), "-")
	base = cmp.Or(columnAliases[base], base)
	return sourceLang{script: scriptOfLang(lang), latin: slices.Index(latinLangs[:], base), base: base}
}

// columnLangs são os códigos de idioma que dão nome às colunas de uma tabela de
// tradução; columnAliases, os que os jogos usam no lugar do código certo.
var (
	columnLangs = wordSet("en ja jp zh cn tw ko kr ru es pt br fr de it pl tr nl sv da no fi " +
		"cs hu ro uk bg el th vi id ar he hi ms sk")
	columnAliases = map[string]string{"jp": "ja", "cn": "zh", "tw": "zh", "kr": "ko", "br": "pt", "nb": "no", "sk": "cs"}
)

// minLangColumns é o mínimo de campos com nome de idioma para o struct valer como
// tabela de tradução: sozinhos, "id" e "no" são campos comuns.
const minLangColumns = 3

// columnLang devolve o idioma que dá nome ao campo ("en", "pt_BR"), ou "".
func columnLang(field string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(field, "_", "-")), "-")
	if !columnLangs[base] {
		return ""
	}
	return cmp.Or(columnAliases[base], base)
}

func (s sourceLang) code() string {
	switch s.script {
	case scriptKana:
		return "ja"
	case scriptHan:
		return "zh-CN"
	case scriptHangul:
		return "ko"
	case scriptCyrillic:
		return "ru"
	}
	if s.latin >= 0 {
		return latinLangs[s.latin]
	}
	return "en"
}

// autoSources são os idiomas procurados, em ordem de preferência, quando o de origem
// não foi escolhido. O inglês vem antes por ser o que os provedores traduzem melhor.
var autoSources = []sourceLang{
	{scriptLatin, 0, "en"}, {scriptKana, -1, "ja"}, {scriptHan, -1, "zh"}, {scriptHangul, -1, "ko"},
	{scriptCyrillic, -1, "ru"}, {scriptLatin, 1, "es"}, {scriptLatin, 2, "pt"}, {scriptLatin, 3, "fr"},
	{scriptLatin, 4, "de"}, {scriptLatin, 5, "it"}, {scriptLatin, 6, "pl"}, {scriptLatin, 7, "tr"},
	{scriptLatin, 8, "nl"}, {scriptLatin, 9, "sv"}, {scriptLatin, 10, "no"}, {scriptLatin, 11, "fi"},
	{scriptLatin, 12, "hu"}, {scriptLatin, 13, "cs"}, {scriptLatin, 14, "ro"}, {scriptLatin, 15, "id"},
	{scriptLatin, 16, "vi"},
}
