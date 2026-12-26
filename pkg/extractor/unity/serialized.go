package unity

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	classIDGameObject    = 1
	classIDMonoBehaviour = 114
	classIDMonoScript    = 115
)

// Tamanho em bytes do menor registro de cada tabela, somando só os campos que
// existem em todas as versões do formato. O nó tem o mesmo tamanho mínimo em todas.
const (
	minTypeSize   = 4
	minObjectSize = 16
	minNodeSize   = 24
)

// SerializedType descreve um tipo registrado na tabela Types de um SerializedFile.
type SerializedType struct {
	ClassID         int32
	IsStripped      bool
	ScriptTypeIndex int16
	Root            *TypeNode
}

// ObjectEntry representa um objeto serializado dentro de um SerializedFile.
type ObjectEntry struct {
	PathID              int64
	ByteStart           int64
	ByteSize            uint32
	TypeID              int32
	ClassID             int32
	File                *SerializedFile
	MetaByteStartOffset int
	MetaByteSizeOffset  int
}

// RawBytes devolve os bytes brutos do objeto no SerializedFile.
func (o *ObjectEntry) RawBytes() ([]byte, error) {
	size := int64(o.ByteSize)
	if o.ByteStart < 0 || o.ByteStart > int64(len(o.File.raw))-size {
		return nil, errOutOfBounds
	}
	return o.File.raw[o.ByteStart : o.ByteStart+size], nil
}

// SerializedFile representa um arquivo .assets, level* ou CAB-* da Unity.
type SerializedFile struct {
	Name           string
	Version        uint32
	UnityVersion   string
	LittleEndian   bool
	EnableTypeTree bool
	DataOffset     int64
	Types          []SerializedType
	Objects        []*ObjectEntry
	ObjectByPathID map[int64]*ObjectEntry
	Externals      []string
	raw            []byte
}

// PPtr aponta para um objeto em outro SerializedFile (ou no mesmo se FileID == 0).
type PPtr struct {
	FileID int32
	PathID int64
}

// MonoScriptInfo guarda a identidade C# de um MonoScript.
type MonoScriptInfo struct {
	Name      string
	ClassName string
	Namespace string
	Assembly  string
}

// FullName devolve "Namespace.ClassName" (ou "ClassName" se sem namespace).
func (m MonoScriptInfo) FullName() string {
	return fullClassName(m.Namespace, m.ClassName)
}

