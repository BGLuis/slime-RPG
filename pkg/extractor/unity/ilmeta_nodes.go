package unity

import "strings"

func (p *MetadataPool) serializedFieldsOf(td *typeDefInfo, genArgs []*TypeNode, depth map[string]int) []*TypeNode {
	// A Unity grava as structs dela (LayerMask, Rect, Bounds, Vector2Int) pelo código
	// nativo, que leva também os campos privados.
	native := td.isValueType && strings.HasPrefix(td.fullName, "UnityEngine.")
	var out []*TypeNode
	for fIdx := td.fieldStart; fIdx < td.fieldEnd; fIdx++ {
		if int(fIdx)-1 < 0 || int(fIdx)-1 >= len(td.asm.fields) {
			continue
		}
		f := td.asm.fields[fIdx-1]
		if native {
			if (f.flags & (fieldAttrStatic | fieldAttrLiteral)) != 0 {
				continue
			}
		} else if !isUnitySerializedField(f) {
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
	if r.nesting >= maxTypeNesting {
		r.pos = len(r.data) // os tipos de fora leriam o resto no lugar errado
		return nil
	}
	p.typesRead++
	if p.typesRead > maxTreeTypes {
		return nil
	}
	r.nesting++
	defer func() { r.nesting-- }()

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
		return &TypeNode{Type: "UInt16", Name: name, MetaFlag: kAlignBytes}
	case elemI1:
		return &TypeNode{Type: "SInt8", Name: name, MetaFlag: kAlignBytes}
	case elemU1:
		return &TypeNode{Type: "UInt8", Name: name, MetaFlag: kAlignBytes}
	case elemI2:
		return &TypeNode{Type: "SInt16", Name: name, MetaFlag: kAlignBytes}
	case elemU2:
		return &TypeNode{Type: "UInt16", Name: name, MetaFlag: kAlignBytes}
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
		return vectorNode(elemNode.Type, name, arrayElement(elemNode))
	case elemGenericInst:
		isValueType, _ := r.readByte() // ELEMENT_TYPE_CLASS or ELEMENT_TYPE_VALUETYPE
		_ = isValueType
		tok, _ := r.readCompressedUint()
		argCount, ok := r.readArgCount()
		if !ok {
			return nil
		}
		genTD := p.resolveTypeDefOrRefToken(am, tok)
		if genTD != nil && genTD.fullName == "System.Collections.Generic.List`1" && argCount == 1 {
			elemNode := p.nodeFromTypeSig(am, "data", r, genArgs, depth)
			if elemNode == nil {
				return nil
			}
			return vectorNode(elemNode.Type, name, arrayElement(elemNode))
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
	case "UnityEngine.AnimationCurve":
		return animationCurveNode(name)
	case "UnityEngine.RectOffset":
		return &TypeNode{Type: "RectOffset", Name: name, Children: []*TypeNode{
			{Type: "int", Name: "m_Left"}, {Type: "int", Name: "m_Right"},
			{Type: "int", Name: "m_Top"}, {Type: "int", Name: "m_Bottom"},
		}}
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
	chain := p.inheritanceChain(td, depth, genArgs...)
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

// arrayElement tira o alinhamento do elemento: num array de bytes ou de bools só o
// array inteiro é alinhado.
func arrayElement(elem *TypeNode) *TypeNode {
	if len(elem.Children) > 0 || elem.MetaFlag&kAlignBytes == 0 {
		return elem
	}
	plain := *elem
	plain.MetaFlag &^= kAlignBytes
	return &plain
}

// animationCurveNode é o formato da Unity 2018.1 em diante, com os pesos das tangentes.
func animationCurveNode(name string) *TypeNode {
	key := &TypeNode{Type: "Keyframe", Name: "data", Children: []*TypeNode{
		{Type: "float", Name: "time"}, {Type: "float", Name: "value"},
		{Type: "float", Name: "inSlope"}, {Type: "float", Name: "outSlope"},
		{Type: "int", Name: "weightedMode"},
		{Type: "float", Name: "inWeight"}, {Type: "float", Name: "outWeight"},
	}}
	return &TypeNode{Type: "AnimationCurve", Name: name, Children: []*TypeNode{
		vectorNode("Keyframe", "m_Curve", key),
		{Type: "int", Name: "m_PreInfinity"},
		{Type: "int", Name: "m_PostInfinity"},
		{Type: "int", Name: "m_RotationOrder"},
	}}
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
