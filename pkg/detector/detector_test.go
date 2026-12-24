package detector

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity"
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

func TestDetect_UnityLocalization(t *testing.T) {
	root := filepath.Join(t.TempDir(), "OfficeGame")
	aaDir := filepath.Join(root, "OfficeGame_Data", "StreamingAssets", "aa", "StandaloneWindows64")
	managed := filepath.Join(root, "OfficeGame_Data", "Managed")
	if err := os.MkdirAll(aaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(managed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managed, "Unity.Localization.dll"), []byte("Unity.Localization"), 0o644); err != nil {
		t.Fatal(err)
	}
	enBundlePath := filepath.Join(aaDir, "localization-string-tables-english_assets_all.bundle")
	jaBundlePath := filepath.Join(aaDir, "localization-string-tables-日本語_assets_all.bundle")
	if err := os.WriteFile(enBundlePath, buildMinimalLocBundle(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jaBundlePath, buildMinimalLocBundle(t), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Detect(root)
	if err != nil {
		t.Fatalf("Detect failed: %v", err)
	}
	if res.Engine != EngineUnityLocalization {
		t.Fatalf("Engine = %q, want %q", res.Engine, EngineUnityLocalization)
	}
	if res.ProbableLang != "en" || res.GameName != "OfficeGame" {
		t.Fatalf("unexpected detection result: %+v", res)
	}

	resFile, err := Detect(jaBundlePath)
	if err != nil {
		t.Fatalf("Detect(.bundle) failed: %v", err)
	}
	if resFile.Engine != EngineUnityLocalization || resFile.ProbableLang != "ja" {
		t.Fatalf("Detect(.bundle) = %+v, want Unity (Localization) ja", resFile)
	}
}

func buildMinimalLocBundle(t *testing.T) []byte {
	t.Helper()
	type ttNode struct {
		lvl  uint8
		t, n string
	}
	nodes := []ttNode{
		{0, "MonoBehaviour", "Base"},
		{1, "LocaleIdentifier", "m_LocaleId"},
		{1, "PPtr<$SharedTableData>", "m_SharedData"},
		{1, "TableEntryData", "m_TableData"},
		{2, "Array", "Array"},
		{3, "int", "size"},
		{3, "TableEntryData", "data"},
		{4, "SInt64", "m_Id"},
		{4, "string", "m_Localized"},
	}
	var sb bytes.Buffer
	offs := map[string]uint32{}
	add := func(s string) uint32 {
		if o, ok := offs[s]; ok {
			return o
		}
		o := uint32(sb.Len())
		offs[s] = o
		sb.WriteString(s)
		sb.WriteByte(0)
		return o
	}
	tOff := make([]uint32, len(nodes))
	nOff := make([]uint32, len(nodes))
	for i, nd := range nodes {
		tOff[i] = add(nd.t)
		nOff[i] = add(nd.n)
	}

	var meta bytes.Buffer
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	_ = binary.Write(&meta, binary.BigEndian, uint32(22))
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	meta.WriteByte(0)
	meta.Write([]byte{0, 0, 0})
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	_ = binary.Write(&meta, binary.BigEndian, int64(0))
	_ = binary.Write(&meta, binary.BigEndian, int64(0))
	_ = binary.Write(&meta, binary.BigEndian, int64(0))
	meta.WriteString("6000.2.7f2")
	meta.WriteByte(0)
	_ = binary.Write(&meta, binary.LittleEndian, int32(19))
	meta.WriteByte(1)
	_ = binary.Write(&meta, binary.LittleEndian, int32(1))
	_ = binary.Write(&meta, binary.LittleEndian, int32(114))
	meta.WriteByte(0)
	_ = binary.Write(&meta, binary.LittleEndian, int16(0))
	meta.Write(make([]byte, 32))
	_ = binary.Write(&meta, binary.LittleEndian, int32(len(nodes)))
	_ = binary.Write(&meta, binary.LittleEndian, int32(sb.Len()))
	for i, nd := range nodes {
		_ = binary.Write(&meta, binary.LittleEndian, uint16(1))
		meta.WriteByte(nd.lvl)
		meta.WriteByte(0)
		_ = binary.Write(&meta, binary.LittleEndian, tOff[i])
		_ = binary.Write(&meta, binary.LittleEndian, nOff[i])
		_ = binary.Write(&meta, binary.LittleEndian, int32(-1))
		_ = binary.Write(&meta, binary.LittleEndian, int32(i))
		_ = binary.Write(&meta, binary.LittleEndian, int32(0))
		_ = binary.Write(&meta, binary.LittleEndian, uint64(0))
	}
	meta.Write(sb.Bytes())
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))
	_ = binary.Write(&meta, binary.LittleEndian, int32(1))
	for meta.Len()%4 != 0 {
		meta.WriteByte(0)
	}
	_ = binary.Write(&meta, binary.LittleEndian, int64(10))
	_ = binary.Write(&meta, binary.LittleEndian, int64(0))
	_ = binary.Write(&meta, binary.LittleEndian, uint32(4))
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))
	for meta.Len()%16 != 0 {
		meta.WriteByte(0)
	}
	do := int64(meta.Len())
	sf := append(meta.Bytes(), 0, 0, 0, 0)
	binary.BigEndian.PutUint32(sf[20:24], uint32(do-48))
	binary.BigEndian.PutUint64(sf[24:32], uint64(len(sf)))
	binary.BigEndian.PutUint64(sf[32:40], uint64(do))
	out, err := unity.WriteUnityFS(&unity.UnityFSArchive{
		FormatVersion: 8, VersionPlayer: "5.x.x", VersionEngine: "6000.2.7f2", Flags: 0x243,
		Entries: []unity.UnityFSEntry{{Path: "CAB-test", Flags: 4, Data: sf}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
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

	// Patches de tradução deixam o japonês em campos que o jogo não mostra
	// (_original, note, nomes de evento) e um ou outro texto visível sem traduzir.
	enPatched := makeMZ(map[string]string{
		"Actors.json": `[null,{"id":1,"name":"Yuzuki","note":"主人公のメモです。ここは表示されません。"}]`,
		"CommonEvents.json": `[null,{"name":"デバッグ部屋のイベント","list":[
			{"code":401,"parameters":["Are you going to sleep now?"],"_original":"今日はもう寝る？"},
			{"code":401,"parameters":["The ceiling... this is my room, so I must have woken up."],"_original":"天井……わたしの、部屋。"},
			{"code":401,"parameters":["そうだね"]}]}]`,
	})
	if res, err := Detect(enPatched); err != nil || res.ProbableLang != "en" {
		t.Errorf("esperava en para jogo com patch em inglês, got lang=%q err=%v", res.ProbableLang, err)
	}

	// Um arquivo cheio de texto sem traduzir não decide sozinho o idioma do jogo.
	enWithLeftoverFile := map[string]string{
		"CommonEvents.json": `[null,{"list":[{"code":401,"parameters":["こんにちは"]}` +
			strings.Repeat(`,{"code":401,"parameters":["こんにちは、冒険を始めましょう！"]}`, 2000) + `]}]`,
	}
	for i := 1; i <= 8; i++ {
		enWithLeftoverFile[fmt.Sprintf("Map%03d.json", i)] = `{"events":[null,{"pages":[{"list":[{"code":0,"parameters":[]}` +
			strings.Repeat(`,{"code":401,"parameters":["The shopkeeper opened the window before breakfast."]}`, 400) + `]}]}]}`
	}
	if res, err := Detect(makeMZ(enWithLeftoverFile)); err != nil || res.ProbableLang != "en" {
		t.Errorf("esperava en com um só arquivo em japonês, got lang=%q err=%v", res.ProbableLang, err)
	}

	// Códigos de controle são letras latinas, mas não são texto em inglês.
	jaWithCodes := makeMZ(map[string]string{
		"CommonEvents.json": `[null,{"list":[{"code":401,"parameters":["\\F[yu_odoroki_\\V[2]]\\FF[dr]\\AA[2]おはよう"]}]}]`,
	})
	if res, err := Detect(jaWithCodes); err != nil || res.ProbableLang != "ja" {
		t.Errorf("esperava ja para fala curta com códigos, got lang=%q err=%v", res.ProbableLang, err)
	}
}
