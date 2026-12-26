package unity

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
)

// syntheticTranslation é o que o jogo de unitytest.Game deve render. O que o jogo tem e não está
// aqui (guids repetidos ou vazios, textos ignorados, classes estranhas) não pode ser extraído.
const syntheticTranslation = `{
  "Info": {"Language": 4, "GameVersion": "0.5.8-pr", "TranslationCount": 30, "WordCount": 0, "CharacterCount": 0},
  "Dialogues": [
    {"name": "Harbor_Intro", "guid": "dlg-harbor", "Tags": [], "Lines": [
      {"lineId": "h1", "originalText": "Welcome to the harbor, <b>Zoey</b>!", "text": "Welcome to the harbor, <b>Zoey</b>!", "Tags": [], "Choices": [
        {"choiceId": "h1-a", "originalText": "Ask about the ship", "text": "Ask about the ship", "Tags": []},
        {"choiceId": "h1-c", "originalText": "", "text": "", "Tags": []},
        {"choiceId": "", "originalText": "Wave and say nothing", "text": "Wave and say nothing", "Tags": []},
        {"choiceId": "h1-d", "originalText": "Leave", "text": "Leave", "Tags": []}
      ]},
      {"lineId": "h4", "originalText": "", "text": "", "Tags": [], "Choices": [
        {"choiceId": "h4-a", "originalText": "Stay silent", "text": "Stay silent", "Tags": []}
      ]},
      {"lineId": "h5", "originalText": "The lighthouse keeper — 灯台守 — is waiting.", "text": "The lighthouse keeper — 灯台守 — is waiting.", "Tags": [], "Choices": []}
    ]},
    {"name": "Late", "guid": "dlg-late", "Tags": [], "Lines": [
      {"lineId": "l1", "originalText": "Only the second asset has lines.", "text": "Only the second asset has lines.", "Tags": [], "Choices": []}
    ]},
    {"name": "Attic", "guid": "dlg-attic", "Tags": [], "Lines": [
      {"lineId": "a1", "originalText": "It is dark up here.", "text": "It is dark up here.", "Tags": [], "Choices": []}
    ]}
  ],
  "UILocalizations": [
    {"guid": "ui-new", "duplicates": [], "originalText": "New Game", "text": "New Game", "Tags": []},
    {"guid": "ui-options", "duplicates": [], "originalText": "Options", "text": "Options", "Tags": []},
    {"guid": "ui-credits", "duplicates": [], "originalText": "Credits", "text": "Credits", "Tags": []},
    {"guid": "ui-exit", "duplicates": [], "originalText": "Exit", "text": "Exit", "Tags": []},
    {"guid": "ui-later", "duplicates": [], "originalText": "Second component wins", "text": "Second component wins", "Tags": []},
    {"guid": "ui-load", "duplicates": [], "originalText": "Load Game", "text": "Load Game", "Tags": []}
  ],
  "LocalizedStrings": [
    {"Identifier": "menu.save", "originalText": "Save game", "text": "Save game"},
    {"Identifier": "menu.empty", "originalText": "", "text": ""}
  ],
  "Missions": [
    {"Id": "mission_lighthouse", "Name": "The Lighthouse", "Description": "Someone turned off the light.",
     "TranslatedName": "The Lighthouse", "TranslatedDescription": "Someone turned off the light.", "Tags": [], "Tasks": [
      {"Id": "task_find", "DisplayName": "Find the lighthouse", "TranslatedDisplayName": "Find the lighthouse", "Tags": []},
      {"Id": "task_report", "DisplayName": "Report to the captain", "TranslatedDisplayName": "Report to the captain", "Tags": []}
    ]},
    {"Id": "mission_free", "Name": "Free Roam", "Description": "Explore the island.",
     "TranslatedName": "Free Roam", "TranslatedDescription": "Explore the island.", "Tags": [], "Tasks": []}
  ],
  "JournalEntries": [
    {"Id": "side_characters:old_friend", "Name": "Old Friend", "Contents": "Met at the harbor.",
     "TranslatedName": "Old Friend", "TranslatedContents": "Met at the harbor.", "Tags": []},
    {"Id": "places:hidden_attic", "Name": "Hidden Attic", "Contents": "Two rooms.",
     "TranslatedName": "Hidden Attic", "TranslatedContents": "Two rooms.", "Tags": []}
  ],
  "Items": [
    {"Id": "item-key", "Name": "Rusty Key", "Description": "Opens the old warehouse.",
     "TranslatedName": "Rusty Key", "TranslatedDescription": "Opens the old warehouse.", "Tags": []},
    {"Id": "item-sword", "Name": "Iron Sword", "Description": "Heavy, but reliable.",
     "TranslatedName": "Iron Sword", "TranslatedDescription": "Heavy, but reliable.", "Tags": []},
    {"Id": "item-note", "Name": "", "Description": "A note with no title.",
     "TranslatedName": "", "TranslatedDescription": "A note with no title.", "Tags": []},
    {"Id": "item-rope", "Name": "Rope", "Description": "",
     "TranslatedName": "Rope", "TranslatedDescription": "", "Tags": []},
    {"Id": "item-blank", "Name": "Sea Map", "Description": "Shows the reefs.",
     "TranslatedName": "Sea Map", "TranslatedDescription": "Shows the reefs.", "Tags": []}
  ],
  "SceneNames": [
    {"Id": "harbor", "Name": "Old Harbor", "TranslatedName": "Old Harbor", "Tags": []},
    {"Id": "lab", "Name": "Laboratory", "TranslatedName": "Laboratory", "Tags": []},
    {"Id": "debug", "Name": "Debug Room", "TranslatedName": "Debug Room", "Tags": []}
  ]
}`

