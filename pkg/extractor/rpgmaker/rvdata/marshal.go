package rvdata

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
)

const (
	TypeNil        = '0'
	TypeTrue       = 'T'
	TypeFalse      = 'F'
	TypeFixnum     = 'i'
	TypeFloat      = 'f'
	TypeString     = '"'
	TypeSymbol     = ':'
	TypeSymlink    = ';'
	TypeArray      = '['
	TypeHash       = '{'
	TypeObject     = 'o'
	TypeUserDef    = 'u'
	TypeUsrMarshal = 'U'
	TypeIVAR       = 'I'
	TypeLink       = '@'
)

var (
	ErrInvalidMarshalMagic = errors.New("invalid ruby marshal magic version (expected 0x04, 0x08)")
	ErrUnsupportedToken    = errors.New("unsupported ruby marshal token")
	ErrInvalidLink         = errors.New("invalid object link index")
	ErrInvalidSymlink      = errors.New("invalid symlink index")
	ErrInvalidCount        = errors.New("count is negative or larger than the bytes left")
	ErrInvalidHashKey      = errors.New("unsupported hash key")
	ErrTooDeep             = errors.New("ruby marshal data is nested too deeply")
)

// maxDepth fica muito acima do aninhamento dos arquivos do RPG Maker. O estouro
// de pilha, como a falta de memória, encerra o processo em vez de virar erro.
const maxDepth = 1000

// RubySymbol representa um identificador Ruby :symbol.
type RubySymbol struct {
	Name string
}

func (s RubySymbol) String() string {
	return ":" + s.Name
}

// RubyString representa uma string Ruby com seus atributos IVAR (ex: encoding :E => true).
type RubyString struct {
	Value      string
	RawBytes   []byte
	Attributes map[string]any
	attrOrder  []string
}

// RubyObject representa uma instância de classe Ruby (ex: RPG::Map, RPG::EventCommand).
type RubyObject struct {
	ClassName  string
	Attributes map[string]any
	attrOrder  []string
}

// RubyHash representa um Hash Ruby. A ordem dos pares é dado do jogo: o Ruby
// percorre um Hash na ordem de inserção, e um map Go não a guarda.
type RubyHash struct {
	Pairs []RubyPair
}

type RubyPair struct {
	Key, Value any
}

// RubyUserDef representa objetos com serialização binária customizada (ex: Table do RGSS).
type RubyUserDef struct {
	ClassName string
	Data      []byte
}

// Reader decodifica fluxos no formato Ruby Marshal 4.8.
type Reader struct {
	r       *bytes.Reader
	objects []any
	symbols []string
	depth   int
	// open são os índices de objects ainda em leitura. Um link para um deles faz
	// um ciclo, que quem percorre o grafo nunca terminaria de visitar.
	open map[int]bool
}

// NewReader inicializa um reader validando o cabeçalho mágico \x04\x08.
func NewReader(data []byte) (*Reader, error) {
	if len(data) < 2 || data[0] != 0x04 || data[1] != 0x08 {
		return nil, ErrInvalidMarshalMagic
	}
	return &Reader{
		r:       bytes.NewReader(data[2:]),
		objects: make([]any, 0),
		symbols: make([]string, 0),
		open:    make(map[int]bool),
	}, nil
}

