package unity

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/lz4"
)

const (
	compNone  = 0
	compLZMA  = 1
	compLZ4   = 2
	compLZ4HC = 3
)

const (
	// Tamanho em bytes de um bloco e do menor arquivo interno no índice do bundle.
	bundleBlockSize   = 10
	minBundleNodeSize = 21
)

// BundleEntry representa um arquivo interno extraído de um bundle UnityFS.
type BundleEntry struct {
	Path string
	Data []byte
}

// UnityFSEntry representa uma entrada completa dentro de um arquivo UnityFS.
type UnityFSEntry struct {
	Path  string
	Flags uint32
	Data  []byte
}

// UnityFSArchive guarda cabeçalho, metadados e entradas de um bundle UnityFS.
type UnityFSArchive struct {
	FormatVersion        uint32
	VersionPlayer        string
	VersionEngine        string
	Flags                uint32
	UncompressedDataHash [16]byte
	Entries              []UnityFSEntry
}

type blockInfo struct {
	uncompressedSize uint32
	compressedSize   uint32
	flags            uint16
}

type dirEntry struct {
	offset int64
	size   int64
	flags  uint32
	path   string
}

// ReadUnityFS lê um arquivo .bundle UnityFS e devolve apenas os arquivos
// internos que podem ser SerializedFiles (ignorando .resS/.resource).
func ReadUnityFS(data []byte) ([]BundleEntry, error) {
	arch, err := readUnityFSInternal(data, true)
	if err != nil {
		return nil, err
	}
	if len(arch.Entries) == 0 {
		return nil, nil
	}
	entries := make([]BundleEntry, len(arch.Entries))
	for i, e := range arch.Entries {
		entries[i] = BundleEntry{Path: e.Path, Data: e.Data}
	}
	return entries, nil
}

// ReadUnityFSArchive lê um arquivo .bundle UnityFS completo com metadados e todas as entradas.
func ReadUnityFSArchive(data []byte) (*UnityFSArchive, error) {
	return readUnityFSInternal(data, false)
}

