package unity

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ECMA-335 TypeDef / Field / ElementType constants.
const (
	fieldAttrStatic      = 0x0010
	fieldAttrInitOnly    = 0x0020
	fieldAttrLiteral     = 0x0040
	fieldAttrNotSerial   = 0x0080
	fieldAttrAccessMask  = 0x0007
	fieldAttrPublic      = 0x0006
	typeAttrInterface    = 0x0020
	typeAttrSerializable = 0x2000

	elemVoid        = 0x01
	elemBoolean     = 0x02
	elemChar        = 0x03
	elemI1          = 0x04
	elemU1          = 0x05
	elemI2          = 0x06
	elemU2          = 0x07
	elemI4          = 0x08
	elemU4          = 0x09
	elemI8          = 0x0a
	elemU8          = 0x0b
	elemR4          = 0x0c
	elemR8          = 0x0d
	elemString      = 0x0e
	elemValueType   = 0x11
	elemClass       = 0x12
	elemVar         = 0x13
	elemGenericInst = 0x15
	elemObject      = 0x1c
	elemSZArray     = 0x1d
	elemCModReqD    = 0x1f
	elemCModOpt     = 0x20
)

// MetadataPool carrega metadados ECMA-335 das DLLs gerenciadas da Unity para gerar TypeNodes.
type MetadataPool struct {
	assemblies map[string]*assemblyMeta
	byFullName map[string]*typeDefInfo // "Asm::Ns.Name" e fallback "Ns.Name"
	typeCache  map[string]*TypeNode
}

type assemblyMeta struct {
	name          string
	pool          *MetadataPool
	stringsHeap   []byte
	blobHeap      []byte
	typeRefs      []typeRefRow
	typeDefs      []*typeDefInfo
	methodStarts  []uint32
	fields        []fieldRow
	memberRefs    []memberRefRow
	methodDefs    []methodDefRow
	customAttrs   []customAttrRow
	typeSpecs     []uint32 // signature blob offset
	assemblyRefs  []string
	nestedClasses map[uint32]uint32 // nested TypeDef 1-based -> enclosing TypeDef 1-based
}

type typeRefRow struct {
	scopeTag uint8
	scopeIdx uint32
	name     string
	ns       string
}

type typeDefInfo struct {
	asm          *assemblyMeta
	rowID        uint32 // 1-based
	flags        uint32
	name         string
	ns           string
	fullName     string
	extendsTag   uint8
	extendsIdx   uint32
	fieldStart   uint32
	fieldEnd     uint32
	isNested     bool
	enclosingRow uint32
	isEnum       bool
	isValueType  bool
}

type fieldRow struct {
	flags          uint16
	name           string
	sigOffset      uint32
	serializeField bool
	nonSerialized  bool
}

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

// LoadMetadataPool lê todas as DLLs relevantes da pasta Managed/.
func LoadMetadataPool(managedDir string) (*MetadataPool, error) {
	pool := &MetadataPool{
		assemblies: make(map[string]*assemblyMeta),
		byFullName: make(map[string]*typeDefInfo),
		typeCache:  make(map[string]*TypeNode),
	}

	entries, err := os.ReadDir(managedDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".dll") {
			continue
		}
		asmName := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		am, err := parseAssemblyMeta(filepath.Join(managedDir, e.Name()), asmName, pool)
		if err != nil {
			continue // ignora DLLs nativas ou não-CLI
		}
		pool.assemblies[strings.ToLower(asmName)] = am
	}

	for _, am := range pool.assemblies {
		for _, td := range am.typeDefs {
			td.fullName = am.resolveTypeDefFullName(td)
			td.isEnum = am.isTypeEnum(td)
			td.isValueType = am.isTypeValueType(td)
			key := strings.ToLower(am.name) + "::" + td.fullName
			pool.byFullName[key] = td
			if _, exists := pool.byFullName[td.fullName]; !exists {
				pool.byFullName[td.fullName] = td
			}
		}
	}
	return pool, nil
}

