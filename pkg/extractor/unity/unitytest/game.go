package unitytest

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing/fstest"
)

// Assemblies descreve as DLLs de Managed/. As da engine variam de propósito a largura dos heaps, e
// UnityEngine.UI tem linhas em todas as tabelas: os tipos aninhados dela só são achados se o parser
// pular com o tamanho certo cada uma das que vêm antes de NestedClass.
func Assemblies() []Assembly {
	return []Assembly{mscorlib(), coreModule(), unityUI(), textMeshPro(), assemblyCSharp()}
}

func public(name string, typ Sig) Field { return Field{Name: name, Flags: FieldPublic, Type: typ} }

// serializeField é um campo não público que a Unity serializa por causa do atributo.
func serializeField(name string, access uint16, typ Sig) Field {
	return Field{Name: name, Flags: access, Type: typ, Attrs: []string{"UnityEngine.SerializeField"}}
}

func enum(name string, flags uint32) Type {
	return Type{Name: name, Flags: flags, Base: "System.Enum", Fields: []Field{public("value__", Int32)}}
}

func mscorlib() Assembly {
	return Assembly{Name: "mscorlib", Types: []Type{
		{Name: "System.Object", Flags: TypePublic | TypeSerializable},
		{Name: "System.ValueType", Flags: TypePublic | TypeSerializable, Base: "System.Object"},
		{Name: "System.Enum", Flags: TypePublic | TypeSerializable, Base: "System.ValueType"},
		{Name: "System.Attribute", Flags: TypePublic | TypeSerializable, Base: "System.Object"},
		{Name: "System.NonSerializedAttribute", Flags: TypePublic, Base: "System.Attribute"},
		{Name: "System.Runtime.CompilerServices.IsVolatile", Flags: TypePublic, Base: "System.Object"},
		{Name: "System.Collections.Generic.List`1", Flags: TypePublic | TypeSerializable, Base: "System.Object"},
		{Name: "System.Collections.Generic.HashSet`1", Flags: TypePublic, Base: "System.Object"},
	}}
}

func coreModule() Assembly {
	const serializable = TypePublic | TypeSerializable
	return Assembly{
		Name:      "UnityEngine.CoreModule",
		HeapSizes: 1,
		Refs: []Ref{{"mscorlib", []string{
			"System.Object", "System.ValueType", "System.Enum", "System.Attribute", "System.Collections.Generic.List`1",
		}}},
		Types: []Type{
			{Name: "UnityEngine.Object", Flags: TypePublic, Base: "System.Object"},
			{Name: "UnityEngine.GameObject", Flags: TypePublic, Base: "UnityEngine.Object"},
			{Name: "UnityEngine.Component", Flags: TypePublic, Base: "UnityEngine.Object"},
			{Name: "UnityEngine.Behaviour", Flags: TypePublic, Base: "UnityEngine.Component"},
			{Name: "UnityEngine.MonoBehaviour", Flags: TypePublic, Base: "UnityEngine.Behaviour"},
			{Name: "UnityEngine.ScriptableObject", Flags: TypePublic, Base: "UnityEngine.Object"},
			{Name: "UnityEngine.SerializeField", Flags: TypePublic, Base: "System.Attribute"},
			{Name: "UnityEngine.SerializeReference", Flags: TypePublic, Base: "System.Attribute"},
			{Name: "UnityEngine.Vector2", Flags: TypePublic, Base: "System.ValueType"},
			{Name: "UnityEngine.Vector3", Flags: TypePublic, Base: "System.ValueType"},
			{Name: "UnityEngine.Vector4", Flags: TypePublic, Base: "System.ValueType"},
			{Name: "UnityEngine.Color", Flags: TypePublic, Base: "System.ValueType"},
			{Name: "UnityEngine.Color32", Flags: TypePublic, Base: "System.ValueType"},
			{Name: "UnityEngine.LayerMask", Flags: TypePublic, Base: "System.ValueType", Fields: []Field{
				serializeField("m_Bits", FieldPrivate, Int32),
			}},
			enum("UnityEngine.Events.PersistentListenerMode", serializable),
			{Name: "UnityEngine.Events.PersistentCall", Flags: serializable, Base: "System.Object", Fields: []Field{
				serializeField("m_Target", FieldPrivate, Class("UnityEngine.Object")),
				serializeField("m_MethodName", FieldPrivate, String),
				serializeField("m_Mode", FieldPrivate, Struct("UnityEngine.Events.PersistentListenerMode")),
			}},
			{Name: "UnityEngine.Events.PersistentCallGroup", Flags: serializable, Base: "System.Object", Fields: []Field{
				serializeField("m_Calls", FieldPrivate, List(Class("UnityEngine.Events.PersistentCall"))),
			}},
			{Name: "UnityEngine.Events.UnityEventBase", Flags: serializable, Base: "System.Object", Fields: []Field{
				serializeField("m_PersistentCalls", FieldPrivate, Class("UnityEngine.Events.PersistentCallGroup")),
				{Name: "m_CallsDirty", Flags: FieldPrivate, Type: Bool},
			}},
			{Name: "UnityEngine.Events.UnityEvent", Flags: serializable, Base: "UnityEngine.Events.UnityEventBase"},
			{Name: "UnityEngine.Events.UnityEvent`1", Flags: serializable, Base: "UnityEngine.Events.UnityEventBase"},
		},
	}
}