func readUnityFSInternal(data []byte, skipResources bool) (*UnityFSArchive, error) {
	r := newBinReader(data, false)
	sig, err := r.readCString()
	if err != nil {
		return nil, err
	}
	if sig != "UnityFS" {
		return nil, fmt.Errorf("unsupported bundle signature %q", sig)
	}
	formatVer, err := r.readUint32()
	if err != nil {
		return nil, err
	}
	verPlayer, err := r.readCString()
	if err != nil {
		return nil, err
	}
	verEngine, err := r.readCString()
	if err != nil {
		return nil, err
	}
	bundleSize, err := r.readInt64()
	if err != nil {
		return nil, err
	}
	compInfoSize, err := r.readUint32()
	if err != nil {
		return nil, err
	}
	uncompInfoSize, err := r.readUint32()
	if err != nil {
		return nil, err
	}
	flags, err := r.readUint32()
	if err != nil {
		return nil, err
	}

	if formatVer >= 7 || isAlignedUnityVersion(verEngine) {
		r.align(16)
	}

	var blocksInfoComp []byte
	blocksStart := r.pos
	if (flags & 0x80) != 0 { // BlocksInfoAtTheEnd
		end := int(bundleSize)
		if end > len(data) || end == 0 {
			end = len(data)
		}
		if end < int(compInfoSize) {
			return nil, errOutOfBounds
		}
		blocksInfoComp = data[end-int(compInfoSize) : end]
	} else {
		blocksInfoComp, err = r.readBytes(int(compInfoSize))
		if err != nil {
			return nil, err
		}
		blocksStart = r.pos
	}

	blocksInfoRaw, err := decompressBundleBlock(blocksInfoComp, int(uncompInfoSize), int(flags&0x3F))
	if err != nil {
		return nil, fmt.Errorf("decompress blocksInfo: %w", err)
	}

	ir := newBinReader(blocksInfoRaw, false)
	hashBytes, err := ir.readBytes(16)
	if err != nil {
		return nil, err
	}
	arch := &UnityFSArchive{
		FormatVersion: formatVer,
		VersionPlayer: verPlayer,
		VersionEngine: verEngine,
		Flags:         flags,
	}
	copy(arch.UncompressedDataHash[:], hashBytes)

	blockCount, err := ir.readCount(bundleBlockSize)
	if err != nil {
		return nil, err
	}
	blocks := make([]blockInfo, blockCount)
	for i := range blocks {
		u, err := ir.readUint32()
		if err != nil {
			return nil, err
		}
		c, err := ir.readUint32()
		if err != nil {
			return nil, err
		}
		fl, err := ir.readUint16()
		if err != nil {
			return nil, err
		}
		blocks[i] = blockInfo{uncompressedSize: u, compressedSize: c, flags: fl}
	}

	nodeCount, err := ir.readCount(minBundleNodeSize)
	if err != nil {
		return nil, err
	}
	nodes := make([]dirEntry, nodeCount)
	for i := range nodes {
		off, err := ir.readInt64()
		if err != nil {
			return nil, err
		}
		sz, err := ir.readInt64()
		if err != nil {
			return nil, err
		}
		fl, err := ir.readUint32()
		if err != nil {
			return nil, err
		}
		p, err := ir.readCString()
		if err != nil {
			return nil, err
		}
		nodes[i] = dirEntry{offset: off, size: sz, flags: fl, path: p}
	}

	// Quando skipResources está ativo, só descomprime blocos necessários para SerializedFiles.
	var wantNodes []dirEntry
	for _, n := range nodes {
		if skipResources {
			ext := strings.ToLower(filepath.Ext(n.path))
			if ext == ".ress" || ext == ".resource" {
				continue
			}
		}
		wantNodes = append(wantNodes, n)
	}
	if len(wantNodes) == 0 {
		return arch, nil
	}

	r.pos = blocksStart
	if (flags & 0x200) != 0 { // BlockInfoNeedPaddingAtStart
		r.align(16)
	}

	// Calcula faixas uncompressed de cada bloco.
	blockUncompStart := make([]int64, len(blocks))
	blockCompStart := make([]int, len(blocks))
	var uncompCursor int64
	compCursor := r.pos
	for i, b := range blocks {
		blockUncompStart[i] = uncompCursor
		blockCompStart[i] = compCursor
		uncompCursor += int64(b.uncompressedSize)
		compCursor += int(b.compressedSize)
	}

	needBlock := make([]bool, len(blocks))
	var totalSize int64
	for _, n := range wantNodes {
		if n.offset < 0 || n.size < 0 || n.offset > uncompCursor-n.size {
			return nil, fmt.Errorf("entry %q outside the bundle data: %w", n.path, errOutOfBounds)
		}
		// Os arquivos internos não se sobrepõem, e cada um é copiado: sem este
		// limite, muitas entradas para os mesmos dados esgotariam a memória.
		totalSize += n.size
		if totalSize > uncompCursor {
			return nil, fmt.Errorf("entry %q overlaps the others: %w", n.path, errOutOfBounds)
		}
		nEnd := n.offset + n.size
		for i, b := range blocks {
			bStart := blockUncompStart[i]
			bEnd := bStart + int64(b.uncompressedSize)
			if bEnd > n.offset && bStart < nEnd {
				needBlock[i] = true
			}
		}
	}

	for i, b := range blocks {
		if !needBlock[i] {
			continue
		}
		if blockCompStart[i]+int(b.compressedSize) > len(data) {
			return nil, errOutOfBounds
		}
		// O tamanho vem do arquivo, e as entradas são alocadas antes de descompactar.
		if int64(b.uncompressedSize) > lz4.MaxRatio*int64(b.compressedSize) {
			return nil, fmt.Errorf("block %d claims %d bytes: %w", i, b.uncompressedSize, errOutOfBounds)
		}
	}

	entries := make([]UnityFSEntry, len(wantNodes))
	for i, n := range wantNodes {
		entries[i] = UnityFSEntry{Path: n.path, Flags: n.flags, Data: make([]byte, n.size)}
	}
	// Cada bloco é copiado e descartado: guardar todos dobraria a memória de um
	// data.unity3d, que descompactado passa de 1 GB.
	for i, b := range blocks {
		if !needBlock[i] {
			continue
		}
		cStart := blockCompStart[i]
		out, err := decompressBundleBlock(data[cStart:cStart+int(b.compressedSize)], int(b.uncompressedSize), int(b.flags&0x3F))
		if err != nil {
			return nil, fmt.Errorf("decompress block %d: %w", i, err)
		}
		if len(out) != int(b.uncompressedSize) {
			return nil, fmt.Errorf("block %d has %d bytes, expected %d: %w", i, len(out), b.uncompressedSize, errOutOfBounds)
		}
		bStart := blockUncompStart[i]
		bEnd := bStart + int64(b.uncompressedSize)
		for j, n := range wantNodes {
			ovStart := max(n.offset, bStart)
			ovEnd := min(n.offset+n.size, bEnd)
			if ovStart < ovEnd {
				copy(entries[j].Data[ovStart-n.offset:ovEnd-n.offset], out[ovStart-bStart:ovEnd-bStart])
			}
		}
	}
	arch.Entries = entries
	return arch, nil
}

func decompressBundleBlock(src []byte, uncompressedSize, compType int) ([]byte, error) {
	switch compType {
	case compNone:
		if uncompressedSize > 0 && len(src) > uncompressedSize {
			return src[:uncompressedSize], nil
		}
		return src, nil
	case compLZ4, compLZ4HC:
		return lz4.DecompressBlock(src, uncompressedSize, true)
	case compLZMA:
		return nil, fmt.Errorf("LZMA compression in UnityFS bundles is not supported")
	default:
		return nil, fmt.Errorf("unknown UnityFS compression flag %d", compType)
	}
}

func isAlignedUnityVersion(ver string) bool {
	return strings.HasPrefix(ver, "2019.4.") || strings.HasPrefix(ver, "2020.") ||
		strings.HasPrefix(ver, "2021.") || strings.HasPrefix(ver, "2022.") ||
		strings.HasPrefix(ver, "2023.") || strings.HasPrefix(ver, "6000.")
}