func (p *MetadataPool) findType(asmName, fullName string) *typeDefInfo {
	if asmName != "" {
		if td := p.byFullName[strings.ToLower(strings.TrimSuffix(asmName, ".dll"))+"::"+fullName]; td != nil {
			return td
		}
	}
	return p.byFullName[fullName]
}

// GetMonoBehaviourNode gera o TypeNode completo de um MonoBehaviour/ScriptableObject.
func (p *MetadataPool) GetMonoBehaviourNode(asmName, fullName string) (*TypeNode, error) {
	cacheKey := strings.ToLower(strings.TrimSuffix(asmName, ".dll")) + "::" + fullName
	if n, ok := p.typeCache[cacheKey]; ok {
		return n, nil
	}
	td := p.findType(asmName, fullName)
	if td == nil {
		return nil, fmt.Errorf("type %s (%s) not found in Managed metadata", fullName, asmName)
	}

	root := &TypeNode{
		Type: td.name,
		Name: "Base",
		Children: []*TypeNode{
			pptrNode("PPtr<GameObject>", "m_GameObject", kAlignBytes),
			{Type: "UInt8", Name: "m_Enabled", MetaFlag: kAlignBytes},
			pptrNode("PPtr<MonoScript>", "m_Script", kAlignBytes),
			stringNode("m_Name", kAlignBytes),
		},
	}

	chain := p.inheritanceChain(td)
	for _, entry := range chain {
		if isUnityBaseObject(entry.td.fullName) {
			continue
		}
		children := p.serializedFieldsOf(entry.td, entry.genArgs, map[string]int{})
		root.Children = append(root.Children, children...)
	}

	p.typeCache[cacheKey] = root
	return root, nil
}

type chainEntry struct {
	td      *typeDefInfo
	genArgs []*TypeNode
}

func (p *MetadataPool) inheritanceChain(td *typeDefInfo, initialArgs ...*TypeNode) []chainEntry {
	var rev []chainEntry
	seen := map[*typeDefInfo]bool{}
	curTD := td
	curArgs := initialArgs
	for curTD != nil && !seen[curTD] {
		seen[curTD] = true
		rev = append(rev, chainEntry{td: curTD, genArgs: curArgs})
		curTD, curArgs = p.resolveBaseType(curTD, curArgs)
	}
	out := make([]chainEntry, len(rev))
	for i := range rev {
		out[i] = rev[len(rev)-1-i]
	}
	return out
}

func (p *MetadataPool) resolveBaseType(td *typeDefInfo, curArgs []*TypeNode) (*typeDefInfo, []*TypeNode) {
	if td.extendsIdx == 0 {
		return nil, nil
	}
	switch td.extendsTag {
	case 0: // TypeDef
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(td.asm.typeDefs) {
			return td.asm.typeDefs[idx], nil
		}
	case 1: // TypeRef
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(td.asm.typeRefs) {
			tr := td.asm.typeRefs[idx]
			asm := td.asm.resolveTypeRefAssembly(tr)
			full := td.asm.resolveTypeRefFullName(tr)
			return p.findType(asm, full), nil
		}
	case 2: // TypeSpec (ex. UnityEvent<T>, GenericRestraint<string>, AssetReferenceT<T>)
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(td.asm.typeSpecs) {
			return p.resolveTypeSpec(td.asm, td.asm.typeSpecs[idx], curArgs)
		}
	}
	return nil, nil
}

func (p *MetadataPool) resolveTypeSpec(am *assemblyMeta, sigOffset uint32, curArgs []*TypeNode) (*typeDefInfo, []*TypeNode) {
	blob := am.readBlob(sigOffset)
	if len(blob) == 0 {
		return nil, nil
	}
	r := newSigReader(blob)
	et, ok := r.readByte()
	if !ok {
		return nil, nil
	}
	if et == elemGenericInst {
		_, _ = r.readByte()
		tok, ok := r.readCompressedUint()
		if !ok {
			return nil, nil
		}
		argCount, _ := r.readCompressedUint()
		args := make([]*TypeNode, argCount)
		for i := uint32(0); i < argCount; i++ {
			args[i] = p.nodeFromTypeSig(am, "data", r, curArgs, map[string]int{})
		}
		return p.resolveTypeDefOrRefToken(am, tok), args
	}
	if et == elemClass || et == elemValueType {
		tok, ok := r.readCompressedUint()
		if !ok {
			return nil, nil
		}
		return p.resolveTypeDefOrRefToken(am, tok), nil
	}
	return nil, nil
}