func TestExtractTranslationFromSyntheticGame(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, unitytest.Game()); err != nil {
		t.Fatal(err)
	}
	checkSyntheticGame(t, root)
}

// Um índice da tabela de metadados passa de 2 para 4 bytes quando a tabela para a qual ele aponta
// cresce (ECMA-335, II.24.2.6), o que ocorre em jogos grandes. O texto extraído não pode mudar.
// Cada tabela é testada logo abaixo do limite, no limite e além dele, onde os índices das linhas
// reais já não cabem em 2 bytes.
func TestExtractTranslationWithWideTableIndexes(t *testing.T) {
	for _, tc := range []struct{ table, bits int }{
		{0x01, 13}, {0x01, 14}, // TypeRef
		{0x02, 16},                         // TypeDef
		{0x04, 11}, {0x04, 15}, {0x04, 16}, // Field
		{0x06, 14}, {0x06, 15}, {0x06, 16}, // MethodDef
		{0x08, 11}, {0x08, 14}, {0x08, 15}, {0x08, 16}, // Param
		{0x0A, 13}, {0x0A, 15}, // MemberRef
		{0x09, 11},                         // InterfaceImpl
		{0x0E, 11},                         // DeclSecurity
		{0x11, 11},                         // StandAloneSig
		{0x14, 11}, {0x14, 15}, {0x14, 16}, // Event
		{0x17, 15}, {0x17, 16}, // Property
		{0x1A, 14}, {0x1A, 16}, // ModuleRef
		{0x1B, 14},             // TypeSpec
		{0x23, 14},             // AssemblyRef
		{0x26, 14},             // File
		{0x27, 11}, {0x27, 14}, // ExportedType
		{0x28, 11}, // ManifestResource
		// GenericParam, MethodSpec e GenericParamConstraint vêm depois da última tabela lida, mas o
		// número de linhas delas ainda decide a largura das colunas de CustomAttribute.
		{0x2A, 11}, {0x2B, 11}, {0x2C, 11},
	} {
		below := 1<<tc.bits - 1
		if tc.table == 0x04 || tc.table == 0x06 {
			below-- // um tipo sem campos ou métodos no fim da tabela aponta para o total + 1
		}
		for _, rows := range []int{below, 1 << tc.bits, 1<<tc.bits + 1<<10} {
			t.Run(fmt.Sprintf("table 0x%02x with %d rows", tc.table, rows), func(t *testing.T) {
				t.Parallel()
				root := writeGameWith(t, func(a *unitytest.Assembly) { a.MinRows = map[int]int{tc.table: rows} })
				checkSyntheticGame(t, root)
			})
		}
	}
}

