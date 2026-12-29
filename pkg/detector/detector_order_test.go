package detector

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
)

type engineFixture struct {
	files map[string][]byte
	want  DetectionResult // DataDir relativo à pasta do jogo
}

// engineFixtures lista um jogo mínimo por posição da ordem de detecção, na
// mesma ordem. Os arquivos de uma engine não alteram o resultado de outra, para
// que só a ordem decida quando dois jogos dividem a pasta.
func engineFixtures(t *testing.T) []engineFixture {
	t.Helper()
	return []engineFixture{
		{
			files: map[string][]byte{"www/data/System.json": []byte(`{"gameTitle":"スライムの大冒険"}`)},
			want: DetectionResult{DataDir: "www/data", Engine: EngineRPGMakerMV, ProbableLang: "ja", LangDetectionConfidence: 96,
				FileCount: 1, Description: "RPG Maker MV · dados em data"},
		},
		{
			files: map[string][]byte{"Data/CommonEvent.dat": nil},
			want: DetectionResult{DataDir: "Data", Engine: EngineWolfRPG, ProbableLang: "ja", LangDetectionConfidence: 50,
				FileCount: 1, Description: "WOLF RPG · dados em Data"},
		},
		{
			files: map[string][]byte{"Data/Map001.rvdata2": nil},
			want: DetectionResult{DataDir: "Data", Engine: EngineRPGMakerVXAce, ProbableLang: "ja", LangDetectionConfidence: 50,
				FileCount: 1, Description: "RPG Maker VX Ace · dados em Data"},
		},
		{
			files: map[string][]byte{"MeuJogo_Data/Managed/Assembly-CSharp.dll": []byte("ANToolkit.Localization TranslationJson")},
			want: DetectionResult{DataDir: "MeuJogo_Data", Engine: EngineUnityANToolkit, ProbableLang: "en", LangDetectionConfidence: 95,
				FileCount: 1, Description: "Unity (ANToolkit) · dados em MeuJogo_Data"},
		},
		{
			files: map[string][]byte{"MeuJogo_Data/StreamingAssets/aa/StandaloneWindows64/localization-string-tables-japanese_assets_all.bundle": buildMinimalLocBundle(t)},
			want: DetectionResult{DataDir: "MeuJogo_Data", Engine: EngineUnityLocalization, ProbableLang: "ja", LangDetectionConfidence: 95,
				FileCount: 1, Description: "Unity (Localization) · dados em MeuJogo_Data"},
		},
		{
			files: playMakerFiles("The Holy King sealed him here.", "Start"),
			want: DetectionResult{DataDir: "MeuJogo_Data", Engine: EngineUnityPlayMaker, ProbableLang: "en", LangDetectionConfidence: 95,
				FileCount: 1, Description: "Unity (PlayMaker) · dados em MeuJogo_Data"},
		},
		{
			files: map[string][]byte{"MeuJogo.pck": godottest.Pack(0,
				godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔、この地にひとりの魔王がいた。"}`)})},
			want: DetectionResult{DataDir: ".", Engine: EngineGodot, ProbableLang: "ja", LangDetectionConfidence: 96,
				FileCount: 1, Description: "Godot · MeuJogo.pck"},
		},
		{
			files: map[string][]byte{"textos.csv": nil},
			want:  DetectionResult{DataDir: ".", Engine: EngineCSV, ProbableLang: "en", LangDetectionConfidence: 50, FileCount: 1, Description: "Diretório de planilhas CSV"},
		},
		{
			files: map[string][]byte{"textos.json": nil},
			want:  DetectionResult{DataDir: ".", Engine: EngineJSON, ProbableLang: "en", LangDetectionConfidence: 50, FileCount: 1, Description: "Diretório de arquivos JSON"},
		},
	}
}

func playMakerFiles(values ...string) map[string][]byte {
	return map[string][]byte{
		"MeuJogo_Data/Managed/PlayMaker.dll": nil,
		"MeuJogo_Data/data.unity3d":          unitytest.PlayMakerData(unitytest.PlayMakerFSM(1, unitytest.FsmArray("text", values...))),
	}
}

// O PlayMaker é comum em jogos que guardam os textos em outro lugar: reconhecê-los
// levaria a uma tradução sem nenhum texto.
func TestDetect_PlayMakerWithoutTextIsUnknown(t *testing.T) {
	checkDetect(t, writeGame(t, playMakerFiles("Magic_1", "Magic_2")), DetectionResult{DataDir: ".", Engine: EngineUnknown})
}

func writeGame(t *testing.T, fileSets ...map[string][]byte) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "MeuJogo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, files := range fileSets {
		for rel, data := range files {
			path := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

// checkDetect compara o resultado inteiro; GamePath, a base de DataDir e o
// GameName, quando vazio em want, saem da pasta do jogo.
func checkDetect(t *testing.T, root string, want DetectionResult) {
	t.Helper()
	want.GamePath = root
	want.DataDir = filepath.Join(root, filepath.FromSlash(want.DataDir))
	if want.GameName == "" {
		want.GameName = "MeuJogo"
	}
	got, err := Detect(root)
	if err != nil {
		t.Fatalf("Detect(%s): %v", root, err)
	}
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("Detect(%s)\n got %+v\nwant %+v", root, *got, want)
	}
}

func TestDetect_OrderBetweenNeighbors(t *testing.T) {
	fixtures := engineFixtures(t)
	for i := range len(fixtures) - 1 {
		winner, loser := fixtures[i], fixtures[i+1]
		t.Run(string(winner.want.Engine)+" antes de "+string(loser.want.Engine), func(t *testing.T) {
			checkDetect(t, writeGame(t, winner.files, loser.files), winner.want)
			checkDetect(t, writeGame(t, loser.files), loser.want)
		})
	}
}

func TestDetect_MZByCoreScript(t *testing.T) {
	mv := engineFixtures(t)[0]
	mv.want.Engine = EngineRPGMakerMZ
	mv.want.Description = "RPG Maker MZ · dados em data"
	checkDetect(t, writeGame(t, mv.files, map[string][]byte{"js/rmmz_core.js": nil}), mv.want)
}

func TestDetect_GodotWithoutTextSample(t *testing.T) {
	godot := engineFixtures(t)[6]
	godot.files = map[string][]byte{"MeuJogo.pck": godottest.Pack(0)}
	godot.want.ProbableLang, godot.want.LangDetectionConfidence = "en", 50
	checkDetect(t, writeGame(t, godot.files), godot.want)
}

// VX Ace e XP são verificados juntos em cada pasta: a pasta Data decide antes da
// raiz, seja qual for a engine; na mesma pasta, o VX Ace vence.
func TestDetect_VXAceAndXPShareFolderOrder(t *testing.T) {
	ace := DetectionResult{DataDir: "Data", Engine: EngineRPGMakerVXAce, ProbableLang: "ja", LangDetectionConfidence: 50,
		FileCount: 1, Description: "RPG Maker VX Ace · dados em Data"}
	xp := DetectionResult{DataDir: "Data", Engine: EngineRPGMakerXP, ProbableLang: "ja", LangDetectionConfidence: 50,
		FileCount: 1, Description: "RPG Maker XP · dados em Data"}
	aceInRoot := ace
	aceInRoot.DataDir, aceInRoot.Description = ".", "RPG Maker VX Ace · dados em MeuJogo"

	cases := map[string]struct {
		files []string
		want  DetectionResult
	}{
		"XP em Data, VX Ace na raiz": {[]string{"Data/Map001.rxdata", "Map001.rvdata2"}, xp},
		"VX Ace em Data, XP na raiz": {[]string{"Data/Map001.rvdata2", "Map001.rxdata"}, ace},
		"os dois em Data":            {[]string{"Data/Map001.rxdata", "Data/Map001.rvdata2"}, ace},
		"só VX Ace na raiz":          {[]string{"Map001.rvdata2"}, aceInRoot},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			files := map[string][]byte{}
			for _, rel := range tc.files {
				files[rel] = nil
			}
			checkDetect(t, writeGame(t, files), tc.want)
		})
	}
}