func unityUI() Assembly {
	return Assembly{
		Name:       "UnityEngine.UI",
		HeapSizes:  4,
		EveryTable: true,
		Refs: []Ref{
			{"mscorlib", []string{"System.Object"}},
			{"UnityEngine.CoreModule", []string{
				"UnityEngine.MonoBehaviour", "UnityEngine.SerializeField", "UnityEngine.Events.UnityEvent", "UnityEngine.Events.UnityEvent`1",
			}},
		},
		Types: []Type{
			{Name: "UnityEngine.UI.FontData", Flags: TypePublic | TypeSerializable, Base: "System.Object", Fields: []Field{
				serializeField("m_FontSize", FieldPrivate, Int32),
				serializeField("m_BestFit", FieldPrivate, Bool),
			}},
			{Name: "UnityEngine.UI.Text", Flags: TypePublic, Base: "UnityEngine.MonoBehaviour", Fields: []Field{
				serializeField("m_FontData", FieldPrivate, Class("UnityEngine.UI.FontData")),
				serializeField("m_Text", FieldFamily, String),
			}},
			{Name: "UnityEngine.UI.Button", Flags: TypePublic, Base: "UnityEngine.MonoBehaviour"},
			{Name: "UnityEngine.UI.Button/ButtonClickedEvent", Flags: TypeNestedPublic | TypeSerializable, Base: "UnityEngine.Events.UnityEvent"},
			{Name: "UnityEngine.UI.Slider", Flags: TypePublic, Base: "UnityEngine.MonoBehaviour"},
			{Name: "UnityEngine.UI.Slider/SliderEvent", Flags: TypeNestedPublic | TypeSerializable, Base: "UnityEngine.Events.UnityEvent`1", BaseArgs: []Sig{Float}},
		},
	}
}

func textMeshPro() Assembly {
	return Assembly{
		Name:      "Unity.TextMeshPro",
		HeapSizes: 2,
		Refs:      []Ref{{"UnityEngine.CoreModule", []string{"UnityEngine.MonoBehaviour", "UnityEngine.SerializeField"}}},
		Types: []Type{
			{Name: "TMPro.TMP_Text", Flags: TypePublic, Base: "UnityEngine.MonoBehaviour", Fields: []Field{
				serializeField("m_text", FieldFamily, String),
				serializeField("m_isRightToLeft", FieldFamily, Bool),
			}},
			{Name: "TMPro.TextMeshPro", Flags: TypePublic, Base: "TMPro.TMP_Text"},
			{Name: "TMPro.TextMeshProUGUI", Flags: TypePublic, Base: "TMPro.TMP_Text"},
		},
	}
}