// DerivesFrom verifica se a classe fullName herda de targetBase (ou é igual a ela).
func (p *MetadataPool) baseTypeOnly(td *typeDefInfo) *typeDefInfo {
	if td.extendsIdx == 0 {
		return nil
	}
	switch td.extendsTag {
	case 0:
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(td.asm.typeDefs) {
			return td.asm.typeDefs[idx]
		}
	case 1:
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(td.asm.typeRefs) {
			tr := td.asm.typeRefs[idx]
			return p.findType(td.asm.resolveTypeRefAssembly(tr), td.asm.resolveTypeRefFullName(tr))
		}
	case 2:
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(td.asm.typeSpecs) {
			blob := td.asm.readBlob(td.asm.typeSpecs[idx])
			r := newSigReader(blob)
			if et, ok := r.readByte(); ok && (et == elemGenericInst || et == elemClass || et == elemValueType) {
				if et == elemGenericInst {
					_, _ = r.readByte()
				}
				if tok, ok := r.readCompressedUint(); ok {
					return p.resolveTypeDefOrRefToken(td.asm, tok)
				}
			}
		}
	}
	return nil
}

func (p *MetadataPool) hasAncestor(td *typeDefInfo, targetFull string) bool {
	seen := map[*typeDefInfo]bool{}
	for cur := td; cur != nil && !seen[cur]; cur = p.baseTypeOnly(cur) {
		seen[cur] = true
		if cur.fullName == targetFull {
			return true
		}
	}
	return false
}

func (p *MetadataPool) DerivesFrom(asmName, fullName, targetBase string) bool {
	td := p.findType(asmName, fullName)
	if td == nil {
		return false
	}
	return p.hasAncestor(td, targetBase)
}

func (p *MetadataPool) serializedFieldsOf(td *typeDefInfo, genArgs []*TypeNode, depth map[string]int) []*TypeNode {
	var out []*TypeNode
	for fIdx := td.fieldStart; fIdx < td.fieldEnd; fIdx++ {
		if int(fIdx)-1 < 0 || int(fIdx)-1 >= len(td.asm.fields) {
			continue
		}
		f := td.asm.fields[fIdx-1]
		if !isUnitySerializedField(f) {
			continue
		}
		node := p.buildFieldNode(td.asm, f.name, f.sigOffset, genArgs, depth)
		if node != nil {
			out = append(out, node)
		}
	}
	return out
}

func isUnitySerializedField(f fieldRow) bool {
	if (f.flags & (fieldAttrStatic | fieldAttrLiteral | fieldAttrInitOnly)) != 0 {
		return false
	}
	if f.nonSerialized || (f.flags&fieldAttrNotSerial) != 0 {
		return false
	}
	isPublic := (f.flags & fieldAttrAccessMask) == fieldAttrPublic
	return isPublic || f.serializeField
}

func (p *MetadataPool) buildFieldNode(am *assemblyMeta, name string, sigOffset uint32, genArgs []*TypeNode, depth map[string]int) *TypeNode {
	blob := am.readBlob(sigOffset)
	if len(blob) < 2 || blob[0] != 0x06 { // FIELD sig
		return nil
	}
	r := newSigReader(blob[1:])
	return p.nodeFromTypeSig(am, name, r, genArgs, depth)
}

