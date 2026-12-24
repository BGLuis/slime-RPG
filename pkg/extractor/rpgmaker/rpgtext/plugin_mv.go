package rpgtext

import (
	"regexp"
	"strings"
)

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
