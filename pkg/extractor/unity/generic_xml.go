package unity

import (
	"bytes"
	"html"
	"strconv"
	"strings"
)

// xmlHeaderElement é o elemento em que um arquivo ResX descreve o próprio formato: os
// valores dele são tipos e versões, com cara de frase.
const xmlHeaderElement = "resheader"

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// xmlTable devolve os textos de um XML como uma tabela: cada elemento que só contém
// texto é uma célula, na coluna com o nome dele. É nil quando o texto não é um XML bem
// formado, como um roteiro com comandos entre < e >.
func xmlTable(body []byte, offset int) *assetTable {
	type element struct {
		name      string
		textStart int
	}
	var open []element
	t := &assetTable{delim: '<'}
	columns := make(map[string]int)
	leaves, roots := 0, 0
	leaf := false // o último marcador abriu o elemento do topo da pilha
	for pos := 0; pos < len(body); {
		lt := bytes.IndexByte(body[pos:], '<')
		if lt < 0 {
			if len(bytes.TrimSpace(body[pos:])) > 0 {
				return nil
			}
			break
		}
		start := pos + lt
		if len(open) == 0 && len(bytes.TrimSpace(body[pos:start])) > 0 {
			return nil
		}
		rest := body[start:]
		switch {
		case bytes.HasPrefix(rest, []byte("<!--")):
			end := bytes.Index(rest, []byte("-->"))
			if end < 0 {
				return nil
			}
			pos, leaf = start+end+3, false
			continue
		case bytes.HasPrefix(rest, []byte("<![CDATA[")):
			end := bytes.Index(rest, []byte("]]>"))
			if end < 0 {
				return nil
			}
			pos, leaf = start+end+3, false
			continue
		case bytes.HasPrefix(rest, []byte("<?")), bytes.HasPrefix(rest, []byte("<!")):
			end := bytes.IndexByte(rest, '>')
			if end < 0 {
				return nil
			}
			pos, leaf = start+end+1, false
			continue
		}

		end := xmlTagEnd(rest)
		if end < 0 {
			return nil
		}
		tag := rest[1:end]
		pos = start + end + 1
		if bytes.HasPrefix(tag, []byte("/")) {
			name := string(bytes.TrimSpace(tag[1:]))
			if len(open) == 0 || open[len(open)-1].name != name {
				return nil
			}
			top := open[len(open)-1]
			open = open[:len(open)-1]
			if leaf {
				parent := ""
				if len(open) > 0 {
					parent = open[len(open)-1].name
				}
				t.addXMLLeaf(columns, body, name, parent, top.textStart, start, leaves, offset)
				leaves++
			}
			leaf = false
			continue
		}
		name := xmlTagName(tag)
		if name == "" {
			return nil
		}
		if len(open) == 0 {
			roots++
		}
		if bytes.HasSuffix(tag, []byte("/")) {
			leaf = false
			continue
		}
		open = append(open, element{name: name, textStart: pos})
		leaf = true
	}
	if len(open) > 0 || roots != 1 || len(t.columns) == 0 {
		return nil
	}
	return t
}

// addXMLLeaf acrescenta o texto body[start:end] do elemento name, sem os espaços em
// volta. index conta todos os elementos de texto do arquivo, para o id não mudar
// quando outro passa a ficar de fora.
func (t *assetTable) addXMLLeaf(columns map[string]int, body []byte, name, parent string, start, end, index, offset int) {
	text := body[start:end]
	trimmed := bytes.TrimSpace(text)
	if len(trimmed) == 0 || parent == xmlHeaderElement {
		return
	}
	start += bytes.Index(text, trimmed)
	column, ok := columns[name]
	if !ok {
		column = len(t.columns)
		columns[name] = column
		t.columns = append(t.columns, nil)
	}
	t.columns[column] = append(t.columns[column], assetCell{
		id:     "x" + strconv.Itoa(index),
		column: name,
		start:  start + offset,
		end:    start + len(trimmed) + offset,
		value:  html.UnescapeString(string(trimmed)),
	})
}

// xmlTagEnd devolve a posição do > que fecha o marcador, que pode ter outros dentro
// dos valores dos atributos, ou -1.
func xmlTagEnd(tag []byte) int {
	quote := byte(0)
	for i, c := range tag {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i
		case c == '<' && i > 0:
			return -1
		}
	}
	return -1
}

func xmlTagName(tag []byte) string {
	end := bytes.IndexAny(tag, " \t\r\n/")
	if end < 0 {
		end = len(tag)
	}
	return string(tag[:end])
}
