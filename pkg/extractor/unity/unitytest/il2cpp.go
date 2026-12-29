package unitytest

import (
	"cmp"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"slices"
)

// Endereços do binário nativo: a seção de dados começa em il2cppDataAddr na memória.
const (
	il2cppImageBase  = 0x180000000
	il2cppSectionRVA = 0x1000
	il2cppDataAddr   = il2cppImageBase + il2cppSectionRVA
	il2cppFileAlign  = 0x200
)

// Pares (posição, tamanho) do cabeçalho de global-metadata.dat que o montador preenche;
// a versão 31 tem il2cppHeaderPairs deles.
const (
	il2cppStrings            = 2
	il2cppMethods            = 5
	il2cppFields             = 11
	il2cppGenericParameters  = 12
	il2cppTypeDefinitions    = 19
	il2cppImages             = 20
	il2cppAttributeData      = 24
	il2cppAttributeDataRange = 25
	il2cppHeaderPairs        = 31
)

// IL2CPP monta, das mesmas descrições das DLLs, os dois arquivos em que um jogo
// compilado com IL2CPP guarda as classes: global-metadata.dat, na versão 31, e o
// binário nativo, com os tipos dos campos.
func IL2CPP(assemblies ...Assembly) (metadata, native []byte) {
	b := &il2cppBuilder{
		names:   &encoder{tokens: map[string]uint32{}},
		strings: []byte{0},
		types:   map[string]int32{},
		params:  map[[2]uint32]uint64{},
		ctors:   map[string]uint32{},
		// Um parâmetro e um método sem uso na frente: nenhum índice coincide com o
		// número do parâmetro ou com a classe do atributo.
		genericParams: make([]byte, 16),
		methods:       make([]byte, il2cppMethodSize),
	}
	le := binary.LittleEndian

	type declared struct {
		Type
		image int
	}
	var all []declared
	for i, a := range assemblies {
		for _, t := range a.Types {
			b.names.tokens[t.Name] = uint32(len(all)+1) << 2
			all = append(all, declared{t, i})
		}
	}

	var typeDefs, fields, images, ranges, attrData []byte
	for i, a := range assemblies {
		type attributed struct {
			token uint32
			attrs []string
		}
		var withAttrs []attributed
		typeStart, fieldRow := len(typeDefs)/il2cppTypeDefSize, uint32(0)
		for index, t := range all {
			if t.image != i {
				continue
			}
			self := uint32(index)
			ns, name, outer := splitName(t.Name)
			declaring, parent, fieldStart := int32(-1), int32(-1), int32(-1)
			if outer != "" {
				declaring = b.typeIndex(Class(outer)(b.names), 0, self)
			}
			switch {
			case len(t.BaseArgs) > 0:
				parent = b.typeIndex(Generic(t.Base, t.BaseArgs...)(b.names), 0, self)
			case t.Base != "":
				parent = b.typeIndex(Class(t.Base)(b.names), 0, self)
			}
			if len(t.Fields) > 0 {
				fieldStart = int32(len(fields) / il2cppFieldSize)
			}
			var bitfield uint32
			switch t.Base {
			case "System.ValueType":
				bitfield = 1
			case "System.Enum":
				bitfield = 3
			}
			row := make([]byte, il2cppTypeDefSize)
			for n, v := range []uint32{
				b.str(name), b.str(ns), ^uint32(0), uint32(declaring), uint32(parent), ^uint32(0), ^uint32(0), t.Flags, uint32(fieldStart),
			} {
				le.PutUint32(row[n*4:], v)
			}
			le.PutUint16(row[68:], uint16(len(t.Fields)))
			le.PutUint32(row[80:], bitfield)
			typeDefs = append(typeDefs, row...)
			if len(t.Attrs) > 0 {
				withAttrs = append(withAttrs, attributed{0x02000000 | uint32(index-typeStart+1), t.Attrs})
			}

			for _, f := range t.Fields {
				fieldRow++
				token := 0x04000000 | fieldRow
				fields = le.AppendUint32(fields, b.str(f.Name))
				fields = le.AppendUint32(fields, uint32(b.typeIndex(f.Type(b.names), f.Flags, self)))
				fields = le.AppendUint32(fields, token)
				if len(f.Attrs) > 0 {
					withAttrs = append(withAttrs, attributed{token, f.Attrs})
				}
			}
		}

		slices.SortFunc(withAttrs, func(x, y attributed) int { return cmp.Compare(x.token, y.token) })
		attrStart := len(ranges) / 8
		for _, w := range withAttrs {
			ranges = le.AppendUint32(le.AppendUint32(ranges, w.token), uint32(len(attrData)))
			attrData = append(attrData, byte(len(w.attrs)))
			for _, attr := range w.attrs {
				attrData = le.AppendUint32(attrData, b.ctor(attr))
			}
			attrData = append(attrData, make([]byte, 3*len(w.attrs))...) // sem argumentos
		}
		for _, v := range []uint32{
			b.str(a.Name + ".dll"), uint32(i), uint32(typeStart), uint32(len(typeDefs)/il2cppTypeDefSize - typeStart),
			0, 0, ^uint32(0), 1, uint32(attrStart), uint32(len(ranges)/8 - attrStart),
		} {
			images = le.AppendUint32(images, v)
		}
	}
	ranges = le.AppendUint32(le.AppendUint32(ranges, 0), uint32(len(attrData))) // fecha o último intervalo

	sections := map[int][]byte{
		il2cppStrings: b.strings, il2cppMethods: b.methods, il2cppFields: fields,
		il2cppGenericParameters: b.genericParams, il2cppTypeDefinitions: typeDefs, il2cppImages: images,
		il2cppAttributeData: attrData, il2cppAttributeDataRange: ranges,
	}
	header := le.AppendUint32(le.AppendUint32(nil, 0xFAB11BAF), 31)
	var body []byte
	for i := range il2cppHeaderPairs {
		header = le.AppendUint32(header, uint32(8+il2cppHeaderPairs*8+len(body)))
		header = le.AppendUint32(header, uint32(len(sections[i])))
		body = append(body, sections[i]...)
	}
	return append(header, body...), b.native(len(all))
}

