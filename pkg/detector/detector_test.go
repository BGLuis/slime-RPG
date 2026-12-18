package detector

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
)

func TestDetect_RPGMakerMZ(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "slime-detect-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dataDir := filepath.Join(tempDir, "www", "data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatalf("failed to create data dir: %v", err)
	}

	// Create System.json with Japanese text
	systemJSON := `{"gameTitle": "スライムの大冒険", "currencyUnit": "G"}`
	if err := os.WriteFile(filepath.Join(dataDir, "System.json"), []byte(systemJSON), 0644); err != nil {
		t.Fatalf("failed to write System.json: %v", err)
	}

	res, err := Detect(tempDir)
	if err != nil {
		t.Fatalf("Detect failed: %v", err)
	}

	if res.Engine != EngineRPGMakerMV && res.Engine != EngineRPGMakerMZ {
		t.Errorf("expected RPG Maker engine, got %v", res.Engine)
	}
	if res.DataDir != dataDir {
		t.Errorf("expected dataDir %s, got %s", dataDir, res.DataDir)
	}
	if res.ProbableLang != "ja" {
		t.Errorf("expected probable language 'ja', got %s", res.ProbableLang)
	}
}

func TestDetect_WolfRPG(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "slime-wolf-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dataDir := filepath.Join(tempDir, "Data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatalf("failed to create data dir: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dataDir, "CommonEvent.dat"), []byte("WOLF"), 0644); err != nil {
		t.Fatalf("failed to write CommonEvent.dat: %v", err)
	}

	res, err := Detect(tempDir)
	if err != nil {
		t.Fatalf("Detect failed: %v", err)
	}

	if res.Engine != EngineWolfRPG {
		t.Errorf("expected WOLF RPG, got %v", res.Engine)
	}
}

func TestDetect_DangerousPath(t *testing.T) {
	_, err := Detect("/")
	if err != ErrDangerousPath {
		t.Errorf("expected ErrDangerousPath for root directory, got %v", err)
	}
}

func TestRestrictedPaths(t *testing.T) {
	cases := map[string]bool{
		"/home/u/.local/share/Trash/files/Game": true,
		"/mnt/hdd/.Trash-1000/files/Game":       true,
		"/home/u/.trash/Game":                   true,
		`C:/$Recycle.Bin/Game`:                  true,
		"/home/u/games/Trashman":                false,
		"/home/u/games/Trash Panda Quest":       false,
	}
	for path, want := range cases {
		if got := isRestrictedPath(path); got != want {
			t.Errorf("isRestrictedPath(%q) = %v, want %v", path, got, want)
		}
	}
	if !isRestrictedPath(filepath.Join("..", "..")) {
		t.Error("a raiz do repositório do Slime deveria ser recusada")
	}
}

func TestGameNameSkipsDataFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "MeuJogo")
	data := filepath.Join(root, "www", "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "System.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, filepath.Join(root, "www"), data} {
		res, err := Detect(path)
		if err != nil {
			t.Fatal(err)
		}
		if res.GameName != "MeuJogo" {
			t.Errorf("Detect(%s).GameName = %q, esperava MeuJogo (o Python grava \"www\")", path, res.GameName)
		}
	}
}