func (p *MetadataPool) nodeFromTypeSig(am *assemblyMeta, name string, r *sigReader, genArgs []*TypeNode, depth map[string]int) *TypeNode {
	// Pula custom modifiers (CMOD_OPT / CMOD_REQD)
	for {
		b, ok := r.peek()
		if !ok || (b != elemCModOpt && b != elemCModReqD) {
			break
		}
		r.readByte()
		_, _ = r.readCompressedUint()
	}

	et, ok := r.readByte()
	if !ok {
		return nil
	}
	switch et {
	case elemBoolean:
		return &TypeNode{Type: "UInt8", Name: name, MetaFlag: kAlignBytes}
	case elemChar:
		return &TypeNode{Type: "UInt16", Name: name}
	case elemI1:
		return &TypeNode{Type: "SInt8", Name: name, MetaFlag: kAlignBytes}
	case elemU1:
		return &TypeNode{Type: "UInt8", Name: name, MetaFlag: kAlignBytes}
	case elemI2:
		return &TypeNode{Type: "SInt16", Name: name}
	case elemU2:
		return &TypeNode{Type: "UInt16", Name: name}
	case elemI4:
		return &TypeNode{Type: "int", Name: name}
	case elemU4:
		return &TypeNode{Type: "unsigned int", Name: name}
	case elemI8:
		return &TypeNode{Type: "SInt64", Name: name}
	case elemU8:
		return &TypeNode{Type: "UInt64", Name: name}
	case elemR4:
		return &TypeNode{Type: "float", Name: name}
	case elemR8:
		return &TypeNode{Type: "double", Name: name}
	case elemString:
		return stringNode(name, kAlignBytes)
	case elemVar:
		idx, ok := r.readCompressedUint()
		if !ok || int(idx) >= len(genArgs) || genArgs[idx] == nil {
			return nil
		}
		cloned := *genArgs[idx]
		cloned.Name = name
		return &cloned
	case elemSZArray:
		elemNode := p.nodeFromTypeSig(am, "data", r, genArgs, depth)
		if elemNode == nil {
			return nil
		}
		return vectorNode(elemNode.Type, name, elemNode)
	case elemGenericInst:
		isValueType, _ := r.readByte() // ELEMENT_TYPE_CLASS or ELEMENT_TYPE_VALUETYPE
		_ = isValueType
		tok, _ := r.readCompressedUint()
		argCount, _ := r.readCompressedUint()
		genTD := p.resolveTypeDefOrRefToken(am, tok)
		if genTD != nil && genTD.fullName == "System.Collections.Generic.List`1" && argCount == 1 {
			elemNode := p.nodeFromTypeSig(am, "data", r, genArgs, depth)
			if elemNode == nil {
				return nil
			}
			return vectorNode(elemNode.Type, name, elemNode)
		}
		subArgs := make([]*TypeNode, argCount)
		for i := uint32(0); i < argCount; i++ {
			subArgs[i] = p.nodeFromTypeSig(am, "data", r, genArgs, depth)
		}
		if genTD != nil && strings.HasPrefix(genTD.fullName, "UnityEngine.Events.UnityEvent") {
			if (genTD.flags&typeAttrSerializable) != 0 || genTD.fullName == "UnityEngine.Events.UnityEvent`1" {
				return p.unityEventNode(name, depth)
			}
			return nil
		}
		if genTD != nil && (genTD.isValueType || p.isSerializableType(genTD)) {
			return p.structOrClassNode(genTD, name, subArgs, depth)
		}
		return nil
	case elemValueType, elemClass:
		tok, _ := r.readCompressedUint()
		td := p.resolveTypeDefOrRefToken(am, tok)
		if td == nil {
			return p.fallbackKnownType(am, tok, name)
		}
		return p.nodeForTypeDef(td, name, depth)
	case elemObject:
		return nil
	}
	return nil
}