func assemblyCSharp() Assembly {
	const serializable = TypePublic | TypeSerializable
	scriptable := func(name string, fields ...Field) Type {
		return Type{Name: name, Flags: TypePublic, Base: "UnityEngine.ScriptableObject", Fields: fields}
	}
	types := []Type{
		{Name: "ANToolkit.Localization.TranslationJson", Flags: TypePublic, Base: "System.Object"},
		scriptable("Asuna.Core.IdentifiedAsset`1", public("Id", TypeParam(0))),
		{Name: "Asuna.Core.Range`1", Flags: serializable, Base: "System.Object", Fields: []Field{
			public("Min", TypeParam(0)), public("Max", TypeParam(0)),
		}},
	}
	// Os tipos seguintes têm tokens acima de 255, que usam os 2 bytes da forma compacta na
	// assinatura, o normal em um jogo real. O atributo deles é do tipo, não do campo de mesmo número.
	for i := range 64 {
		types = append(types, Type{
			Name: fmt.Sprintf("Asuna.Generated.Type%d", i), Flags: TypePublic, Base: "System.Object",
			Attrs: []string{"System.NonSerializedAttribute"},
		})
	}
	types = append(types,
		scriptable("Asuna.Dialogues.Dialogue",
			public("Guid", String),
			public("IgnoreLocalization", Bool),
			public("OnFinished", Class("UnityEngine.Events.UnityEvent")),
			public("Lines", List(Class("Asuna.Dialogues.DialogueLine"))),
		),
		enum("Asuna.Dialogues.Mood", serializable),
		Type{Name: "Asuna.Dialogues.DialogueLine", Flags: serializable, Base: "System.Object", Fields: []Field{
			public("LineID", String),
			public("IgnoreLocalization", Bool),
			public("Mood", Struct("Asuna.Dialogues.Mood")),
			public("BubbleOffset", Struct("UnityEngine.Vector2")),
			public("Text", String),
			public("persistentChoices", List(Class("Asuna.Dialogues.DialogueChoice"))),
		}},
		Type{Name: "Asuna.Dialogues.DialogueChoice", Flags: serializable, Base: "System.Object", Fields: []Field{
			public("ChoiceID", String),
			public("OnPicked", Class("UnityEngine.UI.Button/ButtonClickedEvent")),
			public("IgnoreLocalization", Bool),
			public("Text", String),
		}},

		Type{Name: "ANToolkit.Localization.UILocalization", Flags: TypePublic, Base: "UnityEngine.MonoBehaviour", Fields: []Field{
			public("guid", String),
			public("IgnoreTranslation", Bool),
			public("isPlaceholderText", Bool),
			public("textMeshPro", Class("TMPro.TextMeshProUGUI")),
			public("uiText", Class("UnityEngine.UI.Text")),
			serializeField("_originalText", FieldPrivate, String),
		}},
		scriptable("ANToolkit.Localization.Translation",
			public("Localized", List(Class("ANToolkit.Localization.LocalizedString")))),
		Type{Name: "ANToolkit.Localization.LocalizedString", Flags: serializable, Base: "System.Object", Fields: []Field{
			public("Identifier", String), public("originalText", String),
		}},

		// A base genérica passa por TypeSpec, e Id só tem tipo depois de aplicar o argumento.
		Type{Name: "Asuna.NewMissions.NewMission", Flags: TypePublic, Base: "Asuna.Core.IdentifiedAsset`1", BaseArgs: []Sig{Int32}, Fields: []Field{
			public("DisplayName", String),
			public("Description", String),
			public("Tasks", List(Class("Asuna.NewMissions.NewMissionTask"))),
		}},
		scriptable("Asuna.NewMissions.NewMissionTask", public("DefaultDisplayName", String)),

		scriptable("Asuna.Journal.JournalEntry",
			public("Category", String), public("Name", String), public("Contents", String)),

		// Os campos que não são serializados não ocupam bytes: se um deles entrar na árvore, ou se um
		// serializado sair, os textos que vêm depois são lidos no lugar errado.
		scriptable("Asuna.Items.Item",
			Field{Name: "Count", Flags: FieldPublic | FieldStatic, Type: Int32},
			Field{Name: "MaxStack", Flags: FieldPublic | FieldStatic | FieldLiteral, Type: Int32},
			Field{Name: "Owner", Flags: FieldPublic | FieldNotSerialized, Type: String},
			Field{Name: "Uses", Flags: FieldPrivate, Type: Int32},
			public("Stats", Struct("Asuna.Items.ItemStats")),
			public("Icon", Class("UnityEngine.GameObject")),
			public("TranslationGuid", String),
			public("Name", String),
			public("Description", String),
		),
		Type{Name: "Asuna.Items.ItemStats", Flags: serializable, Base: "System.ValueType", Fields: []Field{
			public("Stackable", Bool), public("Level", Int8), public("Rarity", Uint8),
			public("Price", Int32), public("Seed", Uint32), public("Created", Int64), public("Mask", Uint64),
			public("Weight", Float), public("DropRate", Double),
		}},
		Type{Name: "Asuna.Items.Equipment", Flags: TypePublic, Base: "Asuna.Items.Item", Fields: []Field{public("Slot", String)}},
		Type{Name: "Asuna.Items.Weapon", Flags: TypePublic, Base: "Asuna.Items.Equipment", Fields: []Field{public("Damage", Int32)}},
		scriptable("Asuna.Characters.Perk",
			public("TranslationGuid", String), public("Name", String), public("Description", String)),

		signatureProbe(),
		Type{Name: "Asuna.Core.IMarker", Flags: TypePublic | TypeInterface},
		Type{Name: "Asuna.Core.PlainClass", Flags: TypePublic, Base: "System.Object", Fields: []Field{public("Value", Int32)}},

		// SceneInfo é o último tipo: os campos dele vão até o fim da tabela Field.
		scriptable("ANToolkit.Level.SceneList", public("Infos", Array(Class("ANToolkit.Level.SceneInfo")))),
		Type{Name: "ANToolkit.Level.SceneInfo", Flags: serializable, Base: "System.Object", Fields: []Field{
			public("SceneID", String), public("DisplayName", String),
		}},
	)
	return Assembly{
		Name: "Assembly-CSharp",
		Refs: []Ref{
			{"mscorlib", []string{
				"System.Object", "System.ValueType", "System.Enum", "System.NonSerializedAttribute",
				"System.Runtime.CompilerServices.IsVolatile", "System.Collections.Generic.List`1", "System.Collections.Generic.HashSet`1",
			}},
			{"UnityEngine.CoreModule", []string{
				"UnityEngine.GameObject", "UnityEngine.MonoBehaviour", "UnityEngine.ScriptableObject",
				"UnityEngine.SerializeField", "UnityEngine.SerializeReference",
				"UnityEngine.Vector2", "UnityEngine.Vector3", "UnityEngine.Vector4", "UnityEngine.Color", "UnityEngine.Color32", "UnityEngine.LayerMask",
				"UnityEngine.Events.UnityEvent", "UnityEngine.Events.UnityEvent`1",
			}},
			{"UnityEngine.UI", []string{
				"UnityEngine.UI.FontData", "UnityEngine.UI.Text", "UnityEngine.UI.Button", "UnityEngine.UI.Button/ButtonClickedEvent",
				"UnityEngine.UI.Slider", "UnityEngine.UI.Slider/SliderEvent",
			}},
			{"Unity.TextMeshPro", []string{"TMPro.TextMeshProUGUI"}},
		},
		Types: types,
	}
}

