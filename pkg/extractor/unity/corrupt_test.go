package unity

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
)

// allocatedBytes mede o que fn aloca. O erro sozinho não prova a correção: numa
// máquina com memória sobrando a alocação gigante passa e só depois a leitura falha.
func allocatedBytes(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// Posições dos campos num SerializedFile e num bundle montados por unitytest.
const (
	assetTypeCount   = 48 + len("6000.2.7f2\x00") + 4 + 1 // cabeçalho, versão, plataforma, árvore de tipos
	assetNodeCount   = assetTypeCount + 4 + 4 + 1 + 2 + 16
	assetObjectCount = assetNodeCount // sem árvore de tipos, a tabela de objetos vem logo depois
	assetByteStart   = (assetObjectCount+4+3)&^3 + 8

	bundleInfoSize   = len("UnityFS\x00") + 4 + len("5.x.x\x00") + len("6000.2.7f2\x00") + 8
	bundleInfo       = (bundleInfoSize + 4 + 4 + 4 + 15) &^ 15
	bundleBlockCount = bundleInfo + 16
	bundleNodeCount  = bundleBlockCount + 4 + 4 + 4 + 2
	bundleNodeOffset = bundleNodeCount + 4
	bundleNodeSize   = bundleNodeOffset + 8
)

func textAsset(tree *unitytest.Node) []byte {
	return unitytest.SerializedFile([]string{"sharedassets0.assets"},
		unitytest.AssetObject{PathID: 1, ClassID: unitytest.ClassTextAsset, Tree: tree, Data: []byte("text")})
}

func TestInvalidCountsAreRefusedBeforeAllocating(t *testing.T) {
	asset := textAsset(nil)
	withTree := textAsset(&unitytest.Node{Type: "TextAsset", Name: "Base"})
	bundle := unitytest.Bundle(unitytest.BundleFile{Path: "CAB-text", Data: asset})
	parseAsset := func(data []byte) error { _, err := ParseSerializedFile("a.assets", data); return err }
	parseBundle := func(data []byte) error { _, err := ReadUnityFSArchive(data); return err }

	externals := bytes.Index(asset, []byte("sharedassets0.assets")) - 1 - 16 - 4 - 4
	for _, tc := range []struct {
		name  string
		data  []byte
		pos   int
		want  uint32
		order binary.ByteOrder
		parse func([]byte) error
	}{
		{"tipos", asset, assetTypeCount, 1, binary.LittleEndian, parseAsset},
		{"nós da árvore de tipos", withTree, assetNodeCount, 1, binary.LittleEndian, parseAsset},
		{"objetos", asset, assetObjectCount, 1, binary.LittleEndian, parseAsset},
		{"arquivos externos", asset, externals, 1, binary.LittleEndian, parseAsset},
		{"blocos do bundle", bundle, bundleBlockCount, 1, binary.BigEndian, parseBundle},
		{"arquivos do bundle", bundle, bundleNodeCount, 1, binary.BigEndian, parseBundle},
	} {
		if got := tc.order.Uint32(tc.data[tc.pos:]); got != tc.want {
			t.Fatalf("%s: a posição %d guarda %d, esperava %d", tc.name, tc.pos, got, tc.want)
		}
		if err := tc.parse(tc.data); err != nil {
			t.Fatalf("%s: o arquivo intacto deveria ser lido: %v", tc.name, err)
		}
		for _, count := range []int32{math.MaxInt32, -1} {
			if &tc.data[0] == &withTree[0] && count < 0 {
				continue // sem nós o tipo só não tem árvore, como nos arquivos sem ela
			}
			t.Run(tc.name, func(t *testing.T) {
				damaged := bytes.Clone(tc.data)
				tc.order.PutUint32(damaged[tc.pos:], uint32(count))
				var err error
				used := allocatedBytes(func() { err = tc.parse(damaged) })
				if err == nil {
					t.Errorf("a contagem %d deveria virar erro do arquivo", count)
				}
				if used > 1<<20 {
					t.Errorf("a contagem %d alocou %d bytes para um arquivo de %d", count, used, len(damaged))
				}
			})
		}
	}
}

func TestBundleEntryOutsideTheDataIsAnError(t *testing.T) {
	bundle := unitytest.Bundle(unitytest.BundleFile{Path: "CAB-text", Data: textAsset(nil)})
	for _, tc := range []struct {
		name         string
		offset, size int64
	}{
		{"tamanho negativo", 0, -1},
		{"offset negativo", -8, 16},
		{"tamanho além dos dados", 0, 1 << 40},
		{"offset além dos dados", 1 << 40, 1},
		{"soma que transborda", 1, math.MaxInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			damaged := bytes.Clone(bundle)
			binary.BigEndian.PutUint64(damaged[bundleNodeOffset:], uint64(tc.offset))
			binary.BigEndian.PutUint64(damaged[bundleNodeSize:], uint64(tc.size))
			if _, err := ReadUnityFSArchive(damaged); err == nil {
				t.Error("deveria virar erro do bundle")
			}
		})
	}
}

