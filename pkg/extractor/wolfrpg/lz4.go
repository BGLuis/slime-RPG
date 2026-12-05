package wolfrpg

import (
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

// CompressLZ4 compacta um buffer em formato de bloco LZ4 para Wolf RPG Pro / 3.x.
func CompressLZ4(src []byte) []byte {
	return lz4.CompressBlock(src)
}