// No jogo padrão cada DLL alarga no máximo um heap; aqui todas têm a mesma largura.
func TestExtractTranslationWithHeapSizes(t *testing.T) {
	for _, sizes := range []byte{0, 7} {
		t.Run(fmt.Sprint(sizes), func(t *testing.T) {
			checkSyntheticGame(t, writeGameWith(t, func(a *unitytest.Assembly) { a.HeapSizes = sizes }))
		})
	}
}

// writeGameWith grava o jogo depois de aplicar change a todas as DLLs.
func writeGameWith(t *testing.T, change func(*unitytest.Assembly)) (root string) {
	t.Helper()
	game := unitytest.Game()
	for _, asm := range unitytest.Assemblies() {
		change(&asm)
		game["Game_Data/Managed/"+asm.Name+".dll"].Data = asm.Build()
	}
	root = t.TempDir()
	if err := os.CopyFS(root, game); err != nil {
		t.Fatal(err)
	}
	return root
}

// O bundle repete todos os arquivos base, e nada pode sair duas vezes. Fica fora de unitytest.Game
// porque lá a cópia esconderia um arquivo base que deixasse de ser lido.
func TestExtractTranslationSkipsTextsRepeatedInBundle(t *testing.T) {
	game := unitytest.Game()
	var files []unitytest.BundleFile
	for _, name := range []string{"globalgamemanagers", "globalgamemanagers.assets", "level0", "resources.assets"} {
		files = append(files, unitytest.BundleFile{Path: name, Data: game["Game_Data/"+name].Data})
	}
	game["Game_Data/StreamingAssets/aa/StandaloneWindows64/repeated.bundle"] = &fstest.MapFile{
		Data: unitytest.Bundle(files...), Mode: 0o644,
	}
	root := t.TempDir()
	if err := os.CopyFS(root, game); err != nil {
		t.Fatal(err)
	}
	checkSyntheticGame(t, root)
}

// O bundle não tem MonoScript nenhum: a classe do diálogo só está em globalgamemanagers.assets.
func TestExtractTranslationReadsBundleWithScriptInBaseFile(t *testing.T) {
	const text = "The tavern is closed."
	script := unitytest.PPtr{FileID: 1, PathID: 1} // Asuna.Dialogues.Dialogue
	line := unitytest.Fields{"t1", false, 0, float32(0), float32(0), text, unitytest.Items{}}
	game := unitytest.Game()
	game["Game_Data/StreamingAssets/aa/StandaloneWindows64/tavern.bundle"] = &fstest.MapFile{
		Data: unitytest.Bundle(unitytest.BundleFile{
			Path: "CAB-tavern",
			Data: unitytest.SerializedFile([]string{"globalgamemanagers.assets"}, unitytest.AssetObject{
				PathID: 1, ClassID: unitytest.ClassMonoBehaviour,
				Data: unitytest.Payload(unitytest.PPtr{}, true, script, "Tavern", "dlg-tavern", false, unitytest.Items{}, unitytest.Items{line}),
			}),
		}),
		Mode: 0o644,
	}
	root := t.TempDir()
	if err := os.CopyFS(root, game); err != nil {
		t.Fatal(err)
	}
	raw, _, err := ExtractTranslation(filepath.Join(root, "Game_Data"), 4)
	if err != nil {
		t.Fatal(err)
	}
	var doc translationJson
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(doc.Dialogues, func(d translationJsonDialogue) bool { return d.Guid == "dlg-tavern" })
	if i < 0 {
		t.Fatalf("dlg-tavern is missing from Dialogues: %+v", doc.Dialogues)
	}
	if lines := doc.Dialogues[i].Lines; len(lines) != 1 || lines[0].Text != text {
		t.Errorf("Lines = %+v, want only %q", lines, text)
	}
	if doc.Info.TranslationCount != 31 {
		t.Errorf("TranslationCount = %d, want 31: the other texts must stay the same", doc.Info.TranslationCount)
	}
}

