// Package unitytest monta à mão um jogo Unity (ANToolkit) mínimo para os testes:
// DLLs .NET só com metadados, SerializedFiles da versão 22 e um bundle UnityFS.
package unitytest

import (
	"bytes"
	"cmp"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

// Flags de tipo e de campo da ECMA-335 (II.23.1.5 e II.23.1.15).
const (
	TypePublic       = 0x0001
	TypeNestedPublic = 0x0002
	TypeInterface    = 0x00A0
	TypeSerializable = 0x2000

	FieldPrivate       = 0x0001
	FieldFamily        = 0x0004
	FieldPublic        = 0x0006
	FieldStatic        = 0x0010
	FieldInitOnly      = 0x0020
	FieldLiteral       = 0x0040
	FieldNotSerialized = 0x0080
)

// Assembly descreve uma DLL .NET. Os tipos são citados pelo nome completo, "Ns.Tipo" ou
// "Ns.Tipo/Aninhado", e um tipo externo precisa estar antes dos seus aninhados.
type Assembly struct {
	Name  string
	Refs  []Ref
	Types []Type
	// HeapSizes liga índices de 4 bytes por heap: 1 #Strings, 2 #GUID, 4 #Blob. Os textos e as
	// assinaturas de um heap largo ficam depois dos primeiros 64 KiB.
	HeapSizes byte
	// EveryTable escreve ao menos uma linha em cada tabela, em um stream "#-". As tabelas de
	// indireção (FieldPtr e afins) ficam com uma só, vazia: o parser as pula, e com tantas linhas
	// quanto a tabela apontada esconderiam uma largura calculada pela tabela errada.
	EveryTable bool
	// MinRows põe linhas vazias antes das reais até a tabela ter esse total, para alargar os
	// índices que apontam para ela.
	MinRows map[int]int
}

// Ref lista os tipos importados de outra DLL.
type Ref struct {
	Assembly string
	Types    []string
}

// Type é um TypeDef. Com BaseArgs, a base é genérica e vira um TypeSpec.
type Type struct {
	Name     string
	Flags    uint32
	Base     string
	BaseArgs []Sig
	Fields   []Field
	Attrs    []string
}

// HasCtor diz se o tipo ganha um .ctor, o único método que um tipo pode ter aqui.
func (t Type) HasCtor() bool {
	return t.Base != "" && t.Base != "System.ValueType" && t.Base != "System.Enum"
}

// Field é um campo; Attrs são os atributos C# aplicados a ele.
type Field struct {
	Name  string
	Flags uint16
	Type  Sig
	Attrs []string
}

// Sig codifica um tipo na assinatura de um campo (II.23.2.12).
type Sig func(*encoder) []byte

var (
	Bool   = primitive(0x02)
	Char   = primitive(0x03)
	Int8   = primitive(0x04)
	Uint8  = primitive(0x05)
	Int16  = primitive(0x06)
	Uint16 = primitive(0x07)
	Int32  = primitive(0x08)
	Uint32 = primitive(0x09)
	Int64  = primitive(0x0A)
	Uint64 = primitive(0x0B)
	Float  = primitive(0x0C)
	Double = primitive(0x0D)
	String = primitive(0x0E)
	Object = primitive(0x1C)
)

func primitive(element byte) Sig {
	return func(*encoder) []byte { return []byte{element} }
}

// Class cita uma classe pelo nome completo.
func Class(name string) Sig { return named(0x12, name) }

// Struct cita um struct ou enum pelo nome completo.
func Struct(name string) Sig { return named(0x11, name) }

func named(element byte, name string) Sig {
	return func(e *encoder) []byte { return append([]byte{element}, compressed(e.typeToken(name))...) }
}

// Array é T[].
func Array(elem Sig) Sig {
	return func(e *encoder) []byte { return append([]byte{0x1D}, elem(e)...) }
}

// Generic é uma classe genérica instanciada, citada com a aridade: "Ns.Tipo`1".
func Generic(name string, args ...Sig) Sig {
	return func(e *encoder) []byte {
		sig := append([]byte{0x15}, Class(name)(e)...)
		sig = append(sig, compressed(uint32(len(args)))...)
		for _, a := range args {
			sig = append(sig, a(e)...)
		}
		return sig
	}
}

// List é List<T>.
func List(elem Sig) Sig { return Generic("System.Collections.Generic.List`1", elem) }

// TypeParam é o n-ésimo parâmetro genérico da classe que declara o campo.
func TypeParam(n uint32) Sig {
	return func(*encoder) []byte { return append([]byte{0x13}, compressed(n)...) }
}

// Volatile é um campo volatile, que o compilador marca com modreq(IsVolatile).
func Volatile(typ Sig) Sig {
	return func(e *encoder) []byte {
		sig := append([]byte{0x1F}, compressed(e.typeToken("System.Runtime.CompilerServices.IsVolatile"))...)
		return append(sig, typ(e)...)
	}
}

// compressed codifica um inteiro sem sinal na forma compacta do #Blob (II.23.2).
func compressed(v uint32) []byte {
	switch {
	case v < 0x80:
		return []byte{byte(v)}
	case v < 0x4000:
		return binary.BigEndian.AppendUint16(nil, uint16(v)|0x8000)
	}
	return binary.BigEndian.AppendUint32(nil, v|0xC0000000)
}

// Números das tabelas de metadados (II.22) que o montador preenche.
const (
	tModule          = 0x00
	tTypeRef         = 0x01
	tTypeDef         = 0x02
	tField           = 0x04
	tMethodDef       = 0x06
	tMemberRef       = 0x0A
	tCustomAttribute = 0x0C
	tTypeSpec        = 0x1B
	tAssembly        = 0x20
	tAssemblyRef     = 0x23
	tNestedClass     = 0x29
	tableCount       = 0x2D
)

// column é uma coluna: largura fixa, índice de heap, ou índice de linha das tabelas dadas,
// com tagBits bits para dizer qual delas.
type column struct {
	width   int
	heap    byte
	tagBits int
	tables  []int
}

func rowOf(table int) column { return column{tables: []int{table}} }

func coded(tagBits int, tables ...int) column { return column{tagBits: tagBits, tables: tables} }

var (
	u2   = column{width: 2}
	u4   = column{width: 4}
	str  = column{heap: 1}
	guid = column{heap: 2}
	blob = column{heap: 4}

	typeDefOrRef    = coded(2, 0x02, 0x01, 0x1B)
	hasConstant     = coded(2, 0x04, 0x08, 0x17)
	hasCustomAttr   = coded(5, 0x06, 0x04, 0x01, 0x02, 0x08, 0x09, 0x0A, 0x00, 0x0E, 0x17, 0x14, 0x11, 0x1A, 0x1B, 0x20, 0x23, 0x26, 0x27, 0x28, 0x2A, 0x2C, 0x2B)
	hasFieldMarshal = coded(1, 0x04, 0x08)
	hasDeclSecurity = coded(2, 0x02, 0x06, 0x20)
	memberRefParent = coded(3, 0x02, 0x01, 0x1A, 0x06, 0x1B)
	hasSemantics    = coded(1, 0x14, 0x17)
	methodDefOrRef  = coded(1, 0x06, 0x0A)
	memberForwarded = coded(1, 0x04, 0x06)
	implementation  = coded(2, 0x26, 0x23, 0x27)
	customAttrType  = coded(3, 0x06, 0x0A)
	resolutionScope = coded(2, 0x00, 0x1A, 0x23, 0x01)
	typeOrMethodDef = coded(1, 0x02, 0x06)
)

// schema copia as colunas da ECMA-335, II.22. É escrito à parte do parser de propósito: um tamanho
// de linha errado lá desalinha as tabelas lidas depois, e o teste falha. Isso vale até NestedClass,
// a última que o parser lê.
var schema = [tableCount][]column{
	tModule:          {u2, str, guid, guid, guid},
	tTypeRef:         {resolutionScope, str, str},
	tTypeDef:         {u4, str, str, typeDefOrRef, rowOf(0x04), rowOf(0x06)},
	0x03:             {rowOf(0x04)}, // FieldPtr
	tField:           {u2, str, blob},
	0x05:             {rowOf(0x06)}, // MethodPtr
	tMethodDef:       {u4, u2, u2, str, blob, rowOf(0x08)},
	0x07:             {rowOf(0x08)},               // ParamPtr
	0x08:             {u2, u2, str},               // Param
	0x09:             {rowOf(0x02), typeDefOrRef}, // InterfaceImpl
	tMemberRef:       {memberRefParent, str, blob},
	0x0B:             {u2, hasConstant, blob}, // Constant
	tCustomAttribute: {hasCustomAttr, customAttrType, blob},
	0x0D:             {hasFieldMarshal, blob},                       // FieldMarshal
	0x0E:             {u2, hasDeclSecurity, blob},                   // DeclSecurity
	0x0F:             {u2, u4, rowOf(0x02)},                         // ClassLayout
	0x10:             {u4, rowOf(0x04)},                             // FieldLayout
	0x11:             {blob},                                        // StandAloneSig
	0x12:             {rowOf(0x02), rowOf(0x14)},                    // EventMap
	0x13:             {rowOf(0x14)},                                 // EventPtr
	0x14:             {u2, str, typeDefOrRef},                       // Event
	0x15:             {rowOf(0x02), rowOf(0x17)},                    // PropertyMap
	0x16:             {rowOf(0x17)},                                 // PropertyPtr
	0x17:             {u2, str, blob},                               // Property
	0x18:             {u2, rowOf(0x06), hasSemantics},               // MethodSemantics
	0x19:             {rowOf(0x02), methodDefOrRef, methodDefOrRef}, // MethodImpl
	0x1A:             {str},                                         // ModuleRef
	tTypeSpec:        {blob},
	0x1C:             {u2, memberForwarded, str, rowOf(0x1A)}, // ImplMap
	0x1D:             {u4, rowOf(0x04)},                       // FieldRVA
	tAssembly:        {u4, u2, u2, u2, u2, u4, blob, str, str},
	0x21:             {u4},         // AssemblyProcessor
	0x22:             {u4, u4, u4}, // AssemblyOS
	tAssemblyRef:     {u2, u2, u2, u2, u4, blob, str, str, blob},
	0x26:             {u4, str, blob},                    // File
	0x27:             {u4, u4, str, str, implementation}, // ExportedType
	0x28:             {u4, u4, str, implementation},      // ManifestResource
	tNestedClass:     {rowOf(0x02), rowOf(0x02)},
	0x2A:             {u2, u2, typeOrMethodDef, str}, // GenericParam
	0x2B:             {methodDefOrRef, blob},         // MethodSpec
	0x2C:             {rowOf(0x2A), typeDefOrRef},    // GenericParamConstraint
}

type encoder struct {
	strings, blobs []byte
	rows           [tableCount][][]uint32
	tokens         map[string]uint32 // nome completo -> TypeDefOrRef codificado
	ctors          map[string]uint32 // nome completo -> CustomAttributeType do .ctor
}

func (e *encoder) add(table int, row ...uint32) uint32 {
	e.rows[table] = append(e.rows[table], row)
	return uint32(len(e.rows[table]))
}

func (e *encoder) str(s string) uint32 {
	if s == "" {
		return 0
	}
	off := len(e.strings)
	e.strings = append(append(e.strings, s...), 0)
	return uint32(off)
}

func (e *encoder) blob(b []byte) uint32 {
	off := len(e.blobs)
	e.blobs = append(append(e.blobs, compressed(uint32(len(b)))...), b...)
	return uint32(off)
}

func (e *encoder) typeToken(name string) uint32 {
	tok, ok := e.tokens[name]
	if !ok {
		panic(fmt.Sprintf("unitytest: type %q is neither declared nor imported", name))
	}
	return tok
}

// splitName separa "Ns.Tipo/Aninhado" em namespace, nome e tipo externo.
func splitName(full string) (ns, name, outer string) {
	if i := strings.LastIndexByte(full, '/'); i >= 0 {
		return "", full[i+1:], full[:i]
	}
	if i := strings.LastIndexByte(full, '.'); i >= 0 {
		return full[:i], full[i+1:], ""
	}
	return "", full, ""
}

// Build monta a DLL.
func (a Assembly) Build() []byte {
	e := a.encode(nil)
	if len(a.MinRows) > 0 {
		blank := map[int]int{}
		for t, rows := range a.MinRows {
			blank[t] = rows - len(e.rows[t])
		}
		e = a.encode(blank)
	}

	stream := "#~"
	if a.EveryTable {
		stream = "#-"
	}
	return portableExecutable(metadataRoot([]heap{
		{stream, e.tables(a.HeapSizes)},
		{"#Strings", e.strings},
		{"#GUID", bytes.Repeat([]byte{0x5A}, 16)},
		{"#Blob", e.blobs},
	}))
}

// encode preenche as tabelas, cada uma começando com as linhas vazias pedidas em blank.
func (a Assembly) encode(blank map[int]int) *encoder {
	e := &encoder{strings: []byte{0}, blobs: []byte{0}, tokens: map[string]uint32{}, ctors: map[string]uint32{}}
	if a.HeapSizes&str.heap != 0 {
		e.strings = make([]byte, 1<<16)
	}
	if a.HeapSizes&blob.heap != 0 {
		e.blobs = make([]byte, 1<<16)
	}
	for t, n := range blank {
		row := make([]uint32, len(schema[t]))
		if t == tTypeDef {
			row[4], row[5] = 1, 1 // sem campos nem métodos
		}
		for range n {
			e.add(t, row...)
		}
	}
	e.add(tModule, 0, e.str(a.Name+".dll"), 1, 0, 0)
	e.add(tAssembly, 0x8004, 1, 0, 0, 0, 0, 0, e.str(a.Name), 0)
	e.imports(a.Refs)
	e.types(a.Types)
	if a.EveryTable {
		e.fillTables()
	}
	return e
}

var ctorSig = []byte{0x20, 0x00, 0x01} // HASTHIS, zero parâmetros, void

func (e *encoder) imports(refs []Ref) {
	for _, r := range refs {
		// A cultura vem logo depois do nome: preenchida, denuncia um nome lido com 4 bytes.
		asm := e.add(tAssemblyRef, 0, 0, 0, 0, 0, 0, e.str(r.Assembly), e.str("neutral"), 0)
		for _, full := range r.Types {
			ns, name, outer := splitName(full)
			scope := asm<<2 | 2
			if outer != "" {
				scope = e.typeToken(outer)>>2<<2 | 3
			}
			e.tokens[full] = e.add(tTypeRef, scope, e.str(name), e.str(ns))<<2 | 1
		}
	}
}

func (e *encoder) types(types []Type) {
	field := uint32(len(e.rows[tField]))
	firstRow := e.add(tTypeDef, 0, e.str("<Module>"), 0, 0, 1, 1) + 1
	for i, t := range types {
		e.tokens[t.Name] = (firstRow + uint32(i)) << 2
	}
	for i, t := range types {
		row := firstRow + uint32(i)
		ns, name, outer := splitName(t.Name)
		if outer != "" {
			e.add(tNestedClass, row, e.typeToken(outer)>>2)
		}
		firstField, firstMethod := uint32(len(e.rows[tField])+1), uint32(len(e.rows[tMethodDef])+1)
		e.add(tTypeDef, t.Flags, e.str(name), e.str(ns), e.base(t), firstField, firstMethod)
		if t.HasCtor() {
			e.ctors[t.Name] = e.add(tMethodDef, 0, 0, 0x1886, e.str(".ctor"), e.blob(ctorSig), 1)<<3 | 2
		}
		for _, f := range t.Fields {
			e.add(tField, uint32(f.Flags), e.str(f.Name), e.blob(append([]byte{0x06}, f.Type(e)...)))
		}
	}
	// Os atributos vêm depois porque podem citar o .ctor de um tipo declarado mais adiante.
	for i, t := range types {
		for _, attr := range t.Attrs {
			e.add(tCustomAttribute, (firstRow+uint32(i))<<5|3, e.attributeCtor(attr), e.blob([]byte{1, 0, 0, 0}))
		}
		for _, f := range t.Fields {
			field++
			for _, attr := range f.Attrs {
				e.add(tCustomAttribute, field<<5|1, e.attributeCtor(attr), e.blob([]byte{1, 0, 0, 0}))
			}
		}
	}
	slices.SortFunc(e.rows[tCustomAttribute], func(a, b []uint32) int { return cmp.Compare(a[0], b[0]) })
}

func (e *encoder) base(t Type) uint32 {
	switch {
	case t.Base == "":
		return 0
	case len(t.BaseArgs) > 0:
		return e.add(tTypeSpec, e.blob(Generic(t.Base, t.BaseArgs...)(e)))<<2 | 2
	}
	return e.typeToken(t.Base)
}

func (e *encoder) attributeCtor(attr string) uint32 {
	if _, ok := e.ctors[attr]; !ok {
		typeRef := e.typeToken(attr) >> 2
		e.ctors[attr] = e.add(tMemberRef, typeRef<<3|1, e.str(".ctor"), e.blob(ctorSig))<<3 | 3
	}
	return e.ctors[attr]
}

// fillTables põe uma linha vazia em cada tabela sem linhas.
func (e *encoder) fillTables() {
	for t, cols := range schema {
		if cols != nil && len(e.rows[t]) == 0 {
			e.add(t, make([]uint32, len(cols))...)
		}
	}
}

func (e *encoder) width(c column, heapSizes byte) int {
	switch {
	case c.width != 0:
		return c.width
	case c.heap != 0:
		if heapSizes&c.heap != 0 {
			return 4
		}
		return 2
	}
	for _, t := range c.tables {
		if len(e.rows[t]) >= 1<<(16-c.tagBits) {
			return 4
		}
	}
	return 2
}

// tables escreve o stream de tabelas (II.24.2.6).
func (e *encoder) tables(heapSizes byte) []byte {
	le := binary.LittleEndian
	var valid uint64
	var counts, body []byte
	for t, rows := range e.rows {
		if len(rows) == 0 {
			continue
		}
		valid |= 1 << t
		counts = le.AppendUint32(counts, uint32(len(rows)))
		widths := make([]int, len(schema[t]))
		for i, c := range schema[t] {
			widths[i] = e.width(c, heapSizes)
		}
		for _, row := range rows {
			for i, width := range widths {
				if width == 4 {
					body = le.AppendUint32(body, row[i])
				} else {
					body = le.AppendUint16(body, uint16(row[i]))
				}
			}
		}
	}
	out := []byte{0, 0, 0, 0, 2, 0, heapSizes, 1}
	out = le.AppendUint64(out, valid)
	out = le.AppendUint64(out, 0x16003301FA00) // tabelas ordenadas
	return append(append(out, counts...), body...)
}

type heap struct {
	name string
	data []byte
}

// metadataRoot junta os streams sob a assinatura BSJB (II.24.2.1).
func metadataRoot(heaps []heap) []byte {
	le := binary.LittleEndian
	root := []byte("BSJB\x01\x00\x01\x00\x00\x00\x00\x00\x0c\x00\x00\x00v4.0.30319\x00\x00")
	root = le.AppendUint16(root, 0)
	root = le.AppendUint16(root, uint16(len(heaps)))
	size := len(root)
	for _, h := range heaps {
		size += 8 + len(zeroPad([]byte(h.name+"\x00"), 4))
	}
	var body []byte
	for _, h := range heaps {
		root = le.AppendUint32(root, uint32(size+len(body)))
		body = zeroPad(append(body, h.data...), 4)
		root = le.AppendUint32(root, uint32((len(h.data)+3)&^3))
		root = append(root, zeroPad([]byte(h.name+"\x00"), 4)...)
	}
	return append(root, body...)
}

// portableExecutable embrulha os metadados em um PE32 com uma seção e o cabeçalho CLI.
func portableExecutable(metadata []byte) []byte {
	const (
		peOffset   = 0x80
		headerSize = 0x200
		sectionRVA = 0x2000
		cliSize    = 72
	)
	le := binary.LittleEndian
	section := le.AppendUint32(nil, cliSize)
	section = le.AppendUint16(section, 2) // versão 2.5 do runtime
	section = le.AppendUint16(section, 5)
	section = le.AppendUint32(section, sectionRVA+cliSize)
	section = le.AppendUint32(section, uint32(len(metadata)))
	section = le.AppendUint32(section, 1) // ILONLY
	section = append(zeroPad(section, cliSize), metadata...)
	virtualSize := uint32(len(section))
	section = zeroPad(section, headerSize)

	optional := pe.OptionalHeader32{
		Magic: 0x10B, ImageBase: 0x10000000, SectionAlignment: sectionRVA, FileAlignment: headerSize,
		MajorOperatingSystemVersion: 4, MajorSubsystemVersion: 4,
		SizeOfImage: sectionRVA + (virtualSize+sectionRVA-1)&^(sectionRVA-1), SizeOfHeaders: headerSize,
		Subsystem: 3, NumberOfRvaAndSizes: 16,
	}
	optional.DataDirectory[14] = pe.DataDirectory{VirtualAddress: sectionRVA, Size: cliSize}

	out := make([]byte, peOffset)
	copy(out, "MZ")
	le.PutUint32(out[0x3C:], peOffset)
	out = append(out, "PE\x00\x00"...)
	for _, header := range []any{
		pe.FileHeader{Machine: 0x14C, NumberOfSections: 1, SizeOfOptionalHeader: uint16(binary.Size(optional)), Characteristics: 0x2102},
		optional,
		pe.SectionHeader32{
			Name: [8]uint8{'.', 't', 'e', 'x', 't'}, VirtualSize: virtualSize, VirtualAddress: sectionRVA,
			SizeOfRawData: uint32(len(section)), PointerToRawData: headerSize, Characteristics: 0x60000020,
		},
	} {
		out, _ = binary.Append(out, le, header)
	}
	return append(zeroPad(out, headerSize), section...)
}

// zeroPad completa b com zeros até um múltiplo de n.
func zeroPad(b []byte, n int) []byte {
	return append(b, make([]byte, (n-len(b)%n)%n)...)
}
