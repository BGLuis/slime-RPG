package unity

import (
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Um jogo IL2CPP não traz as DLLs gerenciadas: as classes e os campos ficam em
// global-metadata.dat e os tipos dos campos, no binário nativo. Este arquivo monta com
// os dois o mesmo MetadataPool que as DLLs dariam, com todas as classes numa só
// assemblyMeta e as assinaturas dos campos reescritas no formato ECMA-335.

const (
	il2cppMagic      = 0xFAB11BAF
	il2cppBinaryName = "GameAssembly.dll"

	// Pares (posição, tamanho) do cabeçalho de global-metadata.dat, na ordem em que vêm.
	il2cppStrings            = 2
	il2cppMethods            = 5
	il2cppFields             = 11
	il2cppGenericParameters  = 12
	il2cppTypeDefinitions    = 19
	il2cppImages             = 20
	il2cppAttributeData      = 24
	il2cppAttributeDataRange = 25
	il2cppHeaderPairs        = 26

	il2cppTypeDefSize      = 88
	il2cppFieldSize        = 12
	il2cppImageSize        = 40
	il2cppGenericParamSize = 16
	il2cppAttrRangeSize    = 8

	il2cppPointerSize = 8
	il2cppTypeSize    = 16 // Il2CppType: o dado (índice ou ponteiro) e os bits

	// Posição, em ponteiros, dos campos de Il2CppMetadataRegistration.
	il2cppRegTypesCount       = 6
	il2cppRegFieldOffsetCount = 10

	tokenField = 0x04
)

// il2cppMethodSize devolve o tamanho de Il2CppMethodDefinition, que ganhou um campo na
// versão 31. As versões fora daqui têm outro layout e não são lidas.
func il2cppMethodSize(version uint32) (int, bool) {
	switch version {
	case 29:
		return 32, true
	case 31:
		return 36, true
	}
	return 0, false
}

type il2cppMetadata struct {
	data       []byte
	pairs      [il2cppHeaderPairs][]byte
	methodSize int
}

func readIL2CPPMetadata(path string) (*il2cppMetadata, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 8+il2cppHeaderPairs*8 || binary.LittleEndian.Uint32(data) != il2cppMagic {
		return nil, errors.New("global-metadata.dat: not an IL2CPP metadata file (it may be encrypted)")
	}
	version := binary.LittleEndian.Uint32(data[4:])
	methodSize, ok := il2cppMethodSize(version)
	if !ok {
		return nil, fmt.Errorf("global-metadata.dat: unsupported version %d", version)
	}
	m := &il2cppMetadata{data: data, methodSize: methodSize}
	for i := range m.pairs {
		off := int(binary.LittleEndian.Uint32(data[8+i*8:]))
		size := int(binary.LittleEndian.Uint32(data[12+i*8:]))
		if off < 0 || size < 0 || off+size > len(data) {
			return nil, errors.New("global-metadata.dat: truncated")
		}
		m.pairs[i] = data[off : off+size]
	}
	return m, nil
}

func (m *il2cppMetadata) str(index uint32) string {
	heap := m.pairs[il2cppStrings]
	if int(index) >= len(heap) {
		return ""
	}
	end := int(index)
	for end < len(heap) && heap[end] != 0 {
		end++
	}
	return string(heap[index:end])
}

// il2cppBinary são as seções de dados do binário nativo, endereçadas como em memória.
type il2cppBinary struct {
	sections []il2cppSection
}

type il2cppSection struct {
	addr uint64
	data []byte
}

func readIL2CPPBinary(path string) (*il2cppBinary, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opt, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return nil, errors.New(il2cppBinaryName + ": only 64-bit binaries are supported")
	}
	b := &il2cppBinary{}
	for _, s := range f.Sections {
		if s.Characteristics&pe.IMAGE_SCN_CNT_INITIALIZED_DATA == 0 || s.Characteristics&pe.IMAGE_SCN_MEM_EXECUTE != 0 {
			continue
		}
		data, err := s.Data()
		if err != nil {
			return nil, err
		}
		b.sections = append(b.sections, il2cppSection{addr: opt.ImageBase + uint64(s.VirtualAddress), data: data})
	}
	return b, nil
}

// read devolve size bytes a partir do endereço addr, ou nil se ele cai fora dos dados.
func (b *il2cppBinary) read(addr uint64, size int) []byte {
	for _, s := range b.sections {
		if addr >= s.addr && addr-s.addr <= uint64(len(s.data)) && uint64(size) <= uint64(len(s.data))-(addr-s.addr) {
			return s.data[addr-s.addr : addr-s.addr+uint64(size)]
		}
	}
	return nil
}

