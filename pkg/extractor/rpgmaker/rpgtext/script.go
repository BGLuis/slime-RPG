package rpgtext

import (
	"regexp"
	"sort"
	"strings"
)

// --- Scripts (355, 655, passo de rota 45) ---

var (
	originalMessageRE = regexp.MustCompile(`(?i)\$gameScreen\.OriginalMessage\s*\(\s*`)
	safeCallRE        = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(?:\$gameMessage\.add|this\.addCommand|this\.setHelpWindowText|TickerManager\.show)\s*\(\s*`),
		regexp.MustCompile(`(?i)BattleManager\._logWindow\.push\s*\(\s*['"]addText['"]\s*,\s*`),
		regexp.MustCompile(`(?i)(?:mes|text|str)\s*(?:\+?=|\+)\s*`),
	}
	commaRE       = regexp.MustCompile(`^\s*,\s*`)
	closeCallRE   = regexp.MustCompile(`^\s*\)`)
	subjectRE     = regexp.MustCompile(`\d_t=\d{2,}_subject=`)
	setVarValueRE = regexp.MustCompile(`\$gameVariables\.setValue\s*\(`)
)

// ScriptSpans extrai, de um script JavaScript, só os literais de texto passados a
// funções conhecidas de mensagem (a safelist do ScriptStrategy do Python).
func ScriptSpans(script string) []Span {
	var spans []Span
	taken := func(start, end int) bool {
		for _, sp := range spans {
			if start < sp.End && sp.Start < end {
				return true
			}
		}
		return false
	}
	addLiteral := func(q byte, start, end int) {
		text := unescapeQuotes(script[start:end])
		if taken(start, end) || IsTechnicalOrCode(text, Dialogue) {
			return
		}
		spans = append(spans, Span{Start: start, End: end, Source: text, Mode: modeScript, Quote: string(q)})
	}

	for _, loc := range originalMessageRE.FindAllStringIndex(script, -1) {
		q1, s1, e1, ok := jsLiteral(script, loc[1])
		if !ok {
			continue
		}
		c := commaRE.FindStringIndex(script[e1+1:])
		if c == nil {
			continue
		}
		q2, s2, e2, ok := jsLiteral(script, e1+1+c[1])
		if !ok {
			continue
		}
		addLiteral(q1, s1, e1)
		addLiteral(q2, s2, e2)
	}

	for i, re := range safeCallRE {
		for _, loc := range re.FindAllStringIndex(script, -1) {
			q, s, e, ok := jsLiteral(script, loc[1])
			if !ok {
				continue
			}
			if i == 1 && closeCallRE.FindStringIndex(script[e+1:]) == nil {
				continue
			}
			addLiteral(q, s, e)
		}
	}

	if setVarValueRE.MatchString(script) {
		clean := maskJSComments(script)
		for _, loc := range setVarValueRE.FindAllStringIndex(clean, -1) {
			open := loc[1] - 1
			closeEnd := FindBalancedEnd(clean, open)
			if closeEnd < 0 {
				continue
			}
			comma := findTopLevelComma(clean, open+1, closeEnd-1)
			if comma < 0 {
				continue
			}
			for _, sp := range scriptValueLiteralSpans(script, clean, comma+1, closeEnd-1) {
				if !taken(sp.Start, sp.End) {
					spans = append(spans, sp)
				}
			}
		}
	}

	if len(spans) == 0 && subjectRE.MatchString(script) {
		start := strings.Index(script, "_subject=") + len("_subject=")
		end := len(script)
		if next := strings.Index(script[start:], "_subject="); next >= 0 {
			end = start + next
		}
		for start < end && script[start] == '"' {
			start++
		}
		for end > start && script[end-1] == '"' {
			end--
		}
		if text := script[start:end]; text != "" && !IsTechnicalOrCode(text, Dialogue) {
			spans = append(spans, Span{Start: start, End: end, Source: text, Mode: modeScript, Quote: `"`})
		}
	}

	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	return spans
}

// maskJSComments substitui comentários // e /* */ fora de literais por espaços,
// preservando \n e todos os offsets de byte 1:1 com o script original.
func maskJSComments(s string) string {
	b := []byte(s)
	var quote byte
	for i := 0; i < len(b); i++ {
		if quote != 0 {
			if b[i] == '\\' && i+1 < len(b) {
				i++
				continue
			}
			if b[i] == quote || (quote != '`' && b[i] == '\n') {
				quote = 0
			}
			continue
		}
		if b[i] == '"' || b[i] == '\'' || b[i] == '`' {
			quote = b[i]
			continue
		}
		if b[i] == '/' && i+1 < len(b) {
			if b[i+1] == '/' {
				for i < len(b) && b[i] != '\n' {
					b[i] = ' '
					i++
				}
				continue
			}
			if b[i+1] == '*' {
				b[i], b[i+1] = ' ', ' '
				i += 2
				for i < len(b) {
					if b[i] == '*' && i+1 < len(b) && b[i+1] == '/' {
						b[i], b[i+1] = ' ', ' '
						i++
						break
					}
					if b[i] != '\n' {
						b[i] = ' '
					}
					i++
				}
			}
		}
	}
	return string(b)
}

// findTopLevelComma encontra a primeira vírgula de nível 0 em clean[from:to].
func findTopLevelComma(clean string, from, to int) int {
	depth := 0
	var quote byte
	for i := from; i < to; i++ {
		ch := clean[i]
		if quote != 0 {
			if ch == '\\' && i+1 < to {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'', '`':
			quote = ch
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// scriptValueLiteralSpans extrai literais de texto concatenados ou escolhidos por
// ternário no argumento de valor de $gameVariables.setValue(id, expr).
func scriptValueLiteralSpans(script, clean string, from, to int) []Span {
	var spans []Span
	for i := from; i < to; i++ {
		if !isJSQuote(clean[i]) {
			continue
		}
		closing := jsLiteralEndSameLine(clean, i, to)
		if closing < 0 {
			// Pula literal multiline (template literal) sem tentar extrair por linha.
			if clean[i] == '`' {
				if end := jsLiteralEnd(clean[:to], i); end >= 0 {
					i = end
					continue
				}
			}
			return spans
		}
		if joinsText(clean[from:i], true) && joinsText(clean[closing+1:to], false) {
			s, e := trimSpan(script, i+1, closing)
			if s < e {
				rawInner := unescapeQuotes(script[i+1 : closing])
				trimmedInner := unescapeQuotes(script[s:e])
				if !difficultyRE.MatchString(strings.TrimSpace(rawInner)) &&
					hasTranslatableLetter(trimmedInner) {
					if _, ok := controlVarLiteral(script, i+1, closing, script[i:i+1]); ok {
						spans = append(spans, Span{
							Start:  s,
							End:    e,
							Source: trimmedInner,
							Mode:   modeScript,
							Quote:  script[i : i+1],
						})
					}
				}
			}
		}
		i = closing
	}
	return spans
}

func jsLiteralEndSameLine(s string, i, to int) int {
	for j := i + 1; j < to; j++ {
		switch s[j] {
		case '\n':
			return -1
		case '\\':
			if j+1 < to && s[j+1] != '\n' {
				j++
				continue
			}
			return -1
		case s[i]:
			return j
		}
	}
	return -1
}
