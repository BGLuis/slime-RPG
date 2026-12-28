package unity

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"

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

	nodes := make([]dirEntry, len(arch.Entries))
	var total int64
	for i, ent := range arch.Entries {
		nodes[i] = dirEntry{offset: total, size: int64(len(ent.Data)), flags: ent.Flags, path: ent.Path}
		total += int64(len(ent.Data))
	}
	blocks := encodeBlocks(arch.Entries, nodes, total)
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

	size := len(blocksInfoComp) + 256
	for _, b := range blocks {
		size += len(b.data)
	}
	var out bytes.Buffer
	out.Grow(size)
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

type encodedBlock struct {
	info blockInfo
	data []byte
}

// encodeBlocks compacta, em paralelo, o conteúdo das entradas postas em sequência.
func encodeBlocks(entries []UnityFSEntry, nodes []dirEntry, total int64) []encodedBlock {
	blocks := make([]encodedBlock, (total+unityFSBlockSize-1)/unityFSBlockSize)
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(blocks)) {
		wg.Go(func() {
			for {
				i := next.Add(1) - 1
				if i >= int64(len(blocks)) {
					return
				}
				start := i * unityFSBlockSize
				blocks[i] = encodeBlock(entriesRange(entries, nodes, start, min(start+unityFSBlockSize, total)))
			}
		})
	}
	wg.Wait()
	return blocks
}

func encodeBlock(chunk []byte) encodedBlock {
	data, flags := chunk, uint16(compNone)
	if comp := lz4.CompressBlock(chunk); len(comp) > 0 && len(comp) < len(chunk) {
		// Sem a cópia, a sobra de capacidade de cada bloco ficaria na memória até o fim.
		data, flags = bytes.Clone(comp), compLZ4
	}
	return encodedBlock{
		info: blockInfo{uncompressedSize: uint32(len(chunk)), compressedSize: uint32(len(data)), flags: flags},
		data: data,
	}
}

// entriesRange devolve os bytes [start, end) das entradas em sequência, sem copiar
// quando estão todos na mesma.
func entriesRange(entries []UnityFSEntry, nodes []dirEntry, start, end int64) []byte {
	var out []byte
	for i, n := range nodes {
		ovStart, ovEnd := max(n.offset, start), min(n.offset+n.size, end)
		if ovStart >= ovEnd {
			continue
		}
		part := entries[i].Data[ovStart-n.offset : ovEnd-n.offset]
		if ovEnd-ovStart == end-start {
			return part
		}
		out = append(out, part...)
	}
	return out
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