// Read lê o próximo valor da stream.
func (r *Reader) Read() (any, error) {
	if r.depth >= maxDepth {
		return nil, ErrTooDeep
	}
	r.depth++
	defer func() { r.depth-- }()

	b, err := r.r.ReadByte()
	if err != nil {
		return nil, err
	}

	switch b {
	case TypeNil:
		return nil, nil
	case TypeTrue:
		return true, nil
	case TypeFalse:
		return false, nil
	case TypeFixnum:
		return r.readFixnum()
	case TypeFloat:
		raw, err := r.readBlob()
		if err != nil {
			return nil, err
		}
		f, err := strconv.ParseFloat(string(raw), 64)
		if err != nil {
			return 0.0, nil
		}
		r.objects = append(r.objects, f)
		return f, nil
	case TypeSymbol:
		sym, err := r.readSymbol()
		if err != nil {
			return nil, err
		}
		return sym, nil
	case TypeSymlink:
		idx, err := r.readFixnum()
		if err != nil {
			return nil, err
		}
		if idx < 0 || int(idx) >= len(r.symbols) {
			return nil, fmt.Errorf("%w: %d", ErrInvalidSymlink, idx)
		}
		return RubySymbol{Name: r.symbols[idx]}, nil
	case TypeString:
		raw, err := r.readBlob()
		if err != nil {
			return nil, err
		}
		rs := &RubyString{Value: string(raw), RawBytes: raw}
		r.objects = append(r.objects, rs)
		return rs, nil
	case TypeIVAR:
		// Wrapper para objetos com atributos de instância (especialmente strings com encoding :E)
		next, err := r.r.ReadByte()
		if err != nil {
			return nil, err
		}
		if next == TypeIVAR {
			return nil, fmt.Errorf("%w: repeated %q", ErrUnsupportedToken, next)
		}
		_ = r.r.UnreadByte()
		objIdx := len(r.objects)
		val, err := r.Read()
		if err != nil {
			return nil, err
		}
		isLink := len(r.objects) == objIdx
		_, isObject := val.(*RubyObject)
		if isObject && isLink {
			return nil, fmt.Errorf("%w: instance variables on a link", ErrInvalidLink)
		}
		attrCount, err := r.readCount(minAttributeSize)
		if err != nil {
			return nil, err
		}
		if isObject {
			r.open[objIdx] = true
		}
		// Só o objeto de classe própria entra na tabela do Ruby depois dos ivars.
		_, isUserDef := val.(*RubyUserDef)
		afterIvars := isUserDef && !isLink
		if afterIvars {
			r.objects = r.objects[:len(r.objects)-1]
		}
		attrs := make(map[string]any)
		var order []string
		for range attrCount {
			k, err := r.Read()
			if err != nil {
				return nil, err
			}
			v, err := r.Read()
			if err != nil {
				return nil, err
			}
			var keyName string
			if sym, ok := k.(RubySymbol); ok {
				keyName = sym.Name
			} else {
				keyName = fmt.Sprint(k)
			}
			if _, seen := attrs[keyName]; !seen {
				order = append(order, keyName)
			}
			attrs[keyName] = v
		}
		delete(r.open, objIdx)
		if afterIvars {
			r.objects = append(r.objects, val)
		}

		if rs, ok := val.(*RubyString); ok {
			rs.Attributes = attrs
			rs.attrOrder = order
			if len(attrs) == 1 && attrs["E"] == true {
				if !isLink {
					r.objects[objIdx] = rs.Value
				}
				return rs.Value, nil
			}
			return rs, nil
		}
		if ro, ok := val.(*RubyObject); ok {
			if ro.Attributes == nil {
				ro.Attributes = make(map[string]any)
			}
			for _, k := range order {
				if _, seen := ro.Attributes[k]; !seen {
					ro.attrOrder = append(ro.attrOrder, k)
				}
				ro.Attributes[k] = attrs[k]
			}
			return ro, nil
		}
		return val, nil
	case TypeArray:
		length, err := r.readCount(1)
		if err != nil {
			return nil, err
		}
		arr := make([]any, 0)
		objIdx := len(r.objects)
		r.objects = append(r.objects, arr)
		r.open[objIdx] = true
		for range length {
			elem, err := r.Read()
			if err != nil {
				return nil, err
			}
			arr = append(arr, elem)
		}
		r.objects[objIdx] = arr
		delete(r.open, objIdx)
		return arr, nil
	case TypeHash:
		pairCount, err := r.readCount(2)
		if err != nil {
			return nil, err
		}
		h := &RubyHash{}
		index := make(map[any]int)
		objIdx := len(r.objects)
		r.objects = append(r.objects, h)
		r.open[objIdx] = true
		for range pairCount {
			k, err := r.Read()
			if err != nil {
				return nil, err
			}
			v, err := r.Read()
			if err != nil {
				return nil, err
			}
			switch k.(type) {
			case []any, *RubyHash:
				return nil, fmt.Errorf("%w: %T", ErrInvalidHashKey, k)
			}
			if i, seen := index[k]; seen {
				h.Pairs[i].Value = v
				continue
			}
			index[k] = len(h.Pairs)
			h.Pairs = append(h.Pairs, RubyPair{Key: k, Value: v})
		}
		delete(r.open, objIdx)
		return h, nil
	case TypeObject:
		ro := &RubyObject{Attributes: make(map[string]any)}
		objIdx := len(r.objects)
		r.objects = append(r.objects, ro)
		r.open[objIdx] = true
		className, err := r.readClassName()
		if err != nil {
			return nil, err
		}
		ro.ClassName = className

		attrCount, err := r.readCount(minAttributeSize)
		if err != nil {
			return nil, err
		}
		for range attrCount {
			k, err := r.Read()
			if err != nil {
				return nil, err
			}
			v, err := r.Read()
			if err != nil {
				return nil, err
			}
			var keyName string
			if sym, ok := k.(RubySymbol); ok {
				keyName = sym.Name
			} else {
				keyName = fmt.Sprint(k)
			}
			if _, seen := ro.Attributes[keyName]; !seen {
				ro.attrOrder = append(ro.attrOrder, keyName)
			}
			ro.Attributes[keyName] = v
		}
		delete(r.open, objIdx)
		return ro, nil
	case TypeUserDef:
		className, err := r.readClassName()
		if err != nil {
			return nil, err
		}
		blob, err := r.readBlob()
		if err != nil {
			return nil, err
		}
		ud := &RubyUserDef{
			ClassName: className,
			Data:      blob,
		}
		r.objects = append(r.objects, ud)
		return ud, nil
	case TypeLink:
		linkIdx, err := r.readFixnum()
		if err != nil {
			return nil, err
		}
		if linkIdx < 0 || int(linkIdx) >= len(r.objects) {
			return nil, fmt.Errorf("%w: %d (pool size %d)", ErrInvalidLink, linkIdx, len(r.objects))
		}
		if r.open[int(linkIdx)] {
			return nil, fmt.Errorf("%w: %d links to an enclosing object", ErrInvalidLink, linkIdx)
		}
		return r.objects[linkIdx], nil
	default:
		return nil, fmt.Errorf("%w: %q (0x%02x)", ErrUnsupportedToken, b, b)
	}
}