// signatureProbe tem um campo de cada forma de assinatura. Nenhum objeto do jogo usa esta classe:
// os testes comparam só a árvore de tipos gerada para ela.
func signatureProbe() Type {
	return Type{Name: "Asuna.Core.SignatureProbe", Flags: TypePublic, Base: "UnityEngine.MonoBehaviour", Fields: []Field{
		public("Bool", Bool), public("Char", Char),
		public("Int8", Int8), public("Uint8", Uint8), public("Int16", Int16), public("Uint16", Uint16),
		public("Int32", Int32), public("Uint32", Uint32), public("Int64", Int64), public("Uint64", Uint64),
		public("Float", Float), public("Double", Double), public("String", String),
		public("Volatile", Volatile(Int32)),
		public("Strings", Array(String)),
		public("Numbers", List(Int32)),
		public("Enum", Struct("Asuna.Dialogues.Mood")),
		public("Vector2", Struct("UnityEngine.Vector2")),
		public("Vector3", Struct("UnityEngine.Vector3")),
		public("Vector4", Struct("UnityEngine.Vector4")),
		public("Color", Struct("UnityEngine.Color")),
		public("Color32", Struct("UnityEngine.Color32")),
		public("Mask", Struct("UnityEngine.LayerMask")),
		public("Reference", Class("UnityEngine.GameObject")),
		public("Range", Generic("Asuna.Core.Range`1", Float)),
		public("Event", Class("UnityEngine.Events.UnityEvent")),
		public("EventOf", Generic("UnityEngine.Events.UnityEvent`1", Bool)),
		public("SliderEvent", Class("UnityEngine.UI.Slider/SliderEvent")),
		serializeField("Private", FieldPrivate, Int32),
		{Name: "PrivateReference", Flags: FieldPrivate, Type: Class("UnityEngine.UI.FontData"), Attrs: []string{"UnityEngine.SerializeReference"}},

		{Name: "SkipPrivate", Flags: FieldPrivate, Type: Int32},
		{Name: "SkipStatic", Flags: FieldPublic | FieldStatic, Type: Int32},
		{Name: "SkipReadonly", Flags: FieldPublic | FieldInitOnly, Type: Int32},
		{Name: "SkipFlag", Flags: FieldPublic | FieldNotSerialized, Type: Int32},
		{Name: "SkipAttribute", Flags: FieldPublic, Type: Int32, Attrs: []string{"System.NonSerializedAttribute"}},
		public("SkipObject", Object),
		public("SkipInterface", Class("Asuna.Core.IMarker")),
		public("SkipPlainClass", Class("Asuna.Core.PlainClass")),
		public("SkipHashSet", Generic("System.Collections.Generic.HashSet`1", Int32)),
		public("SkipPlainClasses", List(Class("Asuna.Core.PlainClass"))),
	}}
}

