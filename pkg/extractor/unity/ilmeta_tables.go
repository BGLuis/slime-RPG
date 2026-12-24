package unity

import (
	"encoding/binary"
	"fmt"
)

type memberRefRow struct {
	classTag uint8
	classIdx uint32
	name     string
}

type methodDefRow struct {
	name     string
	ownerIdx uint32 // 1-based TypeDef
}

type customAttrRow struct {
	parentTag uint8
	parentIdx uint32
	typeTag   uint8
	typeIdx   uint32
}

func (am *assemblyMeta) parseTables(data []byte) error {
	l, pos, err := parseTableLayout(data)
	if err != nil {
		return err
	}

	for t := 0; t <= 0x2C; t++ {
		cnt := int(l.rowCounts[t])
		if cnt == 0 {
			continue
		}
		rs := l.rowSize(t)
		if rs == 0 || pos+cnt*rs > len(data) {
			return fmt.Errorf("table 0x%02x unsupported or out of bounds", t)
		}
		rows := data[pos : pos+cnt*rs]
		switch t {
		case 0x01: // TypeRef
			am.readTypeRefs(rows, cnt, rs, l)
		case 0x02: // TypeDef
			am.readTypeDefs(rows, cnt, rs, l)
		case 0x04: // Field
			am.readFields(rows, cnt, rs, l)
		case 0x06: // MethodDef
			am.readMethodDefs(rows, cnt, rs, l)
		case 0x0A: // MemberRef
			am.readMemberRefs(rows, cnt, rs, l)
		case 0x0C: // CustomAttribute
			am.readCustomAttributes(rows, cnt, rs, l)
		case 0x1B: // TypeSpec
			am.readTypeSpecs(rows, cnt, rs, l)
		case 0x23: // AssemblyRef
			am.readAssemblyRefs(rows, cnt, rs, l)
		case 0x29: // NestedClass
			am.readNestedClasses(rows, cnt, rs, l)
		}
		pos += cnt * rs
	}

	am.linkTypeDefs()
	am.applyFieldAttributes()
	return nil
}

// tableLayout guarda o total de linhas de cada tabela do stream #~ e a largura, em bytes, dos
// índices de heap e dos índices codificados.
type tableLayout struct {
	rowCounts [64]uint32

	strIdx  int
	guidIdx int
	blobIdx int

	typeDefOrRef    int
	hasConstant     int
	hasCustomAttr   int
	hasFieldMarshal int
	hasDeclSec      int
	memberRefParent int
	hasSemantics    int
	methodDefOrRef  int
	memberForwarded int
	implementation  int
	customAttrType  int
	resolutionScope int
	typeOrMethodDef int
}

// parseTableLayout lê o cabeçalho do stream #~ e devolve também a posição da primeira linha.
func parseTableLayout(data []byte) (*tableLayout, int, error) {
	if len(data) < 24 {
		return nil, 0, errOutOfBounds
	}
	heapSizes := data[6]
	valid := binary.LittleEndian.Uint64(data[8:16])
	pos := 24

	l := &tableLayout{strIdx: 2, guidIdx: 2, blobIdx: 2}
	for t := 0; t < 64; t++ {
		if (valid & (uint64(1) << t)) != 0 {
			if pos+4 > len(data) {
				return nil, 0, errOutOfBounds
			}
			l.rowCounts[t] = binary.LittleEndian.Uint32(data[pos : pos+4])
			pos += 4
		}
	}

	if (heapSizes & 0x01) != 0 {
		l.strIdx = 4
	}
	if (heapSizes & 0x02) != 0 {
		l.guidIdx = 4
	}
	if (heapSizes & 0x04) != 0 {
		l.blobIdx = 4
	}

	l.typeDefOrRef = l.codedIdx(2, 0x02, 0x01, 0x1B)
	l.hasConstant = l.codedIdx(2, 0x04, 0x08, 0x17)
	l.hasCustomAttr = l.codedIdx(5, 0x06, 0x04, 0x01, 0x02, 0x08, 0x09, 0x0A, 0x00, 0x0E, 0x17, 0x14, 0x11, 0x1A, 0x1B, 0x20, 0x23, 0x26, 0x27, 0x28, 0x2A, 0x2C, 0x2B)
	l.hasFieldMarshal = l.codedIdx(1, 0x04, 0x08)
	l.hasDeclSec = l.codedIdx(2, 0x02, 0x06, 0x20)
	l.memberRefParent = l.codedIdx(3, 0x02, 0x01, 0x1A, 0x06, 0x1B)
	l.hasSemantics = l.codedIdx(1, 0x14, 0x17)
	l.methodDefOrRef = l.codedIdx(1, 0x06, 0x0A)
	l.memberForwarded = l.codedIdx(1, 0x04, 0x06)
	l.implementation = l.codedIdx(2, 0x26, 0x23, 0x27)
	l.customAttrType = l.codedIdx(3, -1, -1, 0x06, 0x0A, -1)
	l.resolutionScope = l.codedIdx(2, 0x00, 0x1A, 0x23, 0x01)
	l.typeOrMethodDef = l.codedIdx(1, 0x02, 0x06)
	return l, pos, nil
}