func TestBundleBlockWithTheWrongSizeIsAnError(t *testing.T) {
	arch := &UnityFSArchive{Entries: []UnityFSEntry{{Path: "CAB-text", Data: bytes.Repeat([]byte("text"), 1000)}}}
	compressed, err := WriteUnityFS(arch)
	if err != nil {
		t.Fatal(err)
	}
	stored := unitytest.Bundle(unitytest.BundleFile{Path: "CAB-text", Data: textAsset(nil)})

	// Um bloco que rende menos bytes do que anuncia deixaria o arquivo interno
	// apontando para além do que foi descomprimido.
	t.Run("bloco sem compressão", func(t *testing.T) {
		damaged := bytes.Clone(stored)
		size := binary.BigEndian.Uint64(damaged[bundleNodeSize:]) + 64
		binary.BigEndian.PutUint32(damaged[bundleBlockCount+4:], uint32(size))
		binary.BigEndian.PutUint64(damaged[bundleNodeSize:], size)
		if _, err := ReadUnityFSArchive(damaged); err == nil {
			t.Error("deveria virar erro do bundle")
		}
	})
	t.Run("índice em LZ4", func(t *testing.T) {
		damaged := bytes.Clone(compressed)
		pos := bundleInfoSize + 4
		binary.BigEndian.PutUint32(damaged[pos:], math.MaxInt32)
		var err error
		used := allocatedBytes(func() { _, err = ReadUnityFSArchive(damaged) })
		if err == nil {
			t.Error("deveria virar erro do bundle")
		}
		if used > 1<<20 {
			t.Errorf("alocou %d bytes para um bundle de %d", used, len(damaged))
		}
	})
}

func TestObjectOutsideTheFileIsAnError(t *testing.T) {
	damaged := textAsset(nil)
	if got := binary.LittleEndian.Uint32(damaged[assetByteStart+8:]); got != 4 {
		t.Fatalf("o tamanho do objeto deveria ser 4, achou %d", got)
	}
	dataOffset := int64(binary.BigEndian.Uint64(damaged[32:]))
	for _, start := range []int64{math.MaxInt64 - dataOffset - 1, -1024, 1 << 40} {
		binary.LittleEndian.PutUint64(damaged[assetByteStart:], uint64(start))
		sf, err := ParseSerializedFile("a.assets", damaged)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sf.Objects[0].RawBytes(); err == nil {
			t.Errorf("objeto em %d deveria virar erro", start)
		}
	}
}

// Até a versão 8 o índice fica no fim do arquivo, na posição tamanho - índice.
func TestOldSerializedFileWithIndexBeforeTheFileIsAnError(t *testing.T) {
	raw := make([]byte, 64)
	binary.BigEndian.PutUint32(raw[0:], 1000) // tamanho do índice
	binary.BigEndian.PutUint32(raw[4:], 64)   // tamanho do arquivo
	binary.BigEndian.PutUint32(raw[8:], 8)    // versão
	if _, err := ParseSerializedFile("a.assets", raw); err == nil {
		t.Error("um índice que começa antes do arquivo deveria virar erro")
	}
}