// scripts são as classes com MonoScript em globalgamemanagers.assets, na ordem dos PathIDs.
var scripts = []struct{ assembly, class string }{
	{"Assembly-CSharp", "Asuna.Dialogues.Dialogue"},
	{"Assembly-CSharp", "ANToolkit.Localization.UILocalization"},
	{"Assembly-CSharp", "ANToolkit.Localization.Translation"},
	{"Assembly-CSharp", "Asuna.NewMissions.NewMission"},
	{"Assembly-CSharp", "Asuna.NewMissions.NewMissionTask"},
	{"Assembly-CSharp", "Asuna.Journal.JournalEntry"},
	{"Assembly-CSharp", "ANToolkit.Level.SceneList"},
	{"Assembly-CSharp", "Asuna.Items.Item"},
	{"Assembly-CSharp", "Asuna.Items.Weapon"},
	{"Assembly-CSharp", "Asuna.Characters.Perk"},
	{"Unity.TextMeshPro", "TMPro.TMP_Text"},
	{"Unity.TextMeshPro", "TMPro.TextMeshPro"},
	{"Unity.TextMeshPro", "TMPro.TextMeshProUGUI"},
	{"UnityEngine.UI", "UnityEngine.UI.Text"},
	{"UnityEngine.UI", "UnityEngine.UI.Button"},
}

func monoScript(pathID int64, assembly, class string) AssetObject {
	ns, name, _ := splitName(class)
	hash := Fields{0, 0, 0, 0}
	return AssetObject{PathID: pathID, ClassID: ClassMonoScript, Data: Payload(name, 0, hash, name, ns, assembly+".dll")}
}

// scriptRef aponta para o MonoScript da classe, visto de um arquivo em que
// globalgamemanagers.assets é o externo fileID (0 dentro dele mesmo).
func scriptRef(fileID int32, class string) PPtr {
	for i, s := range scripts {
		if s.class == class {
			return PPtr{fileID, int64(i + 1)}
		}
	}
	panic("unitytest: no MonoScript for " + class)
}

func monoBehaviour(pathID int64, gameObject, script PPtr, name string, fields ...any) AssetObject {
	header := Fields{gameObject, true, script, name}
	return AssetObject{PathID: pathID, ClassID: ClassMonoBehaviour, Data: Payload(header, Fields(fields))}
}

// Game devolve o jogo como uma árvore de arquivos; os.CopyFS a grava em disco.
func Game() fstest.MapFS {
	files := fstest.MapFS{}
	add := func(name string, data []byte) {
		files["Game_Data/"+name] = &fstest.MapFile{Data: data, Mode: 0o644}
	}
	for _, a := range Assemblies() {
		add("Managed/"+a.Name+".dll", a.Build())
	}
	// Vêm antes das outras DLLs na ordem de leitura e não podem interrompê-la.
	add("Managed/AkSoundEngine.dll", []byte("native library, not a .NET assembly"))
	add("Managed/Ads.dll", assemblyWithMissingRows())
	add("globalgamemanagers", sceneFile())
	add("globalgamemanagers.assets", scriptsFile())
	add("level0", uiFile())
	add("resources.assets", resourcesFile())
	add("level0.resS", []byte("texture data, not a SerializedFile"))
	add("level0.resource", []byte("audio data, not a SerializedFile"))
	add("boot.config", []byte("wait-for-native-debugger=0"))
	add("StreamingAssets/aa/StandaloneWindows64/broken.bundle", []byte("interrupted download"))
	add("StreamingAssets/aa/StandaloneWindows64/story.bundle", storyBundle())
	return files
}