func (p *MetadataPool) fallbackKnownType(am *assemblyMeta, tok uint32, name string) *TypeNode {
	tag := uint8(tok & 0x03)
	idx := tok >> 2
	if tag == 1 && int(idx)-1 >= 0 && int(idx)-1 < len(am.typeRefs) {
		tr := am.typeRefs[idx-1]
		full := fullClassName(tr.ns, tr.name)
		if full == "UnityEngine.Vector2" {
			return vector2Node(name)
		}
		if full == "UnityEngine.Vector4" {
			return vector4Node(name)
		}
		if full == "UnityEngine.Color" {
			return colorNode(name)
		}
		if full == "UnityEngine.Color32" {
			return &TypeNode{Type: "Color32", Name: name, Children: []*TypeNode{{Type: "unsigned int", Name: "rgba"}}}
		}
	}
	return nil
}

func (p *MetadataPool) nodeForTypeDef(td *typeDefInfo, name string, depth map[string]int) *TypeNode {
	if td.isEnum {
		return &TypeNode{Type: "int", Name: name}
	}
	if p.derivesFromUnityObject(td) {
		return pptrNode("PPtr<$"+td.name+">", name, 0)
	}
	if strings.HasPrefix(td.fullName, "UnityEngine.Events.UnityEvent") {
		return p.unityEventNode(name, depth)
	}
	switch td.fullName {
	case "UnityEngine.Vector2":
		return vector2Node(name)
	case "UnityEngine.Vector3":
		return vector3Node(name)
	case "UnityEngine.Vector4":
		return vector4Node(name)
	case "UnityEngine.Color":
		return colorNode(name)
	case "UnityEngine.Color32":
		return &TypeNode{Type: "Color32", Name: name, Children: []*TypeNode{{Type: "unsigned int", Name: "rgba"}}}
	}
	if (td.flags&typeAttrInterface) != 0 || td.fullName == "System.Object" {
		return nil
	}
	if !td.isValueType && !p.isSerializableType(td) {
		return nil
	}
	return p.structOrClassNode(td, name, nil, depth)
}

func (p *MetadataPool) isSerializableType(td *typeDefInfo) bool {
	return (td.flags&typeAttrSerializable) != 0 || isUnitySerializableBuiltin(td.fullName)
}

func (p *MetadataPool) structOrClassNode(td *typeDefInfo, name string, genArgs []*TypeNode, depth map[string]int) *TypeNode {
	if depth[td.fullName] >= 6 {
		return nil
	}
	depth[td.fullName]++
	defer func() { depth[td.fullName]-- }()

	node := &TypeNode{Type: td.name, Name: name}
	chain := p.inheritanceChain(td, genArgs...)
	for _, entry := range chain {
		if isUnityBaseObject(entry.td.fullName) || entry.td.fullName == "System.Object" || entry.td.fullName == "System.ValueType" {
			continue
		}
		node.Children = append(node.Children, p.serializedFieldsOf(entry.td, entry.genArgs, depth)...)
	}
	return node
}

func (p *MetadataPool) unityEventNode(name string, depth map[string]int) *TypeNode {
	td := p.findType("UnityEngine.CoreModule", "UnityEngine.Events.UnityEventBase")
	if td == nil {
		td = p.findType("", "UnityEngine.Events.UnityEventBase")
	}
	if td != nil {
		return p.structOrClassNode(td, name, nil, depth)
	}
	return &TypeNode{Type: "UnityEvent", Name: name}
}

func (p *MetadataPool) derivesFromUnityObject(td *typeDefInfo) bool {
	return p.hasAncestor(td, "UnityEngine.Object")
}

func isUnityBaseObject(full string) bool {
	switch full {
	case "UnityEngine.Object", "UnityEngine.ScriptableObject", "UnityEngine.Component",
		"UnityEngine.Behaviour", "UnityEngine.MonoBehaviour", "System.Object", "System.ValueType":
		return true
	}
	return false
}

func isUnitySerializableBuiltin(full string) bool {
	switch full {
	case "UnityEngine.Events.UnityEventBase", "UnityEngine.Events.PersistentCallGroup",
		"UnityEngine.Events.PersistentCall", "UnityEngine.Events.ArgumentCache",
		"TMPro.VertexGradient", "UnityEngine.UI.FontData":
		return true
	}
	return false
}