func TestDamagedBundleDoesNotStopTheOthers(t *testing.T) {
	const story = "Game_Data/StreamingAssets/aa/StandaloneWindows64/story.bundle"
	extract := func(t *testing.T, damage func([]byte)) map[string]any {
		t.Helper()
		game := unitytest.Game()
		if damage != nil {
			damaged := bytes.Clone(game[story].Data)
			damage(damaged)
			// Lido antes do bundle bom, para que uma falha dele interrompa o resto.
			game[path.Dir(story)+"/a_damaged.bundle"] = &fstest.MapFile{Data: damaged, Mode: 0o644}
		}
		root := t.TempDir()
		if err := os.CopyFS(root, game); err != nil {
			t.Fatal(err)
		}
		raw, err := ExtractTranslationJSON(filepath.Join(root, "Game_Data"), 4)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		delete(doc["Info"].(map[string]any), "GenerationDate")
		return doc
	}

	want, _ := json.Marshal(extract(t, nil))
	for name, count := range map[string]uint32{"gigante": math.MaxInt32, "negativa": math.MaxUint32} {
		t.Run("contagem "+name, func(t *testing.T) {
			got, _ := json.Marshal(extract(t, func(b []byte) {
				binary.BigEndian.PutUint32(b[bundleBlockCount:], count)
			}))
			if !bytes.Equal(got, want) {
				t.Errorf("os textos dos outros arquivos mudaram\n got: %s\nwant: %s", got, want)
			}
		})
	}
}

func TestGenericArgumentCountOfADamagedAssembly(t *testing.T) {
	pool := &MetadataPool{}
	signature := []byte{elemGenericInst, elemClass, 0, 0xC1, 0xFF, 0xFF, 0xFF}
	am := &assemblyMeta{pool: pool, blobHeap: append([]byte{0, byte(len(signature))}, signature...)}
	used := allocatedBytes(func() {
		if node := pool.nodeFromTypeSig(am, "field", newSigReader(signature), nil, map[string]int{}); node != nil {
			t.Errorf("a assinatura sem os argumentos virou %+v", node)
		}
		if _, args := pool.resolveTypeSpec(am, 1, nil, map[string]int{}); args != nil {
			t.Errorf("a assinatura sem os argumentos rendeu %d", len(args))
		}
	})
	if used > 1<<20 {
		t.Errorf("alocou %d bytes para uma assinatura de %d", used, len(signature))
	}
}

// Um índice corrompido pode fazer um tipo ser aninhado nele mesmo, e o estouro de
// pilha encerra o processo.
func TestTypeNestedInItselfDoesNotRecurseForever(t *testing.T) {
	am := &assemblyMeta{
		typeRefs: []typeRefRow{{scopeTag: 3, scopeIdx: 1, name: "Loop"}},
		typeDefs: []*typeDefInfo{{name: "Loop", isNested: true, enclosingRow: 1}},
	}
	am.resolveTypeRefFullName(am.typeRefs[0])
	am.resolveTypeDefFullName(am.typeDefs[0])
	if asm := am.resolveTypeRefAssembly(am.typeRefs[0]); asm != "" {
		t.Errorf("o tipo não tem DLL de origem, achou %q", asm)
	}
}

func TestDamagedLocalizationBundleIsAnError(t *testing.T) {
	const rel = "localization-string-tables-english_assets_all.bundle"
	good := buildSyntheticStringTableBundle(t, "UI_en", "en", []stringTableEntry{{id: 10, localized: "New Game"}}, nil)
	arch, err := ReadUnityFSArchive(good)
	if err != nil {
		t.Fatal(err)
	}
	table := arch.Entries[0]
	damaged := UnityFSEntry{Path: "CAB-damaged", Flags: 4, Data: bytes.Clone(table.Data)}
	binary.LittleEndian.PutUint32(damaged.Data[assetTypeCount:], math.MaxInt32)
	resource := UnityFSEntry{Path: "CAB-test.resS", Data: []byte("texture data, not a SerializedFile")}

	for _, tc := range []struct {
		name    string
		entries []UnityFSEntry
		texts   int
		fails   bool
	}{
		{"só o arquivo danificado", []UnityFSEntry{damaged}, 0, true},
		{"danificado e recursos", []UnityFSEntry{damaged, resource}, 0, true},
		{"danificado e uma tabela boa", []UnityFSEntry{damaged, table}, 1, false},
		{"só recursos", []UnityFSEntry{resource}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := WriteUnityFS(&UnityFSArchive{Entries: tc.entries})
			if err != nil {
				t.Fatal(err)
			}
			ext := NewLocalizationExtractor()
			segs, err := ext.Extract(rel, data, "en")
			if (err != nil) != tc.fails || len(segs) != tc.texts {
				t.Errorf("Extract: %d textos, erro %v; esperava %d, erro: %v", len(segs), err, tc.texts, tc.fails)
			}

			translated, err := ext.Extract(rel, good, "en")
			if err != nil {
				t.Fatal(err)
			}
			translated[0] = translated[0].WithTarget("Novo Jogo")
			if _, err := ext.Inject(rel, data, translated, "pt"); (err != nil) != tc.fails {
				t.Errorf("Inject: erro %v; esperava erro: %v", err, tc.fails)
			}
		})
	}
}

