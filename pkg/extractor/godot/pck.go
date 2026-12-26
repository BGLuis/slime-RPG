// Package godot lê e regrava os pacotes .pck do Godot 4 e traduz os arquivos
// JSON de dados que os jogos guardam dentro deles.
package godot

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
)

// Formato do pacote: core/io/file_access_pack.{h,cpp} e core/io/pck_packer.cpp
// do Godot 4.7.
const (
	packMagic = 0x43504447 // "GDPC"

	packFormatV3 = 3
	packFormatV4 = 4

	packDirEncrypted  = 1 << 0
	packRelFilebase   = 1 << 1
	packSparseBundle  = 1 << 2
	fileEncrypted     = 1 << 0
	fileRemoval       = 1 << 1
	fileDelta         = 1 << 2
	headerFixedLength = 40 // magic, versão, major, minor, patch, flags, file_base, dir_offset
	dirOffsetField    = 32
	packAlignment     = 32 // padrão do PCKPacker e do exportador
)

var (
	ErrNotPack     = errors.New("not a Godot PCK file")
	ErrUnsupported = i18n.NewError("err_godot_pck")
	ErrEncrypted   = errors.New("encrypted Godot PCK entry")
)

// Entry é um arquivo do pacote.
type Entry struct {
	Path   string // sem o prefixo res://
	offset uint64 // relativo a fileBase
	Size   uint64
	md5    [16]byte
	flags  uint32
}

// Encrypted indica uma entrada que o slime não sabe ler.
func (e *Entry) Encrypted() bool { return e.flags&(fileEncrypted|fileDelta) != 0 }

// Pack é um .pck do Godot 4 (formato v3 ou v4) aberto para leitura.
type Pack struct {
	f         *os.File
	path      string
	header    []byte // do início do arquivo até o fim do cabeçalho fixo
	fileBase  uint64
	dirOffset uint64
	Entries   []*Entry // arquivos legíveis, sem as marcas de remoção
	all       []*Entry // ordem original do diretório, regravada como está
	byPath    map[string]*Entry
}

// IsPack indica se o arquivo começa com a assinatura de um .pck.
func IsPack(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return false
	}
	return binary.LittleEndian.Uint32(magic[:]) == packMagic
}

// OpenPack abre um .pck avulso (não embutido no executável). Pacotes com o
// diretório criptografado ou em sparse bundle não são aceitos: o slime não
// saberia regravá-los.
func OpenPack(path string) (*Pack, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	p, err := readPack(f)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	p.path = path
	return p, nil
}

func readPack(f *os.File) (*Pack, error) {
	head := make([]byte, headerFixedLength)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, ErrNotPack
	}
	le := binary.LittleEndian
	if le.Uint32(head) != packMagic {
		return nil, ErrNotPack
	}
	version := le.Uint32(head[4:])
	if version != packFormatV3 && version != packFormatV4 {
		return nil, fmt.Errorf("%w: format version %d", ErrUnsupported, version)
	}
	flags := le.Uint32(head[20:])
	if flags&(packDirEncrypted|packSparseBundle) != 0 {
		return nil, fmt.Errorf("%w: encrypted directory or sparse bundle (flags %#x)", ErrUnsupported, flags)
	}
	p := &Pack{
		f:         f,
		header:    head,
		fileBase:  le.Uint64(head[24:]),
		dirOffset: le.Uint64(head[dirOffsetField:]),
		byPath:    map[string]*Entry{},
	}

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if p.dirOffset >= uint64(info.Size()) {
		return nil, fmt.Errorf("%w: directory offset past end of file", ErrNotPack)
	}
	dir := make([]byte, uint64(info.Size())-p.dirOffset)
	if _, err := f.ReadAt(dir, int64(p.dirOffset)); err != nil {
		return nil, err
	}
	r := bytes.NewReader(dir)
	var count uint32
	if err := binary.Read(r, le, &count); err != nil {
		return nil, err
	}
	for range count {
		var pathLen uint32
		if err := binary.Read(r, le, &pathLen); err != nil {
			return nil, fmt.Errorf("truncated directory: %w", err)
		}
		if int64(pathLen) > int64(r.Len()) {
			return nil, errors.New("truncated directory: path too long")
		}
		name := make([]byte, pathLen)
		_, _ = r.Read(name)
		e := &Entry{Path: strings.TrimPrefix(string(bytes.TrimRight(name, "\x00")), "res://")}
		if err := binary.Read(r, le, &e.offset); err != nil {
			return nil, fmt.Errorf("truncated directory: %w", err)
		}
		if err := binary.Read(r, le, &e.Size); err != nil {
			return nil, fmt.Errorf("truncated directory: %w", err)
		}
		if _, err := io.ReadFull(r, e.md5[:]); err != nil {
			return nil, fmt.Errorf("truncated directory: %w", err)
		}
		if err := binary.Read(r, le, &e.flags); err != nil {
			return nil, fmt.Errorf("truncated directory: %w", err)
		}
		p.all = append(p.all, e)
		if e.flags&fileRemoval != 0 {
			continue
		}
		if p.fileBase+e.offset+e.Size > uint64(info.Size()) {
			return nil, fmt.Errorf("entry %s lies past end of file", e.Path)
		}
		p.Entries = append(p.Entries, e)
		p.byPath[e.Path] = e
	}
	// Um pacote embutido num executável termina com um rodapé depois do
	// diretório; regravar só o diretório o perderia.
	if r.Len() != 0 {
		return nil, fmt.Errorf("%w: %d bytes after the directory", ErrUnsupported, r.Len())
	}
	return p, nil
}

