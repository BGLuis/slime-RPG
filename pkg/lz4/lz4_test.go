package lz4

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func TestDecompressBlockRefusesImpossibleSizes(t *testing.T) {
	block := CompressBlock([]byte("a short block"))
	for _, size := range []int{-1, maxRatio*len(block) + 1, math.MaxInt} {
		if _, err := DecompressBlock(block, size, true); !errors.Is(err, ErrCorrupt) {
			t.Errorf("tamanho %d: %v, esperava ErrCorrupt", size, err)
		}
	}
}

// Dados repetidos chegam perto da compressão máxima do formato e são válidos.
func TestDecompressBlockAcceptsHighlyCompressedData(t *testing.T) {
	data := make([]byte, 1<<20)
	block := CompressBlock(data)
	if ratio := len(data) / len(block); ratio < 250 {
		t.Fatalf("o bloco de teste comprime só %d vezes", ratio)
	}
	got, err := DecompressBlock(block, len(data), true)
	if err != nil || !bytes.Equal(got, data) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
}
