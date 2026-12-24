package rpgtext

import (
	"regexp"
	"strings"
)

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

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 127 {
			return false
		}
	}
	return true
}

var cjkRE = regexp.MustCompile(`[\x{3040}-\x{30ff}\x{3400}-\x{4dbf}\x{4e00}-\x{9fff}\x{f900}-\x{faff}\x{ac00}-\x{d7af}]`)