// il2cppType é um Il2CppType: data é o índice da classe ou do parâmetro genérico, ou o
// endereço do tipo do elemento ou da classe genérica; attrs são os atributos do campo.
type il2cppType struct {
	data  uint64
	attrs uint16
	kind  byte
}

func (b *il2cppBinary) typeAt(addr uint64) (il2cppType, bool) {
	raw := b.read(addr, il2cppTypeSize)
	if raw == nil {
		return il2cppType{}, false
	}
	bits := binary.LittleEndian.Uint32(raw[8:])
	return il2cppType{data: binary.LittleEndian.Uint64(raw), attrs: uint16(bits), kind: byte(bits >> 16)}, true
}

// types devolve a tabela de tipos. Ela é achada por Il2CppMetadataRegistration, que
// repete o número de classes em dois campos; um candidato falso cai ao ler a tabela.
func (b *il2cppBinary) types(typeDefs int) ([]il2cppType, bool) {
	const span = 4 * il2cppPointerSize
	for _, s := range b.sections {
		for off := il2cppRegFieldOffsetCount * il2cppPointerSize; off+span <= len(s.data); off += il2cppPointerSize {
			word := func(i int) uint64 { return binary.LittleEndian.Uint64(s.data[off+i*il2cppPointerSize:]) }
			if word(0) != uint64(typeDefs) || word(2) != uint64(typeDefs) {
				continue
			}
			reg := off - il2cppRegFieldOffsetCount*il2cppPointerSize
			count := binary.LittleEndian.Uint64(s.data[reg+il2cppRegTypesCount*il2cppPointerSize:])
			table := binary.LittleEndian.Uint64(s.data[reg+(il2cppRegTypesCount+1)*il2cppPointerSize:])
			if count == 0 || count > uint64(len(s.data)) {
				continue
			}
			pointers := b.read(table, int(count)*il2cppPointerSize)
			if pointers == nil {
				continue
			}
			types := make([]il2cppType, count)
			ok := true
			for i := range types {
				types[i], ok = b.typeAt(binary.LittleEndian.Uint64(pointers[i*il2cppPointerSize:]))
				if !ok {
					break
				}
			}
			if ok {
				return types, true
			}
		}
	}
	return nil, false
}

// LoadIL2CPPMetadataPool lê as classes de um jogo IL2CPP cuja pasta de dados é dataDir.
func LoadIL2CPPMetadataPool(dataDir string) (*MetadataPool, error) {
	meta, err := readIL2CPPMetadata(filepath.Join(dataDir, "il2cpp_data", "Metadata", "global-metadata.dat"))
	if err != nil {
		return nil, err
	}
	bin, err := readIL2CPPBinary(filepath.Join(filepath.Dir(dataDir), il2cppBinaryName))
	if err != nil {
		return nil, err
	}
	typeDefs := meta.pairs[il2cppTypeDefinitions]
	types, ok := bin.types(len(typeDefs) / il2cppTypeDefSize)
	if !ok {
		return nil, errors.New(il2cppBinaryName + ": type table not found")
	}

	pool := &MetadataPool{
		assemblies: make(map[string]*assemblyMeta),
		byFullName: make(map[string]*typeDefInfo),
		typeCache:  make(map[string]cachedTree),
	}
	l := &il2cppLoader{meta: meta, bin: bin, types: types, am: &assemblyMeta{name: "il2cpp", pool: pool, blobHeap: []byte{0}}}
	l.loadTypeDefs()
	l.loadFields()
	l.loadFieldAttributes()
	l.register(pool)
	return pool, nil
}

type il2cppLoader struct {
	meta  *il2cppMetadata
	bin   *il2cppBinary
	types []il2cppType
	am    *assemblyMeta
}

func (l *il2cppLoader) typeOf(index int32) (il2cppType, bool) {
	if index < 0 || int(index) >= len(l.types) {
		return il2cppType{}, false
	}
	return l.types[index], true
}