// ParseSerializedFile analisa o cabeçalho e índices de um SerializedFile.
func ParseSerializedFile(name string, data []byte) (*SerializedFile, error) {
	r := newBinReader(data, false)

	metaSize, err := r.readUint32()
	if err != nil {
		return nil, err
	}
	fileSize32, err := r.readUint32()
	if err != nil {
		return nil, err
	}
	version, err := r.readUint32()
	if err != nil {
		return nil, err
	}
	dataOffset32, err := r.readUint32()
	if err != nil {
		return nil, err
	}

	sf := &SerializedFile{
		Name:           name,
		Version:        version,
		EnableTypeTree: true,
		ObjectByPathID: make(map[int64]*ObjectEntry),
		raw:            data,
	}

	fileSize := int64(fileSize32)
	dataOffset := int64(dataOffset32)
	var bigEndian bool
	if version >= 9 {
		bigEndian, err = r.readBool()
		if err != nil {
			return nil, err
		}
		if _, err := r.readBytes(3); err != nil {
			return nil, err
		}
		if version >= 22 {
			metaSize, err = r.readUint32()
			if err != nil {
				return nil, err
			}
			fileSize, err = r.readInt64()
			if err != nil {
				return nil, err
			}
			dataOffset, err = r.readInt64()
			if err != nil {
				return nil, err
			}
			if _, err := r.readInt64(); err != nil { // unknown
				return nil, err
			}
		}
	} else {
		r.pos = int(fileSize) - int(metaSize)
		if r.pos < 0 {
			return nil, errOutOfBounds
		}
		bigEndian, err = r.readBool()
		if err != nil {
			return nil, err
		}
	}
	_ = metaSize
	_ = fileSize
	sf.DataOffset = dataOffset
	sf.LittleEndian = !bigEndian
	r.setLittleEndian(sf.LittleEndian)

	if version >= 7 {
		uv, err := r.readCString()
		if err != nil {
			return nil, err
		}
		sf.UnityVersion = uv
	}
	if version >= 8 {
		if _, err := r.readInt32(); err != nil { // targetPlatform
			return nil, err
		}
	}
	if version >= 13 {
		ett, err := r.readBool()
		if err != nil {
			return nil, err
		}
		sf.EnableTypeTree = ett
	}

	typeCount, err := r.readCount(minTypeSize)
	if err != nil {
		return nil, err
	}
	sf.Types = make([]SerializedType, typeCount)
	for i := range typeCount {
		st, err := parseSerializedType(r, version, sf.EnableTypeTree, false)
		if err != nil {
			return nil, fmt.Errorf("type %d: %w", i, err)
		}
		sf.Types[i] = st
	}

	var bigIDEnabled int32
	if version >= 7 && version < 14 {
		bigIDEnabled, err = r.readInt32()
		if err != nil {
			return nil, err
		}
	}

	objCount, err := r.readCount(minObjectSize)
	if err != nil {
		return nil, err
	}
	sf.Objects = make([]*ObjectEntry, 0, objCount)
	for range objCount {
		var pathID int64
		if bigIDEnabled != 0 {
			pathID, err = r.readInt64()
		} else if version < 14 {
			var pid32 int32
			pid32, err = r.readInt32()
			pathID = int64(pid32)
		} else {
			r.align(4)
			pathID, err = r.readInt64()
		}
		if err != nil {
			return nil, err
		}

		metaByteStartOff := r.pos
		var byteStart int64
		if version >= 22 {
			byteStart, err = r.readInt64()
		} else {
			var bs32 uint32
			bs32, err = r.readUint32()
			byteStart = int64(bs32)
		}
		if err != nil {
			return nil, err
		}
		byteStart += dataOffset

		metaByteSizeOff := r.pos
		byteSize, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		typeID, err := r.readInt32()
		if err != nil {
			return nil, err
		}

		classID := typeID
		if version < 16 {
			cid16, err := r.readUint16()
			if err != nil {
				return nil, err
			}
			classID = int32(cid16)
		} else if int(typeID) >= 0 && int(typeID) < len(sf.Types) {
			classID = sf.Types[typeID].ClassID
		}

		if version < 11 {
			if _, err := r.readUint16(); err != nil { // isDestroyed
				return nil, err
			}
		}
		if version >= 11 && version < 17 {
			if _, err := r.readInt16(); err != nil { // scriptTypeIndex
				return nil, err
			}
		}
		if version == 15 || version == 16 {
			if _, err := r.readByte(); err != nil { // isStripped
				return nil, err
			}
		}

		entry := &ObjectEntry{
			PathID:              pathID,
			ByteStart:           byteStart,
			ByteSize:            byteSize,
			TypeID:              typeID,
			ClassID:             classID,
			File:                sf,
			MetaByteStartOffset: metaByteStartOff,
			MetaByteSizeOffset:  metaByteSizeOff,
		}
		sf.Objects = append(sf.Objects, entry)
		sf.ObjectByPathID[pathID] = entry
	}

	if version >= 11 {
		scriptCount, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		for i := int32(0); i < scriptCount; i++ {
			if _, err := r.readInt32(); err != nil {
				return nil, err
			}
			if version < 14 {
				if _, err := r.readInt32(); err != nil {
					return nil, err
				}
			} else {
				r.align(4)
				if _, err := r.readInt64(); err != nil {
					return nil, err
				}
			}
		}
	}

	extCount, err := r.readCount(1)
	if err != nil {
		return nil, err
	}
	sf.Externals = make([]string, extCount)
	for i := range extCount {
		if version >= 6 {
			if _, err := r.readCString(); err != nil { // tempEmpty
				return nil, err
			}
		}
		if version >= 5 {
			if _, err := r.readBytes(16); err != nil { // guid
				return nil, err
			}
			if _, err := r.readInt32(); err != nil { // type
				return nil, err
			}
		}
		p, err := r.readCString()
		if err != nil {
			return nil, err
		}
		sf.Externals[i] = p
	}

	return sf, nil
}