func (p *MetadataPool) resolveTypeDefOrRefToken(am *assemblyMeta, tok uint32) *typeDefInfo {
	tag := uint8(tok & 0x03)
	idx := tok >> 2
	if idx == 0 {
		return nil
	}
	switch tag {
	case 0: // TypeDef
		if int(idx)-1 < len(am.typeDefs) {
			return am.typeDefs[idx-1]
		}
	case 1: // TypeRef
		if int(idx)-1 < len(am.typeRefs) {
			tr := am.typeRefs[idx-1]
			asm := am.resolveTypeRefAssembly(tr)
			return p.findType(asm, am.resolveTypeRefFullName(tr))
		}
	}
	return nil
}

func pptrNode(typ, name string, align int32) *TypeNode {
	return &TypeNode{
		Type:     typ,
		Name:     name,
		MetaFlag: align,
		Children: []*TypeNode{
			{Type: "int", Name: "m_FileID"},
			{Type: "SInt64", Name: "m_PathID"},
		},
	}
}

func stringNode(name string, align int32) *TypeNode {
	return &TypeNode{
		Type:     "string",
		Name:     name,
		MetaFlag: align,
		Children: []*TypeNode{
			{
				Type:     "Array",
				Name:     "Array",
				MetaFlag: kAlignBytes,
				Children: []*TypeNode{
					{Type: "int", Name: "size"},
					{Type: "char", Name: "data"},
				},
			},
		},
	}
}

func vectorNode(elemType, name string, elem *TypeNode) *TypeNode {
	return &TypeNode{
		Type: "vector",
		Name: name,
		Children: []*TypeNode{
			{
				Type:     "Array",
				Name:     "Array",
				MetaFlag: kAlignBytes,
				Children: []*TypeNode{
					{Type: "int", Name: "size"},
					elem,
				},
			},
		},
	}
}

func vector2Node(name string) *TypeNode {
	return &TypeNode{Type: "Vector2", Name: name, Children: []*TypeNode{{Type: "float", Name: "x"}, {Type: "float", Name: "y"}}}
}

func vector3Node(name string) *TypeNode {
	return &TypeNode{Type: "Vector3", Name: name, Children: []*TypeNode{{Type: "float", Name: "x"}, {Type: "float", Name: "y"}, {Type: "float", Name: "z"}}}
}

func vector4Node(name string) *TypeNode {
	return &TypeNode{Type: "Vector4", Name: name, Children: []*TypeNode{{Type: "float", Name: "x"}, {Type: "float", Name: "y"}, {Type: "float", Name: "z"}, {Type: "float", Name: "w"}}}
}

func colorNode(name string) *TypeNode {
	return &TypeNode{Type: "Color", Name: name, Children: []*TypeNode{{Type: "float", Name: "r"}, {Type: "float", Name: "g"}, {Type: "float", Name: "b"}, {Type: "float", Name: "a"}}}
}

// --- ECMA-335 PE & CLI Metadata parser ---