func TestNestedTypeNamesKeepEveryLevel(t *testing.T) {
	am := &assemblyMeta{
		assemblyRefs: []string{"Game"},
		typeRefs: []typeRefRow{
			{scopeTag: 2, scopeIdx: 1, ns: "N", name: "A"},
			{scopeTag: 3, scopeIdx: 1, name: "B"},
			{scopeTag: 3, scopeIdx: 2, name: "C"},
		},
		typeDefs: []*typeDefInfo{
			{ns: "N", name: "A"},
			{name: "B", isNested: true, enclosingRow: 1},
			{name: "C", isNested: true, enclosingRow: 2},
		},
	}
	if got := am.resolveTypeRefFullName(am.typeRefs[2]); got != "N.A/B/C" {
		t.Errorf("TypeRef aninhado = %q", got)
	}
	if got := am.resolveTypeRefAssembly(am.typeRefs[2]); got != "Game" {
		t.Errorf("DLL do TypeRef aninhado = %q", got)
	}
	if got := am.resolveTypeDefFullName(am.typeDefs[2]); got != "N.A/B/C" {
		t.Errorf("TypeDef aninhado = %q", got)
	}
}

// Os arquivos internos são o fim do índice: sem nome, cada um tem o tamanho mínimo.
func TestBundleIndexExactlyFullIsRead(t *testing.T) {
	arch, err := ReadUnityFSArchive(unitytest.Bundle(
		unitytest.BundleFile{Data: []byte("a")}, unitytest.BundleFile{Data: []byte("b")}, unitytest.BundleFile{Data: []byte("c")}))
	if err != nil || len(arch.Entries) != 3 || string(arch.Entries[2].Data) != "c" {
		t.Errorf("bundle mínimo: %+v, %v", arch, err)
	}
}

