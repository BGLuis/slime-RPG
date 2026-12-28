package unitytest

// FsmArray serializa uma variável de lista de string do PlayMaker: os campos de
// NamedVariable seguidos dos de FsmArray.
func FsmArray(name string, values ...string) Fields {
	items := make(Items, len(values))
	for i, v := range values {
		items[i] = v
	}
	const typeString = 4
	return Fields{
		false, name, "", false, false, // useVariable, name, tooltip, showInInspector, networkSync
		typeString, "UnityEngine.Object",
		Items{}, Items{}, Items{}, items, Items{}, Items{},
	}
}

// PlayMakerFSM monta um componente com as variáveis entre outros campos da FSM.
func PlayMakerFSM(pathID int64, variables ...Fields) AssetObject {
	fields := []any{"FSM", "State 1", Items{"everyFrame", "targetProperty"}}
	for _, v := range variables {
		fields = append(fields, v)
	}
	return monoBehaviour(pathID, PPtr{}, PPtr{FileID: 1, PathID: 1}, "", append(fields, "fim da FSM", 7)...)
}

// PlayMakerData monta um data.unity3d com os componentes na cena e um arquivo de texturas.
func PlayMakerData(objects ...AssetObject) []byte {
	return Bundle(
		BundleFile{Path: "level0", Data: SerializedFile([]string{"globalgamemanagers.assets"}, objects...)},
		BundleFile{Path: "sharedassets0.assets.resS", Data: []byte("bytes de textura")},
	)
}