func parseAssemblyMeta(path, name string, pool *MetadataPool) (*assemblyMeta, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var cliDir pe.DataDirectory
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		if len(oh.DataDirectory) <= 14 {
			return nil, fmt.Errorf("no CLI directory")
		}
		cliDir = oh.DataDirectory[14]
	case *pe.OptionalHeader64:
		if len(oh.DataDirectory) <= 14 {
			return nil, fmt.Errorf("no CLI directory")
		}
		cliDir = oh.DataDirectory[14]
	default:
		return nil, fmt.Errorf("unknown PE optional header")
	}
	if cliDir.VirtualAddress == 0 || cliDir.Size == 0 {
		return nil, fmt.Errorf("not a .NET assembly")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	cliOff, ok := rvaToOffset(f.Sections, cliDir.VirtualAddress)
	if !ok || cliOff+32 > len(raw) {
		return nil, fmt.Errorf("invalid CLI header RVA")
	}
	metaRVA := binary.LittleEndian.Uint32(raw[cliOff+8 : cliOff+12])
	metaSize := binary.LittleEndian.Uint32(raw[cliOff+12 : cliOff+16])
	metaOff, ok := rvaToOffset(f.Sections, metaRVA)
	if !ok || metaOff+int(metaSize) > len(raw) {
		return nil, fmt.Errorf("invalid metadata RVA")
	}
	meta := raw[metaOff : metaOff+int(metaSize)]
	if len(meta) < 20 || binary.LittleEndian.Uint32(meta[:4]) != 0x424A5342 {
		return nil, fmt.Errorf("invalid BSJB signature")
	}

	verLen := int(binary.LittleEndian.Uint32(meta[12:16]))
	pos := 16 + verLen
	if pos%4 != 0 {
		pos += 4 - (pos % 4)
	}
	if pos+4 > len(meta) {
		return nil, errOutOfBounds
	}
	streamCount := int(binary.LittleEndian.Uint16(meta[pos+2 : pos+4]))
	pos += 4

	var tildeData, stringsData, blobData []byte
	for i := 0; i < streamCount; i++ {
		if pos+8 > len(meta) {
			return nil, errOutOfBounds
		}
		sOff := int(binary.LittleEndian.Uint32(meta[pos : pos+4]))
		sSize := int(binary.LittleEndian.Uint32(meta[pos+4 : pos+8]))
		pos += 8
		nameStart := pos
		for pos < len(meta) && meta[pos] != 0 {
			pos++
		}
		sName := string(meta[nameStart:pos])
		pos++
		if pos%4 != 0 {
			pos += 4 - (pos % 4)
		}
		if sOff+sSize > len(meta) {
			continue
		}
		switch sName {
		case "#~", "#-":
			tildeData = meta[sOff : sOff+sSize]
		case "#Strings":
			stringsData = meta[sOff : sOff+sSize]
		case "#Blob":
			blobData = meta[sOff : sOff+sSize]
		}
	}
	if tildeData == nil {
		return nil, fmt.Errorf("missing #~ metadata stream")
	}

	am := &assemblyMeta{
		name:          name,
		pool:          pool,
		stringsHeap:   stringsData,
		blobHeap:      blobData,
		nestedClasses: make(map[uint32]uint32),
	}
	if err := am.parseTables(tildeData); err != nil {
		return nil, err
	}
	return am, nil
}

func rvaToOffset(sections []*pe.Section, rva uint32) (int, bool) {
	for _, s := range sections {
		end := s.VirtualAddress + maxU32(s.VirtualSize, s.Size)
		if rva >= s.VirtualAddress && rva < end {
			return int(rva-s.VirtualAddress) + int(s.Offset), true
		}
	}
	return 0, false
}

func maxU32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func (am *assemblyMeta) readString(off uint32) string {
	idx := int(off)
	if idx <= 0 || idx >= len(am.stringsHeap) {
		return ""
	}
	end := idx
	for end < len(am.stringsHeap) && am.stringsHeap[end] != 0 {
		end++
	}
	return string(am.stringsHeap[idx:end])
}