const (
	il2cppTypeDefSize = 88
	il2cppFieldSize   = 12
	il2cppMethodSize  = 36
)

type il2cppBuilder struct {
	names         *encoder // só os nomes: todo tipo é um TypeDef de uma assembly única
	strings       []byte
	methods       []byte
	genericParams []byte
	data          []byte           // seção de dados do binário
	typeAddrs     []uint64         // a tabela de tipos
	types         map[string]int32 // assinatura, atributos e classe dona -> índice na tabela
	params        map[[2]uint32]uint64
	ctors         map[string]uint32
}

func (b *il2cppBuilder) str(s string) uint32 {
	if s == "" {
		return 0
	}
	off := len(b.strings)
	b.strings = append(append(b.strings, s...), 0)
	return uint32(off)
}

// ctor devolve o índice do construtor do atributo.
func (b *il2cppBuilder) ctor(attr string) uint32 {
	if _, ok := b.ctors[attr]; !ok {
		b.ctors[attr] = uint32(len(b.methods) / il2cppMethodSize)
		row := make([]byte, il2cppMethodSize)
		binary.LittleEndian.PutUint32(row, b.str(".ctor"))
		binary.LittleEndian.PutUint32(row[4:], b.names.typeToken(attr)>>2-1)
		b.methods = append(b.methods, row...)
	}
	return b.ctors[attr]
}

// alloc grava as palavras na seção de dados e devolve o endereço delas.
func (b *il2cppBuilder) alloc(words ...uint64) uint64 {
	addr := il2cppDataAddr + uint64(len(b.data))
	for _, w := range words {
		b.data = binary.LittleEndian.AppendUint64(b.data, w)
	}
	return addr
}

// typeIndex devolve o índice, na tabela de tipos, do tipo da assinatura. Os atributos
// do campo fazem parte do tipo, e owner é a classe cujos parâmetros genéricos ele cita.
func (b *il2cppBuilder) typeIndex(sig []byte, attrs uint16, owner uint32) int32 {
	key := fmt.Sprintf("%x/%d/%d", sig, attrs, owner)
	if _, ok := b.types[key]; !ok {
		addr := b.typeAddr(&sig, attrs, owner)
		b.types[key] = int32(len(b.typeAddrs))
		b.typeAddrs = append(b.typeAddrs, addr)
	}
	return b.types[key]
}