// readClassName lê o nome da classe, que no formato é sempre um símbolo.
func (r *Reader) readClassName() (string, error) {
	val, err := r.Read()
	if err != nil {
		return "", err
	}
	sym, ok := val.(RubySymbol)
	if !ok {
		return "", fmt.Errorf("%w: class name is a %T", ErrUnsupportedToken, val)
	}
	return sym.Name, nil
}

// minAttributeSize é o tamanho em bytes do menor atributo: o nome como symlink
// (2 bytes) e um valor de um byte.
const minAttributeSize = 3

// readCount lê uma contagem de elementos que ocupam ao menos minSize bytes cada.
// Ela vem com sinal, e num arquivo corrompido pode ser negativa ou pedir mais
// memória do que existe. O espaço dos elementos não é reservado a partir dela:
// listas aninhadas que cabem no arquivo uma a uma não cabem somadas na memória.
func (r *Reader) readCount(minSize int) (int, error) {
	n, err := r.readFixnum()
	if err != nil {
		return 0, err
	}
	if n < 0 || n > int64(r.r.Len()/minSize) {
		return 0, fmt.Errorf("%w: %d", ErrInvalidCount, n)
	}
	return int(n), nil
}

func (r *Reader) readBlob() ([]byte, error) {
	size, err := r.readCount(1)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r.r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func (r *Reader) readSymbol() (RubySymbol, error) {
	raw, err := r.readBlob()
	if err != nil {
		return RubySymbol{}, err
	}
	sym := string(raw)
	r.symbols = append(r.symbols, sym)
	return RubySymbol{Name: sym}, nil
}

func (r *Reader) readFixnum() (int64, error) {
	b, err := r.r.ReadByte()
	if err != nil {
		return 0, err
	}

	sb := int8(b)
	if sb == 0 {
		return 0, nil
	}
	if sb > 4 {
		return int64(sb) - 5, nil
	}
	if sb < -4 {
		return int64(sb) + 5, nil
	}

	lenBytes := int(sb)
	if lenBytes > 0 {
		var res int64
		for i := 0; i < lenBytes; i++ {
			by, err := r.r.ReadByte()
			if err != nil {
				return 0, err
			}
			res |= int64(by) << (i * 8)
		}
		return res, nil
	}

	// lenBytes < 0
	count := -lenBytes
	var res int64 = -1
	for i := 0; i < count; i++ {
		by, err := r.r.ReadByte()
		if err != nil {
			return 0, err
		}
		mask := ^(int64(0xFF) << (i * 8))
		res = (res & mask) | (int64(by) << (i * 8))
	}
	return res, nil
}

// Writer serializa valores em formato Ruby Marshal 4.8.
type Writer struct {
	buf       bytes.Buffer
	objects   []any
	ptrMap    map[uintptr]int
	symbols   []string
	symbolMap map[string]int
}

// NewWriter inicializa um escritor com cabeçalho mágico \x04\x08.
func NewWriter() *Writer {
	w := &Writer{
		objects:   make([]any, 0),
		ptrMap:    make(map[uintptr]int),
		symbols:   make([]string, 0),
		symbolMap: make(map[string]int),
	}
	w.buf.Write([]byte{0x04, 0x08})
	return w
}

// Bytes retorna o buffer completo serializado.
func (w *Writer) Bytes() []byte {
	return w.buf.Bytes()
}

// Write serializa qualquer valor compatível com Ruby.
func (w *Writer) Write(v any) error {
	if v == nil {
		w.buf.WriteByte(TypeNil)
		return nil
	}

	switch val := v.(type) {
	case bool:
		if val {
			w.buf.WriteByte(TypeTrue)
		} else {
			w.buf.WriteByte(TypeFalse)
		}
		return nil
	case int:
		w.buf.WriteByte(TypeFixnum)
		w.writeFixnum(int64(val))
		return nil
	case int32:
		w.buf.WriteByte(TypeFixnum)
		w.writeFixnum(int64(val))
		return nil
	case int64:
		w.buf.WriteByte(TypeFixnum)
		w.writeFixnum(val)
		return nil
	case float64:
		// Float ocupa um índice na tabela de objetos do Ruby (o Reader também o
		// conta); sem isso, todo TYPE_LINK gravado depois aponta para o objeto errado.
		w.objects = append(w.objects, val)
		w.buf.WriteByte(TypeFloat)
		s := strconv.FormatFloat(val, 'g', -1, 64)
		w.writeBlob([]byte(s))
		return nil
	case RubySymbol:
		return w.writeSymbol(val.Name)
	case string:
		// String Go nativa é gravada como TYPE_IVAR + TYPE_STRING com :E => true (UTF-8).
		// Strings iguais continuam objetos distintos: o Reader converte toda string
		// UTF-8 em string Go, e ligá-las por valor faria o Ruby compartilhar (e
		// mutar em conjunto) strings que eram independentes no arquivo original.
		w.objects = append(w.objects, val)

		w.buf.WriteByte(TypeIVAR)
		w.buf.WriteByte(TypeString)
		w.writeBlob([]byte(val))
		w.writeFixnum(1) // 1 atributo
		if err := w.writeSymbol("E"); err != nil {
			return err
		}
		w.buf.WriteByte(TypeTrue)
		return nil
	case *RubyString:
		ptr := reflect.ValueOf(val).Pointer()
		if idx, ok := w.ptrMap[ptr]; ok {
			w.buf.WriteByte(TypeLink)
			w.writeFixnum(int64(idx))
			return nil
		}
		w.ptrMap[ptr] = len(w.objects)
		w.objects = append(w.objects, val)

		payload := val.RawBytes
		if len(payload) == 0 && len(val.Value) > 0 {
			payload = []byte(val.Value)
		}

		if len(val.Attributes) > 0 {
			w.buf.WriteByte(TypeIVAR)
			w.buf.WriteByte(TypeString)
			w.writeBlob(payload)
			return w.writeAttributes(val.Attributes, val.attrOrder)
		}
		w.buf.WriteByte(TypeString)
		w.writeBlob(payload)
		return nil
	case []any:
		// Slices vazios compartilham o mesmo endereço em Go (zerobase): só um slice
		// não vazio identifica um Array Ruby compartilhado.
		ptr := reflect.ValueOf(val).Pointer()
		if len(val) > 0 {
			if idx, ok := w.ptrMap[ptr]; ok {
				w.buf.WriteByte(TypeLink)
				w.writeFixnum(int64(idx))
				return nil
			}
			w.ptrMap[ptr] = len(w.objects)
		}
		w.objects = append(w.objects, val)

		w.buf.WriteByte(TypeArray)
		w.writeFixnum(int64(len(val)))
		for _, elem := range val {
			if err := w.Write(elem); err != nil {
				return err
			}
		}
		return nil
	case *RubyHash:
		ptr := reflect.ValueOf(val).Pointer()
		if idx, ok := w.ptrMap[ptr]; ok {
			w.buf.WriteByte(TypeLink)
			w.writeFixnum(int64(idx))
			return nil
		}
		w.ptrMap[ptr] = len(w.objects)
		w.objects = append(w.objects, val)

		w.buf.WriteByte(TypeHash)
		w.writeFixnum(int64(len(val.Pairs)))
		for _, pair := range val.Pairs {
			if err := w.Write(pair.Key); err != nil {
				return err
			}
			if err := w.Write(pair.Value); err != nil {
				return err
			}
		}
		return nil
	case *RubyObject:
		ptr := reflect.ValueOf(val).Pointer()
		if idx, ok := w.ptrMap[ptr]; ok {
			w.buf.WriteByte(TypeLink)
			w.writeFixnum(int64(idx))
			return nil
		}
		w.ptrMap[ptr] = len(w.objects)
		w.objects = append(w.objects, val)

		w.buf.WriteByte(TypeObject)
		if err := w.writeSymbol(val.ClassName); err != nil {
			return err
		}
		return w.writeAttributes(val.Attributes, val.attrOrder)
	case *RubyUserDef:
		ptr := reflect.ValueOf(val).Pointer()
		if idx, ok := w.ptrMap[ptr]; ok {
			w.buf.WriteByte(TypeLink)
			w.writeFixnum(int64(idx))
			return nil
		}
		w.ptrMap[ptr] = len(w.objects)
		w.objects = append(w.objects, val)

		w.buf.WriteByte(TypeUserDef)
		if err := w.writeSymbol(val.ClassName); err != nil {
			return err
		}
		w.writeBlob(val.Data)
		return nil
	default:
		return fmt.Errorf("unsupported type to marshal: %T", v)
	}
}

// writeAttributes grava os atributos na ordem em que foram lidos. Os que não
// estavam no arquivo vão no fim, ordenados, para a saída ser sempre a mesma.
func (w *Writer) writeAttributes(attrs map[string]any, order []string) error {
	names := make([]string, 0, len(attrs))
	for _, name := range order {
		if _, ok := attrs[name]; ok {
			names = append(names, name)
		}
	}
	if len(names) < len(attrs) {
		for _, name := range sortedKeys(attrs) {
			if !slices.Contains(order, name) {
				names = append(names, name)
			}
		}
	}

	w.writeFixnum(int64(len(names)))
	for _, name := range names {
		if err := w.writeSymbol(name); err != nil {
			return err
		}
		if err := w.Write(attrs[name]); err != nil {
			return err
		}
	}
	return nil
}

func (w *Writer) writeSymbol(name string) error {
	if idx, ok := w.symbolMap[name]; ok {
		w.buf.WriteByte(TypeSymlink)
		w.writeFixnum(int64(idx))
		return nil
	}

	w.symbolMap[name] = len(w.symbols)
	w.symbols = append(w.symbols, name)

	w.buf.WriteByte(TypeSymbol)
	w.writeBlob([]byte(name))
	return nil
}

func (w *Writer) writeBlob(b []byte) {
	w.writeFixnum(int64(len(b)))
	w.buf.Write(b)
}

func (w *Writer) writeFixnum(val int64) {
	if val == 0 {
		w.buf.WriteByte(0)
		return
	}
	if val > 0 && val < 123 {
		w.buf.WriteByte(byte(val + 5))
		return
	}
	if val < 0 && val > -124 {
		w.buf.WriteByte(byte(int8(val - 5)))
		return
	}

	var bytesBuf [4]byte
	binary.LittleEndian.PutUint32(bytesBuf[:], uint32(val))

	if val > 0 {
		lenBytes := 4
		for lenBytes > 1 && bytesBuf[lenBytes-1] == 0 {
			lenBytes--
		}
		w.buf.WriteByte(byte(lenBytes))
		w.buf.Write(bytesBuf[:lenBytes])
	} else {
		lenBytes := 4
		for lenBytes > 1 && bytesBuf[lenBytes-1] == 0xFF {
			lenBytes--
		}
		w.buf.WriteByte(byte(-lenBytes))
		w.buf.Write(bytesBuf[:lenBytes])
	}
}
