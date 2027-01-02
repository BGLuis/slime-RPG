package formats

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func rels(p *Plan) []string {
	var out []string
	for _, f := range p.Files {
		out = append(out, f.Rel)
	}
	return out
}

// O plano do MV/MZ inclui o js/plugins.js, que fica fora da pasta data, e os HTML
// de plugin em data, mas não o index.html; ignora arquivos de dados sem texto
// (Tilesets, Animations).
func TestRPGMakerPlanIncludesPluginsJS(t *testing.T) {
	game := t.TempDir()
	for _, f := range []string{"www/data/System.json", "www/data/Map001.json", "www/data/Tilesets.json", "www/data/DomMenu.html", "www/index.html", "www/js/plugins.js", "www/js/rpg_core.js"} {
		touch(t, filepath.Join(game, f))
	}
	det, err := detector.Detect(game)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"www/data/DomMenu.html", "www/data/Map001.json", "www/data/System.json", "www/js/plugins.js"}
	if got := rels(plan); !slices.Equal(got, want) {
		t.Errorf("arquivos = %v, esperava %v", got, want)
	}
	if !plan.Includes("www/js/plugins.js") || plan.Includes("www/js/rpg_core.js") {
		t.Error("Includes inconsistente com o plano")
	}
}

func TestRPGMakerPlanIncludesXLSXAndCustomDataJSON(t *testing.T) {
	game := t.TempDir()
	for _, f := range []string{
		"www/data/System.json",
		"www/data/CompanyTerms.json",
		"www/data/Setsumei.json",
		"www/data/ExternMessage.xlsx",
		"www/data/Animations.json",
		"www/data/Tilesets.json",
		"www/data/CommonEvents - コピー.json",
		"www/js/plugins.js",
	} {
		touch(t, filepath.Join(game, f))
	}
	det, err := detector.Detect(game)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"www/data/CompanyTerms.json",
		"www/data/ExternMessage.xlsx",
		"www/data/Setsumei.json",
		"www/data/System.json",
		"www/js/plugins.js",
	}
	if got := rels(plan); !slices.Equal(got, want) {
		t.Errorf("arquivos = %v, esperava %v", got, want)
	}
}

func TestRPGMakerPlanIncludesKRDExternalFilesAndSkipsCopies(t *testing.T) {
	game := t.TempDir()
	for _, f := range []string{
		"data/System.json",
		"data/msg_0.json",
		"data/msg_1.json",
		"data/db_1.json",
		"data/word_1.json",
		"data/CommonEvents.json",
		"data/CommonEvents - コピー.json",
	} {
		touch(t, filepath.Join(game, f))
	}
	det, err := detector.Detect(game)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"data/CommonEvents.json",
		"data/System.json",
		"data/db_1.json",
		"data/msg_0.json",
		"data/msg_1.json",
		"data/word_1.json",
	}
	if got := rels(plan); !slices.Equal(got, want) {
		t.Errorf("arquivos = %v, esperava %v", got, want)
	}
}

// Na detecção do WOLF a pasta de dados pode ser Data/MapData; os eventos comuns
// e bancos de Data/BasicData precisam entrar no plano.
func TestWolfPlanCoversBasicDataAndMapData(t *testing.T) {
	game := t.TempDir()
	for _, f := range []string{"Data/MapData/Map001.mps", "Data/BasicData/CommonEvent.dat", "Data/BasicData/DataBase.dat", "Data/BasicData/DataBase.project", "Data/BasicData/Game.dat", "Data/Evtext/a.txt", "Data/readme.txt"} {
		touch(t, filepath.Join(game, f))
	}
	det, _ := detector.Detect(game)
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Data/BasicData/CommonEvent.dat", "Data/BasicData/DataBase.dat", "Data/BasicData/Game.dat", "Data/Evtext/a.txt", "Data/MapData/Map001.mps"}
	if got := rels(plan); !slices.Equal(got, want) {
		t.Errorf("arquivos = %v, esperava %v", got, want)
	}
}