// Os Addressables costumam separar os MonoScripts num bundle próprio, que pode vir depois do que os
// usa na ordem dos nomes.
func TestExtractTranslationReadsBundleWithScriptInAnotherBundle(t *testing.T) {
	const dir = "Game_Data/StreamingAssets/aa/StandaloneWindows64/"
	dialogue := func(name string) *fstest.MapFile {
		line := unitytest.Fields{"t1", false, 0, float32(0), float32(0), "Hello from " + name + ".", unitytest.Items{}}
		return &fstest.MapFile{Mode: 0o644, Data: unitytest.Bundle(unitytest.BundleFile{
			Path: "CAB-" + name,
			Data: unitytest.SerializedFile([]string{"archive:/CAB-Scripts/CAB-Scripts"}, unitytest.AssetObject{
				PathID: 1, ClassID: unitytest.ClassMonoBehaviour,
				Data: unitytest.Payload(unitytest.PPtr{}, true, unitytest.PPtr{FileID: 1, PathID: 1}, name, "dlg-"+name, false, unitytest.Items{}, unitytest.Items{line}),
			}),
		})}
	}
	game := unitytest.Game()
	game[dir+"m_scripts.bundle"] = &fstest.MapFile{Mode: 0o644, Data: unitytest.Bundle(unitytest.BundleFile{
		Path: "CAB-Scripts",
		Data: game["Game_Data/globalgamemanagers.assets"].Data, // PathID 1: Asuna.Dialogues.Dialogue
	})}
	game[dir+"a_before.bundle"], game[dir+"z_after.bundle"] = dialogue("before"), dialogue("after")
	root := t.TempDir()
	if err := os.CopyFS(root, game); err != nil {
		t.Fatal(err)
	}
	raw, _, err := ExtractTranslation(filepath.Join(root, "Game_Data"), 4)
	if err != nil {
		t.Fatal(err)
	}
	var doc translationJson
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"before", "after"} {
		i := slices.IndexFunc(doc.Dialogues, func(d translationJsonDialogue) bool { return d.Guid == "dlg-"+name })
		if i < 0 {
			t.Errorf("dlg-%s is missing from Dialogues", name)
		} else if lines := doc.Dialogues[i].Lines; len(lines) != 1 || lines[0].Text != "Hello from "+name+"." {
			t.Errorf("dlg-%s: Lines = %+v", name, lines)
		}
	}
	if doc.Info.TranslationCount != 32 {
		t.Errorf("TranslationCount = %d, want 32: the other texts must stay the same", doc.Info.TranslationCount)
	}
}

func checkSyntheticGame(t *testing.T, root string) {
	t.Helper()
	dataDir, ok := IsANToolkitGame(root)
	if !ok {
		t.Fatal("IsANToolkitGame returned false")
	}
	// LoadMetadataPool pula em silêncio uma DLL inválida, e o sintoma seriam só listas vazias.
	for _, asm := range unitytest.Assemblies() {
		meta, err := parseAssemblyMeta(filepath.Join(dataDir, "Managed", asm.Name+".dll"), asm.Name, nil)
		if err != nil {
			t.Fatalf("parseAssemblyMeta(%s): %v", asm.Name, err)
		}
		checkTypes(t, asm, meta)
	}
	raw, _, err := ExtractTranslation(dataDir, 4)
	if err != nil {
		t.Fatalf("ExtractTranslation: %v", err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("invalid output json: %v", err)
	}
	if err := json.Unmarshal([]byte(syntheticTranslation), &want); err != nil {
		t.Fatal(err)
	}
	info := asMap(got["Info"])
	if asString(info["GenerationDate"]) == "" {
		t.Error("Info.GenerationDate is empty")
	}
	delete(info, "GenerationDate")
	compareJSON(t, "", got, want)
}

// checkTypes confere os tipos da DLL, o dono de cada método e de qual DLL vem cada tipo importado. O texto
// extraído não basta para isso: um tipo cuja DLL se perde ainda é achado pelo nome completo.
func checkTypes(t *testing.T, asm unitytest.Assembly, meta *assemblyMeta) {
	t.Helper()
	var assemblies, types []string
	for _, r := range asm.Refs {
		assemblies = append(assemblies, r.Assembly)
		for _, name := range r.Types {
			types = append(types, r.Assembly+"::"+name)
		}
	}
	if got := lastRows(meta.assemblyRefs, len(assemblies)); !slices.Equal(got, assemblies) {
		t.Errorf("%s: assemblyRefs = %q, want %q", asm.Name, got, assemblies)
	}
	var declared, gotDeclared, owners, gotOwners []string
	for _, typ := range asm.Types {
		declared = append(declared, typ.Name)
		if typ.HasCtor() {
			owners = append(owners, typ.Name)
		}
	}
	for _, td := range lastRows(meta.typeDefs, len(declared)) {
		gotDeclared = append(gotDeclared, meta.resolveTypeDefFullName(td))
	}
	if !slices.Equal(gotDeclared, declared) {
		t.Errorf("%s: typeDefs = %q, want %q", asm.Name, gotDeclared, declared)
	}
	for _, m := range lastRows(meta.methodDefs, len(owners)) {
		gotOwners = append(gotOwners, meta.resolveTypeDefFullName(meta.typeDefs[m.ownerIdx-1]))
	}
	if !slices.Equal(gotOwners, owners) {
		t.Errorf("%s: methodDefs owners = %q, want %q", asm.Name, gotOwners, owners)
	}
	var got []string
	for _, tr := range lastRows(meta.typeRefs, len(types)) {
		got = append(got, meta.resolveTypeRefAssembly(tr)+"::"+meta.resolveTypeRefFullName(tr))
	}
	if !slices.Equal(got, types) {
		t.Errorf("%s: typeRefs = %q, want %q", asm.Name, got, types)
	}
}

// lastRows pula as linhas vazias de MinRows, que vêm antes das reais.
func lastRows[T any](rows []T, n int) []T { return rows[max(0, len(rows)-n):] }

func compareJSON(t *testing.T, path string, got, want any) {
	t.Helper()
	switch w := want.(type) {
	case map[string]any:
		g := asMap(got)
		keys := maps.Clone(w)
		maps.Copy(keys, g)
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			compareJSON(t, path+"."+k, g[k], w[k])
		}
	case []any:
		g := asSlice(got)
		if g == nil || len(g) != len(w) {
			t.Errorf("%s = %v\nwant %d elements: %v", path, got, len(w), w)
			return
		}
		for i := range w {
			compareJSON(t, fmt.Sprintf("%s[%d]", path, i), g[i], w[i])
		}
	default:
		if got != want {
			t.Errorf("%s = %#v, want %#v", path, got, want)
		}
	}
}