// Close fecha o arquivo.
func (p *Pack) Close() error { return p.f.Close() }

// Path é o caminho do .pck no disco.
func (p *Pack) Path() string { return p.path }

// Lookup devolve a entrada de um caminho (sem res://).
func (p *Pack) Lookup(path string) (*Entry, bool) {
	e, ok := p.byPath[path]
	return e, ok
}

// Read devolve o conteúdo de uma entrada.
func (p *Pack) Read(e *Entry) ([]byte, error) {
	if e.Encrypted() {
		return nil, fmt.Errorf("%w: %s", ErrEncrypted, e.Path)
	}
	data := make([]byte, e.Size)
	if _, err := p.f.ReadAt(data, int64(p.fileBase+e.offset)); err != nil {
		return nil, err
	}
	return data, nil
}

// Rewrite grava em w o pacote com o conteúdo de replace (caminho -> dados) no
// lugar das entradas correspondentes. Os dados originais são copiados como
// estão, os novos vão depois deles e o diretório é gravado por último, como faz
// o PCKPacker: as entradas não alteradas mantêm seus offsets e o pacote de
// centenas de megabytes não precisa ser reorganizado. Os bytes antigos das
// entradas substituídas ficam no arquivo sem referência.
func (p *Pack) Rewrite(w io.Writer, replace map[string][]byte) error {
	for path := range replace {
		e, ok := p.byPath[path]
		if !ok {
			return fmt.Errorf("%s is not in the pack", path)
		}
		if e.Encrypted() {
			return fmt.Errorf("%w: %s", ErrEncrypted, path)
		}
	}

	paths := make([]string, 0, len(replace))
	for path := range replace {
		paths = append(paths, path)
	}
	slices.Sort(paths)

	type placed struct {
		offset uint64
		md5    [16]byte
	}
	moved := make(map[string]placed, len(paths))
	pos := align(p.dirOffset)
	for _, path := range paths {
		moved[path] = placed{offset: pos - p.fileBase, md5: md5.Sum(replace[path])}
		pos = align(pos + uint64(len(replace[path])))
	}
	newDirOffset := pos

	le := binary.LittleEndian
	header := slices.Clone(p.header)
	le.PutUint64(header[dirOffsetField:], newDirOffset)
	if _, err := w.Write(header); err != nil {
		return err
	}
	if _, err := io.Copy(w, io.NewSectionReader(p.f, headerFixedLength, int64(p.dirOffset)-headerFixedLength)); err != nil {
		return err
	}
	written := p.dirOffset
	pad := func(to uint64) error {
		if to > written {
			if _, err := w.Write(make([]byte, to-written)); err != nil {
				return err
			}
			written = to
		}
		return nil
	}
	for _, path := range paths {
		if err := pad(p.fileBase + moved[path].offset); err != nil {
			return err
		}
		n, err := w.Write(replace[path])
		if err != nil {
			return err
		}
		written += uint64(n)
	}
	if err := pad(newDirOffset); err != nil {
		return err
	}

	var dir bytes.Buffer
	_ = binary.Write(&dir, le, uint32(len(p.all)))
	for _, e := range p.all {
		offset, size, sum := e.offset, e.Size, e.md5
		if m, ok := moved[e.Path]; ok && p.byPath[e.Path] == e {
			offset, size, sum = m.offset, uint64(len(replace[e.Path])), m.md5
		}
		name := []byte(e.Path)
		name = append(name, make([]byte, (4-len(name)%4)%4)...)
		_ = binary.Write(&dir, le, uint32(len(name)))
		dir.Write(name)
		_ = binary.Write(&dir, le, offset)
		_ = binary.Write(&dir, le, size)
		dir.Write(sum[:])
		_ = binary.Write(&dir, le, e.flags)
	}
	_, err := w.Write(dir.Bytes())
	return err
}

func align(n uint64) uint64 {
	if rest := n % packAlignment; rest != 0 {
		return n + packAlignment - rest
	}
	return n
}