func TestDetect_PreviousTranslationInEveryResult(t *testing.T) {
	fixtures := append(engineFixtures(t),
		engineFixture{want: DetectionResult{DataDir: ".", Engine: EngineUnknown}},
		engineFixture{
			files: map[string][]byte{"Data/Map001.rxdata": nil},
			want: DetectionResult{DataDir: "Data", Engine: EngineRPGMakerXP, ProbableLang: "ja", LangDetectionConfidence: 50,
				FileCount: 1, Description: "RPG Maker XP · dados em Data"},
		})
	for _, fx := range fixtures {
		t.Run(string(fx.want.Engine), func(t *testing.T) {
			named := fx.want
			named.HasPreviousTranslation = true
			named.GameName = "Nome Salvo"
			named.PreviousMeta = &MetaRecord{GameName: "Nome Salvo", TargetLang: "pt"}
			checkDetect(t, writeGame(t, fx.files, metaFile(`{"game_name":"Nome Salvo","lang_target":"pt"}`)), named)

			unnamed := fx.want
			unnamed.HasPreviousTranslation = true
			unnamed.PreviousMeta = &MetaRecord{TargetLang: "pt"}
			checkDetect(t, writeGame(t, fx.files, metaFile(`{"lang_target":"pt"}`)), unnamed)

			checkDetect(t, writeGame(t, fx.files, metaFile(`{`)), fx.want)
		})
	}
}