func parseSerializedType(r *binReader, version uint32, enableTypeTree, isRefType bool) (SerializedType, error) {
	var st SerializedType
	st.ScriptTypeIndex = -1

	cid, err := r.readInt32()
	if err != nil {
		return st, err
	}
	st.ClassID = cid

	if version >= 16 {
		b, err := r.readBool()
		if err != nil {
			return st, err
		}
		st.IsStripped = b
	}
	if version >= 17 {
		idx, err := r.readInt16()
		if err != nil {
			return st, err
		}
		st.ScriptTypeIndex = idx
	}
	if version >= 13 {
		if (isRefType && st.ScriptTypeIndex >= 0) || (version < 16 && cid < 0) || (version >= 16 && cid == classIDMonoBehaviour) {
			if _, err := r.readBytes(16); err != nil { // script_id
				return st, err
			}
		}
		if _, err := r.readBytes(16); err != nil { // old_type_hash
			return st, err
		}
	}
	if enableTypeTree {
		var ttSize int32 = 1
		if version >= 23 {
			if _, err := r.readBytes(16); err != nil { // content hash
				return st, err
			}
			ttSize, err = r.readInt32()
			if err != nil {
				return st, err
			}
		}
		if version >= 12 || version == 10 {
			if version < 23 || ttSize != 0 {
				root, err := parseTypeTreeBlob(r, version)
				if err != nil {
					return st, err
				}
				st.Root = root
			}
		}
		if version >= 21 {
			if isRefType {
				for range 3 {
					if _, err := r.readCString(); err != nil {
						return st, err
					}
				}
			} else {
				depLen, err := r.readInt32()
				if err != nil {
					return st, err
				}
				if depLen > 0 {
					if _, err := r.readBytes(int(depLen) * 4); err != nil {
						return st, err
					}
				}
			}
		}
	}
	return st, nil
}

type rawTTNode struct {
	level      uint8
	typeOffset uint32
	nameOffset uint32
	byteSize   int32
	metaFlag   int32
}

func parseTypeTreeBlob(r *binReader, version uint32) (*TypeNode, error) {
	nodeCount, err := r.readInt32()
	if err != nil {
		return nil, err
	}
	strBufSize, err := r.readInt32()
	if err != nil {
		return nil, err
	}
	if nodeCount <= 0 {
		if strBufSize > 0 {
			if _, err := r.readBytes(int(strBufSize)); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}

	if int(nodeCount) > r.remaining()/minNodeSize {
		return nil, errOutOfBounds
	}
	rawNodes := make([]rawTTNode, nodeCount)
	for i := int32(0); i < nodeCount; i++ {
		if _, err := r.readUint16(); err != nil { // version
			return nil, err
		}
		lvl, err := r.readByte()
		if err != nil {
			return nil, err
		}
		if _, err := r.readByte(); err != nil { // typeFlags
			return nil, err
		}
		tOff, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		nOff, err := r.readUint32()
		if err != nil {
			return nil, err
		}
		bSize, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		if _, err := r.readInt32(); err != nil { // index
			return nil, err
		}
		mFlag, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		if version >= 19 {
			if _, err := r.readUint64(); err != nil { // refTypeHash
				return nil, err
			}
		}
		rawNodes[i] = rawTTNode{
			level:      lvl,
			typeOffset: tOff,
			nameOffset: nOff,
			byteSize:   bSize,
			metaFlag:   mFlag,
		}
	}

	strBuf, err := r.readBytes(int(strBufSize))
	if err != nil {
		return nil, err
	}

	nodes := make([]*TypeNode, nodeCount)
	for i, rn := range rawNodes {
		nodes[i] = &TypeNode{
			Type:     resolveTTString(strBuf, rn.typeOffset),
			Name:     resolveTTString(strBuf, rn.nameOffset),
			ByteSize: rn.byteSize,
			MetaFlag: rn.metaFlag,
			Level:    rn.level,
		}
	}

	var stack []*TypeNode
	for _, n := range nodes {
		for len(stack) > 0 && stack[len(stack)-1].Level >= n.Level {
			stack = stack[:len(stack)-1]
		}
		if len(stack) > 0 {
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, n)
		}
		stack = append(stack, n)
	}
	return nodes[0], nil
}

