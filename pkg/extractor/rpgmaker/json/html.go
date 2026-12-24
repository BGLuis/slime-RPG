package json

import (
	"bytes"
	"fmt"
	"html"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/model"
	nethtml "golang.org/x/net/html"
)

// htmlTemplateRE casa os trechos que o plugin substitui em runtime.
var htmlTemplateRE = regexp.MustCompile(`\{\{.*?\}\}|\$\{[^}]*\}`)

var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\u00a0", "&nbsp;")

func isHTMLFile(filePath string) bool {
	return strings.EqualFold(filepath.Ext(filePath), ".html")
}

// htmlText é um texto visível e sua posição, em bytes, no arquivo.
type htmlText struct {
	start, end int
	source     string
}

// scanHTML localiza os textos visíveis de um HTML de plugin (ex.: data/DomMenu.html).
// Atributos ficam de fora: o JavaScript do plugin localiza os elementos por eles.
func scanHTML(data []byte) ([]htmlText, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("html is not valid UTF-8")
	}
	var texts []htmlText
	z := nethtml.NewTokenizer(bytes.NewReader(data))
	pos, isCode := 0, false
	for {
		tt := z.Next()
		raw := string(z.Raw())
		start := pos
		pos += len(raw)
		switch tt {
		case nethtml.ErrorToken:
			return texts, nil
		case nethtml.StartTagToken:
			name, _ := z.TagName()
			isCode = string(name) == "script" || string(name) == "style"
		case nethtml.EndTagToken:
			isCode = false
		case nethtml.TextToken:
			trimmed := strings.TrimSpace(raw)
			if isCode || !isVisibleHTMLText(trimmed) {
				continue
			}
			start += strings.Index(raw, trimmed)
			// O navegador junta quebras de linha e indentação num espaço só.
			source := strings.Join(strings.Fields(outsideTemplates(trimmed, html.UnescapeString)), " ")
			texts = append(texts, htmlText{start: start, end: start + len(trimmed), source: source})
		}
	}
}

func isVisibleHTMLText(text string) bool {
	prose := html.UnescapeString(htmlTemplateRE.ReplaceAllString(text, ""))
	return strings.ContainsFunc(prose, unicode.IsLetter) &&
		!strings.Contains(prose, "<%") &&
		!rpgtext.IsTechnicalOrCode(prose, rpgtext.Dialogue)
}

// outsideTemplates aplica fn ao texto, menos aos trechos {{...}} e ${...}.
func outsideTemplates(text string, fn func(string) string) string {
	var b strings.Builder
	last := 0
	for _, loc := range htmlTemplateRE.FindAllStringIndex(text, -1) {
		b.WriteString(fn(text[last:loc[0]]))
		b.WriteString(text[loc[0]:loc[1]])
		last = loc[1]
	}
	b.WriteString(fn(text[last:]))
	return b.String()
}

func (e *MVExtractor) extractHTML(base string, data []byte) ([]*model.Segment, error) {
	texts, err := scanHTML(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse html %s: %w", base, err)
	}
	var segments []*model.Segment
	for i, t := range texts {
		seg, err := model.NewSegment(fmt.Sprintf("%s#text:%d", base, i), t.source, model.KindMenu, nil, nil)
		if err == nil {
			segments = append(segments, seg)
		}
	}
	return segments, nil
}

// injectHTML troca só os textos traduzidos; o resto do arquivo fica byte a byte igual.
func (e *MVExtractor) injectHTML(base string, data []byte, segments []*model.Segment) ([]byte, error) {
	targets := make(map[string]string)
	for _, s := range segments {
		if s.IsResolved() && s.Target() != s.Source() {
			targets[s.ID()] = s.Target()
		}
	}
	if len(targets) == 0 {
		return data, nil
	}
	texts, err := scanHTML(data)
	if err != nil {
		return nil, fmt.Errorf("failed to inject html %s: %w", base, err)
	}
	var out bytes.Buffer
	last := 0
	for i, t := range texts {
		target, ok := targets[fmt.Sprintf("%s#text:%d", base, i)]
		if !ok {
			continue
		}
		out.Write(data[last:t.start])
		out.WriteString(outsideTemplates(target, htmlEscaper.Replace))
		last = t.end
	}
	out.Write(data[last:])
	return out.Bytes(), nil
}