func (l *tableLayout) tblIdx(t int) int {
	if l.rowCounts[t] >= 65536 {
		return 4
	}
	return 2
}

func (l *tableLayout) codedIdx(bits int, tables ...int) int {
	threshold := uint32(1) << (16 - bits)
	for _, t := range tables {
		if t >= 0 && t < 64 && l.rowCounts[t] >= threshold {
			return 4
		}
	}
	return 2
}

// rowSize devolve 0 para uma tabela desconhecida.
func (l *tableLayout) rowSize(t int) int {
	switch t {
	case 0x01: // TypeRef
		return l.resolutionScope + l.strIdx*2
	case 0x02: // TypeDef
		return 4 + l.strIdx*2 + l.typeDefOrRef + l.tblIdx(0x04) + l.tblIdx(0x06)
	case 0x04: // Field
		return 2 + l.strIdx + l.blobIdx
	case 0x06: // MethodDef
		return 4 + 2 + 2 + l.strIdx + l.blobIdx + l.tblIdx(0x08)
	case 0x0A: // MemberRef
		return l.memberRefParent + l.strIdx + l.blobIdx
	case 0x0C: // CustomAttribute
		return l.hasCustomAttr + l.customAttrType + l.blobIdx
	case 0x1B: // TypeSpec
		return l.blobIdx
	case 0x23: // AssemblyRef
		return 8 + 4 + l.blobIdx + l.strIdx*2 + l.blobIdx
	case 0x29: // NestedClass
		return l.tblIdx(0x02) * 2
	}
	return l.skippedRowSize(t)
}

// skippedRowSize cobre as tabelas que parseTables só pula.
func (l *tableLayout) skippedRowSize(t int) int {
	switch t {
	case 0x00: // Module
		return 2 + l.strIdx + l.guidIdx*3
	case 0x03: // FieldPtr
		return l.tblIdx(0x04)
	case 0x05: // MethodPtr
		return l.tblIdx(0x06)
	case 0x07: // ParamPtr
		return l.tblIdx(0x08)
	case 0x08: // Param
		return 2 + 2 + l.strIdx
	case 0x09: // InterfaceImpl
		return l.tblIdx(0x02) + l.typeDefOrRef
	case 0x0B: // Constant
		return 2 + l.hasConstant + l.blobIdx
	case 0x0D: // FieldMarshal
		return l.hasFieldMarshal + l.blobIdx
	case 0x0E: // DeclSecurity
		return 2 + l.hasDeclSec + l.blobIdx
	case 0x0F: // ClassLayout
		return 2 + 4 + l.tblIdx(0x02)
	case 0x10: // FieldLayout
		return 4 + l.tblIdx(0x04)
	case 0x11: // StandAloneSig
		return l.blobIdx
	case 0x12: // EventMap
		return l.tblIdx(0x02) + l.tblIdx(0x14)
	case 0x13: // EventPtr
		return l.tblIdx(0x14)
	case 0x14: // Event
		return 2 + l.strIdx + l.typeDefOrRef
	case 0x15: // PropertyMap
		return l.tblIdx(0x02) + l.tblIdx(0x17)
	case 0x16: // PropertyPtr
		return l.tblIdx(0x17)
	case 0x17: // Property
		return 2 + l.strIdx + l.blobIdx
	case 0x18: // MethodSemantics
		return 2 + l.tblIdx(0x06) + l.hasSemantics
	case 0x19: // MethodImpl
		return l.tblIdx(0x02) + l.methodDefOrRef*2
	case 0x1A: // ModuleRef
		return l.strIdx
	case 0x1C: // ImplMap
		return 2 + l.memberForwarded + l.strIdx + l.tblIdx(0x1A)
	case 0x1D: // FieldRVA
		return 4 + l.tblIdx(0x04)
	case 0x20: // Assembly
		return 4 + 8 + 4 + l.blobIdx + l.strIdx*2
	case 0x21: // AssemblyProcessor
		return 4
	case 0x22: // AssemblyOS
		return 12
	case 0x26: // File
		return 4 + l.strIdx + l.blobIdx
	case 0x27: // ExportedType
		return 4 + 4 + l.strIdx*2 + l.implementation
	case 0x28: // ManifestResource
		return 4 + 4 + l.strIdx + l.implementation
	case 0x2A: // GenericParam
		return 2 + 2 + l.typeOrMethodDef + l.strIdx
	case 0x2B: // MethodSpec
		return l.methodDefOrRef + l.blobIdx
	case 0x2C: // GenericParamConstraint
		return l.tblIdx(0x2A) + l.typeDefOrRef
	}
	return 0
}