func resolveTTString(buf []byte, off uint32) string {
	if (off & 0x80000000) != 0 {
		if s, ok := commonTypeStrings[off&0x7FFFFFFF]; ok {
			return s
		}
		return ""
	}
	idx := int(off)
	if idx < 0 || idx >= len(buf) {
		return ""
	}
	end := idx
	for end < len(buf) && buf[end] != 0 {
		end++
	}
	return string(buf[idx:end])
}

// ReadMonoScript extrai a identidade C# de um objeto MonoScript (ClassID 115).
func (o *ObjectEntry) ReadMonoScript() (MonoScriptInfo, error) {
	raw, err := o.RawBytes()
	if err != nil {
		return MonoScriptInfo{}, err
	}
	r := newBinReader(raw, o.File.LittleEndian)
	name, err := r.readAlignedString()
	if err != nil {
		return MonoScriptInfo{}, err
	}
	if _, err := r.readInt32(); err != nil { // m_ExecutionOrder
		return MonoScriptInfo{}, err
	}
	if _, err := r.readBytes(16); err != nil { // m_PropertiesHash
		return MonoScriptInfo{}, err
	}
	cls, err := r.readAlignedString()
	if err != nil {
		return MonoScriptInfo{}, err
	}
	ns, err := r.readAlignedString()
	if err != nil {
		return MonoScriptInfo{}, err
	}
	asm, err := r.readAlignedString()
	if err != nil {
		return MonoScriptInfo{}, err
	}
	return MonoScriptInfo{
		Name:      name,
		ClassName: cls,
		Namespace: ns,
		Assembly:  strings.TrimSuffix(asm, ".dll"),
	}, nil
}

// ReadMonoBehaviourScriptPPtr lê apenas o PPtr m_Script do cabeçalho padrão de MonoBehaviour.
func (o *ObjectEntry) ReadMonoBehaviourScriptPPtr() (PPtr, error) {
	raw, err := o.RawBytes()
	if err != nil {
		return PPtr{}, err
	}
	r := newBinReader(raw, o.File.LittleEndian)
	// m_GameObject: FileID (4) + PathID (8)
	if _, err := r.readInt32(); err != nil {
		return PPtr{}, err
	}
	if _, err := r.readInt64(); err != nil {
		return PPtr{}, err
	}
	// m_Enabled: UInt8 (1) + align(4)
	if _, err := r.readByte(); err != nil {
		return PPtr{}, err
	}
	r.align(4)
	fid, err := r.readInt32()
	if err != nil {
		return PPtr{}, err
	}
	pid, err := r.readInt64()
	if err != nil {
		return PPtr{}, err
	}
	return PPtr{FileID: fid, PathID: pid}, nil
}

// ReadGameObjectComponents lê a lista de PPtrs dos componentes de um GameObject (ClassID 1).
func (o *ObjectEntry) ReadGameObjectComponents() ([]PPtr, error) {
	raw, err := o.RawBytes()
	if err != nil {
		return nil, err
	}
	r := newBinReader(raw, o.File.LittleEndian)
	count, err := r.readInt32()
	if err != nil {
		return nil, err
	}
	if count < 0 || count > 4096 {
		return nil, fmt.Errorf("invalid GameObject component count %d", count)
	}
	out := make([]PPtr, count)
	for i := int32(0); i < count; i++ {
		fid, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		pid, err := r.readInt64()
		if err != nil {
			return nil, err
		}
		out[i] = PPtr{FileID: fid, PathID: pid}
	}
	return out, nil
}