// assemblyWithMissingRows é uma DLL válida até o stream de tabelas, que anuncia mais linhas do que tem.
func assemblyWithMissingRows() []byte {
	dll := Assembly{Name: "Ads"}.Build()
	tables := bytes.Index(dll, []byte{0, 0, 0, 0, 2, 0, 0, 1})
	binary.LittleEndian.PutUint32(dll[tables+24:], 1<<16) // linhas de Module
	return dll
}

func sceneFile() []byte {
	scene := func(id, name string) Fields { return Fields{id, name} }
	return SerializedFile([]string{"globalgamemanagers.assets"},
		monoBehaviour(1, PPtr{}, scriptRef(1, "ANToolkit.Level.SceneList"), "SceneList", Items{
			scene("harbor", "Old Harbor"),
			scene("", "Scene without id"),
			scene("debug", ""),
			scene("harbor", "Repeated scene"),
			scene("lab", "Laboratory"),
			scene("debug", "Debug Room"),
		}),
	)
}

func scriptsFile() []byte {
	var objects []AssetObject
	for i, s := range scripts {
		objects = append(objects, monoScript(int64(i+1), s.assembly, s.class))
	}
	// Tarefa em um arquivo diferente do da missão que a usa.
	objects = append(objects, monoBehaviour(100, PPtr{}, scriptRef(0, "Asuna.NewMissions.NewMissionTask"), "task_report", "Report to the captain"))
	return SerializedFile(nil, objects...)
}

func uiFile() []byte {
	script := func(class string) PPtr { return scriptRef(2, class) }
	text := func(id int64, class, value string) AssetObject {
		return monoBehaviour(id, PPtr{}, script(class), "", value, false)
	}
	localization := func(id int64, gameObject PPtr, guid string, ignore, placeholder bool, tmp, legacy PPtr, original string) AssetObject {
		return monoBehaviour(id, gameObject, script("ANToolkit.Localization.UILocalization"), "", guid, ignore, placeholder, tmp, legacy, original)
	}
	none := PPtr{}
	button := Payload(Items{PPtr{0, 14}, PPtr{0, 13}, PPtr{0, 24}, PPtr{0, 12}, PPtr{0, 16}}, 5, "ExitButton")
	return SerializedFile([]string{"resources.assets", "globalgamemanagers.assets"},
		text(10, "TMPro.TextMeshProUGUI", "New Game"),
		text(11, "TMPro.TextMeshProUGUI", ""),
		text(12, "TMPro.TextMeshPro", "Exit"),
		monoBehaviour(13, none, script("UnityEngine.UI.Button"), ""),
		// Os Transforms têm os bytes de um texto e de um GameObject: só a ClassID os distingue.
		AssetObject{PathID: 14, ClassID: ClassTransform, Data: text(14, "TMPro.TextMeshPro", "Transform read as text").Data},
		AssetObject{PathID: 15, ClassID: ClassGameObject, Data: button},
		AssetObject{PathID: 18, ClassID: ClassTransform, Data: button},
		text(16, "TMPro.TextMeshPro", "Second text of the button"),
		text(17, "TMPro.TMP_Text", "Load Game"),

		localization(20, PPtr{0, 15}, "ui-new", false, false, PPtr{0, 10}, PPtr{1, 50}, "Stale text"),
		localization(21, PPtr{0, 15}, "ui-options", false, false, PPtr{0, 11}, PPtr{1, 50}, "Stale text"),
		localization(22, PPtr{0, 999}, "ui-credits", false, false, none, none, "Credits"),
		localization(23, PPtr{0, 18}, "ui-later", false, false, none, none, ""),
		localization(24, PPtr{0, 15}, "ui-exit", false, false, none, none, "Stale text"),
		localization(25, none, "ui-later", false, false, none, none, "Second component wins"),
		localization(26, none, "ui-new", false, false, none, none, "Repeated guid"),
		localization(27, none, "", false, false, none, none, "Component without guid"),
		localization(28, none, "ui-ignored", true, false, none, none, "Ignored component"),
		localization(29, none, "ui-placeholder", false, true, none, none, "Placeholder component"),
		localization(30, none, "ui-load", false, false, PPtr{0, 17}, none, "Stale text"),
	)
}