func metaFile(body string) map[string][]byte {
	return map[string][]byte{".slime/meta.json": []byte(body)}
}

func TestDetect_DirectFile(t *testing.T) {
	const locBundle = "localization-string-tables-japanese_assets_all.bundle"
	files := map[string][]byte{
		"TEXTOS.CSV":     nil,
		"textos.json":    nil,
		"Map001.mps":     nil,
		"Map001.rvdata2": nil,
		"es.tjson":       nil,
		locBundle:        buildMinimalLocBundle(t),
		"outro.bundle":   []byte("UnityFS sem StringTable"),
		"Map001.rxdata":  nil,
		"Jogo.exe":       nil,
	}
	// O meta.json da pasta não vale para um arquivo avulso.
	root := writeGame(t, files, metaFile(`{"game_name":"Nome Salvo"}`))

	recognized := map[string]DetectionResult{
		"TEXTOS.CSV":     {Engine: EngineCSV, ProbableLang: "en", LangDetectionConfidence: 50, Description: "Planilha de localização CSV"},
		"textos.json":    {Engine: EngineJSON, ProbableLang: "en", LangDetectionConfidence: 50, Description: "Arquivo de textos JSON"},
		"Map001.mps":     {Engine: EngineWolfRPG, ProbableLang: "ja", LangDetectionConfidence: 50, Description: "Mapa binário do WOLF RPG"},
		"Map001.rvdata2": {Engine: EngineRPGMakerVXAce, ProbableLang: "ja", LangDetectionConfidence: 50, Description: "Arquivo binário RPG Maker VX Ace"},
		"es.tjson":       {Engine: EngineUnityANToolkit, ProbableLang: "en", Description: "Arquivo de localização Unity (ANToolkit)"},
		locBundle: {Engine: EngineUnityLocalization, ProbableLang: "ja", LangDetectionConfidence: 95,
			Description: "Bundle de localização Unity (StringTable)"},
	}
	for name := range files {
		t.Run(name, func(t *testing.T) {
			want, ok := recognized[name]
			if ok {
				want.DataDir = ".."
				want.FileCount = 1
			} else {
				// Extensão desconhecida ou bundle sem StringTable: segue para a
				// detecção de pasta com o caminho do próprio arquivo.
				want = DetectionResult{DataDir: ".", Engine: EngineUnknown}
			}
			want.GameName = name
			checkDetect(t, filepath.Join(root, name), want)
		})
	}
}

func textGameFiles(rows ...unitytest.TalkRow) map[string][]byte {
	files := make(map[string][]byte)
	for rel, f := range unitytest.TextGame([]unitytest.AssetObject{unitytest.TalkData(10, rows...)}, nil) {
		files[rel] = f.Data
	}
	return files
}

// Um jogo Unity sem formato de localização próprio é reconhecido pelos textos que
// guarda nos campos das classes dele.
func TestDetect_UnityGameWithTextsInFields(t *testing.T) {
	files := textGameFiles(unitytest.TalkRow{ID: "talk_001", Speaker: "リッター", Text: "聖王が彼をここに封印した。"})
	checkDetect(t, writeGame(t, files), DetectionResult{DataDir: "Game_Data", Engine: EngineUnityAssets, ProbableLang: "ja",
		LangDetectionConfidence: 80, FileCount: 1, Description: "Unity · dados em Game_Data"})
}

// Todo jogo Unity tem nomes internos nos assets: sem texto, reconhecê-lo levaria a uma
// tradução vazia.
func TestDetect_UnityGameWithoutTextIsUnknown(t *testing.T) {
	files := textGameFiles(unitytest.TalkRow{ID: "talk_001", Face: "face_笑顔"})
	checkDetect(t, writeGame(t, files), DetectionResult{DataDir: ".", Engine: EngineUnknown})
}