// Uma DLL danificada tem de virar erro, que LoadMetadataPool ignora, e não um panic ou uma DLL
// lida pela metade.
func TestParseAssemblyMetaRejectsMissingRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Ads.dll")
	if err := os.WriteFile(path, unitytest.Game()["Game_Data/Managed/Ads.dll"].Data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseAssemblyMeta(path, "Ads", nil); err == nil {
		t.Error("parseAssemblyMeta accepted a table with missing rows")
	}
}

func TestParseTablesRejectsBrokenStreams(t *testing.T) {
	// stream tem o cabeçalho de 24 bytes com só a tabela dada, seguido de rest.
	stream := func(table int, rest ...byte) []byte {
		data := make([]byte, 24)
		binary.LittleEndian.PutUint64(data[8:], 1<<table)
		return append(data, rest...)
	}
	for name, data := range map[string][]byte{
		"short header":     make([]byte, 23),
		"cut row count":    stream(0x00, 0, 0, 0),
		"unknown table":    stream(0x1E, 1, 0, 0, 0, 0, 0, 0, 0),
		"missing rows":     stream(0x01, 1, 0, 0, 0),
		"cut in a row":     stream(0x01, 1, 0, 0, 0, 0, 0, 0, 0),
		"unread table cut": stream(0x00, 1, 0, 0, 0),
	} {
		t.Run(name, func(t *testing.T) {
			if err := new(assemblyMeta).parseTables(data); err == nil {
				t.Error("parseTables accepted a broken stream")
			}
		})
	}
	// Um SerializeField em um campo inexistente (0 e 2, em uma DLL de um campo só) é ignorado sem
	// perder os atributos seguintes.
	am := &assemblyMeta{
		typeRefs:   []typeRefRow{{ns: "UnityEngine", name: "SerializeField"}},
		memberRefs: []memberRefRow{{classTag: 1, classIdx: 1}},
		fields:     make([]fieldRow, 1),
	}
	const ctor = 1<<3 | 3
	attributes := stream(0x0C, 3, 0, 0, 0,
		0<<5|1, 0, ctor, 0, 0, 0,
		2<<5|1, 0, ctor, 0, 0, 0,
		1<<5|1, 0, ctor, 0, 0, 0)
	if err := am.parseTables(attributes); err != nil || !am.fields[0].serializeField {
		t.Errorf("parseTables = %v, serializeField = %v, want nil and true", err, am.fields[0].serializeField)
	}
}

