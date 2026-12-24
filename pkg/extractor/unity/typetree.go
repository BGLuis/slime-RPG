package unity

import (
	"fmt"
	"strings"
)

const kAlignBytes = 0x4000

// TypeNode representa um nó da árvore de tipos serializados de um objeto Unity.
type TypeNode struct {
	Type     string
	Name     string
	ByteSize int32
	MetaFlag int32
	Level    uint8
	Children []*TypeNode
}

// ReadValue lê um valor binário guiado por um TypeNode e retorna mapas, slices e primitivos Go.
func ReadValue(node *TypeNode, r *binReader) (any, error) {
	align := (node.MetaFlag & kAlignBytes) != 0

	var val any
	var err error

	switch node.Type {
	case "SInt8":
		var b byte
		b, err = r.readByte()
		val = int8(b)
	case "UInt8", "char":
		val, err = r.readByte()
	case "bool":
		val, err = r.readBool()
	case "short", "SInt16":
		val, err = r.readInt16()
	case "unsigned short", "UInt16":
		val, err = r.readUint16()
	case "int", "SInt32":
		val, err = r.readInt32()
	case "unsigned int", "UInt32", "Type*":
		val, err = r.readUint32()
	case "long long", "SInt64":
		val, err = r.readInt64()
	case "unsigned long long", "UInt64", "FileSize":
		val, err = r.readUint64()
	case "float":
		val, err = r.readFloat32()
	case "double":
		val, err = r.readFloat64()
	case "string":
		// Se o TypeNode representa List<string>/string[], trata como vetor em vez de string única.
		if isNonCharArrayNode(node) {
			return readVector(node, r)
		}
		val, err = r.readAlignedString()
		if align {
			r.align(4)
		}
		return val, err
	case "TypelessData":
		size, e := r.readInt32()
		if e != nil {
			return nil, e
		}
		b, e := r.readBytes(int(size))
		if e != nil {
			return nil, e
		}
		val = b
	case "Array":
		size, e := r.readInt32()
		if e != nil {
			return nil, e
		}
		if size < 0 || len(node.Children) < 2 {
			return nil, fmt.Errorf("invalid array node %s size=%d", node.Name, size)
		}
		if int(size) > r.remaining() {
			return nil, fmt.Errorf("array %s size=%d exceeds remaining bytes=%d", node.Name, size, r.remaining())
		}
		elemNode := node.Children[1]
		items := make([]any, 0, size)
		for i := int32(0); i < size; i++ {
			posBefore := r.pos
			item, e := ReadValue(elemNode, r)
			if e != nil {
				return nil, e
			}
			if r.pos == posBefore && i == 0 && size > 1024 {
				return nil, fmt.Errorf("zero-byte array element %s with size=%d", elemNode.Type, size)
			}
			items = append(items, item)
		}
		if align {
			r.align(4)
		}
		return items, nil
	default:
		if len(node.Children) == 1 && node.Children[0].Name == "Array" {
			return readVector(node, r)
		}
		m := make(map[string]any, len(node.Children))
		for _, c := range node.Children {
			cv, e := ReadValue(c, r)
			if e != nil {
				return nil, fmt.Errorf("%s.%s: %w", node.Name, c.Name, e)
			}
			m[c.Name] = cv
		}
		val = m
	}

	if err != nil {
		return nil, err
	}
	if align {
		r.align(4)
	}
	return val, nil
}

func isNonCharArrayNode(node *TypeNode) bool {
	if len(node.Children) != 1 || node.Children[0].Name != "Array" {
		return false
	}
	arr := node.Children[0]
	if len(arr.Children) < 2 {
		return false
	}
	return arr.Children[1].Type != "char"
}

func readVector(node *TypeNode, r *binReader) (any, error) {
	arr := node.Children[0]
	v, err := ReadValue(arr, r)
	if err != nil {
		return nil, err
	}
	if (node.MetaFlag & kAlignBytes) != 0 {
		r.align(4)
	}
	return v, nil
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case byte:
		return x != 0
	case int8:
		return x != 0
	case int32:
		return x != 0
	}
	return false
}

func asPPtr(v any) (fileID int32, pathID int64, ok bool) {
	m := asMap(v)
	if m == nil {
		return 0, 0, false
	}
	f, fok := toInt32(m["m_FileID"])
	p, pok := toInt64(m["m_PathID"])
	return f, p, fok && pok
}

func toInt32(v any) (int32, bool) {
	switch x := v.(type) {
	case int32:
		return x, true
	case uint32:
		return int32(x), true
	case int:
		return int32(x), true
	}
	return 0, false
}

func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case uint64:
		return int64(x), true
	case int32:
		return int64(x), true
	case int:
		return int64(x), true
	}
	return 0, false
}

func fullClassName(ns, cls string) string {
	ns = strings.TrimSpace(ns)
	cls = strings.TrimSpace(cls)
	if ns == "" {
		return cls
	}
	return ns + "." + cls
}