func line(id string, ignore bool, text string, choices ...any) Fields {
	return Fields{id, ignore, 2, float32(1.5), float32(-0.5), text, Items(choices)}
}

func choice(id string, ignore bool, text string) Fields {
	return Fields{id, persistentCalls("OpenDoor"), ignore, text}
}

func persistentCalls(method string) Items { return Items{Fields{PPtr{}, method, 1}} }

func dialogue(id int64, script PPtr, name, guid string, ignore bool, lines ...any) AssetObject {
	return monoBehaviour(id, PPtr{}, script, name, guid, ignore, persistentCalls("SaveGame"), Items(lines))
}

func resourcesFile() []byte {
	script := func(class string) PPtr { return scriptRef(1, class) }
	talk := func(id int64, name, guid string, ignore bool, lines ...any) AssetObject {
		return dialogue(id, script("Asuna.Dialogues.Dialogue"), name, guid, ignore, lines...)
	}
	asset := func(id int64, class, name string, fields ...any) AssetObject {
		return monoBehaviour(id, PPtr{}, script(class), name, fields...)
	}
	stats := Fields{true, int8(-3), uint8(200), 250, uint32(4_000_000_000), int64(-5), uint64(1 << 63), float32(1.25), 0.125}
	item := func(id int64, class, guid, name, description string, extra ...any) AssetObject {
		return asset(id, class, name, stats, PPtr{0, 999}, guid, name, description, Fields(extra))
	}
	mission := func(id int64, name, title, description string, tasks ...any) AssetObject {
		return asset(id, "Asuna.NewMissions.NewMission", name, 7, title, description, Items(tasks))
	}
	journal := func(id int64, category, name, contents string) AssetObject {
		return asset(id, "Asuna.Journal.JournalEntry", "", category, name, contents)
	}
	truncate := func(o AssetObject) AssetObject {
		o.Data = o.Data[:len(o.Data)-8]
		return o
	}

	return SerializedFile([]string{"globalgamemanagers.assets"},
		talk(1, "Harbor_Intro", "dlg-harbor", false,
			line("h1", false, "Welcome to the harbor, <b>Zoey</b>!",
				choice("h1-a", false, "Ask about the ship"),
				choice("h1-b", true, "Ignored choice"),
				choice("h1-c", false, ""),
				choice("", false, ""),
				choice("", false, "Wave and say nothing"),
				choice("h1-d", false, "Leave")),
			line("h2", true, "Ignored line"),
			line("h3", false, ""),
			line("h4", false, "", choice("h4-a", false, "Stay silent")),
			line("h5", false, "The lighthouse keeper — 灯台守 — is waiting.")),
		talk(2, "Repeated", "dlg-harbor", false, line("r1", false, "Repeated dialogue")),
		talk(3, "Ignored", "dlg-ignored", true, line("i1", false, "Ignored dialogue")),
		talk(4, "NoGuid", "", false, line("n1", false, "Dialogue without guid")),
		talk(5, "Empty", "dlg-late", false),
		talk(6, "Late", "dlg-late", false, line("l1", false, "Only the second asset has lines.")),
		monoBehaviour(7, PPtr{}, PPtr{}, "Script removed from the game", "dlg-orphan"),
		// Um asset que não é MonoScript, com os bytes de um, não dá classe a ninguém.
		AssetObject{PathID: 14, ClassID: ClassTextAsset, Data: monoScript(14, "Assembly-CSharp", "Asuna.Dialogues.Dialogue").Data},
		dialogue(15, PPtr{0, 14}, "Impostor", "dlg-impostor", false, line("p1", false, "Dialogue with a false script")),
		truncate(talk(8, "Truncated", "dlg-truncated", false, line("t1", false, "Truncated line"))),

		// Um objeto ilegível de cada tipo, antes dos bons: só ele pode ser pulado.
		truncate(asset(9, "ANToolkit.Localization.Translation", "Strings", Items{Fields{"menu.broken", "Truncated string"}})),
		truncate(mission(10, "mission_broken", "Truncated mission", "Truncated mission")),
		truncate(journal(11, "Places", "Truncated entry", "Truncated entry")),
		truncate(asset(12, "ANToolkit.Level.SceneList", "SceneList", Items{Fields{"broken", "Truncated scene"}})),
		truncate(item(13, "Asuna.Items.Item", "item-broken", "Truncated item", "Truncated item")),

		item(20, "Asuna.Items.Item", "item-key", "Rusty Key", "Opens the old warehouse."),
		item(21, "Asuna.Items.Weapon", "item-sword", "Iron Sword", "Heavy, but reliable.", "MainHand", 12),
		item(22, "Asuna.Items.Item", "item-key", "Repeated item", "Repeated item"),
		item(23, "Asuna.Items.Item", "", "Item without guid", "Item without guid"),
		item(24, "Asuna.Items.Item", "item-blank", "", ""),
		item(25, "Asuna.Items.Item", "item-note", "", "A note with no title."),
		item(28, "Asuna.Items.Item", "item-rope", "Rope", ""),
		item(27, "Asuna.Items.Item", "item-blank", "Sea Map", "Shows the reefs."),
		asset(26, "Asuna.Characters.Perk", "Perk", "perk-1", "Not an item", "Not an item"),

		asset(30, "Asuna.NewMissions.NewMissionTask", "task_find", "Find the lighthouse"),
		asset(31, "Asuna.NewMissions.NewMissionTask", "", "Task without name"),
		truncate(asset(36, "Asuna.NewMissions.NewMissionTask", "task_broken", "Truncated task")),
		mission(32, "mission_lighthouse", "The Lighthouse", "Someone turned off the light.",
			PPtr{0, 30}, PPtr{}, PPtr{0, 31}, PPtr{0, 36}, PPtr{0, 12345}, PPtr{1, 100}),
		mission(33, "mission_free", "Free Roam", "Explore the island."),
		mission(34, "mission_free", "Repeated mission", "Repeated mission"),
		mission(35, "", "Mission without name", "Mission without name"),

		journal(40, "Side Characters", "Old Friend", "Met at the harbor."),
		journal(41, "side characters", "OLD FRIEND", "Repeated entry"),
		journal(42, "Places", "", "Entry without name"),

		asset(45, "ANToolkit.Localization.Translation", "Strings", Items{
			Fields{"menu.save", "Save game"},
			Fields{"", "String without identifier"},
			Fields{"menu.empty", ""},
			Fields{"menu.save", "Repeated string"},
		}),
		asset(46, "ANToolkit.Localization.Translation", "Strings", Items{
			Fields{"menu.save", "Repeated in another asset"},
		}),
		asset(47, "ANToolkit.Level.SceneList", "SceneList", Items{
			Fields{"harbor", "Repeated in another list"},
		}),

		monoBehaviour(50, PPtr{}, script("UnityEngine.UI.Text"), "", 14, true, "Options"),
	)
}

