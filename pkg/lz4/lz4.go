// Package lz4 fornece compressão e descompressão de blocos LZ4 em Go puro.
package lz4

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// ErrCorrupt indica fluxo LZ4 inválido ou truncado.
var ErrCorrupt = errors.New("lz4 data corrupt")

// MaxRatio é o quanto o formato LZ4 consegue comprimir: cada byte do bloco rende
// no máximo 255 bytes.
const MaxRatio = 255

// DecompressBlock descompacta um bloco LZ4 bruto com tamanho descomprimido esperado.
// Quando strictOffset é true, offsets inválidos retornam ErrCorrupt; caso contrário, encerram o loop.
func DecompressBlock(src []byte, uncompressedSize int, strictOffset bool) ([]byte, error) {
	srcLen := len(src)
	// O tamanho vem do arquivo: um valor corrompido pediria gigabytes, e a falta
	// de memória encerra o processo em vez de virar erro.
	if uncompressedSize < 0 || uncompressedSize > MaxRatio*srcLen {
		return nil, ErrCorrupt
	}
	srcPos := 0
	dst := make([]byte, 0, uncompressedSize)

	for srcPos < srcLen {
		token := src[srcPos]
		srcPos++

		litLen := int(token >> 4)
		if litLen == 15 {
			for srcPos < srcLen {
				s := int(src[srcPos])
				srcPos++
				litLen += s
				if s != 255 {
					break
				}
			}
		}

		if litLen > 0 {
			if srcPos+litLen > srcLen {
				return nil, ErrCorrupt
			}
			dst = append(dst, src[srcPos:srcPos+litLen]...)
			srcPos += litLen
		}

		if srcPos >= srcLen {
			break
		}

		if srcPos+2 > srcLen {
			return nil, ErrCorrupt
		}
		offset := int(binary.LittleEndian.Uint16(src[srcPos : srcPos+2]))
		srcPos += 2
		if offset == 0 || offset > len(dst) {
			if strictOffset {
				return nil, ErrCorrupt
			}
			break
		}

		matchLen := int(token&0x0F) + 4
		if matchLen == 19 {
			for srcPos < srcLen {
				s := int(src[srcPos])
				srcPos++
				matchLen += s
				if s != 255 {
					break
				}
			}
		}

		for i := 0; i < matchLen; i++ {
			dst = append(dst, dst[len(dst)-offset])
		}
	}

	if uncompressedSize > 0 && len(dst) > uncompressedSize {
		return dst[:uncompressedSize], nil
	}
	return dst, nil
}

// CompressBlock compacta um buffer no formato de bloco LZ4 padrão.
func CompressBlock(src []byte) []byte {
	srcLen := len(src)
	if srcLen == 0 {
		return nil
	}

	// Guarda a posição + 1: zero indica entrada vazia.
	var hashTable [1 << 14]int
	pos := 0
	anchor := 0
	var dst bytes.Buffer

	hashFn := func(p int) uint32 {
		val := binary.LittleEndian.Uint32(src[p : p+4])
		return ((val * 2654435761) & 0xFFFFFFFF) >> 18
	}

	for pos <= srcLen-12 {
		h := hashFn(pos)
		ref := hashTable[h] - 1
		hashTable[h] = pos + 1

		if ref >= 0 && (pos-ref) < 65536 && bytes.Equal(src[ref:ref+4], src[pos:pos+4]) {
			matchLen := 4
			for pos+matchLen < srcLen-5 && src[ref+matchLen] == src[pos+matchLen] {
				matchLen++
			}

			litLen := pos - anchor
			offset := pos - ref

			tokenLit := litLen
			if tokenLit > 15 {
				tokenLit = 15
			}
			tokenMatch := matchLen - 4
			if tokenMatch > 15 {
				tokenMatch = 15
			}

			dst.WriteByte(byte((tokenLit << 4) | tokenMatch))

			if litLen >= 15 {
				rem := litLen - 15
				for rem >= 255 {
					dst.WriteByte(255)
					rem -= 255
				}
				dst.WriteByte(byte(rem))
			}

			if litLen > 0 {
				dst.Write(src[anchor : anchor+litLen])
			}

			offsetBuf := make([]byte, 2)
			binary.LittleEndian.PutUint16(offsetBuf, uint16(offset))
			dst.Write(offsetBuf)

			if matchLen-4 >= 15 {
				rem := (matchLen - 4) - 15
				for rem >= 255 {
					dst.WriteByte(255)
					rem -= 255
				}
				dst.WriteByte(byte(rem))
			}

			pos += matchLen
			anchor = pos
			continue
		}
		pos++
	}

	litLen := srcLen - anchor
	tokenLit := litLen
	if tokenLit > 15 {
		tokenLit = 15
	}
	dst.WriteByte(byte(tokenLit << 4))

	if litLen >= 15 {
		rem := litLen - 15
		for rem >= 255 {
			dst.WriteByte(255)
			rem -= 255
		}
		dst.WriteByte(byte(rem))
	}

	if litLen > 0 {
		dst.Write(src[anchor:srcLen])
	}

	return dst.Bytes()
}