func TestDetect_UnityANToolkit(t *testing.T) {
	root := filepath.Join(t.TempDir(), "NeonGame")
	managed := filepath.Join(root, "NeonGame_Data", "Managed")
	if err := os.MkdirAll(managed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managed, "Assembly-CSharp.dll"), []byte("...ANToolkit.Localization...TranslationJson..."), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Detect(root)
	if err != nil {
		t.Fatalf("Detect failed: %v", err)
	}
	if res.Engine != EngineUnityANToolkit {
		t.Fatalf("Engine = %q, want %q", res.Engine, EngineUnityANToolkit)
	}
	if res.GameName != "NeonGame" {
		t.Fatalf("GameName = %q, want NeonGame", res.GameName)
	}

	tjson := filepath.Join(t.TempDir(), "es_translation.tjson")
	if err := os.WriteFile(tjson, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	resFile, err := Detect(tjson)
	if err != nil {
		t.Fatalf("Detect(.tjson) failed: %v", err)
	}
	if resFile.Engine != EngineUnityANToolkit {
		t.Fatalf("Engine(.tjson) = %q, want %q", resFile.Engine, EngineUnityANToolkit)
	}
}

func TestDetect_GodotSamplesLanguageInsideThePack(t *testing.T) {
	root := filepath.Join(t.TempDir(), "HolyKnight")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	pck := godottest.Pack(0,
		godottest.File{Path: "assets/tiles/a.json", Data: []byte(`{"w":16,"h":16,"layer":"floor_layer_main"}`)},
		godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔、この地にひとりの魔王がいた。"}`)},
	)
	if err := os.WriteFile(filepath.Join(root, "HolyKnight.pck"), pck, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "HolyKnight.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	if res.Engine != EngineGodot || res.ProbableLang != "ja" {
		t.Fatalf("Engine = %q, ProbableLang = %q; want Godot, ja", res.Engine, res.ProbableLang)
	}

	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "data.pck"), []byte("not a godot pack"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, _ := Detect(other); res.Engine == EngineGodot {
		t.Fatal("um .pck sem a assinatura GDPC não é jogo Godot")
	}
}

func TestDetect_DistinguishesChineseJapaneseKoreanAndEnglish(t *testing.T) {
	makeMZ := func(files map[string]string) string {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, ok := files["System.json"]; !ok {
			files["System.json"] = `{"gameTitle":"Test"}`
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dataDir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return root
	}

	zhRoot := makeMZ(map[string]string{
		"Actors.json":       `[null,{"id":1,"name":"菲雅"},{"id":2,"name":"修塔恩"},{"id":3,"name":"芙蕾雅"}]`,
		"CommonEvents.json": `[null,{"list":[{"code":401,"parameters":["（他们聚集在旅店一层的就餐区，点了一些旅店菜单上提供的饭菜。）"]}]}]`,
	})
	if res, err := Detect(zhRoot); err != nil || res.ProbableLang != "zh-CN" {
		t.Errorf("esperava zh-CN para jogo chinês, got lang=%q err=%v", res.ProbableLang, err)
	}

	// Jogo japonês cujo Actors.json tem apenas kanji deve continuar detectado como "ja"
	// ao ler diálogos com hiragana/katakana em arquivos seguintes.
	jaKanjiFirst := makeMZ(map[string]string{
		"Actors.json":       `[null,{"id":1,"name":"田中太郎"},{"id":2,"name":"佐藤花子"}]`,
		"CommonEvents.json": `[null,{"list":[{"code":401,"parameters":["こんにちは、冒険を始めましょう！"]}]}]`,
	})
	if res, err := Detect(jaKanjiFirst); err != nil || res.ProbableLang != "ja" {
		t.Errorf("esperava ja para jogo japonês com kanji em Actors.json, got lang=%q err=%v", res.ProbableLang, err)
	}

	koRoot := makeMZ(map[string]string{
		"Actors.json": `[null,{"id":1,"name":"모험가"},{"id":2,"name":"마법사입니다"}]`,
	})
	if res, err := Detect(koRoot); err != nil || res.ProbableLang != "ko" {
		t.Errorf("esperava ko para jogo coreano, got lang=%q err=%v", res.ProbableLang, err)
	}

	enRoot := makeMZ(map[string]string{
		"Actors.json": `[null,{"id":1,"name":"Hero"}]`,
	})
	if res, err := Detect(enRoot); err != nil || res.ProbableLang != "en" {
		t.Errorf("esperava en para jogo inglês, got lang=%q err=%v", res.ProbableLang, err)
	}
}
