package unitytest

import (
	"encoding/binary"
	"fmt"
	"slices"
)

const unityVersion = "6000.2.7f2"

// ClassIDs da Unity usados pelo jogo sintético.
const (
	ClassGameObject    = 1
	ClassTransform     = 4
	ClassTextAsset     = 49
	ClassMonoBehaviour = 114
	ClassMonoScript    = 115
)

// PPtr aponta para um objeto: FileID 0 é o próprio arquivo e N é o N-ésimo externo.
type PPtr struct {
	FileID int32
	PathID int64
}

// AssetObject é um objeto de um SerializedFile. Tree é opcional: sem ela, quem lê precisa das DLLs.
type AssetObject struct {
	PathID  int64
	ClassID int32
	Tree    *Node
	Data    []byte
}

// Node é um nó da árvore de tipos embutida no arquivo.
type Node struct {
	Type, Name string
	Align      bool
	Children   []Node
}

// Items é um vetor serializado: contagem e elementos.
type Items []any

// Fields é um struct ou classe serializável: os campos em sequência.
type Fields []any

// Payload serializa os valores como a Unity faz em um MonoBehaviour: bool e byte ocupam 4 bytes,
// strings têm o tamanho na frente e zeros até múltiplo de 4.
func Payload(values ...any) []byte {
	var b []byte
	for _, v := range values {
		b = appendValue(b, v)
	}
	return b
}

func appendValue(b []byte, value any) []byte {
	le := binary.LittleEndian
	switch v := value.(type) {
	case string:
		b = le.AppendUint32(b, uint32(len(v)))
		return zeroPad(append(b, v...), 4)
	case Items:
		b = le.AppendUint32(b, uint32(len(v)))
		return appendValue(b, Fields(v))
	case Fields:
		for _, f := range v {
			b = appendValue(b, f)
		}
		return b
	case int:
		return le.AppendUint32(b, uint32(int32(v)))
	}
	out, err := binary.Append(b, le, value)
	if err != nil {
		panic(fmt.Sprintf("unitytest: cannot serialize %T", value))
	}
	return zeroPad(out, 4)
}

// SerializedFile monta um arquivo .assets da versão 22, com um tipo por objeto.
func SerializedFile(externals []string, objects ...AssetObject) []byte {
	const headerSize = 48
	le, be := binary.LittleEndian, binary.BigEndian
	hasTree := slices.ContainsFunc(objects, func(o AssetObject) bool { return o.Tree != nil })

	// O alinhamento do índice conta do início do arquivo; o cabeçalho, com 48 bytes, não o altera.
	meta := append([]byte(unityVersion), 0)
	meta = le.AppendUint32(meta, 19) // StandaloneWindows64
	meta, _ = binary.Append(meta, le, hasTree)
	meta = le.AppendUint32(meta, uint32(len(objects)))
	for _, o := range objects {
		meta = le.AppendUint32(meta, uint32(o.ClassID))
		meta = append(meta, 0)          // IsStripped
		meta = le.AppendUint16(meta, 0) // ScriptTypeIndex
		if o.ClassID == ClassMonoBehaviour {
			meta = append(meta, make([]byte, 16)...) // script_id
		}
		meta = append(meta, make([]byte, 16)...) // old_type_hash
		if hasTree {
			meta = append(meta, typeTree(o.Tree)...)
			meta = le.AppendUint32(meta, 0) // dependências
		}
	}
	var data []byte
	meta = le.AppendUint32(meta, uint32(len(objects)))
	for i, o := range objects {
		data = zeroPad(data, 16)
		meta = zeroPad(meta, 4)
		meta = le.AppendUint64(meta, uint64(o.PathID))
		meta = le.AppendUint64(meta, uint64(len(data)))
		meta = le.AppendUint32(meta, uint32(len(o.Data)))
		meta = le.AppendUint32(meta, uint32(i))
		data = append(data, o.Data...)
	}
	meta = le.AppendUint32(meta, 0) // ScriptTypes
	meta = le.AppendUint32(meta, uint32(len(externals)))
	for _, path := range externals {
		meta = append(meta, make([]byte, 1+16+4)...) // vazio, guid e tipo
		meta = append(append(meta, path...), 0)
	}

	metaSize := len(meta)
	dataOffset := (headerSize + metaSize + 15) &^ 15
	out := make([]byte, headerSize)
	be.PutUint32(out[8:], 22)
	be.PutUint32(out[20:], uint32(metaSize))
	be.PutUint64(out[24:], uint64(dataOffset+len(data)))
	be.PutUint64(out[32:], uint64(dataOffset))
	return append(zeroPad(append(out, meta...), 16), data...)
}

func typeTree(root *Node) []byte {
	le := binary.LittleEndian
	var nodes, names []byte
	count := uint32(0)
	name := func(s string) uint32 {
		off := len(names)
		names = append(append(names, s...), 0)
		return uint32(off)
	}
	var walk func(n Node, level byte)
	walk = func(n Node, level byte) {
		nodes = append(nodes, 1, 0, level, 0)
		nodes = le.AppendUint32(nodes, name(n.Type))
		nodes = le.AppendUint32(nodes, name(n.Name))
		nodes = le.AppendUint32(nodes, 0xFFFFFFFF) // tamanho variável
		nodes = le.AppendUint32(nodes, count)
		metaFlag := uint32(0)
		if n.Align {
			metaFlag = 0x4000
		}
		nodes = le.AppendUint32(nodes, metaFlag)
		nodes = le.AppendUint64(nodes, 0)
		count++
		for _, c := range n.Children {
			walk(c, level+1)
		}
	}
	if root != nil {
		walk(*root, 0)
	}
	out := le.AppendUint32(nil, count)
	out = le.AppendUint32(out, uint32(len(names)))
	return append(append(out, nodes...), names...)
}

// BundleFile é um arquivo dentro de um bundle.
type BundleFile struct {
	Path string
	Data []byte
}

// Bundle monta um UnityFS v8 sem compressão.
func Bundle(files ...BundleFile) []byte {
	be := binary.BigEndian
	var data, dir []byte
	for _, f := range files {
		dir = be.AppendUint64(dir, uint64(len(data)))
		dir = be.AppendUint64(dir, uint64(len(f.Data)))
		dir = be.AppendUint32(dir, 4)
		dir = append(append(dir, f.Path...), 0)
		data = append(data, f.Data...)
	}
	info := make([]byte, 16) // hash dos dados
	info = be.AppendUint32(info, 1)
	info = be.AppendUint32(info, uint32(len(data)))
	info = be.AppendUint32(info, uint32(len(data)))
	info = be.AppendUint16(info, 0)
	info = be.AppendUint32(info, uint32(len(files)))
	info = append(info, dir...)

	out := []byte("UnityFS\x00\x00\x00\x00\x085.x.x\x00" + unityVersion + "\x00")
	sizeAt := len(out)
	out = be.AppendUint64(out, 0)
	out = be.AppendUint32(out, uint32(len(info)))
	out = be.AppendUint32(out, uint32(len(info)))
	out = be.AppendUint32(out, 0x240) // diretório junto do índice, dados alinhados em 16
	out = append(zeroPad(out, 16), info...)
	out = append(zeroPad(out, 16), data...)
	be.PutUint64(out[sizeAt:], uint64(len(out)))
	return out
}
