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
	if len(data) < 24 {
		return errOutOfBounds
	}
	heapSizes := data[6]
	valid := binary.LittleEndian.Uint64(data[8:16])
	pos := 24

	var rowCounts [64]uint32
	for t := 0; t < 64; t++ {
		if (valid & (uint64(1) << t)) != 0 {
			if pos+4 > len(data) {
				return errOutOfBounds
			}
			rowCounts[t] = binary.LittleEndian.Uint32(data[pos : pos+4])
			pos += 4
		}
	}

	strIdx := 2
	if (heapSizes & 0x01) != 0 {
		strIdx = 4
	}
	guidIdx := 2
	if (heapSizes & 0x02) != 0 {
		guidIdx = 4
	}
	blobIdx := 2
	if (heapSizes & 0x04) != 0 {
		blobIdx = 4
	}

	tblIdx := func(t int) int {
		if rowCounts[t] >= 65536 {
			return 4
		}
		return 2
	}
	codedIdx := func(bits int, tables ...int) int {
		threshold := uint32(1) << (16 - bits)
		for _, t := range tables {
			if t >= 0 && t < 64 && rowCounts[t] >= threshold {
				return 4
			}
		}
		return 2
	}

	typeDefOrRef := codedIdx(2, 0x02, 0x01, 0x1B)
	hasConstant := codedIdx(2, 0x04, 0x08, 0x17)
	hasCustomAttr := codedIdx(5, 0x06, 0x04, 0x01, 0x02, 0x08, 0x09, 0x0A, 0x00, 0x0E, 0x17, 0x14, 0x11, 0x1A, 0x1B, 0x20, 0x23, 0x26, 0x27, 0x28, 0x2A, 0x2C, 0x2B)
	hasFieldMarshal := codedIdx(1, 0x04, 0x08)
	hasDeclSec := codedIdx(2, 0x02, 0x06, 0x20)
	memberRefParent := codedIdx(3, 0x02, 0x01, 0x1A, 0x06, 0x1B)
	hasSemantics := codedIdx(1, 0x14, 0x17)
	methodDefOrRef := codedIdx(1, 0x06, 0x0A)
	memberForwarded := codedIdx(1, 0x04, 0x06)
	implementation := codedIdx(2, 0x26, 0x23, 0x27)
	customAttrType := codedIdx(3, -1, -1, 0x06, 0x0A, -1)
	resolutionScope := codedIdx(2, 0x00, 0x1A, 0x23, 0x01)
	typeOrMethodDef := codedIdx(1, 0x02, 0x06)

	rowSize := func(t int) int {
		switch t {
		case 0x00: // Module
			return 2 + strIdx + guidIdx*3
		case 0x01: // TypeRef
			return resolutionScope + strIdx*2
		case 0x02: // TypeDef
			return 4 + strIdx*2 + typeDefOrRef + tblIdx(0x04) + tblIdx(0x06)
		case 0x03: // FieldPtr
			return tblIdx(0x04)
		case 0x04: // Field
			return 2 + strIdx + blobIdx
		case 0x05: // MethodPtr
			return tblIdx(0x06)
		case 0x06: // MethodDef
			return 4 + 2 + 2 + strIdx + blobIdx + tblIdx(0x08)
		case 0x07: // ParamPtr
			return tblIdx(0x08)
		case 0x08: // Param
			return 2 + 2 + strIdx
		case 0x09: // InterfaceImpl
			return tblIdx(0x02) + typeDefOrRef
		case 0x0A: // MemberRef
			return memberRefParent + strIdx + blobIdx
		case 0x0B: // Constant
			return 2 + hasConstant + blobIdx
		case 0x0C: // CustomAttribute
			return hasCustomAttr + customAttrType + blobIdx
		case 0x0D: // FieldMarshal
			return hasFieldMarshal + blobIdx
		case 0x0E: // DeclSecurity
			return 2 + hasDeclSec + blobIdx
		case 0x0F: // ClassLayout
			return 2 + 4 + tblIdx(0x02)
		case 0x10: // FieldLayout
			return 4 + tblIdx(0x04)
		case 0x11: // StandAloneSig
			return blobIdx
		case 0x12: // EventMap
			return tblIdx(0x02) + tblIdx(0x14)
		case 0x13: // EventPtr
			return tblIdx(0x14)
		case 0x14: // Event
			return 2 + strIdx + typeDefOrRef
		case 0x15: // PropertyMap
			return tblIdx(0x02) + tblIdx(0x17)
		case 0x16: // PropertyPtr
			return tblIdx(0x17)
		case 0x17: // Property
			return 2 + strIdx + blobIdx
		case 0x18: // MethodSemantics
			return 2 + tblIdx(0x06) + hasSemantics
		case 0x19: // MethodImpl
			return tblIdx(0x02) + methodDefOrRef*2
		case 0x1A: // ModuleRef
			return strIdx
		case 0x1B: // TypeSpec
			return blobIdx
		case 0x1C: // ImplMap
			return 2 + memberForwarded + strIdx + tblIdx(0x1A)
		case 0x1D: // FieldRVA
			return 4 + tblIdx(0x04)
		case 0x20: // Assembly
			return 4 + 8 + 4 + blobIdx + strIdx*2
		case 0x21: // AssemblyProcessor
			return 4
		case 0x22: // AssemblyOS
			return 12
		case 0x23: // AssemblyRef
			return 8 + 4 + blobIdx + strIdx*2 + blobIdx
		case 0x26: // File
			return 4 + strIdx + blobIdx
		case 0x27: // ExportedType
			return 4 + 4 + strIdx*2 + implementation
		case 0x28: // ManifestResource
			return 4 + 4 + strIdx + implementation
		case 0x29: // NestedClass
			return tblIdx(0x02) * 2
		case 0x2A: // GenericParam
			return 2 + 2 + typeOrMethodDef + strIdx
		case 0x2B: // MethodSpec
			return methodDefOrRef + blobIdx
		case 0x2C: // GenericParamConstraint
			return tblIdx(0x2A) + typeDefOrRef
		}
		return 0
	}

	readIdx := func(p int, sz int) uint32 {
		if sz == 4 {
			return binary.LittleEndian.Uint32(data[p : p+4])
		}
		return uint32(binary.LittleEndian.Uint16(data[p : p+2]))
	}

	for t := 0; t <= 0x2C; t++ {
		cnt := int(rowCounts[t])
		if cnt == 0 {
			continue
		}
		rs := rowSize(t)
		if rs == 0 || pos+cnt*rs > len(data) {
			return fmt.Errorf("table 0x%02x unsupported or out of bounds", t)
		}
		base := pos
		switch t {
		case 0x01: // TypeRef
			am.typeRefs = make([]typeRefRow, cnt)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				scope := readIdx(rp, resolutionScope)
				nOff := readIdx(rp+resolutionScope, strIdx)
				nsOff := readIdx(rp+resolutionScope+strIdx, strIdx)
				am.typeRefs[i] = typeRefRow{
					scopeTag: uint8(scope & 0x03),
					scopeIdx: scope >> 2,
					name:     am.readString(nOff),
					ns:       am.readString(nsOff),
				}
			}
		case 0x02: // TypeDef
			am.typeDefs = make([]*typeDefInfo, cnt)
			methodStarts := make([]uint32, cnt)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				flags := binary.LittleEndian.Uint32(data[rp : rp+4])
				nOff := readIdx(rp+4, strIdx)
				nsOff := readIdx(rp+4+strIdx, strIdx)
				ext := readIdx(rp+4+strIdx*2, typeDefOrRef)
				fList := readIdx(rp+4+strIdx*2+typeDefOrRef, tblIdx(0x04))
				mList := readIdx(rp+4+strIdx*2+typeDefOrRef+tblIdx(0x04), tblIdx(0x06))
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
					am.typeDefs[i].fieldEnd = rowCounts[0x04] + 1
				}
			}
			am.methodStarts = methodStarts
		case 0x04: // Field
			am.fields = make([]fieldRow, cnt)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				fl := binary.LittleEndian.Uint16(data[rp : rp+2])
				nOff := readIdx(rp+2, strIdx)
				sOff := readIdx(rp+2+strIdx, blobIdx)
				am.fields[i] = fieldRow{
					flags:     fl,
					name:      am.readString(nOff),
					sigOffset: sOff,
				}
			}
		case 0x06: // MethodDef
			am.methodDefs = make([]methodDefRow, cnt)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				nOff := readIdx(rp+8, strIdx)
				am.methodDefs[i] = methodDefRow{name: am.readString(nOff)}
			}
		case 0x0A: // MemberRef
			am.memberRefs = make([]memberRefRow, cnt)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				cls := readIdx(rp, memberRefParent)
				nOff := readIdx(rp+memberRefParent, strIdx)
				am.memberRefs[i] = memberRefRow{
					classTag: uint8(cls & 0x07),
					classIdx: cls >> 3,
					name:     am.readString(nOff),
				}
			}
		case 0x0C: // CustomAttribute
			am.customAttrs = make([]customAttrRow, cnt)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				par := readIdx(rp, hasCustomAttr)
				typ := readIdx(rp+hasCustomAttr, customAttrType)
				am.customAttrs[i] = customAttrRow{
					parentTag: uint8(par & 0x1F),
					parentIdx: par >> 5,
					typeTag:   uint8(typ & 0x07),
					typeIdx:   typ >> 3,
				}
			}
		case 0x1B: // TypeSpec
			am.typeSpecs = make([]uint32, cnt)
			for i := 0; i < cnt; i++ {
				am.typeSpecs[i] = readIdx(base+i*rs, blobIdx)
			}
		case 0x23: // AssemblyRef
			am.assemblyRefs = make([]string, cnt)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				nOff := readIdx(rp+12+blobIdx, strIdx)
				am.assemblyRefs[i] = am.readString(nOff)
			}
		case 0x29: // NestedClass
			sz := tblIdx(0x02)
			for i := 0; i < cnt; i++ {
				rp := base + i*rs
				nested := readIdx(rp, sz)
				enclosing := readIdx(rp+sz, sz)
				am.nestedClasses[nested] = enclosing
			}
		}
		pos += cnt * rs
	}

	// Mapeia cada MethodDef para seu TypeDef dono e marca NestedClasses / CustomAttributes.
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

	return nil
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