// Com muitos blocos, o resto do índice não dá folga a um tamanho mínimo maior que o real.
func TestBundleWithManyBlocksIsRead(t *testing.T) {
	data := make([]byte, 100*unityFSBlockSize)
	for i := range 100 {
		data[i*unityFSBlockSize] = byte(i)
	}
	bundle, err := WriteUnityFS(&UnityFSArchive{Entries: []UnityFSEntry{{Path: "CAB-big", Data: data}}})
	if err != nil {
		t.Fatal(err)
	}
	arch, err := ReadUnityFSArchive(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if len(arch.Entries) != 1 || !bytes.Equal(arch.Entries[0].Data, data) {
		t.Error("o arquivo interno voltou diferente")
	}
}

// class Foo : Base<Foo> é C# válido e comum. Resolver o argumento da base passa de
// novo por Foo, e o estouro de pilha encerraria o processo.
func TestClassThatIsTheArgumentOfItsOwnBase(t *testing.T) {
	const serializable = unitytest.TypePublic | unitytest.TypeSerializable
	public := func(name string, typ unitytest.Sig) unitytest.Field {
		return unitytest.Field{Name: name, Flags: unitytest.FieldPublic, Type: typ}
	}
	class := func(name, base string, args []unitytest.Sig, fields ...unitytest.Field) unitytest.Type {
		return unitytest.Type{Name: name, Flags: serializable, Base: base, BaseArgs: args, Fields: fields}
	}
	arg := func(name string) []unitytest.Sig { return []unitytest.Sig{unitytest.Class(name)} }
	root := writeGameWith(t, func(a *unitytest.Assembly) {
		if a.Name != "Assembly-CSharp" {
			return
		}
		for i := range a.Types {
			if a.Types[i].Name == "Asuna.Dialogues.Dialogue" {
				// Sem campos, estas classes não ocupam bytes nos objetos do jogo.
				a.Types[i].Fields = append(a.Types[i].Fields, public("Own", unitytest.Class("T.Own")), public("Ping", unitytest.Class("T.Ping")))
			}
		}
		a.Types = append([]unitytest.Type{
			class("T.Empty`1", "System.Object", nil),
			class("T.Own", "T.Empty`1", arg("T.Own")),
			class("T.Ping", "T.Empty`1", arg("T.Pong")),
			class("T.Pong", "T.Empty`1", arg("T.Ping")),
			class("T.Base`1", "System.Object", nil, public("Value", unitytest.TypeParam(0))),
			class("T.Bar", "System.Object", nil, public("Title", unitytest.String)),
			class("T.Foo", "T.Base`1", arg("T.Bar"), public("Count", unitytest.Int32)),
			{Name: "T.Holder", Flags: unitytest.TypePublic, Base: "UnityEngine.MonoBehaviour",
				Fields: []unitytest.Field{public("Foo", unitytest.Class("T.Foo"))}},
		}, a.Types...)
	})
	pool, err := LoadMetadataPool(filepath.Join(root, "Game_Data", "Managed"))
	if err != nil {
		t.Fatal(err)
	}
	node, err := pool.GetMonoBehaviourNode("Assembly-CSharp", "T.Holder")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := describeNodeType(node.Children[len(node.Children)-1]), "Foo(Value Bar(Title string), Count int)"; got != want {
		t.Errorf("Foo : Base<Bar> = %q, esperava %q", got, want)
	}
	checkSyntheticGame(t, root)
}

// Cada entrada cabe no bundle, mas todas apontam para os mesmos dados: copiá-los
// para cada uma multiplicaria o arquivo pelo número de entradas.
func TestOverlappingBundleEntriesAreAnError(t *testing.T) {
	const count, size = 64, 1 << 20
	files := make([]unitytest.BundleFile, count)
	files[0].Data = make([]byte, size)
	damaged := unitytest.Bundle(files...)
	for i := range count {
		node := damaged[bundleNodeOffset+i*minBundleNodeSize:]
		binary.BigEndian.PutUint64(node, 0)
		binary.BigEndian.PutUint64(node[8:], size)
	}
	var err error
	used := allocatedBytes(func() { _, err = ReadUnityFSArchive(damaged) })
	if err == nil {
		t.Error("deveria virar erro do bundle")
	}
	if used > size {
		t.Errorf("alocou %d bytes para um bundle de %d", used, len(damaged))
	}
}

// Um byte por nível basta para aninhar, e o estouro de pilha encerra o processo.
func TestDeeplyNestedSignatureIsNotSerialized(t *testing.T) {
	const levels = 2_500_000
	list := &typeDefInfo{fullName: "System.Collections.Generic.List`1"}
	pool := &MetadataPool{}
	am := &assemblyMeta{pool: pool, typeDefs: []*typeDefInfo{list}}
	parse := func(level []byte, count int) *TypeNode {
		r := newSigReader(append(bytes.Repeat(level, count), elemI4))
		return pool.nodeFromTypeSig(am, "field", r, nil, map[string]int{})
	}
	for name, level := range map[string][]byte{
		"array":               {elemSZArray},
		"lista":               {elemGenericInst, elemClass, 1 << 2, 1},
		"argumento de classe": {elemGenericInst, elemClass, 0, 1},
	} {
		if node := parse(level, levels); node != nil {
			t.Errorf("%s: a assinatura virou %s", name, node.Type)
		}
	}
	if parse([]byte{elemSZArray}, maxTypeNesting-1) == nil {
		t.Errorf("%d níveis ainda cabem no limite", maxTypeNesting-1)
	}
	// Argumentos lado a lado não aninham.
	signature := append([]byte{elemGenericInst, elemClass, 0, 100}, bytes.Repeat([]byte{elemI4}, 100)...)
	am.blobHeap = append([]byte{0, byte(len(signature))}, signature...)
	if _, args := pool.resolveTypeSpec(am, 1, nil, map[string]int{}); len(args) != 100 || args[99] == nil {
		t.Errorf("os 100 argumentos viraram %v", args)
	}
	// Depois do limite, o resto da assinatura não pode ser lido como outros tipos.
	r := newSigReader(append(bytes.Repeat([]byte{elemSZArray}, maxTypeNesting+1), elemI4))
	pool.nodeFromTypeSig(am, "field", r, nil, map[string]int{})
	if _, ok := r.peek(); ok {
		t.Error("a leitura deveria parar no limite")
	}
}

// writeGameWithCycle grava o jogo com count classes serializáveis, cada uma com um
// campo de cada uma das outras, e um campo da primeira em Dialogue e em T.Holder.
func writeGameWithCycle(t *testing.T, count int) (root string) {
	t.Helper()
	field := func(class int) unitytest.Field {
		name := fmt.Sprintf("C%d", class)
		return unitytest.Field{Name: name, Flags: unitytest.FieldPublic, Type: unitytest.Class("T." + name)}
	}
	return writeGameWith(t, func(a *unitytest.Assembly) {
		if a.Name != "Assembly-CSharp" {
			return
		}
		for i := range a.Types {
			if a.Types[i].Name == "Asuna.Dialogues.Dialogue" {
				a.Types[i].Fields = append(a.Types[i].Fields, field(0))
			}
		}
		types := []unitytest.Type{{Name: "T.Holder", Flags: unitytest.TypePublic, Base: "UnityEngine.MonoBehaviour",
			Fields: []unitytest.Field{field(0)}}}
		for i := range count {
			var others []unitytest.Field
			for j := range count {
				if j != i {
					others = append(others, field(j))
				}
			}
			types = append(types, unitytest.Type{Name: fmt.Sprintf("T.C%d", i),
				Flags: unitytest.TypePublic | unitytest.TypeSerializable, Base: "System.Object", Fields: others})
		}
		a.Types = append(types, a.Types...)
	})
}

// Classes que se referenciam são C# válido, mas os caminhos entre elas se multiplicam:
// quatro já esgotavam a memória, o que encerra o processo.
func TestClassesInACycleHaveALimitedTree(t *testing.T) {
	countNodes := func(root *TypeNode) (nodes int) {
		var visit func(*TypeNode)
		visit = func(n *TypeNode) {
			nodes++
			for _, c := range n.Children {
				visit(c)
			}
		}
		visit(root)
		return nodes
	}
	load := func(t *testing.T, root string) *MetadataPool {
		pool, err := LoadMetadataPool(filepath.Join(root, "Game_Data", "Managed"))
		if err != nil {
			t.Fatal(err)
		}
		return pool
	}
	for _, tc := range []struct{ classes, nodes int }{{2, 24}, {3, 86_231}} {
		t.Run(fmt.Sprintf("%d classes cabem", tc.classes), func(t *testing.T) {
			node, err := load(t, writeGameWithCycle(t, tc.classes)).GetMonoBehaviourNode("Assembly-CSharp", "T.Holder")
			if err != nil {
				t.Fatal(err)
			}
			if got := countNodes(node); got != tc.nodes {
				t.Errorf("a árvore tem %d nós, esperava %d", got, tc.nodes)
			}
			if tc.classes == 2 {
				const want = "C0(C1 C1(C0 C0(C1 C1(C0 C0(C1 C1(C0 C0(C1 C1(C0 C0(C1 C1(C0 C0(C1 C1)))))))))))"
				if got := describeNodeType(node.Children[len(node.Children)-1]); got != want {
					t.Errorf("a árvore é %s, esperava %s", got, want)
				}
			}
		})
	}

	t.Run("4 classes são um erro", func(t *testing.T) {
		root := writeGameWithCycle(t, 4)
		pool := load(t, root)
		build := func() (used uint64) {
			var node *TypeNode
			var err error
			used = allocatedBytes(func() { node, err = pool.GetMonoBehaviourNode("Assembly-CSharp", "T.Holder") })
			if err == nil || node != nil {
				t.Errorf("GetMonoBehaviourNode = %v, %v; esperava só o erro", node, err)
			}
			return used
		}
		if used := build(); used > 256<<20 {
			t.Errorf("alocou %d bytes até o limite", used)
		}
		if used := build(); used > 1<<20 {
			t.Errorf("alocou %d bytes para repetir o erro", used)
		}
		if _, err := pool.GetMonoBehaviourNode("Assembly-CSharp", "Asuna.Core.SignatureProbe"); err != nil {
			t.Errorf("o limite de uma classe afetou outra: %v", err)
		}

		// Os textos das classes que não estão no ciclo continuam sendo lidos.
		raw, err := ExtractTranslationJSON(filepath.Join(root, "Game_Data"), 4)
		if err != nil {
			t.Fatal(err)
		}
		var doc translationJson
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.UILocalizations) != 6 || len(doc.Items) != 5 {
			t.Errorf("sobraram %d textos de interface e %d itens; esperava 6 e 5", len(doc.UILocalizations), len(doc.Items))
		}
	})
}