func (l *il2cppLoader) loadTypeDefs() {
	raw := l.meta.pairs[il2cppTypeDefinitions]
	count := len(raw) / il2cppTypeDefSize
	l.am.typeDefs = make([]*typeDefInfo, count)
	for i := range count {
		row := raw[i*il2cppTypeDefSize:]
		field := func(n int) uint32 { return binary.LittleEndian.Uint32(row[n*4:]) }
		fieldStart := int32(field(8))
		fieldCount := uint32(binary.LittleEndian.Uint16(row[68:]))
		bitfield := binary.LittleEndian.Uint32(row[80:])
		td := &typeDefInfo{
			asm:         l.am,
			rowID:       uint32(i + 1),
			flags:       field(7),
			name:        l.meta.str(field(0)),
			ns:          l.meta.str(field(1)),
			fieldStart:  1,
			fieldEnd:    1,
			isValueType: bitfield&1 != 0,
			isEnum:      bitfield&2 != 0,
		}
		if fieldStart >= 0 {
			td.fieldStart = uint32(fieldStart) + 1
			td.fieldEnd = td.fieldStart + fieldCount
		}
		l.am.typeDefs[i] = td
		if outer, ok := l.typeOf(int32(binary.LittleEndian.Uint32(row[12:]))); ok && int(outer.data) < count {
			td.isNested = true
			td.enclosingRow = uint32(outer.data) + 1
		}
		parent, ok := l.typeOf(int32(binary.LittleEndian.Uint32(row[16:])))
		switch {
		case !ok:
		case parent.kind == elemClass:
			td.extendsIdx = uint32(parent.data) + 1
		case parent.kind == elemGenericInst:
			l.am.typeSpecs = append(l.am.typeSpecs, l.addBlob(l.appendType(nil, parent, 0)))
			td.extendsTag = 2
			td.extendsIdx = uint32(len(l.am.typeSpecs))
		}
	}
}

func (l *il2cppLoader) loadFields() {
	raw := l.meta.pairs[il2cppFields]
	l.am.fields = make([]fieldRow, len(raw)/il2cppFieldSize)
	signatures := make(map[int32]uint32) // tipo -> assinatura já gravada
	for i := range l.am.fields {
		row := raw[i*il2cppFieldSize:]
		typeIndex := int32(binary.LittleEndian.Uint32(row[4:]))
		t, ok := l.typeOf(typeIndex)
		if !ok {
			continue
		}
		sig, seen := signatures[typeIndex]
		if !seen {
			sig = l.addBlob(l.appendType([]byte{0x06}, t, 0))
			signatures[typeIndex] = sig
		}
		l.am.fields[i] = fieldRow{flags: t.attrs, name: l.meta.str(binary.LittleEndian.Uint32(row)), sigOffset: sig}
	}
}

func (l *il2cppLoader) addBlob(blob []byte) uint32 {
	off := uint32(len(l.am.blobHeap))
	l.am.blobHeap = append(appendCompressedUint(l.am.blobHeap, uint32(len(blob))), blob...)
	return off
}

