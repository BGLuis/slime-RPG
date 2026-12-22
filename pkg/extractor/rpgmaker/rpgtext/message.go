package rpgtext

import (
	"regexp"
	"strings"
)

// --- Mostrar texto (101, 401, 405) e mudanças de nome/perfil (320, 324, 325) ---

var (
	titleRE    = regexp.MustCompile(`^(?:<<([^<>]*)>>|<([^<>]*)>)(\s*)`)
	krdBlockRE = regexp.MustCompile(`(?is)\\LANG\[\d+\](.*?)\\LANGEND|\\LANGF\[[^\]]+\](.*?)(?:\\|/)LANGFEND`)
	textKeys   = []string{"icon:", "secret:", "title:", "name:", "text:", "message:", "text1:", "text2:", "secretText:", "id:"}
)

// KRDLangSpans isola os trechos de texto dentro de blocos \LANG[n]...\LANGEND e
// \LANGF[key]...\LANGFEND do plugin KRD_MZ_Multilingual quando não há prosa
// traduzível fora dos blocos.
func KRDLangSpans(s string) ([]Span, bool) {
	matches := krdBlockRE.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return nil, false
	}

	var outside strings.Builder
	pos := 0
	for _, m := range matches {
		outside.WriteString(s[pos:m[0]])
		pos = m[1]
	}
	outside.WriteString(s[pos:])
	rem := StripNestedControlCodes(outside.String())
	rem = strings.NewReplacer("『", "", "』", "", "「", "", "」", "", "(", "", ")", "").Replace(rem)
	if strings.TrimSpace(rem) != "" {
		return nil, false
	}

	var spans []Span
	for _, m := range matches {
		is, ie := m[2], m[3]
		if is < 0 {
			is, ie = m[4], m[5]
		}
		if is < ie && !IsTechnicalOrCode(s[is:ie], Dialogue) {
			spans = append(spans, sub(s, is, ie))
		}
	}
	return spans, true
}

// ShowTextSpans segue o ShowTextStrategy do Python: "<Nome>fala" separa título e
// fala; "name: valor" traduz só o valor; o resto é traduzido inteiro.
func ShowTextSpans(s string) []Span {
	if IsTechnicalOrCode(s, Dialogue) {
		return nil
	}
	if spans, ok := KRDLangSpans(s); ok {
		return spans
	}
	if m := titleRE.FindStringSubmatchIndex(s); m != nil && !isMarkupTitle(s, m) {
		ts, te := m[2], m[3]
		if ts < 0 {
			ts, te = m[4], m[5]
		}
		titleOK := !IsTechnicalOrCode(s[ts:te], Dialogue)
		bs, be := trimSpan(s, m[1], len(s))
		if bs == be {
			if titleOK {
				return []Span{sub(s, ts, te)}
			}
			return nil
		}
		if IsTechnicalOrCode(s[bs:be], Dialogue) {
			return nil
		}
		if titleOK {
			return []Span{sub(s, ts, te), sub(s, bs, be)}
		}
		return []Span{sub(s, bs, be)}
	}
	for _, key := range textKeys {
		if !strings.HasPrefix(s, key) {
			continue
		}
		colon := strings.Index(s, ":") + 1
		bs, be := trimSpan(s, colon, len(s))
		rest := s[bs:be]
		lower := strings.ToLower(rest)
		if bs == be || IsTechnicalOrCode(rest, Dialogue) || IsNumeric(rest) || lower == "true" || lower == "false" {
			return nil
		}
		return []Span{sub(s, bs, be)}
	}
	return []Span{Whole(s)}
}

// markupTags são tags de formatação de mensagem (HTML e plugins como o YEP
// Message Core) que aparecem no início da fala e não são nome de locutor.
var markupTags = toSet("b", "i", "u", "s", "br", "center", "left", "right", "wordwrap", "font", "color", "size", "small", "big")

// isMarkupTitle evita tratar "<b>Oi</b>" ou "<WordWrap>" como título "<Nome>".
func isMarkupTitle(s string, m []int) bool {
	if m[2] >= 0 {
		return false
	}
	title := s[m[4]:m[5]]
	if strings.HasPrefix(title, "/") || strings.Contains(title, "=") || markupTags[strings.ToLower(title)] {
		return true
	}
	return strings.Contains(strings.ToLower(s[m[1]:]), "</"+strings.ToLower(title)+">")
}

// --- Escolhas (102, 402) ---

// ChoiceSpan traduz só o texto da escolha, preservando uma condição inline como
// show_if(v[1] > 0).
func ChoiceSpan(s string) (Span, bool) {
	start, end, ok := choiceBody(s)
	if !ok {
		return Span{}, false
	}
	return sub(s, start, end), true
}

// ChoiceSpans devolve os trechos traduzíveis de uma escolha, preservando
// condições inline e separando blocos \LANG[n]...\LANGEND / \LANGF[k]...\LANGFEND.
func ChoiceSpans(s string) []Span {
	start, end, ok := choiceBody(s)
	if !ok {
		return nil
	}
	if spans, ok := KRDLangSpans(s[start:end]); ok {
		for i := range spans {
			spans[i].Start += start
			spans[i].End += start
		}
		return spans
	}
	return []Span{sub(s, start, end)}
}

var (
	trailingCondKeywordRE = regexp.MustCompile(`(?i)(?:if|en)$`)
	boolLiteralRE         = regexp.MustCompile(`(?i)^\s*(?:true|false)\s*$`)
	// Escolhas de plugins de menu por imagem ("freemode00|144|48"): nome do arquivo e
	// coordenadas separados por barra vertical, sem nada a traduzir.
	pipeDirectiveRE = regexp.MustCompile(`^[A-Za-z0-9_.\-/]+(?:\|[A-Za-z0-9_.\-/]*)+$`)
)

// choiceBody delimita o texto visível de uma escolha: fica de fora a condição no
// início (show_if(...)) e as do fim, coladas ao texto (if(s[1])en(v[2]>0), do
// MPP_ChoiceEX), que o tradutor não pode ver nem como placeholder solto.
func choiceBody(s string) (start, end int, ok bool) {
	prefix, body := ParseChoiceCondition(s)
	start, end = len(prefix), len(s)
	if cut := trailingConditionStart(body); cut < len(body) {
		_, end = trimSpan(s, start, start+cut)
	}
	text := s[start:end]
	if IsTechnicalOrCode(text, Dialogue) || pipeDirectiveRE.MatchString(strings.TrimSpace(text)) {
		return 0, 0, false
	}
	return start, end, true
}

// trailingConditionStart devolve onde começam as condições if(...)/en(...) do fim
// de s, ou len(s) se não houver. "Jardim (norte)" e "garden(now)" não são condição:
// o conteúdo dos parênteses precisa ser código (v[1], $game..., !, =) ou um booleano.
func trailingConditionStart(s string) int {
	end := len(s)
	for {
		trimmed := strings.TrimRight(s[:end], " \t\r\n")
		if !strings.HasSuffix(trimmed, ")") {
			return end
		}
		open := matchingOpenParen(trimmed)
		if open < 0 {
			return end
		}
		kw := trailingCondKeywordRE.FindStringIndex(trimmed[:open])
		inner := trimmed[open+1 : len(trimmed)-1]
		if kw == nil || !(inlineCode.MatchString(inner) || boolLiteralRE.MatchString(inner)) {
			return end
		}
		end = kw[0]
	}
}

// matchingOpenParen devolve o índice do parêntese que abre o último de s.
func matchingOpenParen(s string) int {
	depth := 0
	for i := len(s) - 1; i >= 0; i-- {
		switch s[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
