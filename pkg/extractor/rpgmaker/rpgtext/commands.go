package rpgtext

import (
	"regexp"
	"strings"
	"unicode"
)

// Span é um trecho [start, end) de uma string do JSON que vira um segmento. Os
// comandos do RPG Maker misturam texto e sintaxe na mesma string (título <Nome>,
// prefixo "name:", condição show_if(...), literais dentro de JavaScript); só o
// trecho de texto é traduzido e o resto da string é preservado na injeção.
type Span struct {
	Start, End int
	Source     string // texto enviado à tradução (literais JS sem o escape das aspas)
	Mode       string // como codificar a tradução: "" (texto puro), modeScript ou modeControlVar
	Quote      string // delimitador do literal JS
}

const (
	modeScript            = "script"
	modeControlVar        = "cvar"
	modePluginQuoted      = "plugin_quoted"
	modePluginToken       = "plugin_token"
	modePluginChoiceToken = "plugin_choice_token"
)

// Whole é a string inteira como um único trecho.
func Whole(s string) Span { return Span{Start: 0, End: len(s), Source: s} }

func sub(s string, start, end int) Span { return Span{Start: start, End: end, Source: s[start:end]} }

func trimSpan(s string, start, end int) (int, int) {
	for start < end && isSpace(s[start]) {
		start++
	}
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return start, end
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

// jsLiteral lê o literal JS que abre em s[i] e devolve o conteúdo [start, end),
// sem as aspas. Como no Python, o literal não atravessa quebras de linha.
func jsLiteral(s string, i int) (quote byte, start, end int, ok bool) {
	if i >= len(s) || (s[i] != '"' && s[i] != '\'') {
		return 0, 0, 0, false
	}
	quote = s[i]
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\n':
			return 0, 0, 0, false
		case '\\':
			if j+1 < len(s) && s[j+1] != '\n' {
				j++
				continue
			}
			return 0, 0, 0, false
		case quote:
			return quote, i + 1, j, true
		}
	}
	return 0, 0, 0, false
}