func appendCompressedUint(b []byte, v uint32) []byte {
	switch {
	case v < 0x80:
		return append(b, byte(v))
	case v < 0x4000:
		return append(b, 0x80|byte(v>>8), byte(v))
	}
	return append(b, 0xC0|byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

func typeDefToken(index uint64) uint32 { return (uint32(index) + 1) << 2 }

// appendType escreve o tipo como numa assinatura ECMA-335. O que a Unity não grava
// (ponteiros, matrizes de várias dimensões) vira object, que o gerador deixa de fora.
func (l *il2cppLoader) appendType(sig []byte, t il2cppType, nesting int) []byte {
	start := len(sig)
	if nesting >= maxTypeNesting {
		return append(sig, elemObject)
	}
	switch t.kind {
	case elemBoolean, elemChar, elemI1, elemU1, elemI2, elemU2, elemI4, elemU4, elemI8, elemU8, elemR4, elemR8, elemString:
		return append(sig, t.kind)
	case elemValueType, elemClass:
		if t.data >= uint64(len(l.am.typeDefs)) {
			return append(sig[:start], elemObject)
		}
		return appendCompressedUint(append(sig, t.kind), typeDefToken(t.data))
	case elemVar:
		params := l.meta.pairs[il2cppGenericParameters]
		if t.data >= uint64(len(params)/il2cppGenericParamSize) {
			return append(sig[:start], elemObject)
		}
		num := binary.LittleEndian.Uint16(params[t.data*il2cppGenericParamSize+12:])
		return appendCompressedUint(append(sig, elemVar), uint32(num))
	case elemSZArray:
		elem, ok := l.bin.typeAt(t.data)
		if !ok {
			return append(sig[:start], elemObject)
		}
		return l.appendType(append(sig, elemSZArray), elem, nesting+1)
	case elemGenericInst:
		// Il2CppGenericClass: o tipo genérico e, no contexto, os argumentos da classe.
		class := l.bin.read(t.data, 2*il2cppPointerSize)
		if class == nil {
			return append(sig[:start], elemObject)
		}
		def, ok := l.bin.typeAt(binary.LittleEndian.Uint64(class))
		inst := l.bin.read(binary.LittleEndian.Uint64(class[il2cppPointerSize:]), 2*il2cppPointerSize)
		if !ok || inst == nil || def.data >= uint64(len(l.am.typeDefs)) {
			return append(sig[:start], elemObject)
		}
		argc := binary.LittleEndian.Uint64(inst)
		if argc > maxTypeNesting {
			return append(sig[:start], elemObject)
		}
		argv := l.bin.read(binary.LittleEndian.Uint64(inst[il2cppPointerSize:]), int(argc)*il2cppPointerSize)
		if argv == nil {
			return append(sig[:start], elemObject)
		}
		out := appendCompressedUint(append(sig, elemGenericInst, def.kind), typeDefToken(def.data))
		out = appendCompressedUint(out, uint32(argc))
		for i := range int(argc) {
			arg, ok := l.bin.typeAt(binary.LittleEndian.Uint64(argv[i*il2cppPointerSize:]))
			if !ok {
				return append(sig[:start], elemObject)
			}
			out = l.appendType(out, arg, nesting+1)
		}
		return out
	}
	return append(sig[:start], elemObject)
}

// loadFieldAttributes marca os campos com [SerializeField] e [SerializeReference]. Os
// atributos de cada imagem vêm ordenados pelo token do membro, e os dados de um vão
// até o começo dos do seguinte.
func (l *il2cppLoader) loadFieldAttributes() {
	images := l.meta.pairs[il2cppImages]
	ranges := l.meta.pairs[il2cppAttributeDataRange]
	data := l.meta.pairs[il2cppAttributeData]
	fields := l.meta.pairs[il2cppFields]
	methods := l.meta.pairs[il2cppMethods]
	rangeCount := len(ranges) / il2cppAttrRangeSize

	for i := range len(images) / il2cppImageSize {
		img := images[i*il2cppImageSize:]
		typeStart := int(binary.LittleEndian.Uint32(img[8:]))
		typeCount := int(binary.LittleEndian.Uint32(img[12:]))
		attrStart := int(binary.LittleEndian.Uint32(img[32:]))
		attrCount := int(binary.LittleEndian.Uint32(img[36:]))

		byToken := make(map[uint32]int)
		for t := typeStart; t < typeStart+typeCount && t < len(l.am.typeDefs); t++ {
			td := l.am.typeDefs[t]
			for f := td.fieldStart; f < td.fieldEnd && int(f) <= len(l.am.fields); f++ {
				byToken[binary.LittleEndian.Uint32(fields[(f-1)*il2cppFieldSize+8:])] = int(f - 1)
			}
		}
		for r := attrStart; r < attrStart+attrCount && r < rangeCount; r++ {
			token := binary.LittleEndian.Uint32(ranges[r*il2cppAttrRangeSize:])
			field, ok := byToken[token]
			if !ok || token>>24 != tokenField {
				continue
			}
			start := int(binary.LittleEndian.Uint32(ranges[r*il2cppAttrRangeSize+4:]))
			end := len(data)
			if r+1 < rangeCount {
				end = int(binary.LittleEndian.Uint32(ranges[(r+1)*il2cppAttrRangeSize+4:]))
			}
			// Os dados abrem com o número de atributos, num byte enquanto forem menos
			// de 128, e o construtor de cada um.
			if start >= end || end > len(data) || data[start] >= 0x80 {
				continue
			}
			for c := range int(data[start]) {
				at := start + 1 + c*4
				if at+4 > end {
					break
				}
				ctor := int(binary.LittleEndian.Uint32(data[at:]))
				if ctor < 0 || (ctor+1)*l.meta.methodSize > len(methods) {
					continue
				}
				owner := int(binary.LittleEndian.Uint32(methods[ctor*l.meta.methodSize+4:]))
				if owner < 0 || owner >= len(l.am.typeDefs) {
					continue
				}
				switch td := l.am.typeDefs[owner]; fullClassName(td.ns, td.name) {
				case "UnityEngine.SerializeField", "UnityEngine.SerializeReference":
					l.am.fields[field].serializeField = true
				}
			}
		}
	}
}

// register põe cada classe no índice sob o nome da imagem dela, que é o nome de
// assembly que os MonoScripts trazem.
func (l *il2cppLoader) register(pool *MetadataPool) {
	for _, td := range l.am.typeDefs {
		td.fullName = l.am.resolveTypeDefFullName(td)
	}
	images := l.meta.pairs[il2cppImages]
	for i := range len(images) / il2cppImageSize {
		img := images[i*il2cppImageSize:]
		name := strings.ToLower(strings.TrimSuffix(l.meta.str(binary.LittleEndian.Uint32(img)), ".dll"))
		typeStart := int(binary.LittleEndian.Uint32(img[8:]))
		typeCount := int(binary.LittleEndian.Uint32(img[12:]))
		for t := typeStart; t < typeStart+typeCount && t < len(l.am.typeDefs); t++ {
			td := l.am.typeDefs[t]
			pool.byFullName[name+"::"+td.fullName] = td
			if _, exists := pool.byFullName[td.fullName]; !exists {
				pool.byFullName[td.fullName] = td
			}
		}
	}
	pool.assemblies[l.am.name] = l.am
}
