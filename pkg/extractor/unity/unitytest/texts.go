package unitytest

import "testing/fstest"

// Classes do jogo de textos, na ordem dos PathIDs dos MonoScripts.
const (
	scriptTalkData = iota + 1
	scriptI2Source
	scriptUtageBook
)

// TalkRow é uma fala do jogo de textos. Face e Motion são nomes internos escritos em
// japonês, e o campo de Face (faceLabel) tem nome de texto: só o conteúdo os distingue.
type TalkRow struct {
	ID, Speaker, Text, Face, Motion string
	Flags                           []byte
}

// TalkData monta um ScriptableObject com as falas. O campo da classe base, os campos
// curtos, a lista de bytes, o campo privado, o genérico e a referência a outro asset
// vêm antes dos textos: se a árvore gerada das classes errar um deles, os textos saem
// do lugar.
func TalkData(pathID int64, rows ...TalkRow) AssetObject {
	items := make(Items, len(rows))
	for i, r := range rows {
		items[i] = Fields{r.ID, int16(i), len(r.Flags), r.Flags, i * 10, Fields{i, "tag_" + r.ID}, PPtr{}, r.Speaker, r.Text, r.Face, r.Motion}
	}
	return monoBehaviour(pathID, PPtr{}, PPtr{FileID: 1, PathID: scriptTalkData}, "", 3, items)
}

// I2Term é um termo do I2 Localization, com um valor por idioma. Type 0 é texto; os
// demais guardam nomes de fontes, sprites e sons.
type I2Term struct {
	Name   string
	Type   int
	Values []string
}

// I2Source monta o LanguageSourceAsset do I2 Localization. Cada idioma é um par de
// nome e código.
func I2Source(pathID int64, languages [][2]string, terms ...I2Term) AssetObject {
	termItems := make(Items, len(terms))
	for i, t := range terms {
		values := make(Items, len(t.Values))
		for j, v := range t.Values {
			values[j] = v
		}
		termItems[i] = Fields{t.Name, t.Type, values}
	}
	langItems := make(Items, len(languages))
	for i, l := range languages {
		langItems[i] = Fields{l[0], l[1]}
	}
	return monoBehaviour(pathID, PPtr{}, PPtr{FileID: 1, PathID: scriptI2Source}, "", termItems, langItems)
}

// UtageBook monta o AdvImportBook em que o Utage guarda as planilhas do roteiro. Cada
// planilha é uma lista de linhas, e a primeira dá nome às colunas.
func UtageBook(pathID int64, sheets ...[][]string) AssetObject {
	grids := make(Items, len(sheets))
	for i, sheet := range sheets {
		rows := make(Items, len(sheet))
		for r, cells := range sheet {
			strings := make(Items, len(cells))
			for c, cell := range cells {
				strings[c] = cell
			}
			rows[r] = Fields{r, strings, len(cells) == 0, false}
		}
		grids[i] = Fields{rows, "Sheet" + string(rune('A'+i)), 0, 0, 0}
	}
	return monoBehaviour(pathID, PPtr{}, PPtr{FileID: 1, PathID: scriptUtageBook}, "", grids)
}

// TextAsset monta um arquivo de texto embutido no jogo.
func TextAsset(pathID int64, name, text string) AssetObject {
	return AssetObject{PathID: pathID, ClassID: ClassTextAsset, Data: Payload(name, text)}
}

// Trailing devolve o objeto com bytes a mais no fim, como o de uma classe que mudou
// depois de o asset ser gravado.
func Trailing(obj AssetObject, extra ...byte) AssetObject {
	obj.Data = append(append([]byte{}, obj.Data...), extra...)
	return obj
}

// TextGame devolve um jogo Unity sem formato de localização próprio: as classes estão
// em Managed/Game.dll, e os objetos de resources vão para resources.assets e os de
// bundle para um bundle em StreamingAssets.
func TextGame(resources, bundle []AssetObject) fstest.MapFS {
	files := textGameData(resources, bundle)
	for _, a := range textAssemblies() {
		files["Game_Data/Managed/"+a.Name+".dll"] = &fstest.MapFile{Data: a.Build(), Mode: 0o644}
	}
	return files
}

