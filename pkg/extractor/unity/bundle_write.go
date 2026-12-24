package unity

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/BGLuis/slime-rpg/pkg/lz4"
)

const unityFSBlockSize = 131072 // 128 KiB

// WriteUnityFS serializa um UnityFSArchive em formato UnityFS com compressão LZ4 por bloco.
func WriteUnityFS(arch *UnityFSArchive) ([]byte, error) {
	if arch == nil {
		return nil, fmt.Errorf("nil UnityFSArchive")
	}

	formatVer := arch.FormatVersion
	if formatVer == 0 {
		formatVer = 8
	}
	verPlayer := arch.VersionPlayer
	if verPlayer == "" {
		verPlayer = "5.x.x"
	}
	verEngine := arch.VersionEngine
	if verEngine == "" {
		verEngine = "2022.3.0f1"
	}

	var stream bytes.Buffer
	nodes := make([]dirEntry, len(arch.Entries))
	for i, ent := range arch.Entries {
		off := int64(stream.Len())
		stream.Write(ent.Data)
		nodes[i] = dirEntry{
			offset: off,
			size:   int64(len(ent.Data)),
			flags:  ent.Flags,
			path:   ent.Path,
		}
	}
	raw := stream.Bytes()

	type encodedBlock struct {
		info blockInfo
		data []byte
	}
	var blocks []encodedBlock
	for off := 0; off < len(raw); off += unityFSBlockSize {
		end := off + unityFSBlockSize
		if end > len(raw) {
			end = len(raw)
		}
		chunk := raw[off:end]
		comp := lz4.CompressBlock(chunk)
		if len(comp) > 0 && len(comp) < len(chunk) {
			blocks = append(blocks, encodedBlock{
				info: blockInfo{
					uncompressedSize: uint32(len(chunk)),
					compressedSize:   uint32(len(comp)),
					flags:            compLZ4,
				},
				data: comp,
			})
		} else {
			blocks = append(blocks, encodedBlock{
				info: blockInfo{
					uncompressedSize: uint32(len(chunk)),
					compressedSize:   uint32(len(chunk)),
					flags:            compNone,
				},
				data: chunk,
			})
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, encodedBlock{
			info: blockInfo{uncompressedSize: 0, compressedSize: 0, flags: compNone},
		})
	}

	var infoBuf bytes.Buffer
	var zeroHash [16]byte
	infoBuf.Write(zeroHash[:])
	_ = binary.Write(&infoBuf, binary.BigEndian, int32(len(blocks)))
	for _, b := range blocks {
		_ = binary.Write(&infoBuf, binary.BigEndian, b.info.uncompressedSize)
		_ = binary.Write(&infoBuf, binary.BigEndian, b.info.compressedSize)
		_ = binary.Write(&infoBuf, binary.BigEndian, b.info.flags)
	}
	_ = binary.Write(&infoBuf, binary.BigEndian, int32(len(nodes)))
	for _, n := range nodes {
		_ = binary.Write(&infoBuf, binary.BigEndian, n.offset)
		_ = binary.Write(&infoBuf, binary.BigEndian, n.size)
		_ = binary.Write(&infoBuf, binary.BigEndian, n.flags)
		infoBuf.WriteString(n.path)
		infoBuf.WriteByte(0)
	}

	blocksInfoRaw := infoBuf.Bytes()
	infoCompFlag := compNone
	blocksInfoComp := blocksInfoRaw
	if comp := lz4.CompressBlock(blocksInfoRaw); len(comp) > 0 && len(comp) < len(blocksInfoRaw) {
		blocksInfoComp = comp
		infoCompFlag = compLZ4
	}

	outFlags := uint32(0x40) | uint32(infoCompFlag)
	if (arch.Flags&0x200) != 0 || formatVer >= 7 {
		outFlags |= 0x200
	}

	var out bytes.Buffer
	out.WriteString("UnityFS")
	out.WriteByte(0)
	_ = binary.Write(&out, binary.BigEndian, formatVer)
	out.WriteString(verPlayer)
	out.WriteByte(0)
	out.WriteString(verEngine)
	out.WriteByte(0)

	bundleSizePos := out.Len()
	_ = binary.Write(&out, binary.BigEndian, int64(0))
	_ = binary.Write(&out, binary.BigEndian, uint32(len(blocksInfoComp)))
	_ = binary.Write(&out, binary.BigEndian, uint32(len(blocksInfoRaw)))
	_ = binary.Write(&out, binary.BigEndian, outFlags)

	if formatVer >= 7 || isAlignedUnityVersion(verEngine) {
		padTo(&out, 16)
	}
	out.Write(blocksInfoComp)
	if (outFlags & 0x200) != 0 {
		padTo(&out, 16)
	}
	for _, b := range blocks {
		out.Write(b.data)
	}

	res := out.Bytes()
	binary.BigEndian.PutUint64(res[bundleSizePos:bundleSizePos+8], uint64(len(res)))
	return res, nil
}

func padTo(buf *bytes.Buffer, align int) {
	if align <= 1 {
		return
	}
	rem := buf.Len() % align
	if rem != 0 {
		for range align - rem {
			buf.WriteByte(0)
		}
	}
}
