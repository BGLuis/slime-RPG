package dxa

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
)

// Rewritable indica se Rewrite sabe regravar este contêiner. Só os do editor
// Pro 3.5: é o único formato em que o resultado foi aceito pelo motor do jogo.
func (a *Archive) Rewritable() bool { return a.cryptVersion >= 0x3FC }

// Rewrite grava em w uma cópia do contêiner com o conteúdo dos arquivos de
// replace (indexado por Entry.Path) trocado. Os demais arquivos são copiados
// como estão gravados, e as tabelas mudam só nos endereços e tamanhos.
func (a *Archive) Rewrite(w io.Writer, replace map[string][]byte) error {
	if !a.Rewritable() {
		return fmt.Errorf("%w: rewriting encryption version %#x", ErrUnsupported, a.cryptVersion)
	}

	fileTable := bytes.Clone(a.fileTable)
	encoded := make([][]byte, len(a.Entries))
	sizes := make([]uint64, len(a.Entries))
	var dataLen uint64
	for i, e := range a.Entries {
		record := fileTable[e.tableOff:]
		sizes[i] = a.storedSize(e)
		if data, ok := replace[e.Path]; ok {
			original, err := a.read(e)
			if err != nil {
				return err
			}
			if bytes.HasPrefix(original, unpackNotice) {
				data = append(bytes.Clone(unpackNotice), data...)
			}
			stored, huffSize := a.encode(data)
			encoded[i], sizes[i] = stored, uint64(len(stored))
			binary.LittleEndian.PutUint64(record[48:], uint64(len(data)))
			binary.LittleEndian.PutUint64(record[56:], none)
			binary.LittleEndian.PutUint64(record[64:], huffSize)
		}
		binary.LittleEndian.PutUint64(record[40:], dataLen)
		dataLen = align4(dataLen + sizes[i])
	}

	tables := huffmanEncode(lzEncode(append(append(bytes.Clone(a.nameTable), fileTable...), a.dirTable...)))
	a.pass2.xor(tables, 0)

	head := make([]byte, headerSize)
	if _, err := a.f.ReadAt(head, 0); err != nil {
		return err
	}
	scrambleHeader(head, a.pwd, a.cryptVersion)
	oldTables := a.head.nameTableStart
	newTables := a.head.dataStart + dataLen
	for _, off := range []int{16, 24, 32} {
		// Os endereços das tabelas de arquivos e de diretórios costumam ser
		// relativos à de nomes; os absolutos acompanham o deslocamento dela.
		if v := binary.LittleEndian.Uint64(head[off:]); v >= oldTables {
			binary.LittleEndian.PutUint64(head[off:], v-oldTables+newTables)
		}
	}
	scrambleHeader(head, a.pwd, a.cryptVersion)

	size := int64(newTables) + int64(len(tables))
	seal := a.sealer(size, int64(newTables), len(tables))
	if _, err := w.Write(head); err != nil {
		return err
	}
	pos := int64(a.head.dataStart)
	write := func(b []byte) error {
		seal(b, pos)
		pos += int64(len(b))
		_, err := w.Write(b)
		return err
	}
	for i, e := range a.Entries {
		stored := encoded[i]
		if stored == nil && sizes[i] > 0 {
			var err error
			if stored, err = a.readAt(int64(e.dataStart), int(sizes[i])); err != nil {
				return err
			}
		}
		if err := write(stored); err != nil {
			return err
		}
		if err := write(make([]byte, align4(sizes[i])-sizes[i])); err != nil {
			return err
		}
	}
	return write(tables)
}

func align4(n uint64) uint64 { return (n + 3) &^ 3 }

// storedSize é quanto a entrada ocupa no contêiner.
func (a *Archive) storedSize(e *Entry) uint64 {
	switch {
	case e.huffman:
		stored := e.dataSize
		if e.compressed {
			stored = e.pressSize
		}
		if kb := uint64(a.head.huffmanEncodeKB) * 1024; a.head.huffmanEncodeKB != 0xFF && stored > kb*2 {
			return e.huffSize + stored - kb*2
		}
		return e.huffSize
	case e.compressed:
		return e.pressSize
	}
	return e.dataSize
}

// encode devolve data como o editor Pro grava os arquivos de dados: sem LZ, com
// Huffman no arquivo inteiro ou, nos maiores, só nas duas pontas. O resultado já
// está cifrado com a chave dos dados.
func (a *Archive) encode(data []byte) (stored []byte, huffSize uint64) {
	if len(data) == 0 {
		return nil, none
	}
	n := len(data)
	var middle []byte
	ends := data
	if kb := int(a.head.huffmanEncodeKB) * 1024; a.head.huffmanEncodeKB != 0xFF && n > kb*2 {
		ends = append(bytes.Clone(data[:kb]), data[n-kb:]...)
		middle = bytes.Clone(data[kb : n-kb])
	}
	huff := huffmanEncode(ends)
	a.pass2.xor(huff, n)
	a.pass2.xor(middle, n+len(huff))
	return append(huff, middle...), uint64(len(huff))
}

// sealer devolve a função que aplica a um trecho, pela posição dele no arquivo
// final, as camadas que readAt desfaz: o AES do início e das tabelas e o XOR do
// arquivo inteiro. Todas são XOR, então cifrar é aplicar os mesmos fluxos.
func (a *Archive) sealer(size, tablesStart int64, tablesLen int) func(b []byte, off int64) {
	body := int64(0x400)
	if isV35(a.cryptVersion) {
		body = v35BodySize(size, a.pwd, a.proKey, a.cryptVersion)
	}
	aes := newAESCTR(a.pwd, a.proKey, a.cryptVersion)
	first, second := make([]byte, body), make([]byte, tablesLen)
	aes.xor(first)
	aes.xor(second)

	stream := func(b []byte, off int64, key []byte, start int64) {
		lo, hi := max(off, start), min(off+int64(len(b)), start+int64(len(key)))
		for i := lo; i < hi; i++ {
			b[i-off] ^= key[i-start]
		}
	}
	return func(b []byte, off int64) {
		stream(b, off, first, headerSize)
		stream(b, off, second, tablesStart)
		if lo, hi := max(off, headerSize), min(off+int64(len(b)), size-headerSize); hi > lo {
			a.pass1.xor(b[lo-off:hi-off], int(lo))
		}
	}
}