func readIdx(data []byte, p int, sz int) uint32 {
	if sz == 4 {
		return binary.LittleEndian.Uint32(data[p : p+4])
	}
	return uint32(binary.LittleEndian.Uint16(data[p : p+2]))
}

func (am *assemblyMeta) readTypeRefs(rows []byte, cnt, rs int, l *tableLayout) {
	am.typeRefs = make([]typeRefRow, cnt)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		scope := readIdx(rows, rp, l.resolutionScope)
		nOff := readIdx(rows, rp+l.resolutionScope, l.strIdx)
		nsOff := readIdx(rows, rp+l.resolutionScope+l.strIdx, l.strIdx)
		am.typeRefs[i] = typeRefRow{
			scopeTag: uint8(scope & 0x03),
			scopeIdx: scope >> 2,
			name:     am.readString(nOff),
			ns:       am.readString(nsOff),
		}
	}
}

func (am *assemblyMeta) readTypeDefs(rows []byte, cnt, rs int, l *tableLayout) {
	am.typeDefs = make([]*typeDefInfo, cnt)
	methodStarts := make([]uint32, cnt)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		flags := binary.LittleEndian.Uint32(rows[rp : rp+4])
		nOff := readIdx(rows, rp+4, l.strIdx)
		nsOff := readIdx(rows, rp+4+l.strIdx, l.strIdx)
		ext := readIdx(rows, rp+4+l.strIdx*2, l.typeDefOrRef)
		fList := readIdx(rows, rp+4+l.strIdx*2+l.typeDefOrRef, l.tblIdx(0x04))
		mList := readIdx(rows, rp+4+l.strIdx*2+l.typeDefOrRef+l.tblIdx(0x04), l.tblIdx(0x06))
		methodStarts[i] = mList
		am.typeDefs[i] = &typeDefInfo{
			asm:        am,
			rowID:      uint32(i + 1),
			flags:      flags,
			name:       am.readString(nOff),
			ns:         am.readString(nsOff),
			extendsTag: uint8(ext & 0x03),
			extendsIdx: ext >> 2,
			fieldStart: fList,
		}
	}
	for i := 0; i < cnt; i++ {
		if i+1 < cnt {
			am.typeDefs[i].fieldEnd = am.typeDefs[i+1].fieldStart
		} else {
			am.typeDefs[i].fieldEnd = l.rowCounts[0x04] + 1
		}
	}
	am.methodStarts = methodStarts
}

func (am *assemblyMeta) readFields(rows []byte, cnt, rs int, l *tableLayout) {
	am.fields = make([]fieldRow, cnt)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		fl := binary.LittleEndian.Uint16(rows[rp : rp+2])
		nOff := readIdx(rows, rp+2, l.strIdx)
		sOff := readIdx(rows, rp+2+l.strIdx, l.blobIdx)
		am.fields[i] = fieldRow{
			flags:     fl,
			name:      am.readString(nOff),
			sigOffset: sOff,
		}
	}
}

func (am *assemblyMeta) readMethodDefs(rows []byte, cnt, rs int, l *tableLayout) {
	am.methodDefs = make([]methodDefRow, cnt)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		nOff := readIdx(rows, rp+8, l.strIdx)
		am.methodDefs[i] = methodDefRow{name: am.readString(nOff)}
	}
}

func (am *assemblyMeta) readMemberRefs(rows []byte, cnt, rs int, l *tableLayout) {
	am.memberRefs = make([]memberRefRow, cnt)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		cls := readIdx(rows, rp, l.memberRefParent)
		nOff := readIdx(rows, rp+l.memberRefParent, l.strIdx)
		am.memberRefs[i] = memberRefRow{
			classTag: uint8(cls & 0x07),
			classIdx: cls >> 3,
			name:     am.readString(nOff),
		}
	}
}