// Uma classe que não está nas DLLs só pode ser lida se o arquivo trouxer a árvore de tipos.
func TestExtractTranslationWithClassMissingFromAssemblies(t *testing.T) {
	root := writeGameWith(t, func(a *unitytest.Assembly) {
		a.Types = slices.DeleteFunc(a.Types, func(typ unitytest.Type) bool { return typ.Name == "Asuna.Journal.JournalEntry" })
	})
	raw, unreadable, err := ExtractTranslation(filepath.Join(root, "Game_Data"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(unreadable, []string{"Asuna.Journal.JournalEntry"}) {
		t.Errorf("unreadable = %q, want only Asuna.Journal.JournalEntry", unreadable)
	}
	var doc translationJson
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.JournalEntries) != 1 || doc.JournalEntries[0].Id != "places:hidden_attic" {
		t.Errorf("JournalEntries = %+v, want only places:hidden_attic", doc.JournalEntries)
	}
	if doc.Info.TranslationCount != 29 {
		t.Errorf("TranslationCount = %d, want 29: only one journal entry may be lost", doc.Info.TranslationCount)
	}
}

func TestMonoBehaviourNodeFollowsFieldSignatures(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, unitytest.Game()); err != nil {
		t.Fatal(err)
	}
	pool, err := LoadMetadataPool(filepath.Join(root, "Game_Data", "Managed"))
	if err != nil {
		t.Fatal(err)
	}
	node, err := pool.GetMonoBehaviourNode("Assembly-CSharp.dll", "Asuna.Core.SignatureProbe")
	if err != nil {
		t.Fatal(err)
	}
	const (
		object = "(m_FileID int, m_PathID SInt64)"
		event  = "(m_PersistentCalls PersistentCallGroup(m_Calls []PersistentCall(m_Target PPtr<$Object>" + object + ", m_MethodName string, m_Mode int)))"
	)
	want := []string{
		"m_GameObject PPtr<GameObject>" + object, "m_Enabled UInt8", "m_Script PPtr<MonoScript>" + object, "m_Name string",
		"Bool UInt8", "Char UInt16", "Int8 SInt8", "Uint8 UInt8", "Int16 SInt16", "Uint16 UInt16",
		"Int32 int", "Uint32 unsigned int", "Int64 SInt64", "Uint64 UInt64", "Float float", "Double double", "String string",
		"Volatile int", "Strings []string", "Numbers []int", "Enum int",
		"Vector2 Vector2(x float, y float)",
		"Vector3 Vector3(x float, y float, z float)",
		"Vector4 Vector4(x float, y float, z float, w float)",
		"Color Color(r float, g float, b float, a float)",
		"Color32 Color32(rgba unsigned int)",
		"Mask LayerMask(m_Bits int)",
		"Reference PPtr<$GameObject>" + object,
		"Range Range`1(Min float, Max float)",
		"Event UnityEventBase" + event,
		"EventOf UnityEventBase" + event,
		"SliderEvent SliderEvent" + event,
		"Private int",
		"PrivateReference FontData(m_FontSize int, m_BestFit UInt8)",
	}
	var got []string
	for _, c := range node.Children {
		got = append(got, c.Name+" "+describeNodeType(c))
	}
	if !slices.Equal(got, want) {
		t.Errorf("fields:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// describeNodeType escreve o tipo como em Go: vetores viram []T e os demais nós listam os filhos.
// O alinhamento fica de fora: só os campos que têm objetos no jogo sintético o conferem.
func describeNodeType(n *TypeNode) string {
	if len(n.Children) == 1 && n.Children[0].Type == "Array" {
		elem := n.Children[0].Children[1]
		if elem.Type == "char" {
			return "string"
		}
		return "[]" + describeNodeType(elem)
	}
	if len(n.Children) == 0 {
		return n.Type
	}
	fields := make([]string, len(n.Children))
	for i, c := range n.Children {
		fields[i] = c.Name + " " + describeNodeType(c)
	}
	return n.Type + "(" + strings.Join(fields, ", ") + ")"
}