// unescapeQuotes remove a barra de aspas escapadas (\' e \"), como o
// _unescape_quotes do Python: os demais escapes JS ficam como estão.
func unescapeQuotes(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\'') && (i == 0 || s[i-1] != '\\') {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// sanitizeScriptLiteral prepara a tradução para voltar a um literal JS delimitado
// por quote. A origem já é conteúdo de literal (só as aspas foram desescapadas),
// então só o delimitador e quebras de linha reais são escapados; escapes como \n
// e \\C[2] vindos da origem continuam válidos. Aspas que o tradutor colocou em
// volta de uma fala entre 「」 ou 『』 são removidas (issue #36 da versão Python).
func sanitizeScriptLiteral(text, quote, original string) string {
	s := strings.TrimSpace(text)
	orig := strings.TrimSpace(original)
	if (strings.HasPrefix(orig, "「") && strings.HasSuffix(orig, "」")) || (strings.HasPrefix(orig, "『") && strings.HasSuffix(orig, "』")) {
		for {
			stripped := stripQuotePair(s)
			if stripped == s {
				break
			}
			s = strings.TrimSpace(stripped)
		}
	}

	if preEscapedCodeRE.MatchString(original) {
		s = doublePreEscapedCodes(s)
	}

	var b strings.Builder
	backslashes := 0
	for _, r := range s {
		switch {
		case string(r) == quote && backslashes%2 == 0:
			b.WriteString(`\` + quote)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == ' ':
			b.WriteString(` `)
		case r == ' ':
			b.WriteString(` `)
		default:
			b.WriteRune(r)
		}
		if r == '\\' {
			backslashes++
		} else {
			backslashes = 0
		}
	}
	return b.String()
}

var (
	preEscapedCodeRE = regexp.MustCompile(`\\\\[A-Za-z]+\[[^\]]*\]`)
	escapedCodeRunRE = regexp.MustCompile(`\\+[A-Za-z]+\[[^\]]*\]`)
)

// doublePreEscapedCodes devolve a barra dupla de códigos como \\C[2] quando o
// tradutor a reduziu a uma barra só: dentro de um literal JS "\C[2]" vira "C[2]"
// em execução e o código de cor se perde (ScriptStrategy._PRE_ESCAPED_FORMAT_CODE).
func doublePreEscapedCodes(s string) string {
	return escapedCodeRunRE.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, `\\`) {
			return m
		}
		return `\` + m
	})
}

func stripQuotePair(s string) string {
	for _, pair := range [][2]string{{`"`, `"`}, {`'`, `'`}, {"“", "”"}, {"‘", "’"}} {
		if len(s) >= len(pair[0])+len(pair[1]) && strings.HasPrefix(s, pair[0]) && strings.HasSuffix(s, pair[1]) {
			return s[len(pair[0]) : len(s)-len(pair[1])]
		}
	}
	return s
}

// Encode devolve o texto que substitui o trecho original.
func (sp Span) Encode(target string) string {
	switch sp.Mode {
	case modeScript:
		return sanitizeScriptLiteral(target, sp.Quote, sp.Source)
	case modeControlVar:
		t := strings.NewReplacer("“", `"`, "”", `"`, "‘", "'", "’", "'").Replace(target)
		t = strings.TrimSpace(t)
		if sp.Quote != "" {
			if len(t) >= 2 && strings.HasPrefix(t, sp.Quote) && strings.HasSuffix(t, sp.Quote) {
				t = t[1 : len(t)-1]
			}
			return sanitizeScriptLiteral(t, sp.Quote, sp.Source)
		}
		return t
	case modePluginQuoted:
		// Plugins MV com parseArgs simples (ex.: RevolverChoice) fecham o token na
		// primeira aspa igual ao delimitador sem interpretar escape \".
		t := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(strings.TrimSpace(target))
		if sp.Quote == `"` {
			t = strings.ReplaceAll(t, `"`, `'`)
		} else if sp.Quote == `'` {
			t = strings.ReplaceAll(t, `'`, `"`)
		}
		return t
	case modePluginToken:
		// Game_Interpreter.command356 divide argumentos por espaço ASCII (" ").
		// Trocar espaços ASCII por NBSP (\u00A0) preserva a contagem de args no MV.
		t := strings.TrimSpace(target)
		return strings.NewReplacer("\r\n", "\u00A0", "\n", "\u00A0", "\r", "\u00A0", "\t", "\u00A0", " ", "\u00A0").Replace(t)
	case modePluginChoiceToken:
		// Além do split(" ") do MV, escolhas inline (ex.: LL_GalgeChoiceWindowMV) dividem por ','.
		t := strings.TrimSpace(target)
		return strings.NewReplacer("\r\n", "\u00A0", "\n", "\u00A0", "\r", "\u00A0", "\t", "\u00A0", " ", "\u00A0", ",", "，").Replace(t)
	}
	return target
}

// hasTranslatableLetter garante que o texto contém ao menos uma letra real após
// remover códigos de controle e escapes literais (\n, \r, \t), descartando
// literais como "\n" ou "% \n".
func hasTranslatableLetter(s string) bool {
	cleaned := StripNestedControlCodes(StripInlineCode(s))
	cleaned = strings.NewReplacer(`\n`, "", `\r`, "", `\t`, "").Replace(cleaned)
	for _, r := range cleaned {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func toSet(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

func isJSQuote(b byte) bool { return b == '"' || b == '\'' || b == '`' }

// jsLiteralEnd devolve o índice da aspa que fecha o literal aberto em s[i], ou -1.
func jsLiteralEnd(s string, i int) int {
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case s[i]:
			return j
		}
	}
	return -1
}

// joinsText indica se o código vizinho de um literal apenas o concatena ou
// seleciona: antes dele vem "+", "?", ":" ou um parêntese de agrupamento; depois,
// "+", ":", ")" ou o fim da expressão.
func joinsText(code string, before bool) bool {
	code = strings.TrimSpace(code)
	if code == "" {
		return true
	}
	if !before {
		return strings.ContainsRune("+:);", rune(code[0]))
	}
	last := code[len(code)-1]
	if last != '(' {
		return strings.ContainsRune("+?:", rune(last))
	}
	callee := strings.TrimSpace(code[:len(code)-1])
	if callee == "" {
		return true
	}
	prev := rune(callee[len(callee)-1])
	return !isWordRune(prev) && !strings.ContainsRune("$)].", prev)
}