func (am *assemblyMeta) readCustomAttributes(rows []byte, cnt, rs int, l *tableLayout) {
	am.customAttrs = make([]customAttrRow, cnt)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		par := readIdx(rows, rp, l.hasCustomAttr)
		typ := readIdx(rows, rp+l.hasCustomAttr, l.customAttrType)
		am.customAttrs[i] = customAttrRow{
			parentTag: uint8(par & 0x1F),
			parentIdx: par >> 5,
			typeTag:   uint8(typ & 0x07),
			typeIdx:   typ >> 3,
		}
	}
}

func (am *assemblyMeta) readTypeSpecs(rows []byte, cnt, rs int, l *tableLayout) {
	am.typeSpecs = make([]uint32, cnt)
	for i := 0; i < cnt; i++ {
		am.typeSpecs[i] = readIdx(rows, i*rs, l.blobIdx)
	}
}

func (am *assemblyMeta) readAssemblyRefs(rows []byte, cnt, rs int, l *tableLayout) {
	am.assemblyRefs = make([]string, cnt)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		nOff := readIdx(rows, rp+12+l.blobIdx, l.strIdx)
		am.assemblyRefs[i] = am.readString(nOff)
	}
}

func (am *assemblyMeta) readNestedClasses(rows []byte, cnt, rs int, l *tableLayout) {
	sz := l.tblIdx(0x02)
	for i := 0; i < cnt; i++ {
		rp := i * rs
		nested := readIdx(rows, rp, sz)
		enclosing := readIdx(rows, rp+sz, sz)
		am.nestedClasses[nested] = enclosing
	}
}

// linkTypeDefs mapeia cada MethodDef para seu TypeDef dono e marca NestedClasses.
func (am *assemblyMeta) linkTypeDefs() {
	for i, td := range am.typeDefs {
		mStart := am.methodStarts[i]
		mEnd := uint32(len(am.methodDefs) + 1)
		if i+1 < len(am.typeDefs) {
			mEnd = am.methodStarts[i+1]
		}
		for m := mStart; m < mEnd && int(m)-1 < len(am.methodDefs); m++ {
			if m >= 1 {
				am.methodDefs[m-1].ownerIdx = td.rowID
			}
		}
	}
	for _, td := range am.typeDefs {
		if enc, ok := am.nestedClasses[td.rowID]; ok {
			td.isNested = true
			td.enclosingRow = enc
		}
	}
}

// applyFieldAttributes marca os campos pelos CustomAttributes.
func (am *assemblyMeta) applyFieldAttributes() {
	for _, ca := range am.customAttrs {
		if ca.parentTag != 0x01 { // tag 1 = Field em HasCustomAttribute (0=MethodDef, 1=Field)
			continue
		}
		fIdx := int(ca.parentIdx) - 1
		if fIdx < 0 || fIdx >= len(am.fields) {
			continue
		}
		attrFull := am.resolveCustomAttrTypeName(ca)
		switch attrFull {
		case "UnityEngine.SerializeField", "UnityEngine.SerializeReference":
			am.fields[fIdx].serializeField = true
		case "System.NonSerializedAttribute":
			am.fields[fIdx].nonSerialized = true
		}
	}
}

func (am *assemblyMeta) resolveCustomAttrTypeName(ca customAttrRow) string {
	switch ca.typeTag {
	case 2: // MethodDef (atributo definido na própria DLL)
		mdIdx := int(ca.typeIdx) - 1
		if mdIdx >= 0 && mdIdx < len(am.methodDefs) {
			tdIdx := int(am.methodDefs[mdIdx].ownerIdx) - 1
			if tdIdx >= 0 && tdIdx < len(am.typeDefs) {
				return fullClassName(am.typeDefs[tdIdx].ns, am.typeDefs[tdIdx].name)
			}
		}
	case 3: // MemberRef (atributo importado de outra DLL)
		mrIdx := int(ca.typeIdx) - 1
		if mrIdx >= 0 && mrIdx < len(am.memberRefs) {
			mr := am.memberRefs[mrIdx]
			switch mr.classTag {
			case 0: // TypeDef
				idx := int(mr.classIdx) - 1
				if idx >= 0 && idx < len(am.typeDefs) {
					return fullClassName(am.typeDefs[idx].ns, am.typeDefs[idx].name)
				}
			case 1: // TypeRef
				idx := int(mr.classIdx) - 1
				if idx >= 0 && idx < len(am.typeRefs) {
					return fullClassName(am.typeRefs[idx].ns, am.typeRefs[idx].name)
				}
			}
		}
	}
	return ""
}
