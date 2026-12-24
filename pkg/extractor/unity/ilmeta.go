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
	typeCache  map[string]cachedTree
	// typesRead conta os tipos lidos das assinaturas para a árvore em montagem.
	typesRead int
}

// cachedTree guarda também o erro, porque cada objeto da classe pede a árvore e
// chegar ao limite leva centenas de milissegundos.
type cachedTree struct {
	root *TypeNode
	err  error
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

// LoadMetadataPool lê todas as DLLs relevantes da pasta Managed/.
func LoadMetadataPool(managedDir string) (*MetadataPool, error) {
	pool := &MetadataPool{
		assemblies: make(map[string]*assemblyMeta),
		byFullName: make(map[string]*typeDefInfo),
		typeCache:  make(map[string]cachedTree),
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

// maxTreeTypes limita os tipos lidos para uma árvore, porque o limite de repetições
// vale por classe e, entre classes que se referenciam, os caminhos se multiplicam.
// Três classes em ciclo com cinco textos cada ainda cabem (uns 600 mil tipos, 170 MB).
const maxTreeTypes = 750_000

// GetMonoBehaviourNode gera o TypeNode completo de um MonoBehaviour/ScriptableObject.
func (p *MetadataPool) GetMonoBehaviourNode(asmName, fullName string) (*TypeNode, error) {
	cacheKey := strings.ToLower(strings.TrimSuffix(asmName, ".dll")) + "::" + fullName
	if tree, ok := p.typeCache[cacheKey]; ok {
		return tree.root, tree.err
	}
	td := p.findType(asmName, fullName)
	if td == nil {
		return nil, fmt.Errorf("type %s (%s) not found in Managed metadata", fullName, asmName)
	}

	p.typesRead = 0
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

	chain := p.inheritanceChain(td, map[string]int{})
	for _, entry := range chain {
		if isUnityBaseObject(entry.td.fullName) {
			continue
		}
		children := p.serializedFieldsOf(entry.td, entry.genArgs, map[string]int{})
		root.Children = append(root.Children, children...)
	}

	if p.typesRead > maxTreeTypes {
		err := fmt.Errorf("type tree of %s (%s) exceeds %d types: its classes reference each other too many times", fullName, asmName, maxTreeTypes)
		p.typeCache[cacheKey] = cachedTree{err: err}
		return nil, err
	}
	p.typeCache[cacheKey] = cachedTree{root: root}
	return root, nil
}

type chainEntry struct {
	td      *typeDefInfo
	genArgs []*TypeNode
}

func (p *MetadataPool) inheritanceChain(td *typeDefInfo, depth map[string]int, initialArgs ...*TypeNode) []chainEntry {
	var rev []chainEntry
	seen := map[*typeDefInfo]bool{}
	curTD := td
	curArgs := initialArgs
	for curTD != nil && !seen[curTD] {
		seen[curTD] = true
		rev = append(rev, chainEntry{td: curTD, genArgs: curArgs})
		curTD, curArgs = p.resolveBaseType(curTD, curArgs, depth)
	}
	out := make([]chainEntry, len(rev))
	for i := range rev {
		out[i] = rev[len(rev)-1-i]
	}
	return out
}

func (p *MetadataPool) resolveBaseType(td *typeDefInfo, curArgs []*TypeNode, depth map[string]int) (*typeDefInfo, []*TypeNode) {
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
			return p.resolveTypeSpec(td.asm, td.asm.typeSpecs[idx], curArgs, depth)
		}
	}
	return nil, nil
}

func (p *MetadataPool) resolveTypeSpec(am *assemblyMeta, sigOffset uint32, curArgs []*TypeNode, depth map[string]int) (*typeDefInfo, []*TypeNode) {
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
		argCount, ok := r.readArgCount()
		if !ok {
			return nil, nil
		}
		args := make([]*TypeNode, argCount)
		for i := uint32(0); i < argCount; i++ {
			args[i] = p.nodeFromTypeSig(am, "data", r, curArgs, depth)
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

// maxTypeNesting limita a subida pelos tipos externos, porque numa DLL corrompida
// um tipo pode estar aninhado nele mesmo, e o aninhamento de tipos numa assinatura.
const maxTypeNesting = 64

// outermostTypeRef sobe de um TypeRef aninhado até o tipo mais externo e devolve
// também o caminho dos aninhados, "/Externo/Interno".
func (am *assemblyMeta) outermostTypeRef(tr typeRefRow) (typeRefRow, string) {
	path := ""
	for range maxTypeNesting {
		idx := int(tr.scopeIdx) - 1
		if tr.scopeTag != 3 || idx < 0 || idx >= len(am.typeRefs) {
			break
		}
		path = "/" + tr.name + path
		tr = am.typeRefs[idx]
	}
	return tr, path
}

func (am *assemblyMeta) resolveTypeRefAssembly(tr typeRefRow) string {
	tr, _ = am.outermostTypeRef(tr)
	idx := int(tr.scopeIdx) - 1
	if tr.scopeTag == 2 && idx >= 0 && idx < len(am.assemblyRefs) { // AssemblyRef
		return am.assemblyRefs[idx]
	}
	return ""
}

func (am *assemblyMeta) resolveTypeRefFullName(tr typeRefRow) string {
	tr, path := am.outermostTypeRef(tr)
	return fullClassName(tr.ns, tr.name) + path
}

func (am *assemblyMeta) resolveTypeDefFullName(td *typeDefInfo) string {
	path := ""
	for range maxTypeNesting {
		idx := int(td.enclosingRow) - 1
		if !td.isNested || idx < 0 || idx >= len(am.typeDefs) {
			break
		}
		path = "/" + td.name + path
		td = am.typeDefs[idx]
	}
	return fullClassName(td.ns, td.name) + path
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
