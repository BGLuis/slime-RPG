package wolfrpg

import (
	"encoding/binary"
	"errors"

	"github.com/BGLuis/slime-rpg/pkg/lz4"
)

var (
	ErrLZ4Corrupt = errors.New("lz4 data corrupt")
)

// DecompressLZ4 descompacta um bloco LZ4 utilizado pelo Wolf RPG Pro / 3.x.
func DecompressLZ4(src []byte, uncompressedSize int) ([]byte, error) {
	out, err := lz4.DecompressBlock(src, uncompressedSize, false)
	if errors.Is(err, lz4.ErrCorrupt) {
		return nil, ErrLZ4Corrupt
	}
	return out, err
}

// unpackBody lê o bloco em que o WOLF RPG 3.5 guarda o corpo de um arquivo de
// dados: tamanho original, tamanho comprimido e os dados em LZ4.
func unpackBody(packed []byte) ([]byte, error) {
	if len(packed) < 8 {
		return nil, ErrLZ4Corrupt
	}
	size, stored := binary.LittleEndian.Uint32(packed), binary.LittleEndian.Uint32(packed[4:])
	if uint64(stored) > uint64(len(packed)-8) {
		return nil, ErrLZ4Corrupt
	}
	return DecompressLZ4(packed[8:8+stored], int(size))
}

func packBody(body []byte) []byte {
	packed := CompressLZ4(body)
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(body)))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(packed)))
	return append(out, packed...)
}

// CompressLZ4 compacta um buffer em formato de bloco LZ4 para Wolf RPG Pro / 3.x.
func CompressLZ4(src []byte) []byte {
	return lz4.CompressBlock(src)
}
