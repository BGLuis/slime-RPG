// Package unity lê containers UnityFS, SerializedFiles e metadados .NET para
// extrair textos de jogos Unity que utilizam ANToolkit.Localization.
package unity

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

var (
	errOutOfBounds = errors.New("unexpected end of binary stream")
)

type binReader struct {
	data []byte
	pos  int
	bo   binary.ByteOrder
}

func newBinReader(data []byte, littleEndian bool) *binReader {
	var bo binary.ByteOrder = binary.BigEndian
	if littleEndian {
		bo = binary.LittleEndian
	}
	return &binReader{data: data, bo: bo}
}

func (r *binReader) setLittleEndian(le bool) {
	if le {
		r.bo = binary.LittleEndian
	} else {
		r.bo = binary.BigEndian
	}
}

func (r *binReader) remaining() int {
	return len(r.data) - r.pos
}

func (r *binReader) align(n int) {
	if n <= 1 {
		return
	}
	rem := r.pos % n
	if rem != 0 {
		r.pos += n - rem
		if r.pos > len(r.data) {
			r.pos = len(r.data)
		}
	}
}

func (r *binReader) readBytes(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.data) {
		return nil, io.ErrUnexpectedEOF
	}
	out := r.data[r.pos : r.pos+n]
	r.pos += n
	return out, nil
}

func (r *binReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, errOutOfBounds
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *binReader) readBool() (bool, error) {
	b, err := r.readByte()
	return b != 0, err
}

func (r *binReader) readInt16() (int16, error) {
	b, err := r.readBytes(2)
	if err != nil {
		return 0, err
	}
	return int16(r.bo.Uint16(b)), nil
}

func (r *binReader) readUint16() (uint16, error) {
	b, err := r.readBytes(2)
	if err != nil {
		return 0, err
	}
	return r.bo.Uint16(b), nil
}

func (r *binReader) readInt32() (int32, error) {
	b, err := r.readBytes(4)
	if err != nil {
		return 0, err
	}
	return int32(r.bo.Uint32(b)), nil
}

// readCount lê uma contagem de elementos que ocupam ao menos minSize bytes cada.
// O valor de um arquivo corrompido pode ser negativo ou pedir gigabytes, e em Go
// a falta de memória encerra o processo em vez de virar erro.
func (r *binReader) readCount(minSize int) (int, error) {
	n, err := r.readInt32()
	if err != nil {
		return 0, err
	}
	if n < 0 || int(n) > r.remaining()/minSize {
		return 0, fmt.Errorf("invalid count %d with %d bytes left: %w", n, r.remaining(), errOutOfBounds)
	}
	return int(n), nil
}

func (r *binReader) readUint32() (uint32, error) {
	b, err := r.readBytes(4)
	if err != nil {
		return 0, err
	}
	return r.bo.Uint32(b), nil
}

func (r *binReader) readInt64() (int64, error) {
	b, err := r.readBytes(8)
	if err != nil {
		return 0, err
	}
	return int64(r.bo.Uint64(b)), nil
}

func (r *binReader) readUint64() (uint64, error) {
	b, err := r.readBytes(8)
	if err != nil {
		return 0, err
	}
	return r.bo.Uint64(b), nil
}

func (r *binReader) readFloat32() (float32, error) {
	u, err := r.readUint32()
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(u), nil
}

func (r *binReader) readFloat64() (float64, error) {
	u, err := r.readUint64()
	if err != nil {
		return 0, err
	}
	return math.Float64frombits(u), nil
}

func (r *binReader) readCString() (string, error) {
	start := r.pos
	for r.pos < len(r.data) {
		if r.data[r.pos] == 0 {
			s := string(r.data[start:r.pos])
			r.pos++
			return s, nil
		}
		r.pos++
	}
	return "", errOutOfBounds
}

func (r *binReader) readAlignedString() (string, error) {
	length, err := r.readInt32()
	if err != nil {
		return "", err
	}
	if length <= 0 {
		return "", nil
	}
	b, err := r.readBytes(int(length))
	if err != nil {
		return "", err
	}
	r.align(4)
	return string(b), nil
}
