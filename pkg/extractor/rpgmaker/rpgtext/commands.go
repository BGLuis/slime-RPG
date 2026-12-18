package rpgtext

import (
	"regexp"
	"sort"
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

// --- Comando de plugin MV (356) ---

var (
	pluginMVPrefixes = []*regexp.Regexp{
		regexp.MustCompile(`^D_TEXT`),
		regexp.MustCompile(`^addLog`),
		regexp.MustCompile(`(?i)^LogMessage`),
		regexp.MustCompile(`^InformationWindow \d+ Text:`),
		regexp.MustCompile(`^mes =`),
	}
	pluginMVQuotedRE  = regexp.MustCompile(`(?i)^RV_ADD\s+`)
	pluginMVTokenRE   = regexp.MustCompile(`(?i)^(?:Result_AddEx|Result_AddMsg|LL_GalgeChoiceWindowMV\s+setMessageText)\s+`)
	pluginMVChoicesRE = regexp.MustCompile(`(?i)^LL_GalgeChoiceWindowMV\s+setChoices\s+`)
)

// PluginMVSpan devolve o primeiro trecho traduzível de um comando de plugin MV.
func PluginMVSpan(s string) (Span, bool) {
	spans := PluginMVSpans(s)
	if len(spans) == 0 {
		return Span{}, false
	}
	return spans[0], true
}

// PluginMVSpans extrai os trechos traduzíveis de comandos de plugin MV (código 356):
// mensagens de linha inteira (D_TEXT, addLog, LogMessage, InformationWindow, mes =),
// argumento entre aspas (RV_ADD), argumento token único (Result_AddEx, Result_AddMsg,
// LL_GalgeChoiceWindowMV setMessageText) e listas de escolhas separadas por vírgula
// (LL_GalgeChoiceWindowMV setChoices).
func PluginMVSpans(s string) []Span {
	for _, re := range pluginMVPrefixes {
		prefix := re.FindString(s)
		if prefix == "" {
			continue
		}
		idx := strings.Index(s, prefix+" ")
		if idx < 0 {
			continue
		}
		start := idx + len(prefix) + 1
		if IsTechnicalOrCode(s[start:], Dialogue) {
			return nil
		}
		return []Span{sub(s, start, len(s))}
	}

	if loc := pluginMVQuotedRE.FindStringIndex(s); loc != nil {
		if q, start, end, ok := jsLiteral(s, loc[1]); ok {
			if !IsTechnicalOrCode(s[start:end], Dialogue) {
				return []Span{{Start: start, End: end, Source: s[start:end], Mode: modePluginQuoted, Quote: string(q)}}
			}
			return nil
		}
		if sp, ok := pluginTokenSpan(s, loc[1]); ok {
			return []Span{sp}
		}
		return nil
	}

	if loc := pluginMVTokenRE.FindStringIndex(s); loc != nil {
		if sp, ok := pluginTokenSpan(s, loc[1]); ok {
			return []Span{sp}
		}
		return nil
	}

	if loc := pluginMVChoicesRE.FindStringIndex(s); loc != nil {
		start := loc[1]
		end := len(s)
		if sp := strings.IndexByte(s[start:], ' '); sp >= 0 {
			end = start + sp
		}
		var spans []Span
		pos := start
		for pos <= end {
			rel := strings.IndexByte(s[pos:end], ',')
			partEnd := end
			if rel >= 0 {
				partEnd = pos + rel
			}
			ts, te := trimSpan(s, pos, partEnd)
			if ts < te && !IsTechnicalOrCode(s[ts:te], Dialogue) {
				spans = append(spans, Span{Start: ts, End: te, Source: s[ts:te], Mode: modePluginChoiceToken})
			}
			if rel < 0 {
				break
			}
			pos = partEnd + 1
		}
		return spans
	}

	return nil
}

func pluginTokenSpan(s string, start int) (Span, bool) {
	if start >= len(s) {
		return Span{}, false
	}
	end := len(s)
	if sp := strings.IndexByte(s[start:], ' '); sp >= 0 {
		end = start + sp
	}
	tok := s[start:end]
	if tok == "" || IsTechnicalOrCode(tok, Dialogue) || !hasTranslatableLetter(tok) {
		return Span{}, false
	}
	return Span{Start: start, End: end, Source: tok, Mode: modePluginToken}, true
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

// --- Comando de plugin MZ (357) ---

var (
	mzTechnicalKeys = toSet(
		"switchTypeEX", "switchIdEX", "targetIdEX", "variableIdEX",
		"loop", "smooth", "volume", "reload", "autoplay", "finishSwitch",
		"fileName", "pitch", "pan", "wait", "repeat", "skippable",
		"WordWrap", "FontFace", "FontSize", "TextSpeed", "AutoColor",
		"MessageRows", "MessageWidth", "ChoiceLineHeight", "ChoiceRows",
		"switchType", "variableId", "value", "operation", "operand",
		"image", "picture", "icon", "se", "bgm", "bgs", "me",
		"windowPosition", "direction", "id", "animationType", "customPattern",
		"cellNumber", "frameNumber", "fade", "pictureNumber", "align",
		"position", "type", "mode", "easing", "color", "opacity", "blendMode",
	)
	mzTextKeys     = toSet("text", "message", "description", "title", "name", "label", "tooltip", "help", "content", "body")
	mzTextSuffixes = []string{"text", "message", "description", "title", "label", "tooltip", "help", "content", "body"}
	mzCJKRE        = regexp.MustCompile(`[\x{3040}-\x{9fff}]`)
)

func toSet(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

func mzIsTextKey(key string) bool {
	k := strings.ToLower(key)
	if mzTextKeys[k] {
		return true
	}
	for _, sfx := range mzTextSuffixes {
		if strings.HasSuffix(k, sfx) {
			return true
		}
	}
	return false
}

// MZPluginTextKeys segue o PluginStrategyMZ do Python: chaves de texto ou valores
// com cara de frase (espaço, pontuação ou CJK), nunca chaves técnicas.
func MZPluginTextKeys(args map[string]any) []string {
	var keys []string
	for _, key := range sortedKeys(args) {
		if IsTechnicalMZKey(key) {
			continue
		}
		val, ok := args[key].(string)
		if !ok {
			continue
		}
		ctx := Param
		if mzIsTextKey(key) {
			ctx = Dialogue
		}
		if IsTechnicalOrCode(val, ctx) || isTechnicalMZValue(val) {
			continue
		}
		if mzIsTextKey(key) || strings.Contains(val, " ") || strings.ContainsAny(val, ".,;:!?　、。！？") || mzCJKRE.MatchString(val) {
			keys = append(keys, key)
		}
	}
	return keys
}

// IsTechnicalMZKey indica se o argumento de um comando de plugin MZ guarda um id,
// arquivo ou script, e nunca texto visível.
func IsTechnicalMZKey(key string) bool {
	if mzTechnicalKeys[key] {
		return true
	}
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "id" || k == "ids" || strings.HasSuffix(k, "id") || strings.HasSuffix(k, "ids") {
		return true
	}
	for _, sfx := range []string{"filename", "imagename", "skin", "bgm", "bgs", "se", "me", "script", "formula", "switch", "variable"} {
		if strings.HasSuffix(k, sfx) {
			return true
		}
	}
	return false
}

func isTechnicalMZValue(val string) bool {
	t := strings.TrimSpace(val)
	if t == "" {
		return true
	}
	// Array JSON de IDs/números (ex.: "[\"82\",\"106\",\"360\"]")
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !mzCJKRE.MatchString(t) {
		return true
	}
	if mzCJKRE.MatchString(t) || strings.Contains(t, " ") {
		return false
	}
	// Paths ("voice/redlight/system_5") ou identificadores snake/camelCase ("onaniFuta")
	if strings.Contains(t, "/") || strings.Contains(t, "_") {
		return true
	}
	hasUpper, hasLower := false, false
	for i, r := range t {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				hasUpper = true
			}
		} else if r >= 'a' && r <= 'z' {
			hasLower = true
		}
	}
	return hasUpper && hasLower
}

// --- Controle de variáveis (122) com script ---

var (
	difficultyRE      = regexp.MustCompile(`(?i)^['"]?\s*(?:easy|normal|hard|very\s*hard|expert|nightmare|hell|beginner|insane|lunatic)\s*['"]?;?$`)
	asciiIdentifierRE = regexp.MustCompile(`^[A-Za-z0-9_.\-]+$`)
)

// ControlVarSpans segue o ControlVariablesStrategy do Python: no operando script
// (params[3] == 4) só literais de texto e frases soltas são traduzidos; enums de
// dificuldade, identificadores e expressões ficam como estão. Numa concatenação
// ('Dia ' + $gameVariables.value(1) + ' de 30') cada literal é um trecho próprio.
func ControlVarSpans(val string) []Span {
	trimmedAll := strings.TrimSpace(val)
	if trimmedAll == "" || difficultyRE.MatchString(trimmedAll) {
		return nil
	}
	lower := strings.ToLower(trimmedAll)
	if IsTechnicalOrCode(val, Dialogue) || IsNumeric(val) || lower == "true" || lower == "false" {
		return nil
	}

	start, end := trimSpan(val, 0, len(val))
	for end > start && val[end-1] == ';' {
		end--
	}
	trimmed := val[start:end]

	if len(trimmed) >= 2 && isJSQuote(trimmed[0]) {
		if closing := jsLiteralEnd(val, start); closing == end-1 {
			if sp, ok := controlVarLiteral(val, start+1, closing, trimmed[:1]); ok {
				return []Span{sp}
			}
			return nil
		}
	}
	if strings.ContainsAny(trimmed, "\"'`") {
		if spans := concatLiteralSpans(val, start, end); len(spans) > 0 {
			return spans
		}
	}

	if strings.Contains(trimmed, " ") && !strings.ContainsAny(trimmed, "$()=;+[]<>{}") {
		if cjkRE.MatchString(trimmed) || (!asciiIdentifierRE.MatchString(trimmed) && !IsTechnicalOrCode(trimmed, Dialogue)) {
			return []Span{{Start: start, End: end, Source: trimmed, Mode: modeControlVar}}
		}
	}
	return nil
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

// controlVarLiteral avalia o conteúdo [start, end) de um literal delimitado por
// quote: texto com CJK ou com espaços é traduzível; uma palavra ASCII solta é
// tratada como identificador ou enum.
func controlVarLiteral(val string, start, end int, quote string) (Span, bool) {
	inner := unescapeQuotes(val[start:end])
	if IsTechnicalOrCode(inner, Dialogue) {
		return Span{}, false
	}
	if !cjkRE.MatchString(inner) && isASCII(inner) && (asciiIdentifierRE.MatchString(inner) || !strings.Contains(inner, " ")) {
		return Span{}, false
	}
	return Span{Start: start, End: end, Source: inner, Mode: modeControlVar, Quote: quote}, true
}

// concatLiteralSpans devolve os literais de texto de uma expressão que só os
// concatena ou escolhe ('a' + x + 'b', cond ? 'a' : 'b'). Um literal usado como
// argumento, chave ou termo de comparação decide o fluxo do script e fica intacto.
// Os espaços nas bordas ficam fora do trecho: o tradutor os descartaria.
func concatLiteralSpans(val string, from, to int) []Span {
	var spans []Span
	for i := from; i < to; i++ {
		if !isJSQuote(val[i]) {
			continue
		}
		closing := jsLiteralEnd(val[:to], i)
		if closing < 0 {
			return nil
		}
		if joinsText(val[from:i], true) && joinsText(val[closing+1:to], false) {
			s, e := trimSpan(val, i+1, closing)
			if full, ok := controlVarLiteral(val, i+1, closing, val[i:i+1]); ok && s < e {
				full.Start, full.End, full.Source = s, e, unescapeQuotes(val[s:e])
				spans = append(spans, full)
			}
		}
		i = closing
	}
	return spans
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

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 127 {
			return false
		}
	}
	return true
}

// --- Notas do banco de dados ---

var noteTagRE = regexp.MustCompile(`(?i)<(Desc|Help|Text|Profile|Message|EventNotice|Notice|Info[^:>]*|(?:Name|Nickname|Profile|Desc|Message[1-4])_\d+):\s*([^>]+)>`)

// NoteSpans traduz só o conteúdo de tags de nota de texto (<Desc: ...>, <Help: ...>);
// o resto da nota são diretivas de plugin.
func NoteSpans(note string) []Span {
	var spans []Span
	for _, m := range noteTagRE.FindAllStringSubmatchIndex(note, -1) {
		s, e := trimSpan(note, m[4], m[5])
		if s < e && !IsTechnicalOrCode(note[s:e], Dialogue) {
			spans = append(spans, sub(note, s, e))
		}
	}
	return spans
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var cjkRE = regexp.MustCompile(`[\x{3040}-\x{30ff}\x{3400}-\x{4dbf}\x{4e00}-\x{9fff}\x{f900}-\x{faff}\x{ac00}-\x{d7af}]`)
