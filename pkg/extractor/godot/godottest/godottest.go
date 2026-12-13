// Package godottest monta pacotes .pck do Godot 4 para os testes.
package godottest

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"slices"
)

// File é uma entrada do pacote. Flags 2 marca uma remoção (PACK_FILE_REMOVAL).
type File struct {
	Path  string
	Data  []byte
	Flags uint32
}

// Pack monta um .pck no formato v4 do Godot 4.7, como o PCKPacker: cabeçalho,
// arquivos alinhados em 32 bytes e o diretório no fim.
func Pack(packFlags uint32, files ...File) []byte {
	le := binary.LittleEndian
	var b bytes.Buffer
	for _, v := range []uint32{0x43504447, 4, 4, 7, 0, packFlags | 2} {
		_ = binary.Write(&b, le, v)
	}
	_ = binary.Write(&b, le, uint64(0)) // file_base
	_ = binary.Write(&b, le, uint64(0)) // dir_offset
	b.Write(make([]byte, 16*4))
	pad := func() { b.Write(make([]byte, (32-b.Len()%32)%32)) }
	pad()
	fileBase := uint64(b.Len())

	offsets := make([]uint64, len(files))
	for i, f := range files {
		offsets[i] = uint64(b.Len()) - fileBase
		b.Write(f.Data)
		pad()
	}
	dirOffset := uint64(b.Len())
	_ = binary.Write(&b, le, uint32(len(files)))
	for i, f := range files {
		name := []byte(f.Path)
		name = append(name, make([]byte, (4-len(name)%4)%4)...)
		_ = binary.Write(&b, le, uint32(len(name)))
		b.Write(name)
		_ = binary.Write(&b, le, offsets[i])
		_ = binary.Write(&b, le, uint64(len(f.Data)))
		sum := md5.Sum(f.Data)
		b.Write(sum[:])
		_ = binary.Write(&b, le, f.Flags)
	}

	out := slices.Clone(b.Bytes())
	le.PutUint64(out[24:], fileBase)
	le.PutUint64(out[32:], dirOffset)
	return out
}

// Script monta um GDScript compilado (tokenizador v101, sem compressão) cuja
// tabela de constantes tem as strings dadas, sem identificadores nem tokens.
func Script(constants ...string) []byte {
	le := binary.LittleEndian
	b := []byte("GDSC")
	for _, v := range []uint32{101, 0, 0, uint32(len(constants)), 0, 0} {
		b = le.AppendUint32(b, v)
	}
	for _, s := range constants {
		b = le.AppendUint32(b, 4) // Variant::STRING
		b = le.AppendUint32(b, uint32(len(s)))
		b = append(b, s...)
		b = append(b, make([]byte, (4-len(s)%4)%4)...)
	}
	return b
}
