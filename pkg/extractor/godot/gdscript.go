package godot

import (
	"encoding/binary"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Formato do GDScript compilado: modules/gdscript/gdscript_tokenizer_buffer.cpp
// e core/io/marshalls.cpp (decode_variant) do Godot 4.7.
const (
	gdscMagic             = "GDSC"
	gdscVersion           = 101
	variantNil            = 0
	variantBool           = 1
	variantInt            = 2
	variantFloat          = 3
	variantString         = 4
	variantStringName     = 21
	variantNodePath       = 22
	variantHeaderTypeMask = 0xFF
	variantFlag64         = 1 << 16
)

var errUnknownConstant = errors.New("unsupported constant type in GDScript buffer")

var (
	zstdOnce    sync.Once
	zstdDecoder *zstd.Decoder
	zstdEncoder *zstd.Encoder
	zstdErr     error
)

func zstdCodec() error {
	zstdOnce.Do(func() {
		if zstdDecoder, zstdErr = zstd.NewReader(nil); zstdErr == nil {
			zstdEncoder, zstdErr = zstd.NewWriter(nil)
		}
	})
	return zstdErr
}

// ScriptStrings devolve os literais de texto de um script do Godot: as
// constantes String e StringName de um .gdc ou as strings entre aspas de um .gd.
func ScriptStrings(name string, data []byte) ([]string, error) {
	if strings.EqualFold(path.Ext(name), ".gd") {
		return sourceStrings(string(data)), nil
	}
	sc, err := parseScript(data)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range sc.constants {
		if c.kind == variantString || c.kind == variantStringName {
			out = append(out, c.text)
		}
	}
	return out, nil
}

// compiledScript é um .gdc decodificado. Só a tabela de constantes é
// interpretada: os identificadores antes dela e os mapas de linha e os tokens
// depois dela são copiados como estão, porque os tokens referem as constantes
// pelo índice, não pela posição.
type compiledScript struct {
	compressed bool
	head       []byte // contagens e identificadores
	constants  []constant
	tail       []byte // mapas de linha e coluna, tokens
}

type constant struct {
	kind uint32
	raw  []byte // Variant codificado, cabeçalho incluído
	text string // valor das constantes String e StringName
}

func parseScript(data []byte) (*compiledScript, error) {
	le := binary.LittleEndian
	if len(data) < 12 || string(data[:4]) != gdscMagic {
		return nil, errors.New("not a compiled GDScript")
	}
	if v := le.Uint32(data[4:]); v != gdscVersion {
		return nil, fmt.Errorf("GDScript tokenizer version %d (supported: %d)", v, gdscVersion)
	}
	sc := &compiledScript{}
	contents := data[12:]
	if size := le.Uint32(data[8:]); size != 0 {
		if err := zstdCodec(); err != nil {
			return nil, err
		}
		var err error
		if contents, err = zstdDecoder.DecodeAll(contents, make([]byte, 0, size)); err != nil {
			return nil, err
		}
		if len(contents) != int(size) {
			return nil, errors.New("GDScript buffer size mismatch")
		}
		sc.compressed = true
	}

	r := &reader{b: contents}
	identifiers, constants := r.u32(), r.u32()
	r.skip(8) // token_line_count, token_count
	for range identifiers {
		r.skip(int(r.u32()) * 4) // UTF-32 com XOR 0xb6
	}
	if r.err != nil {
		return nil, r.err
	}
	sc.head = contents[:len(contents)-len(r.b)]
	for range constants {
		before := r.b
		c := constant{kind: r.u32() & variantHeaderTypeMask}
		header := le.Uint32(before)
		switch c.kind {
		case variantNil:
		case variantBool:
			r.skip(4)
		case variantInt, variantFloat:
			if header&variantFlag64 != 0 {
				r.skip(8)
			} else {
				r.skip(4)
			}
		case variantString, variantStringName:
			c.text = r.str()
		case variantNodePath:
			names := r.u32()
			if names&0x80000000 == 0 {
				return nil, errUnknownConstant
			}
			subnames, flags := r.u32(), r.u32()
			if flags&2 != 0 {
				subnames++
			}
			for range names&0x7FFFFFFF + subnames {
				r.str()
			}
		default:
			return nil, fmt.Errorf("%w: %d", errUnknownConstant, c.kind)
		}
		if r.err != nil {
			return nil, r.err
		}
		c.raw = before[:len(before)-len(r.b)]
		sc.constants = append(sc.constants, c)
	}
	sc.tail = r.b
	return sc, nil
}

// encode grava o script com o texto das constantes String trocado por
// replace (índice da constante -> texto), comprimido como o original.
func (sc *compiledScript) encode(replace map[int]string) ([]byte, error) {
	le := binary.LittleEndian
	body := append([]byte(nil), sc.head...)
	for i, c := range sc.constants {
		text, ok := replace[i]
		if !ok || c.kind != variantString {
			body = append(body, c.raw...)
			continue
		}
		body = le.AppendUint32(body, variantString)
		body = le.AppendUint32(body, uint32(len(text)))
		body = append(body, text...)
		body = append(body, make([]byte, (4-len(text)%4)%4)...)
	}
	body = append(body, sc.tail...)

	out := []byte(gdscMagic)
	out = le.AppendUint32(out, gdscVersion)
	if !sc.compressed {
		out = le.AppendUint32(out, 0)
		return append(out, body...), nil
	}
	if err := zstdCodec(); err != nil {
		return nil, err
	}
	out = le.AppendUint32(out, uint32(len(body)))
	return zstdEncoder.EncodeAll(body, out), nil
}

// sourceLiteralRE casa as strings de uma linha do GDScript em texto, com aspas
// simples ou duplas e os prefixos & (StringName) e ^ (NodePath).
var sourceLiteralRE = regexp.MustCompile(`"((?:[^"\\\n]|\\.)*)"|'((?:[^'\\\n]|\\.)*)'`)

func sourceStrings(src string) []string {
	var out []string
	for _, m := range sourceLiteralRE.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1]+m[2])
	}
	return out
}

type reader struct {
	b   []byte
	err error
}

func (r *reader) skip(n int) {
	if r.err != nil {
		return
	}
	if n < 0 || n > len(r.b) {
		r.err = errors.New("truncated GDScript buffer")
		return
	}
	r.b = r.b[n:]
}

func (r *reader) u32() uint32 {
	if r.err != nil || len(r.b) < 4 {
		r.err = errors.New("truncated GDScript buffer")
		return 0
	}
	v := binary.LittleEndian.Uint32(r.b)
	r.b = r.b[4:]
	return v
}

func (r *reader) str() string {
	n := int(r.u32())
	if r.err != nil || n < 0 || n > len(r.b) {
		r.err = errors.New("truncated GDScript buffer")
		return ""
	}
	s := string(r.b[:n])
	r.skip(n + (4-n%4)%4)
	return s
}