// typeAddr grava o Il2CppType do começo da assinatura, e os que ele cita, e avança sig.
func (b *il2cppBuilder) typeAddr(sig *[]byte, attrs uint16, owner uint32) uint64 {
	next := func() byte {
		v := (*sig)[0]
		*sig = (*sig)[1:]
		return v
	}
	number := func() uint32 {
		switch first := next(); {
		case first&0x80 == 0:
			return uint32(first)
		case first&0x40 == 0:
			return uint32(first&0x3F)<<8 | uint32(next())
		default:
			return uint32(first&0x1F)<<24 | uint32(next())<<16 | uint32(next())<<8 | uint32(next())
		}
	}
	il2cppType := func(data uint64, kind byte) uint64 {
		return b.alloc(data, uint64(attrs)|uint64(kind)<<16)
	}

	kind := next()
	for kind == 0x1F || kind == 0x20 { // os modificadores não entram no tipo
		number()
		kind = next()
	}
	switch kind {
	case 0x11, 0x12:
		return il2cppType(uint64(number()>>2-1), kind)
	case 0x13:
		return il2cppType(b.genericParam(owner, number()), kind)
	case 0x1D:
		return il2cppType(b.typeAddr(sig, 0, owner), kind)
	case 0x15:
		defKind, def := next(), uint64(number()>>2-1)
		args := make([]uint64, number())
		for i := range args {
			args[i] = b.typeAddr(sig, 0, owner)
		}
		// Il2CppGenericClass aponta para o tipo genérico e para os argumentos.
		defAddr := b.alloc(def, uint64(defKind)<<16)
		inst := b.alloc(uint64(len(args)), b.alloc(args...))
		return il2cppType(b.alloc(defAddr, inst, 0, 0), kind)
	}
	return il2cppType(0, kind)
}

func (b *il2cppBuilder) genericParam(owner, num uint32) uint64 {
	key := [2]uint32{owner, num}
	if _, ok := b.params[key]; !ok {
		b.params[key] = uint64(len(b.genericParams) / 16)
		row := make([]byte, 16)
		binary.LittleEndian.PutUint32(row, owner)
		binary.LittleEndian.PutUint16(row[12:], uint16(num))
		b.genericParams = append(b.genericParams, row...)
	}
	return b.params[key]
}

// native monta o binário: os tipos e Il2CppMetadataRegistration, que diz onde está a
// tabela deles. Antes do registro vai um engodo com os mesmos contadores e um ponteiro
// para fora dos dados.
func (b *il2cppBuilder) native(typeDefs int) []byte {
	table := b.alloc(b.typeAddrs...)
	perType := b.alloc(make([]uint64, typeDefs)...)
	count := uint64(typeDefs)
	b.alloc(count, 0xDEAD0000, count, 0)
	b.alloc(0, 0, 0, 0, 0, 0, uint64(len(b.typeAddrs)), table, 0, 0, count, perType, count, perType, 0, 0)

	const peOffset = 0x80
	le := binary.LittleEndian
	virtualSize := uint32(len(b.data))
	section := zeroPad(b.data, il2cppFileAlign)
	optional := pe.OptionalHeader64{
		Magic: 0x20B, ImageBase: il2cppImageBase, SectionAlignment: il2cppSectionRVA, FileAlignment: il2cppFileAlign,
		MajorOperatingSystemVersion: 6, MajorSubsystemVersion: 6,
		SizeOfImage:   il2cppSectionRVA + (virtualSize+il2cppSectionRVA-1)&^(il2cppSectionRVA-1),
		SizeOfHeaders: il2cppFileAlign, Subsystem: 3, NumberOfRvaAndSizes: 16,
	}
	out := make([]byte, peOffset)
	copy(out, "MZ")
	le.PutUint32(out[0x3C:], peOffset)
	out = append(out, "PE\x00\x00"...)
	for _, header := range []any{
		pe.FileHeader{Machine: 0x8664, NumberOfSections: 1, SizeOfOptionalHeader: uint16(binary.Size(optional)), Characteristics: 0x2022},
		optional,
		pe.SectionHeader32{
			Name: [8]uint8{'.', 'd', 'a', 't', 'a'}, VirtualSize: virtualSize, VirtualAddress: il2cppSectionRVA,
			SizeOfRawData: uint32(len(section)), PointerToRawData: il2cppFileAlign, Characteristics: 0xC0000040,
		},
	} {
		out, _ = binary.Append(out, le, header)
	}
	return append(zeroPad(out, il2cppFileAlign), section...)
}
