package rpgtext

import "regexp"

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