// TextGameIL2CPP devolve o mesmo jogo compilado com IL2CPP: sem as DLLs, com as
// classes em global-metadata.dat e no binário nativo ao lado da pasta de dados.
func TextGameIL2CPP(resources, bundle []AssetObject) fstest.MapFS {
	files := textGameData(resources, bundle)
	metadata, native := IL2CPP(textAssemblies()...)
	files["Game_Data/il2cpp_data/Metadata/global-metadata.dat"] = &fstest.MapFile{Data: metadata, Mode: 0o644}
	files["GameAssembly.dll"] = &fstest.MapFile{Data: native, Mode: 0o644}
	return files
}

func textAssemblies() []Assembly { return []Assembly{mscorlib(), coreModule(), textAssembly()} }

func textGameData(resources, bundle []AssetObject) fstest.MapFS {
	files := fstest.MapFS{}
	add := func(name string, data []byte) {
		files["Game_Data/"+name] = &fstest.MapFile{Data: data, Mode: 0o644}
	}
	externals := []string{"globalgamemanagers.assets"}
	add("globalgamemanagers", SerializedFile(nil))
	add("globalgamemanagers.assets", SerializedFile(nil,
		monoScript(scriptTalkData, "Game", "TalkData"),
		monoScript(scriptI2Source, "Game", "I2.Loc.LanguageSourceAsset"),
		monoScript(scriptUtageBook, "Game", "Utage.AdvImportBook"),
	))
	add("resources.assets", SerializedFile(externals, resources...))
	if bundle != nil {
		add("StreamingAssets/story.bundle", Bundle(BundleFile{Path: "CAB-story", Data: SerializedFile(externals, bundle...)}))
	}
	return files
}

func textAssembly() Assembly {
	const serializable = TypePublic | TypeSerializable
	data := func(name string, fields ...Field) Type {
		return Type{Name: name, Flags: serializable, Base: "System.Object", Fields: fields}
	}
	scriptable := func(name string, fields ...Field) Type {
		return Type{Name: name, Flags: TypePublic, Base: "UnityEngine.ScriptableObject", Fields: fields}
	}
	return Assembly{
		Name: "Game",
		Refs: []Ref{
			{"mscorlib", []string{"System.Object", "System.Collections.Generic.List`1"}},
			{"UnityEngine.CoreModule", []string{"UnityEngine.ScriptableObject", "UnityEngine.SerializeField"}},
		},
		Types: []Type{
			scriptable("DataAsset`1", public("version", TypeParam(0))),
			{Name: "TalkData", Flags: TypePublic, Base: "DataAsset`1", BaseArgs: []Sig{Int32}, Fields: []Field{
				public("rows", List(Class("TalkRow"))),
			}},
			data("TalkRow",
				public("id", String), public("order", Int16), public("flags", Array(Uint8)),
				serializeField("delay", FieldPrivate, Int32), Field{Name: "cached", Flags: FieldPrivate, Type: String},
				public("extra", Generic("Tagged`1", Int32)), public("next", Class("TalkData")),
				public("speaker", String), public("text", String), public("faceLabel", String), public("motion", String),
			),
			data("Tagged`1", public("value", TypeParam(0)), public("tag", String)),
			scriptable("I2.Loc.LanguageSourceAsset", public("mSource", Class("I2.Loc.LanguageSourceData"))),
			data("I2.Loc.LanguageSourceData",
				public("mTerms", List(Class("I2.Loc.TermData"))),
				public("mLanguages", List(Class("I2.Loc.LanguageData"))),
			),
			data("I2.Loc.TermData", public("Term", String), public("TermType", Int32), public("Languages", Array(String))),
			data("I2.Loc.LanguageData", public("Name", String), public("Code", String)),
			scriptable("Utage.AdvImportBook", serializeField("importGridList", FieldPrivate, List(Class("Utage.AdvImportScenarioSheet")))),
			data("Utage.StringGrid",
				serializeField("rows", FieldPrivate, List(Class("Utage.StringGridRow"))), serializeField("name", FieldPrivate, String),
				serializeField("type", FieldPrivate, Int32), serializeField("textLength", FieldPrivate, Int32),
				serializeField("headerRow", FieldFamily, Int32),
			),
			{Name: "Utage.AdvImportScenarioSheet", Flags: serializable, Base: "Utage.StringGrid"},
			data("Utage.StringGridRow",
				serializeField("rowIndex", FieldPrivate, Int32), serializeField("strings", FieldPrivate, Array(String)),
				serializeField("isEmpty", FieldPrivate, Bool), serializeField("isCommentOut", FieldPrivate, Bool),
			),
		},
	}
}