// packWolf grava dentro de game/Data/<name>.wolf os arquivos informados.
func packWolf(t *testing.T, game, name string, files map[string][]byte) string {
	t.Helper()
	var list []dxa.File
	for p, d := range files {
		list = append(list, dxa.File{Path: p, Read: func() ([]byte, error) { return d, nil }})
	}
	path := filepath.Join(game, "Data", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := dxa.Write(f, list); err != nil {
		t.Fatal(err)
	}
	return path
}

// Um jogo só com .wolf deixa de ser recusado: os arquivos do contêiner entram no
// plano, mas só os que não existem soltos (o arquivo solto tem prioridade) e só
// os que o extrator trata; contêineres multimídia nem são abertos.
func TestPackedWolfFilesJoinThePlan(t *testing.T) {
	game := t.TempDir()
	packWolf(t, game, "BasicData.wolf", map[string][]byte{
		"CommonEvent.dat": []byte("a"), "Game.dat": []byte("b"), "icon.png": []byte("c"),
	})
	packWolf(t, game, "MapData.wolf", map[string][]byte{"Map001.mps": []byte("d")})
	touch(t, filepath.Join(game, "Data", "BGM.wolf"))
	touch(t, filepath.Join(game, "Data", "BasicData", "Game.dat"))

	det, err := detector.Detect(game)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()

	want := []string{"Data/BasicData/CommonEvent.dat", "Data/BasicData/Game.dat", "Data/MapData/Map001.mps"}
	if got := rels(plan); !slices.Equal(got, want) {
		t.Fatalf("arquivos = %v, esperava %v", got, want)
	}
	for _, f := range plan.Files {
		loose := f.Rel == "Data/BasicData/Game.dat"
		if loose != (f.Read == nil) {
			t.Errorf("%s: Read definido=%v, mas solto=%v", f.Rel, f.Read != nil, loose)
		}
	}
	data, err := plan.Files[0].Read()
	if err != nil || string(data) != "a" {
		t.Errorf("conteúdo do contêiner = %q, %v", data, err)
	}
}

func TestCorruptWolfArchiveFailsInsteadOfBeingIgnored(t *testing.T) {
	game := t.TempDir()
	touch(t, filepath.Join(game, "Data", "BasicData.wolf"))
	det, _ := detector.Detect(game)
	if _, err := ForDetection(det, nil); err == nil {
		t.Error("contêiner inválido deveria gerar erro")
	}
}

func TestWolfDefaultsKeepTitleAndFont(t *testing.T) {
	x := WolfOptions(ForEngine(detector.EngineWolfRPG, nil))
	if !x.PreserveTitle || x.TargetFont != "" || x.RepackMode {
		t.Errorf("padrões = %+v", x)
	}
}

// O reempacotamento só acontece com RepackMode e junta o conteúdo dos
// contêineres com os arquivos traduzidos, que prevalecem.
func TestPlanRepackOnlyWhenRepackModeIsOn(t *testing.T) {
	game := t.TempDir()
	packWolf(t, game, "BasicData.wolf", map[string][]byte{"CommonEvent.dat": []byte("original"), "Game.dat": []byte("game")})
	det, _ := detector.Detect(game)
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()

	process := t.TempDir()
	touchContent(t, filepath.Join(process, "Data", "BasicData", "CommonEvent.dat"), "traduzido")

	if rel, err := plan.Repack(process, game); err != nil || rel != "" {
		t.Fatalf("sem RepackMode nada deve ser gerado: %q %v", rel, err)
	}
	WolfOptions(plan.Format).RepackMode = true
	rel, err := plan.Repack(process, game)
	if err != nil || rel != "Data/Data.wolf" {
		t.Fatalf("Repack = %q, %v", rel, err)
	}
	a, err := dxa.Open(filepath.Join(process, filepath.FromSlash(rel)), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got := map[string]string{}
	for _, e := range a.Entries {
		b, _ := a.Read(e)
		got[e.Path] = string(b)
	}
	want := map[string]string{"BasicData/CommonEvent.dat": "traduzido", "BasicData/Game.dat": "game"}
	if len(got) != 2 || got["BasicData/CommonEvent.dat"] != want["BasicData/CommonEvent.dat"] || got["BasicData/Game.dat"] != "game" {
		t.Errorf("Data.wolf = %v", got)
	}
}

func touchContent(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWolfOptionsReachTheExtractor(t *testing.T) {
	x := WolfOptions(ForEngine(detector.EngineWolfRPG, map[string]string{
		OptWolfPreserveTit: "não", OptWolfTargetFont: "MS Gothic", OptWolfRepackMode: "sim",
	}))
	if x.PreserveTitle || x.TargetFont != "MS Gothic" || !x.RepackMode {
		t.Errorf("opções = %+v", x)
	}
}

func TestWolfBooleanOptionsRejectUnknownValues(t *testing.T) {
	for _, k := range []string{OptWolfPreserveTit, OptWolfRepackMode} {
		if err := ValidateOptions(map[string]string{k: "talvez"}); err == nil {
			t.Errorf("%s=talvez deveria ser rejeitado", k)
		}
	}
}

func TestUnityANToolkitPlanAndSlotOption(t *testing.T) {
	if err := ValidateOptions(map[string]string{OptUnitySlot: "invalid"}); err == nil {
		t.Fatal("unity.slot=invalid deveria falhar")
	}
	if err := ValidateOptions(map[string]string{OptUnitySlot: "ja"}); err != nil {
		t.Fatalf("unity.slot=ja deveria ser válido: %v", err)
	}

	root := filepath.Join(t.TempDir(), "Game")
	managed := filepath.Join(root, "Game_Data", "Managed")
	if err := os.MkdirAll(managed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managed, "Assembly-CSharp.dll"), []byte("ANToolkit.Localization TranslationJson"), 0o644); err != nil {
		t.Fatal(err)
	}
	det, err := detector.Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ForDetection(det, map[string]string{OptUnitySlot: "ru"})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	if len(plan.Files) != 1 || plan.Files[0].Rel != "Game_Data/StreamingAssets/Languages/ru_translation.tjson" {
		t.Fatalf("plan.Files = %+v", plan.Files)
	}
	if err := os.RemoveAll(managed); err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Files[0].Read(); err == nil {
		t.Error("ler um jogo sem as DLLs deveria falhar")
	}
}

func TestUnityLocalizationPlanAndLocaleOption(t *testing.T) {
	if err := ValidateOptions(map[string]string{OptUnityLocale: "ja"}); err != nil {
		t.Fatalf("unity.locale=ja deveria ser válido: %v", err)
	}

	root := filepath.Join(t.TempDir(), "OfficeGame")
	managed := filepath.Join(root, "OfficeGame_Data", "Managed")
	aa := filepath.Join(root, "OfficeGame_Data", "StreamingAssets", "aa", "StandaloneWindows64")
	touch(t, filepath.Join(managed, "Unity.Localization.dll"))
	touch(t, filepath.Join(aa, "localization-string-tables-english_assets_all.bundle"))
	touch(t, filepath.Join(aa, "localization-string-tables-日本語_assets_all.bundle"))

	det, err := detector.Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	if det.Engine != detector.EngineUnityLocalization {
		t.Fatalf("Engine = %q, want %q", det.Engine, detector.EngineUnityLocalization)
	}

	plan, err := ForJob(det, nil, "en", "pt")
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	wantEn := "OfficeGame_Data/StreamingAssets/aa/StandaloneWindows64/localization-string-tables-english_assets_all.bundle"
	if len(plan.Files) != 1 || plan.Files[0].Rel != wantEn {
		t.Fatalf("plan.Files = %+v, want %q", plan.Files, wantEn)
	}

	planJa, err := ForJob(det, map[string]string{OptUnityLocale: "ja"}, "en", "pt")
	if err != nil {
		t.Fatal(err)
	}
	defer planJa.Close()
	wantJa := "OfficeGame_Data/StreamingAssets/aa/StandaloneWindows64/localization-string-tables-日本語_assets_all.bundle"
	if len(planJa.Files) != 1 || planJa.Files[0].Rel != wantJa {
		t.Fatalf("planJa.Files = %+v, want %q", planJa.Files, wantJa)
	}

	if _, err := ForJob(det, map[string]string{OptUnityLocale: "klingon"}, "en", "pt"); err == nil {
		t.Fatal("esperava erro para unity.locale inexistente")
	}

	forced, err := ForceExtractor(&detector.DetectionResult{GamePath: root, DataDir: root, Engine: detector.EngineUnknown}, "unityloc")
	if err != nil || forced.Engine != detector.EngineUnityLocalization {
		t.Fatalf("ForceExtractor(unityloc) = %+v, %v", forced, err)
	}
}

// O plano leva só o data.unity3d, e não os outros arquivos .unity3d da pasta.
func TestUnityPlayMakerPlan(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Jogo")
	dataDir := filepath.Join(root, "Jogo_Data")
	touch(t, filepath.Join(dataDir, "Managed", "PlayMaker.dll"))
	touch(t, filepath.Join(dataDir, "StreamingAssets", "extra.unity3d"))
	data := unitytest.PlayMakerData(unitytest.PlayMakerFSM(1, unitytest.FsmArray("text", "Start", "Find Ella in the hive.")))
	if err := os.WriteFile(filepath.Join(dataDir, "data.unity3d"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	det, err := detector.Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	forced, err := ForceExtractor(&detector.DetectionResult{GamePath: root, DataDir: root, Engine: detector.EngineUnknown}, "playmaker")
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]*detector.DetectionResult{"detectado": det, "forçado": forced} {
		plan, err := ForJob(d, nil, "en", "pt")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer plan.Close()
		if len(plan.Files) != 1 || plan.Files[0].Rel != "Jogo_Data/data.unity3d" || plan.Format.Name() != "playmaker" {
			t.Errorf("%s: plano %+v com o formato %q", name, plan.Files, plan.Format.Name())
		}
	}
}

// O plano leva só os arquivos em que o jogo guarda textos, e as opções escolhem os campos.
func TestUnityAssetsPlan(t *testing.T) {
	game := func(rows ...unitytest.TalkRow) string {
		root := filepath.Join(t.TempDir(), "Jogo")
		objects := []unitytest.AssetObject{unitytest.TalkData(10, rows...)}
		if err := os.CopyFS(root, unitytest.TextGame(objects, nil)); err != nil {
			t.Fatal(err)
		}
		return root
	}
	root := game(unitytest.TalkRow{ID: "talk_001", Speaker: "リッター", Text: "聖王が彼をここに封印した。"})
	const rel = "Game_Data/resources.assets"

	det, err := detector.Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	forced, err := ForceExtractor(&detector.DetectionResult{GamePath: root, DataDir: root, Engine: detector.EngineUnknown}, "unityassets")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]*detector.DetectionResult{"detectado": det, "forçado": forced} {
		for exclude, want := range map[string][]string{"": {"リッター", "聖王が彼をここに封印した。"}, "speaker": {"聖王が彼をここに封印した。"}} {
			plan, err := ForJob(d, map[string]string{OptUnityExclude: exclude}, "ja", "pt")
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			defer plan.Close()
			if len(plan.Files) != 1 || plan.Files[0].Rel != rel || plan.Format.Name() != "unityassets" || !plan.Format.Handles(rel) {
				t.Fatalf("%s: plano %+v com o formato %q", name, plan.Files, plan.Format.Name())
			}
			segs, err := plan.Format.Extract(rel, data, "ja", "pt")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for i, s := range segs {
				got = append(got, s.Source())
				segs[i] = s.WithTarget("O Rei Santo o selou aqui.")
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s, unity.exclude=%q: textos %q, quero %q", name, exclude, got, want)
			}
			out, err := plan.Format.Inject(rel, data, segs, "ja", "pt")
			if err != nil || !bytes.Contains(out, []byte("O Rei Santo o selou aqui.")) || bytes.Contains(out, []byte("聖王が彼をここに封印した。")) {
				t.Errorf("%s: a tradução não entrou no arquivo (%v)", name, err)
			}
		}
	}

	empty := game(unitytest.TalkRow{ID: "talk_001", Face: "face_笑顔"})
	forced, err = ForceExtractor(&detector.DetectionResult{GamePath: empty, DataDir: empty, Engine: detector.EngineUnknown}, "unityassets")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ForJob(forced, nil, "ja", "pt"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("jogo sem textos: %v, quero ErrUnsupported", err)
	}
}

// O motor do WOLF RPG deixa de ler os arquivos que têm mais de um link (recusa
// os contêineres, inclusive os de mídia, e trava no save de sistema): o backup
// de um jogo dele não pode ter hardlink.
func TestWolfBackupCopiesEveryFileInsteadOfLinking(t *testing.T) {
	game := t.TempDir()
	packWolf(t, game, "BasicData.wolf", map[string][]byte{"CommonEvent.dat": []byte("a")})
	touch(t, filepath.Join(game, "Data", "BGM.wolf"))
	det, _ := detector.Detect(game)
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	for _, rel := range []string{"Data/BasicData/CommonEvent.dat", "Data/BasicData.wolf", "Data/BGM.wolf", "Save/SystemData.sav"} {
		if !plan.BackupByCopy(rel) {
			t.Errorf("%s precisa de cópia própria no backup", rel)
		}
	}

	other := t.TempDir()
	touch(t, filepath.Join(other, "www", "data", "System.json"))
	touch(t, filepath.Join(other, "www", "js", "rpg_core.js"))
	det, err = detector.Detect(other)
	if err != nil {
		t.Fatal(err)
	}
	rm, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rm.Close()
	if !rm.BackupByCopy("www/data/System.json") || rm.BackupByCopy("www/img/titulo.png") {
		t.Error("nos outros motores só o que a tradução reescreve precisa de cópia; a mídia continua em hardlink")
	}
}

func TestGodotPlanReadsInsideThePackAndRebuildsIt(t *testing.T) {
	root := t.TempDir()
	story := []byte(`{"lines":[{"speaker":"イリア","text":"遠い昔。"}]}`)
	categories := []byte(`[{"name":"拘束"},{"name":"発情"},{"name":"羞恥心"}]`)
	enemies := []byte(`[{"name":"スライム","tags":["発情:媚薬"]}]`)
	script := []byte("extends Node\nfunc bound(cat):\n\treturn cat == \"拘束\"\n")
	pck := godottest.Pack(0,
		godottest.File{Path: "data/categories.json", Data: categories},
		godottest.File{Path: "data/enemies.json", Data: enemies},
		godottest.File{Path: "data/story.json", Data: story},
		godottest.File{Path: "scripts/pool.gd", Data: script},
	)
	if err := os.WriteFile(filepath.Join(root, "Game.pck"), pck, 0o644); err != nil {
		t.Fatal(err)
	}
	det, err := detector.Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	extracted := map[string][]string{}
	for _, f := range plan.Files {
		if f.Read == nil {
			t.Fatalf("%s: o JSON tem de ser lido de dentro do pacote", f.Rel)
		}
		data, err := f.Read()
		if err != nil {
			t.Fatal(err)
		}
		segs, err := f.Format.Extract(f.Rel, data, "ja", "pt")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range segs {
			extracted[f.Rel] = append(extracted[f.Rel], s.Source())
		}
	}
	// "拘束" é literal do script; "発情" é a categoria das tags de outro arquivo.
	want := map[string][]string{
		"data/categories.json": {"羞恥心"},
		"data/enemies.json":    {"スライム"},
		"data/story.json":      {"イリア", "遠い昔。"},
	}
	for rel, w := range want {
		if !slices.Equal(extracted[rel], w) {
			t.Errorf("%s: got %q, want %q", rel, extracted[rel], w)
		}
	}
	if len(extracted) != len(want) {
		t.Errorf("arquivos extraídos = %v", extracted)
	}

	process := t.TempDir()
	translated := []byte(`{"lines":[{"speaker":"Iria","text":"Há muito tempo."}]}`)
	if err := os.MkdirAll(filepath.Join(process, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(process, "data", "story.json"), translated, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := plan.Rebuild(process, root); err != nil {
		t.Fatal(err)
	}
	rebuilt, err := godot.OpenPack(filepath.Join(process, "Game.pck"))
	if err != nil {
		t.Fatalf("o pacote traduzido não foi gerado: %v", err)
	}
	defer rebuilt.Close()
	e, _ := rebuilt.Lookup("data/story.json")
	if inside, _ := rebuilt.Read(e); string(inside) != string(translated) {
		t.Fatalf("data/story.json no pacote = %s", inside)
	}

	// Numa segunda tradução a cópia solta deixada pela primeira é a entrada;
	// o original dela fica no backup.
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", "story.json"), translated, 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	for _, f := range again.Files {
		if (f.Rel == "data/story.json") != (f.Read == nil) {
			t.Fatalf("%s: só o arquivo com cópia solta é lido do disco", f.Rel)
		}
	}
}

func TestGodotPlanTranslatesCompiledScriptsWithTheData(t *testing.T) {
	root := t.TempDir()
	pck := godottest.Pack(0,
		godottest.File{Path: "data/categories.json", Data: []byte(`[{"name":"拘束"}]`)},
		godottest.File{Path: "scripts/hub.gdc", Data: godottest.Script("res://data/categories.json", "拘束", "所持メダル")},
	)
	if err := os.WriteFile(filepath.Join(root, "Game.pck"), pck, 0o644); err != nil {
		t.Fatal(err)
	}
	det, err := detector.Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ForDetection(det, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	extracted := map[string][]string{}
	for _, f := range plan.Files {
		data, err := f.Read()
		if err != nil {
			t.Fatal(err)
		}
		segs, err := f.Format.Extract(f.Rel, data, "ja", "pt")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range segs {
			extracted[f.Rel] = append(extracted[f.Rel], s.Source())
		}
	}
	// "拘束" está no código e no JSON: sai dos dois, e a deduplicação dá a
	// mesma tradução aos dois lados da comparação.
	want := map[string][]string{
		"data/categories.json": {"拘束"},
		"scripts/hub.gdc":      {"拘束", "所持メダル"},
	}
	for rel, w := range want {
		if !slices.Equal(extracted[rel], w) {
			t.Errorf("%s: got %q, want %q", rel, extracted[rel], w)
		}
	}
}

func TestForceGodotWithoutPackFails(t *testing.T) {
	det, err := detector.Detect(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	forced, err := ForceExtractor(det, "godot")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ForDetection(forced, nil); err == nil {
		t.Fatal("forçar godot numa pasta sem .pck deveria falhar")
	}
}