func (am *assemblyMeta) readBlob(off uint32) []byte {
	idx := int(off)
	if idx <= 0 || idx >= len(am.blobHeap) {
		return nil
	}
	b0 := am.blobHeap[idx]
	var length int
	var start int
	switch {
	case (b0 & 0x80) == 0:
		length = int(b0)
		start = idx + 1
	case (b0&0xC0) == 0x80 && idx+1 < len(am.blobHeap):
		length = int(b0&0x3F)<<8 | int(am.blobHeap[idx+1])
		start = idx + 2
	case (b0&0xE0) == 0xC0 && idx+3 < len(am.blobHeap):
		length = int(b0&0x1F)<<24 | int(am.blobHeap[idx+1])<<16 | int(am.blobHeap[idx+2])<<8 | int(am.blobHeap[idx+3])
		start = idx + 4
	default:
		return nil
	}
	if start+length > len(am.blobHeap) {
		return nil
	}
	return am.blobHeap[start : start+length]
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

func (am *assemblyMeta) resolveTypeRefAssembly(tr typeRefRow) string {
	switch tr.scopeTag {
	case 3: // TypeRef (nested)
		idx := int(tr.scopeIdx) - 1
		if idx >= 0 && idx < len(am.typeRefs) {
			return am.resolveTypeRefAssembly(am.typeRefs[idx])
		}
	case 2: // AssemblyRef
		idx := int(tr.scopeIdx) - 1
		if idx >= 0 && idx < len(am.assemblyRefs) {
			return am.assemblyRefs[idx]
		}
	}
	return ""
}

func (am *assemblyMeta) resolveTypeRefFullName(tr typeRefRow) string {
	if tr.scopeTag == 3 { // TypeRef (nested)
		idx := int(tr.scopeIdx) - 1
		if idx >= 0 && idx < len(am.typeRefs) {
			return am.resolveTypeRefFullName(am.typeRefs[idx]) + "/" + tr.name
		}
	}
	return fullClassName(tr.ns, tr.name)
}

func (am *assemblyMeta) resolveTypeDefFullName(td *typeDefInfo) string {
	if !td.isNested || td.enclosingRow == 0 {
		return fullClassName(td.ns, td.name)
	}
	idx := int(td.enclosingRow) - 1
	if idx >= 0 && idx < len(am.typeDefs) {
		return am.resolveTypeDefFullName(am.typeDefs[idx]) + "/" + td.name
	}
	return fullClassName(td.ns, td.name)
}

func (am *assemblyMeta) baseTypeFullName(td *typeDefInfo) string {
	if td.extendsIdx == 0 {
		return ""
	}
	switch td.extendsTag {
	case 0:
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(am.typeDefs) {
			return fullClassName(am.typeDefs[idx].ns, am.typeDefs[idx].name)
		}
	case 1:
		idx := int(td.extendsIdx) - 1
		if idx >= 0 && idx < len(am.typeRefs) {
			return fullClassName(am.typeRefs[idx].ns, am.typeRefs[idx].name)
		}
	}
	return ""
}

func (am *assemblyMeta) isTypeEnum(td *typeDefInfo) bool {
	return am.baseTypeFullName(td) == "System.Enum"
}

func (am *assemblyMeta) isTypeValueType(td *typeDefInfo) bool {
	b := am.baseTypeFullName(td)
	return b == "System.ValueType" || b == "System.Enum"
}

// sigReader lê assinaturas comprimidas ECMA-335 (#Blob).
type sigReader struct {
	data []byte
	pos  int
}

func newSigReader(data []byte) *sigReader {
	return &sigReader{data: data}
}

func (s *sigReader) peek() (byte, bool) {
	if s.pos >= len(s.data) {
		return 0, false
	}
	return s.data[s.pos], true
}

func (s *sigReader) readByte() (byte, bool) {
	if s.pos >= len(s.data) {
		return 0, false
	}
	b := s.data[s.pos]
	s.pos++
	return b, true
}

func (s *sigReader) readCompressedUint() (uint32, bool) {
	b0, ok := s.readByte()
	if !ok {
		return 0, false
	}
	if (b0 & 0x80) == 0 {
		return uint32(b0), true
	}
	if (b0 & 0xC0) == 0x80 {
		b1, ok := s.readByte()
		if !ok {
			return 0, false
		}
		return uint32(b0&0x3F)<<8 | uint32(b1), true
	}
	if (b0 & 0xE0) == 0xC0 {
		b1, ok1 := s.readByte()
		b2, ok2 := s.readByte()
		b3, ok3 := s.readByte()
		if !ok1 || !ok2 || !ok3 {
			return 0, false
		}
		return uint32(b0&0x1F)<<24 | uint32(b1)<<16 | uint32(b2)<<8 | uint32(b3), true
	}
	return 0, false
}