// writeGameMissing grava o jogo com as classes de names fora das DLLs; quem as cita passa a
// importá-las de uma DLL que não existe.
func writeGameMissing(t *testing.T, names ...string) (root string) {
	t.Helper()
	isMissing := func(typ unitytest.Type) bool { return slices.Contains(names, typ.Name) }
	return writeGameWith(t, func(a *unitytest.Assembly) {
		if !slices.ContainsFunc(a.Types, isMissing) {
			return
		}
		a.Types = slices.DeleteFunc(a.Types, isMissing)
		a.Refs = append(a.Refs, unitytest.Ref{Assembly: "Gone", Types: names})
	})
}

// Quando nenhum objeto de uma classe é lido, o nome dela é o que resta para avisar.
func TestClassesNotReadAreListed(t *testing.T) {
	// A lista de tarefas troca de tipo: sem o dela, a missão seria lida sem a lista, e nenhuma tarefa com ela.
	removeMissionTask := func(a *unitytest.Assembly) {
		a.Types = slices.DeleteFunc(a.Types, func(typ unitytest.Type) bool { return typ.Name == "Asuna.NewMissions.NewMissionTask" })
		for _, typ := range a.Types {
			if typ.Name == "Asuna.NewMissions.NewMission" {
				typ.Fields[len(typ.Fields)-1].Type = unitytest.List(unitytest.Class(typ.Name))
			}
		}
	}
	withoutStory := writeGameMissing(t)
	if err := os.Remove(filepath.Join(withoutStory, "Game_Data", "StreamingAssets", "aa", "StandaloneWindows64", "story.bundle")); err != nil {
		t.Fatal(err)
	}
	const dialogue, item, mission = "Asuna.Dialogues.Dialogue", "Asuna.Items.Item", "Asuna.NewMissions.NewMission"
	for _, tc := range []struct {
		name string
		root string
		want []string
	}{
		// O jogo tem um objeto danificado de cada classe, mas outros dela são lidos.
		{"jogo normal", writeGameMissing(t), nil},
		{"objeto danificado depois dos lidos", withoutStory, nil},
		{"ciclo de 4 classes", writeGameWithCycle(t, 4), []string{dialogue}},
		{"várias classes", writeGameMissing(t, "TMPro.TextMeshPro", "ANToolkit.Level.SceneList", "Asuna.Items.Item", "ANToolkit.Localization.Translation", "Asuna.NewMissions.NewMission"),
			[]string{"ANToolkit.Level.SceneList", "ANToolkit.Localization.Translation", "Asuna.Items.Item", "Asuna.NewMissions.NewMission", "TMPro.TextMeshPro"}},
		{"tarefa de uma missão", writeGameWith(t, removeMissionTask), []string{"Asuna.NewMissions.NewMissionTask"}},
		// Weapon não aparece: sem a classe base, nada diz que ela é um item.
		{"item", writeGameMissing(t, item), []string{item}},
		// A árvore é gerada sem o que falta, e os campos seguintes são lidos no lugar errado.
		{"tipo de um campo", writeGameMissing(t, "Asuna.Items.ItemStats"), []string{item, "Asuna.Items.Weapon"}},
		{"classe base", writeGameMissing(t, "Asuna.Core.IdentifiedAsset`1"), []string{mission}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, unreadable, err := ExtractTranslation(filepath.Join(tc.root, "Game_Data"), 4)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(unreadable, tc.want) {
				t.Errorf("classes não lidas = %q, esperava %q", unreadable, tc.want)
			}
		})
	}
}