// storyBundle tem os próprios MonoScripts e repete um guid dos arquivos base. A árvore de tipos da
// JournalEntry tem os campos em outra ordem que a da DLL: a do arquivo é a que vale.
func storyBundle() []byte {
	str := func(name string) Node {
		return Node{Type: "string", Name: name, Children: []Node{{Type: "Array", Name: "Array", Align: true, Children: []Node{
			{Type: "int", Name: "size"}, {Type: "char", Name: "data"},
		}}}}
	}
	pptr := func(name string) Node {
		return Node{Type: "PPtr<Object>", Name: name, Children: []Node{{Type: "int", Name: "m_FileID"}, {Type: "SInt64", Name: "m_PathID"}}}
	}
	entry := monoBehaviour(5, PPtr{}, PPtr{0, 2}, "", "Two rooms.", "Hidden Attic", "Places")
	entry.Tree = &Node{Type: "MonoBehaviour", Name: "Base", Children: []Node{
		pptr("m_GameObject"), {Type: "UInt8", Name: "m_Enabled", Align: true}, pptr("m_Script"), str("m_Name"),
		str("Contents"), str("Name"), str("Category"),
	}}
	const name = "CAB-0123456789abcdef"
	return Bundle(
		BundleFile{name, SerializedFile(nil,
			entry,
			monoScript(1, "Assembly-CSharp", "Asuna.Dialogues.Dialogue"),
			monoScript(2, "Assembly-CSharp", "Asuna.Journal.JournalEntry"),
			dialogue(3, PPtr{0, 1}, "Repeated", "dlg-harbor", false, line("r1", false, "Repeated in the bundle")),
			dialogue(4, PPtr{0, 1}, "Attic", "dlg-attic", false, line("a1", false, "It is dark up here.")),
		)},
		BundleFile{strings.ToLower(name) + ".resS", []byte("texture data, not a SerializedFile")},
	)
}