// ResolvePPtr resolve um PPtr a partir de um SerializedFile usando o mapa por nome base.
func ResolvePPtr(from *SerializedFile, p PPtr, filesByBase map[string]*SerializedFile) *ObjectEntry {
	if p.PathID == 0 || from == nil {
		return nil
	}
	target := from
	if p.FileID > 0 {
		target = filesByBase[externalBase(from, p)]
		if target == nil {
			return nil
		}
	}
	return target.ObjectByPathID[p.PathID]
}

// externalBase devolve o nome, em minúsculas, do arquivo externo para o qual p
// aponta, ou "" se p não aponta para um.
func externalBase(from *SerializedFile, p PPtr) string {
	idx := int(p.FileID) - 1
	if idx < 0 || idx >= len(from.Externals) {
		return ""
	}
	return strings.ToLower(filepath.Base(strings.ReplaceAll(from.Externals[idx], "\\", "/")))
}

var commonTypeStrings = map[uint32]string{
	0: "AABB", 5: "AnimationClip", 19: "AnimationCurve", 34: "AnimationState",
	49: "Array", 55: "Base", 60: "BitField", 69: "bitset", 76: "bool",
	81: "char", 86: "ColorRGBA", 96: "Component", 106: "data", 111: "deque",
	117: "double", 124: "dynamic_array", 138: "FastPropertyName", 155: "first",
	161: "float", 167: "Font", 172: "GameObject", 183: "Generic Mono",
	196: "GradientNEW", 208: "GUID", 213: "GUIStyle", 222: "int", 226: "list",
	231: "long long", 241: "map", 245: "Matrix4x4f", 256: "MdFour",
	263: "MonoBehaviour", 277: "MonoScript", 288: "m_ByteSize", 299: "m_Curve",
	307: "m_EditorClassIdentifier", 331: "m_EditorHideFlags", 349: "m_Enabled",
	359: "m_ExtensionPtr", 374: "m_GameObject", 387: "m_Index", 395: "m_IsArray",
	405: "m_IsStatic", 416: "m_MetaFlag", 427: "m_Name", 434: "m_ObjectHideFlags",
	452: "m_PrefabInternal", 469: "m_PrefabParentObject", 490: "m_Script",
	499: "m_StaticEditorFlags", 519: "m_Type", 526: "m_Version", 536: "Object",
	543: "pair", 548: "PPtr<Component>", 564: "PPtr<GameObject>", 581: "PPtr<Material>",
	596: "PPtr<MonoBehaviour>", 616: "PPtr<MonoScript>", 633: "PPtr<Object>",
	646: "PPtr<Prefab>", 659: "PPtr<Sprite>", 672: "PPtr<TextAsset>",
	688: "PPtr<Texture>", 702: "PPtr<Texture2D>", 718: "PPtr<Transform>",
	734: "Prefab", 741: "Quaternionf", 753: "Rectf", 759: "RectInt",
	767: "RectOffset", 778: "second", 785: "set", 789: "short", 795: "size",
	800: "SInt16", 807: "SInt32", 814: "SInt64", 821: "SInt8",
	827: "staticvector", 840: "string", 847: "TextAsset", 857: "TextMesh",
	866: "Texture", 874: "Texture2D", 884: "Transform", 894: "TypelessData",
	907: "UInt16", 914: "UInt32", 921: "UInt64", 928: "UInt8",
	934: "unsigned int", 947: "unsigned long long", 966: "unsigned short",
	981: "vector", 988: "Vector2f", 997: "Vector3f", 1006: "Vector4f",
	1015: "m_ScriptingClassIdentifier", 1042: "Gradient", 1051: "Type*",
	1057: "int2_storage", 1070: "int3_storage", 1083: "BoundsInt",
	1093: "m_CorrespondingSourceObject", 1121: "m_PrefabInstance",
	1138: "m_PrefabAsset", 1152: "FileSize", 1161: "Hash128",
	1169: "RenderingLayerMask", 1188: "fixed_array", 1200: "EntityId",
	1209: "LoadableObjectId", 1226: "LoadableSceneId",
}
