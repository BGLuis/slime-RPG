package unity

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"
	"unicode/utf8"
)

// errInexactTree indica que a árvore de tipos não descreve o objeto: a leitura
// terminou antes ou depois do fim dele.
var errInexactTree = errors.New("type tree does not match the object")

// textSpan é um texto nos bytes de um objeto. raw[start:end] vai do tamanho do texto
// até o último byte de alinhamento.
type textSpan struct {
	path       string // com as posições: "sheets[0].list[3].text"
	field      string // sem elas: "sheets[].list[].text"
	start, end int
	value      string
}

// fixedSizes é o tamanho dos tipos primitivos da Unity.
var fixedSizes = map[string]int{
	"SInt8": 1, "UInt8": 1, "char": 1, "bool": 1,
	"short": 2, "SInt16": 2, "unsigned short": 2, "UInt16": 2,
	"int": 4, "SInt32": 4, "unsigned int": 4, "UInt32": 4, "Type*": 4, "float": 4,
	"long long": 8, "SInt64": 8, "unsigned long long": 8, "UInt64": 8, "FileSize": 8, "double": 8,
}

type stringWalker struct {
	r     *binReader
	path  []byte
	field []byte
	out   []textSpan
}

// stringsOf devolve os textos de um objeto, na ordem em que estão gravados. A árvore
// tem de consumir o objeto inteiro: uma árvore gerada das DLLs pode divergir da classe
// real, e daí em diante leria como texto bytes que não são.
func stringsOf(root *TypeNode, raw []byte, littleEndian bool) ([]textSpan, error) {
	w := &stringWalker{r: newBinReader(raw, littleEndian)}
	for _, c := range root.Children {
		if err := w.walk(c, true); err != nil {
			return nil, err
		}
	}
	w.r.align(4)
	if w.r.pos != len(raw) {
		return nil, errInexactTree
	}
	return w.out, nil
}

func (w *stringWalker) walk(node *TypeNode, named bool) error {
	pathLen, fieldLen := len(w.path), len(w.field)
	if named {
		if pathLen > 0 {
			w.path = append(w.path, '.')
			w.field = append(w.field, '.')
		}
		w.path = append(w.path, node.Name...)
		w.field = append(w.field, node.Name...)
	}
	err := w.walkValue(node)
	w.path, w.field = w.path[:pathLen], w.field[:fieldLen]
	if err != nil {
		return err
	}
	if node.MetaFlag&kAlignBytes != 0 {
		w.r.align(4)
	}
	return nil
}

func (w *stringWalker) walkValue(node *TypeNode) error {
	if size, ok := fixedSizes[node.Type]; ok {
		_, err := w.r.readBytes(size)
		return err
	}
	switch node.Type {
	case "string":
		if isNonCharArrayNode(node) {
			return w.walkArray(node.Children[0])
		}
		return w.walkString()
	case "TypelessData":
		size, err := w.r.readInt32()
		if err != nil {
			return err
		}
		_, err = w.r.readBytes(int(size))
		return err
	case "Array":
		return w.walkArray(node)
	}
	if len(node.Children) == 1 && node.Children[0].Name == "Array" {
		return w.walkArray(node.Children[0])
	}
	for _, c := range node.Children {
		if err := w.walk(c, true); err != nil {
			return err
		}
	}
	return nil
}

func (w *stringWalker) walkString() error {
	start := w.r.pos
	length, err := w.r.readInt32()
	if err != nil {
		return err
	}
	if length < 0 {
		return errInexactTree
	}
	b, err := w.r.readBytes(int(length))
	if err != nil {
		return err
	}
	w.r.align(4)
	if length > 0 && utf8.Valid(b) {
		w.out = append(w.out, textSpan{
			path:  string(w.path),
			field: string(w.field),
			start: start,
			end:   w.r.pos,
			value: string(b),
		})
	}
	return nil
}

func (w *stringWalker) walkArray(arr *TypeNode) error {
	if len(arr.Children) < 2 {
		return errInexactTree
	}
	count, err := w.r.readInt32()
	if err != nil {
		return err
	}
	if count < 0 || int(count) > w.r.remaining() {
		return errInexactTree
	}
	elem := arr.Children[1]
	if size, ok := fixedSizes[elem.Type]; ok && elem.MetaFlag&kAlignBytes == 0 {
		if _, err := w.r.readBytes(int(count) * size); err != nil {
			return err
		}
		if arr.MetaFlag&kAlignBytes != 0 {
			w.r.align(4)
		}
		return nil
	}
	pathLen, fieldLen := len(w.path), len(w.field)
	w.field = append(w.field, "[]"...)
	for i := range int(count) {
		before := w.r.pos
		w.path = append(w.path[:pathLen], '[')
		w.path = strconv.AppendInt(w.path, int64(i), 10)
		w.path = append(w.path, ']')
		if err := w.walk(elem, false); err != nil {
			return err
		}
		if w.r.pos == before {
			return errInexactTree // elemento sem bytes: a contagem não é de um array
		}
	}
	w.path, w.field = w.path[:pathLen], w.field[:fieldLen]
	if arr.MetaFlag&kAlignBytes != 0 {
		w.r.align(4)
	}
	return nil
}

// replaceStrings troca, nos bytes de um objeto, os textos cujo caminho está em
// translations. Cada texto ocupa um múltiplo de quatro bytes a partir do fim dele, e
// por isso o alinhamento do que vem depois não muda.
func replaceStrings(raw []byte, spans []textSpan, translations map[string]string, littleEndian bool) ([]byte, bool) {
	bo := byteOrder(littleEndian)
	var buf bytes.Buffer
	last := 0
	changed := false
	for _, sp := range spans {
		tr, ok := translations[sp.path]
		// Um texto que acaba fora do alinhamento é o último de um objeto cortado.
		if !ok || tr == sp.value || sp.end%4 != 0 {
			continue
		}
		buf.Write(raw[last:sp.start])
		_ = binary.Write(&buf, bo, int32(len(tr)))
		buf.WriteString(tr)
		for pad := (4 - (sp.start+4+len(tr))%4) % 4; pad > 0; pad-- {
			buf.WriteByte(0)
		}
		last = sp.end
		changed = true
	}
	if !changed {
		return raw, false
	}
	buf.Write(raw[last:])
	return buf.Bytes(), true
}