// Ao contrário de um bundle, sem as DLLs ou um arquivo base a extração não continua.
func TestGameWithoutAReadableBaseFileIsAnError(t *testing.T) {
	for name, damage := range map[string]func(dataDir string) error{
		"sem DLLs":                func(dir string) error { return os.RemoveAll(filepath.Join(dir, "Managed")) },
		"arquivo base danificado": func(dir string) error { return os.WriteFile(filepath.Join(dir, "level0"), []byte("level0"), 0o644) },
		"arquivo base que não abre": func(dir string) error {
			level := filepath.Join(dir, "level0")
			if err := os.Remove(level); err != nil {
				return err
			}
			return os.Symlink(level+".gone", level)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dataDir := filepath.Join(writeGameMissing(t), "Game_Data")
			if err := damage(dataDir); err != nil {
				if runtime.GOOS == "windows" {
					t.Skip(err) // criar um link exige privilégio
				}
				t.Fatal(err)
			}
			if raw, err := ExtractTranslationJSON(dataDir, 4); err == nil {
				t.Errorf("ExtractTranslationJSON devolveu %d bytes, esperava um erro", len(raw))
			}
		})
	}
}

// Asuna.Items.Item é um item pelo nome: fora das DLLs, a árvore de tipos do bundle ainda permite lê-lo.
func TestItemMissingFromAssembliesIsReadWithTheTypeTreeOfTheBundle(t *testing.T) {
	str := func(name string) unitytest.Node {
		return unitytest.Node{Type: "string", Name: name, Children: []unitytest.Node{{Type: "Array", Name: "Array", Align: true,
			Children: []unitytest.Node{{Type: "int", Name: "size"}, {Type: "char", Name: "data"}}}}}
	}
	pptr := func(name string) unitytest.Node {
		return unitytest.Node{Type: "PPtr<Object>", Name: name, Children: []unitytest.Node{{Type: "int", Name: "m_FileID"}, {Type: "SInt64", Name: "m_PathID"}}}
	}
	root := writeGameMissing(t, "Asuna.Items.Item")
	bundle := unitytest.Bundle(unitytest.BundleFile{Path: "CAB-items", Data: unitytest.SerializedFile(nil,
		unitytest.AssetObject{PathID: 1, ClassID: unitytest.ClassMonoScript,
			Data: unitytest.Payload("Item", 0, unitytest.Fields{0, 0, 0, 0}, "Item", "Asuna.Items", "Assembly-CSharp.dll")},
		unitytest.AssetObject{PathID: 2, ClassID: unitytest.ClassMonoBehaviour,
			Data: unitytest.Payload(unitytest.PPtr{}, true, unitytest.PPtr{PathID: 1}, "", "item-lamp", "Oil Lamp", "Still warm."),
			Tree: &unitytest.Node{Type: "MonoBehaviour", Name: "Base", Children: []unitytest.Node{
				pptr("m_GameObject"), {Type: "UInt8", Name: "m_Enabled", Align: true}, pptr("m_Script"), str("m_Name"),
				str("TranslationGuid"), str("Name"), str("Description"),
			}}},
	)})
	path := filepath.Join(root, "Game_Data", "StreamingAssets", "aa", "StandaloneWindows64", "items.bundle")
	if err := os.WriteFile(path, bundle, 0o644); err != nil {
		t.Fatal(err)
	}
	raw, unreadable, err := ExtractTranslation(filepath.Join(root, "Game_Data"), 4)
	if err != nil {
		t.Fatal(err)
	}
	var doc translationJson
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) != 1 || doc.Items[0].Name != "Oil Lamp" || doc.Items[0].Description != "Still warm." {
		t.Errorf("itens = %+v, esperava só Oil Lamp", doc.Items)
	}
	// Os itens de resources.assets, sem árvore de tipos, continuam de fora.
	if !slices.Equal(unreadable, []string{"Asuna.Items.Item"}) {
		t.Errorf("classes não lidas = %q, esperava Asuna.Items.Item", unreadable)
	}
}
