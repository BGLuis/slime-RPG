package unity

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
)

// Rebuild reconstrói o SerializedFile substituindo apenas os payloads informados
// em replacements (por PathID), preservando cabeçalho, TypeTree e os demais objetos.
func (sf *SerializedFile) Rebuild(replacements map[int64][]byte) ([]byte, error) {
	if sf == nil {
		return nil, fmt.Errorf("nil SerializedFile")
	}
	if sf.Version < 9 {
		return nil, fmt.Errorf("SerializedFile version %d is not supported for rebuild", sf.Version)
	}
	if sf.DataOffset <= 0 || sf.DataOffset > int64(len(sf.raw)) {
		return nil, fmt.Errorf("invalid SerializedFile dataOffset %d", sf.DataOffset)
	}

	meta := append([]byte(nil), sf.raw[:sf.DataOffset]...)
	var bo binary.ByteOrder = binary.BigEndian
	if sf.LittleEndian {
		bo = binary.LittleEndian
	}

	align := 8
	if sf.Version >= 22 {
		align = 16
	}

	ordered := append([]*ObjectEntry(nil), sf.Objects...)
	slices.SortStableFunc(ordered, func(a, b *ObjectEntry) int {
		switch {
		case a.ByteStart < b.ByteStart:
			return -1
		case a.ByteStart > b.ByteStart:
			return 1
		default:
			return 0
		}
	})

	var dataBuf bytes.Buffer
	for i, obj := range ordered {
		payload, ok := replacements[obj.PathID]
		if !ok {
			var err error
			payload, err = obj.RawBytes()
			if err != nil {
				return nil, fmt.Errorf("read object %d: %w", obj.PathID, err)
			}
		}

		if i > 0 {
			padTo(&dataBuf, align)
		}

		relStart := int64(dataBuf.Len())
		newSize := uint32(len(payload))
		dataBuf.Write(payload)

		if sf.Version >= 22 {
			if obj.MetaByteStartOffset < 0 || obj.MetaByteStartOffset+8 > len(meta) {
				return nil, fmt.Errorf("invalid byteStart offset for object %d", obj.PathID)
			}
			bo.PutUint64(meta[obj.MetaByteStartOffset:obj.MetaByteStartOffset+8], uint64(relStart))
		} else {
			if obj.MetaByteStartOffset < 0 || obj.MetaByteStartOffset+4 > len(meta) {
				return nil, fmt.Errorf("invalid byteStart offset for object %d", obj.PathID)
			}
			bo.PutUint32(meta[obj.MetaByteStartOffset:obj.MetaByteStartOffset+4], uint32(relStart))
		}

		if obj.MetaByteSizeOffset < 0 || obj.MetaByteSizeOffset+4 > len(meta) {
			return nil, fmt.Errorf("invalid byteSize offset for object %d", obj.PathID)
		}
		bo.PutUint32(meta[obj.MetaByteSizeOffset:obj.MetaByteSizeOffset+4], newSize)
	}

	totalSize := int64(len(meta)) + int64(dataBuf.Len())
	if sf.Version >= 22 {
		if len(meta) < 32 {
			return nil, errOutOfBounds
		}
		binary.BigEndian.PutUint64(meta[24:32], uint64(totalSize))
	} else {
		if len(meta) < 8 {
			return nil, errOutOfBounds
		}
		binary.BigEndian.PutUint32(meta[4:8], uint32(totalSize))
	}

	out := make([]byte, 0, totalSize)
	out = append(out, meta...)
	out = append(out, dataBuf.Bytes()...)
	return out, nil
}
