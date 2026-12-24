package wolfrpg

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/BGLuis/slime-rpg/pkg/langcode"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

// openEvtext abre um script de texto (Data/Evtext/*.txt). Cada linha que não é
// vazia nem comando ("/...") é um segmento; a tradução vira uma única linha, com
// a indentação e a quebra de linha originais.
func openEvtext(data []byte) *document {
	isUTF8 := false
	content, _, err := transform.String(japanese.ShiftJIS.NewDecoder(), string(data))
	if err != nil || (strings.ContainsRune(content, utf8.RuneError) && utf8.Valid(data)) {
		content, isUTF8 = string(data), true
	}
	terminator := "\n"
	if strings.Contains(content, "\r\n") {
		terminator = "\r\n"
	}
	lines := strings.SplitAfter(content, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	blocks, firstMarker := languageBlocks(lines)
	langs := map[string]bool{}
	for _, b := range blocks {
		langs[b.lang] = true
	}

	return &document{
		utf8:  isUTF8,
		langs: langs,
		walk: func(fn func(textSlot)) {
			for i, line := range lines[:firstMarker] {
				stripped := strings.TrimSpace(line)
				if stripped == "" || strings.HasPrefix(stripped, "/") {
					continue
				}
				fn(textSlot{
					id: fmt.Sprintf("line:%d", i), text: stripped, kind: model.KindDialogue,
					ctx: map[string]any{"line": i},
					set: func(tr string) { lines[i] = evtextLine(line, tr, terminator) },
				})
			}
			for _, b := range blocks {
				fn(textSlot{
					id: fmt.Sprintf("line:%d", b.first), text: b.text, kind: model.KindDialogue, lang: b.lang,
					ctx: map[string]any{"line": b.first, "lang": b.tag},
					set: func(tr string) { setLanguageBlock(lines, b, tr, terminator) },
				})
			}
		},
		save: func() []byte {
			out := strings.Join(lines, "")
			if isUTF8 {
				return []byte(out)
			}
			return encodeShiftJIS(out)
		},
	}
}

// evtextLine monta a linha traduzida como a versão Python: uma linha só, com a
// indentação e o terminador originais, e o "：" final de rótulos preservado.
func evtextLine(orig, translated, defaultTerminator string) string {
	tr := strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimSpace(translated), "\r", "")), " ")
	if tr == strings.TrimSpace(orig) {
		return orig
	}
	terminator := ""
	switch {
	case strings.HasSuffix(orig, "\r\n"):
		terminator = "\r\n"
	case strings.HasSuffix(orig, "\n"):
		terminator = "\n"
	default:
		terminator = defaultTerminator
	}
	prefix := orig[:len(orig)-len(strings.TrimLeft(orig, " \t"))]
	if strings.HasSuffix(strings.TrimRight(orig, "\r\n \t"), "：") {
		switch {
		case strings.HasSuffix(tr, ":"):
			tr = strings.TrimSuffix(tr, ":") + "："
		case !strings.HasSuffix(tr, "："):
			tr += "："
		}
	}
	return prefix + tr + terminator
}

// Alguns jogos guardam as falas de todos os idiomas no mesmo arquivo, em blocos
// abertos por um marcador numa linha só:
//
//	[JP]
//	あれがお父様が
//	おっしゃっていた･･････。
//
//	[ENG]
//	So that is what Father spoke of…
//
// O jogo localiza o bloco pelo marcador, que por isso nunca é texto.
var languageMarkerRE = regexp.MustCompile(`^\[([A-Za-z]{2,3})\]$`)

// Marcadores que usam o código do país em vez do código do idioma.
var countryLanguages = map[string]string{"cn": "zh", "kr": "ko"}

type languageBlock struct {
	tag, lang   string
	first, last int // primeira e última linha com texto
	text        string
}

func markerLanguage(line string) (tag, lang string) {
	m := languageMarkerRE.FindStringSubmatch(strings.TrimSpace(strings.TrimLeft(line, "\ufeff")))
	if m == nil {
		return "", ""
	}
	if lang = countryLanguages[strings.ToLower(m[1])]; lang == "" {
		lang = langcode.Normalize(m[1])
	}
	return m[1], lang
}

// languageBlocks devolve os blocos de idioma do arquivo e a linha do primeiro
// marcador (len(lines) quando o arquivo não usa marcadores). O texto vai da
// primeira à última linha preenchida: linhas em branco no meio separam parágrafos.
func languageBlocks(lines []string) (blocks []languageBlock, firstMarker int) {
	firstMarker = len(lines)
	var cur *languageBlock
	flush := func() {
		if cur == nil || cur.first < 0 {
			return
		}
		content := make([]string, 0, cur.last-cur.first+1)
		for _, line := range lines[cur.first : cur.last+1] {
			content = append(content, strings.TrimSpace(line))
		}
		cur.text = strings.Join(content, "\n")
		blocks = append(blocks, *cur)
	}
	for i, line := range lines {
		if tag, lang := markerLanguage(line); lang != "" {
			flush()
			if firstMarker == len(lines) {
				firstMarker = i
			}
			cur = &languageBlock{tag: tag, lang: lang, first: -1}
			continue
		}
		if cur != nil && strings.TrimSpace(line) != "" {
			if cur.first < 0 {
				cur.first = i
			}
			cur.last = i
		}
	}
	flush()
	return blocks, firstMarker
}

// setLanguageBlock troca as linhas do bloco pela tradução, que pode ter outro
// número de linhas.
func setLanguageBlock(lines []string, b languageBlock, translated, terminator string) {
	out := strings.Split(strings.Trim(strings.ReplaceAll(translated, "\r", ""), "\n \t"), "\n")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	if len(out) == 1 && out[0] == "" {
		return
	}
	lastTerminator := lines[b.last][len(strings.TrimRight(lines[b.last], "\r\n")):]
	for i := b.first; i <= b.last; i++ {
		lines[i] = ""
	}
	lines[b.first] = strings.Join(out, terminator) + lastTerminator
}
