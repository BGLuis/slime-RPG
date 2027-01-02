package validator

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

func TestValidateJSAndCheckTranslated(t *testing.T) {
	valid := []string{
		`null; // comentário`,
		`a.id - b.id; // ordenação`,
		`(() => { const itemName = ES.v(19); return "『" + itemName + "』"; })();`,
		`width * 0.8`,
		`Graphics.width + 100`,
	}
	for _, code := range valid {
		if err := ValidateJS(code); err != nil {
			t.Errorf("ValidateJS(%q) falhou inesperadamente: %v", code, err)
		}
		if !IsLikelyJS(code) {
			t.Errorf("IsLikelyJS(%q) deveria retornar true", code)
		}
	}

	if IsLikelyJS("Olá, mundo!") {
		t.Error("frase normal não deveria ser detectada como JS")
	}

	cases := []struct {
		name string
		orig string
		bad  string
	}{
		{"null traduzido", "null; // なし", "nulo; // なし"},
		{"return traduzido", "(() => { return 'ok'; })()", "(() => { retornar 'ok'; })()"},
		{"decimal com vírgula", "width * 0.8", "width * 0,8"},
		{"Graphics traduzido", "Graphics.width + 100", "Largura gráfica + 100"},
		{"this traduzido", "[this._actor]; // actor", "[este._ator]; // actor"},
	}
	for _, tc := range cases {
		if msg := CheckTranslatedJS(tc.orig, tc.bad); msg == "" {
			t.Errorf("%s: esperava detectar quebra entre %q e %q", tc.name, tc.orig, tc.bad)
		}
	}
}

func TestAssetIndexAndCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "img/system/Window.png_"), "x")
	mustWrite(t, filepath.Join(dir, "img/parallaxes/blackback.png_"), "x")
	mustWrite(t, filepath.Join(dir, "audio/bgm/Town.ogg_"), "x")

	idx := NewAssetIndex(dir)
	for _, okRef := range []string{"Window", "window", "img/system/Window.png", "Town", "blackBack"} {
		if !idx.Exists(okRef) {
			t.Errorf("AssetIndex.Exists(%q) deveria ser true", okRef)
		}
	}
	for _, badRef := range []string{"Janela", "Cidade", "Inexistente"} {
		if idx.Exists(badRef) {
			t.Errorf("AssetIndex.Exists(%q) deveria ser false", badRef)
		}
	}

	if p, ok := resolveCaseInsensitive(dir, "img/parallaxes/blackBack.png_"); !ok || !strings.EqualFold(filepath.Base(p), "blackback.png_") {
		t.Errorf("resolveCaseInsensitive falhou: got (%q, %v)", p, ok)
	}
}

func TestValidateStatic_CatchesBrokenGame(t *testing.T) {
	origDir := t.TempDir()
	gameDir := t.TempDir()

	setupMiniMZ := func(root, skin, listScript, mapScript, dialogue string) {
		mustWrite(t, filepath.Join(root, "index.html"), "<html></html>")
		mustWrite(t, filepath.Join(root, "img/system/Window.png_"), "png")
		mustWrite(t, filepath.Join(root, "audio/bgm/Town.ogg_"), "ogg")
		mustWrite(t, filepath.Join(root, "data/System.json"), `{"gameTitle":"Test"}`)
		mustWrite(t, filepath.Join(root, "data/MapInfos.json"), `[null,{"id":1,"name":"Map1"}]`)
		mustWrite(t, filepath.Join(root, "data/Map001.json"), `{
			"displayName":"Inicio",
			"events":[null,{"id":1,"pages":[{"list":[
				{"code":401,"parameters":[`+quoteJSON(dialogue)+`]},
				{"code":355,"parameters":[`+quoteJSON(mapScript)+`]}
			]}]}]
		}`)
		mustWrite(t, filepath.Join(root, "js/plugins.js"), `var $plugins = [
			{"name":"UskMessageSceneEx","status":true,"parameters":{
				"list":"[\"{\\\"skin\\\":\\\"`+skin+`\\\",\\\"label\\\":\\\"Mensagem\\\"}\"]"
			}},
			{"name":"SceneCustomMenu","status":true,"parameters":{
				"ListScript":`+quoteJSON(listScript)+`,
				"baseBgm":`+quoteJSON(condStr(skin == "Window", "Town", "Cidade"))+`
			}}
		];`)
	}

	setupMiniMZ(origDir, "Window", "null; // なし", "this.moveTowardPlayer();", `Olá \V[1]!`)
	setupMiniMZ(gameDir, "Janela", "nulo; // なし", "este.moveTowardPlayer();", "Olá!")

	rep, err := ValidateStatic(context.Background(), gameDir, origDir)
	if err != nil {
		t.Fatalf("ValidateStatic falhou: %v", err)
	}
	if !rep.HasErrors() {
		t.Fatalf("esperava erros críticos, obteve issues=%v", rep.Issues)
	}

	cats := map[Category]int{}
	for _, it := range rep.Issues {
		cats[it.Category]++
	}
	if cats[CategoryAsset] < 2 {
		t.Errorf("esperava pelo menos 2 erros de asset (Window->Janela e Town->Cidade), issues=%+v", rep.Issues)
	}
	if cats[CategoryScript] < 2 {
		t.Errorf("esperava pelo menos 2 erros de script (plugins.js e Map001.json), issues=%+v", rep.Issues)
	}
	if cats[CategoryControlCode] < 1 {
		t.Errorf("esperava aviso de código de controle \\V[1] perdido, issues=%+v", rep.Issues)
	}
}

func TestGuardSegments_RevertsUnsafeTranslations(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "img/system/Window.png_"), "png")
	assets := NewAssetIndex(dir)

	sAsset, _ := model.NewSegment("plugins.js#p1", "Window", model.KindMenu, map[string]any{"param": "list/0/skin"}, nil)
	sAsset = sAsset.WithTarget("Janela")

	sScript, _ := model.NewSegment("plugins.js#p2", "null; // comment", model.KindMenu, map[string]any{"param": "ListScript"}, nil)
	sScript = sScript.WithTarget("nulo; // comment")

	sSafe, _ := model.NewSegment("plugins.js#p3", "New Game", model.KindMenu, map[string]any{"param": "Title"}, nil)
	sSafe = sSafe.WithTarget("Novo Jogo")

	guarded, warnings := GuardSegments(dir, "js/plugins.js", []*model.Segment{sAsset, sScript, sSafe}, assets)
	if len(warnings) != 2 {
		t.Fatalf("esperava 2 avisos de proteção, obteve %d: %v", len(warnings), warnings)
	}
	if guarded[0].Target() != "Window" {
		t.Errorf("asset deveria ter sido revertido para Window, got %q", guarded[0].Target())
	}
	if guarded[1].Target() != "null; // comment" {
		t.Errorf("script deveria ter sido revertido para original, got %q", guarded[1].Target())
	}
	if guarded[2].Target() != "Novo Jogo" {
		t.Errorf("texto normal não deveria ser revertido, got %q", guarded[2].Target())
	}
}

func TestHeal_FixesBrokenCSVQuotesAndPluginsSelectively(t *testing.T) {
	origDir := t.TempDir()
	gameDir := t.TempDir()

	writeGame := func(root, csvBody, skin, title string) {
		mustWrite(t, filepath.Join(root, "index.html"), "<html></html>")
		mustWrite(t, filepath.Join(root, "img/system/Window.png_"), "png")
		mustWrite(t, filepath.Join(root, "data/System.json"), `{"gameTitle":"Test"}`)
		mustWrite(t, filepath.Join(root, "data/unique/eventsOpening.csv"), csvBody)
		mustWrite(t, filepath.Join(root, "js/plugins.js"), `var $plugins = [
			{"name":"UskMessageSceneEx","status":true,"parameters":{
				"skin":`+quoteJSON(skin)+`,
				"title":`+quoteJSON(title)+`
			}}
		];`)
	}

	origCSV := "op01,\"\n:voice[mira/1]\nこんにちは\n\"\n\n\n"
	brokenCSV := "op01,\"\n:voice[mira/1]\nEla disse \"\"Olá\"\" hoje\n\"\nop02,\"\n:voice[mira/2]\nTudo bem\n\"\n"
	origCSV2 := origCSV + "op02,\"\n:voice[mira/2]\n大丈夫\n\"\n\n\n"

	writeGame(origDir, origCSV2, "Window", "Original Title")
	writeGame(gameDir, brokenCSV, "Janela", "Título Traduzido")

	res, err := Heal(context.Background(), gameDir, Options{
		OriginalDir: origDir,
		RunRuntime:  false,
	}, nil, nil)
	if err != nil {
		t.Fatalf("Heal falhou: %v", err)
	}
	if !res.Clean || res.Report.HasErrors() {
		t.Fatalf("esperava jogo limpo após Heal, issues=%+v", res.Report.Issues)
	}
	if len(res.Actions) != 2 {
		t.Fatalf("esperava 2 ações (CSV e plugins.js), obteve %+v", res.Actions)
	}

	fixedCSV, _ := os.ReadFile(filepath.Join(gameDir, "data/unique/eventsOpening.csv"))
	if !strings.Contains(string(fixedCSV), "Ela disse “Olá” hoje") {
		t.Errorf("tradução do CSV deveria ter sido preservada com aspas tipográficas, got:\n%s", fixedCSV)
	}
	fixedPlugins, _ := os.ReadFile(filepath.Join(gameDir, "js/plugins.js"))
	if !strings.Contains(string(fixedPlugins), `"skin":"Window"`) || !strings.Contains(string(fixedPlugins), `"title":"Título Traduzido"`) {
		t.Errorf("plugins.js deveria reverter apenas 'skin' e manter 'title', got:\n%s", fixedPlugins)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func quoteJSON(s string) string {
	b, _ := os.ReadFile("/dev/null")
	_ = b
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + r.Replace(s) + `"`
}

func condStr(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// Plugins listados mais de uma vez com parâmetros distintos (ex.: MOG_TitleCommands)
// não podem gerar falso positivo, nem levar a auto-correção a trocar valores de
// outros plugins que apenas coincidem com o texto do issue.
func TestHeal_DuplicatePluginNamesDoNotFlipUnrelatedValues(t *testing.T) {
	origDir := t.TempDir()
	gameDir := t.TempDir()

	writeGame := func(root, title, script string) {
		mustWrite(t, filepath.Join(root, "index.html"), "<html></html>")
		mustWrite(t, filepath.Join(root, "data/System.json"), `{"gameTitle":"Test"}`)
		mustWrite(t, filepath.Join(root, "js/plugins.js"), `var $plugins = [
			{"name":"MOG_TitleCommands","status":true,"parameters":{"Cursor Visible":"true"}},
			{"name":"MOG_TitleCommands","status":true,"parameters":{"Cursor Visible":"false"}},
			{"name":"OptionEx","status":true,"parameters":{"useFastMessage":"false","useDash":"true","title":`+quoteJSON(title)+`,"ListScript":`+quoteJSON(script)+`}}
		];`)
	}
	// O script quebrado vira exatamente o valor de outro parâmetro ("true"): só ele pode ser revertido.
	writeGame(origDir, "Options", "false")
	writeGame(gameDir, "Opções", "true")

	res, err := Heal(context.Background(), gameDir, Options{OriginalDir: origDir}, nil, nil)
	if err != nil {
		t.Fatalf("Heal falhou: %v", err)
	}
	if res.Report.HasErrors() {
		t.Fatalf("esperava jogo limpo após Heal, issues=%+v", res.Report.Issues)
	}

	got, _ := os.ReadFile(filepath.Join(gameDir, "js/plugins.js"))
	for _, want := range []string{
		`{"Cursor Visible":"true"}`,
		`{"Cursor Visible":"false"}`,
		`"useFastMessage":"false"`,
		`"title":"Opções"`,
		`"useDash":"true"`,
		`"ListScript":"false"`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("plugins.js deveria conter %s após Heal, got:\n%s", want, got)
		}
	}
}

func TestValidateJS_AllowsFunctionBodyReturnAndHealsTranslatedCondition(t *testing.T) {
	for _, code := range []string{"return true", "return true\n", "return false", "return $gameSwitches.value(1)"} {
		if err := ValidateJS(code); err != nil {
			t.Errorf("ValidateJS(%q) deveria aceitar corpo de função, erro: %v", code, err)
		}
		if !IsLikelyJS(code) {
			t.Errorf("IsLikelyJS(%q) deveria ser true", code)
		}
	}
	if msg := CheckTranslatedJS("return true", "retornar verdadeiro"); msg == "" {
		t.Error("CheckTranslatedJS deveria detectar tradução de 'return true' para 'retornar verdadeiro'")
	}

	// GuardSegments deve proteger condition com return mesmo antes da injeção.
	seg, _ := model.NewSegment("plugins.js#p1", "return true", model.KindMenu, map[string]any{"param": "buttons/0/condition"}, nil)
	seg = seg.WithTarget("retornar verdadeiro")
	guarded, warnings := GuardSegments("", "js/plugins.js", []*model.Segment{seg}, nil)
	if len(warnings) != 1 || guarded[0].Target() != "return true" {
		t.Fatalf("GuardSegments deveria reverter condition traduzido: target=%q warnings=%v", guarded[0].Target(), warnings)
	}

	// No original, condition com "return true" não pode gerar falso positivo;
	// no traduzido, "retornar verdadeiro" deve ser detectado e curado seletivamente.
	origDir := t.TempDir()
	gameDir := t.TempDir()
	writeGame := func(root, cond, title string) {
		mustWrite(t, filepath.Join(root, "index.html"), "<html></html>")
		mustWrite(t, filepath.Join(root, "data/System.json"), `{"gameTitle":"Test"}`)
		mustWrite(t, filepath.Join(root, "js/plugins.js"), `var $plugins = [
			{"name":"EliMZ_MobileControls","status":true,"parameters":{
				"singlePad":`+quoteJSON(`{"condition":`+quoteJSON(cond)+`,"img":"dirpad2"}`)+`,
				"title":`+quoteJSON(title)+`
			}}
		];`)
	}
	writeGame(origDir, "return true", "Controls")
	writeGame(gameDir, "retornar verdadeiro", "Controles")

	origRep, err := ValidateStatic(context.Background(), origDir, "")
	if err != nil {
		t.Fatalf("ValidateStatic(orig) falhou: %v", err)
	}
	if origRep.HasErrors() {
		t.Fatalf("original com 'return true' não deveria ter erro estático, issues=%+v", origRep.Issues)
	}

	res, err := Heal(context.Background(), gameDir, Options{OriginalDir: origDir, RunRuntime: false}, nil, nil)
	if err != nil {
		t.Fatalf("Heal falhou: %v", err)
	}
	if !res.Clean || res.Report.HasErrors() {
		t.Fatalf("esperava jogo limpo após Heal, issues=%+v", res.Report.Issues)
	}
	got, _ := os.ReadFile(filepath.Join(gameDir, "js/plugins.js"))
	if !strings.Contains(string(got), `\"condition\":\"return true\"`) || !strings.Contains(string(got), `"title":"Controles"`) {
		t.Errorf("Heal deveria reverter apenas condition e manter title, got:\n%s", got)
	}
}

func TestHealRuntimeByBisect_IsolatesNewErrorDespitePreexistingAssets404(t *testing.T) {
	origDir := t.TempDir()
	gameDir := t.TempDir()

	writeGame := func(root, gameTitle, badParam, goodParam string) {
		mustWrite(t, filepath.Join(root, "index.html"), "<html></html>")
		mustWrite(t, filepath.Join(root, "data/System.json"), `{"gameTitle":`+quoteJSON(gameTitle)+`}`)
		mustWrite(t, filepath.Join(root, "js/plugins.js"), `var $plugins = [
			{"name":"Mobile","status":true,"parameters":{
				"broken":`+quoteJSON(badParam)+`,
				"label":`+quoteJSON(goodParam)+`
			}}
		];`)
	}
	writeGame(origDir, "Original", "Web Browser", "Controls")
	writeGame(gameDir, "Traduzido", "Navegador da Web", "Controles")

	preexisting := Issue{
		Severity: SeverityError,
		Category: CategoryAsset,
		File:     "img/screen_controls/ok.png",
		Message:  "HTTP 404 ao carregar recurso no boot/runtime: img/screen_controls/ok.png",
	}

	origRunner := runtimeRunner
	t.Cleanup(func() { runtimeRunner = origRunner })
	runtimeRunner = func(_ context.Context, webRoot string, _ Options) (*RuntimeResult, error) {
		raw, _ := os.ReadFile(filepath.Join(webRoot, "js/plugins.js"))
		issues := []Issue{preexisting}
		if strings.Contains(string(raw), "Navegador da Web") {
			issues = append(issues, Issue{
				Severity: SeverityError,
				Category: CategoryRuntime,
				Message:  "Exceção JavaScript em runtime: SyntaxError: Unexpected identifier",
			})
		}
		return &RuntimeResult{Ran: true, Issues: issues}, nil
	}

	actions := healRuntimeByBisect(
		context.Background(),
		gameDir,
		gameDir,
		newOriginals(gameDir, origDir),
		Options{OriginalDir: origDir, RunRuntime: true},
		[]string{"data/System.json", "js/plugins.js"},
		nil,
	)
	if len(actions) != 1 || actions[0].File != "js/plugins.js" || actions[0].Reverted != 1 {
		t.Fatalf("esperava 1 reversão cirúrgica em js/plugins.js, obteve %+v", actions)
	}

	gotPlugins, _ := os.ReadFile(filepath.Join(gameDir, "js/plugins.js"))
	if !strings.Contains(string(gotPlugins), `"broken":"Web Browser"`) || !strings.Contains(string(gotPlugins), `"label":"Controles"`) {
		t.Errorf("plugins.js deveria reverter apenas 'broken' e manter 'label', got:\n%s", gotPlugins)
	}
	gotSystem, _ := os.ReadFile(filepath.Join(gameDir, "data/System.json"))
	if !strings.Contains(string(gotSystem), `"Traduzido"`) {
		t.Errorf("System.json não deveria ter sido revertido, got:\n%s", gotSystem)
	}

	// Se nenhum erro novo existir (apenas o 404 pré-existente), não deve reverter nada.
	actions = healRuntimeByBisect(
		context.Background(),
		gameDir,
		gameDir,
		newOriginals(gameDir, origDir),
		Options{OriginalDir: origDir, RunRuntime: true},
		[]string{"data/System.json", "js/plugins.js"},
		nil,
	)
	if len(actions) != 0 {
		t.Fatalf("sem erros novos, não deveria gerar ações, obteve %+v", actions)
	}
	gotSystem, _ = os.ReadFile(filepath.Join(gameDir, "data/System.json"))
	if !strings.Contains(string(gotSystem), `"Traduzido"`) {
		t.Errorf("tradução deveria ser preservada quando só há erros pré-existentes, got:\n%s", gotSystem)
	}
}

// Cancelar em qualquer ponto para a busca na hora: com o contexto cancelado todo
// teste falha, e continuar acusaria arquivos sem culpa. Os arquivos em teste voltam
// ao conteúdo recebido; os consertos já concluídos ficam e são devolvidos.
func TestHealCancelledAtAnyPointKeepsOnlyFinishedRepairs(t *testing.T) {
	texts := func(prefix string, broken int) string {
		var list []string
		for i := range 8 {
			text := fmt.Sprintf("%s %d", prefix, i)
			if i == broken {
				text = "QUEBRA"
			}
			list = append(list, quoteJSON(text))
		}
		return "[" + strings.Join(list, ",") + "]"
	}
	rels := []string{"data/Map001.json", "data/Map002.json", "data/Map003.json", "data/System.json"}
	origDir := t.TempDir()
	mustWrite(t, filepath.Join(origDir, "js/rpg_core.js"), "")
	for _, rel := range rels[:3] {
		mustWrite(t, filepath.Join(origDir, rel), texts("original", -1))
	}
	mustWrite(t, filepath.Join(origDir, "data/System.json"), "{}")

	origRunner := runtimeRunner
	t.Cleanup(func() { runtimeRunner = origRunner })
	// heal cancela durante a execução cancelAt do navegador; 0 não cancela. A
	// execução interrompida devolve um erro ou, com quiet, nenhum problema.
	heal := func(cancelAt int, quiet bool) (res *HealResult, calls int, files map[string]string, err error) {
		gameDir := t.TempDir()
		mustWrite(t, filepath.Join(gameDir, "js/rpg_core.js"), "")
		mustWrite(t, filepath.Join(gameDir, "data/Map001.json"), texts("traduzido", 5))
		mustWrite(t, filepath.Join(gameDir, "data/Map002.json"), texts("traduzido", -1))
		mustWrite(t, filepath.Join(gameDir, "data/Map003.json"), texts("traduzido", 2))
		mustWrite(t, filepath.Join(gameDir, "data/System.json"), "{quebrado")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		runtimeRunner = func(ctx context.Context, webRoot string, _ Options) (*RuntimeResult, error) {
			calls++
			if calls == cancelAt {
				cancel()
			}
			out := &RuntimeResult{Ran: true}
			if ctx.Err() != nil {
				if quiet {
					return out, nil
				}
				return nil, ctx.Err()
			}
			for _, rel := range rels {
				if raw, _ := os.ReadFile(filepath.Join(webRoot, rel)); strings.Contains(string(raw), "QUEBRA") {
					out.Issues = append(out.Issues, Issue{Severity: SeverityError, Category: CategoryRuntime, Message: "texto quebrou o jogo"})
				}
			}
			return out, nil
		}
		res, err = Heal(ctx, gameDir, Options{OriginalDir: origDir, RunRuntime: true}, rels, func(msg string) {
			if ctx.Err() != nil && strings.Contains(msg, "preservadas") {
				t.Errorf("cancelado na execução %d, concluiu sem ter testado: %q", cancelAt, msg)
			}
		})
		files = make(map[string]string)
		for _, rel := range rels {
			raw, _ := os.ReadFile(filepath.Join(gameDir, rel))
			files[rel] = string(raw)
		}
		return res, calls, files, err
	}

	res, total, files, err := heal(0, false)
	if err != nil || !res.Clean || files["data/System.json"] != "{}" {
		t.Fatalf("sem cancelar: err=%v res=%+v arquivos=%v", err, res, files)
	}
	for i, broken := range []int{5, -1, 2} {
		want := strings.Replace(texts("traduzido", broken), "QUEBRA", fmt.Sprintf("original %d", broken), 1)
		if files[rels[i]] != want {
			t.Fatalf("sem cancelar, %s = %s", rels[i], files[rels[i]])
		}
	}
	received := map[string]string{
		"data/Map001.json": texts("traduzido", 5), "data/Map002.json": texts("traduzido", -1),
		"data/Map003.json": texts("traduzido", 2), "data/System.json": "{quebrado",
	}
	halfway := false // um culpado confirmado e o outro ainda em teste
	for k := 1; k <= total; k++ {
		for _, quiet := range []bool{false, true} {
			res, calls, files, err := heal(k, quiet)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("cancelado na execução %d: err = %v", k, err)
			}
			if calls != k {
				t.Errorf("cancelado na execução %d: o navegador abriu mais %d vez(es)", k, calls-k)
			}
			repaired := make(map[string]bool)
			if res != nil {
				for _, act := range res.Actions {
					repaired[act.File] = true
				}
			}
			for _, rel := range rels {
				if repaired[rel] == (files[rel] == received[rel]) {
					t.Errorf("cancelado na execução %d: %s conserto=%v conteúdo=%s", k, rel, repaired[rel], files[rel])
				}
				if repaired[rel] && strings.Contains(strings.ToLower(files[rel]), "quebra") {
					t.Errorf("cancelado na execução %d: %s dado como consertado: %s", k, rel, files[rel])
				}
			}
			if repaired["data/Map002.json"] {
				t.Errorf("cancelado na execução %d: acusou um arquivo sem culpa", k)
			}
			// O JSON inválido é consertado logo depois da primeira execução.
			if k > 1 && files["data/System.json"] != "{}" {
				t.Errorf("cancelado na execução %d: o JSON inválido voltou ao jogo", k)
			}
			halfway = halfway || repaired["data/Map001.json"] != repaired["data/Map003.json"]
		}
	}
	if !halfway {
		t.Error("o cenário precisa de um cancelamento entre os dois culpados")
	}
}

// O job identifica os arquivos pela pasta do jogo. Num RPG Maker MV eles ficam em www/,
// e o conserto precisa achar os candidatos ali e devolver os mesmos nomes.
func TestHealUsesPathsRelativeToTheGameFolder(t *testing.T) {
	origRunner := runtimeRunner
	t.Cleanup(func() { runtimeRunner = origRunner })
	runtimeRunner = func(_ context.Context, webRoot string, _ Options) (*RuntimeResult, error) {
		out := &RuntimeResult{Ran: true}
		if raw, _ := os.ReadFile(filepath.Join(webRoot, "data/Map001.json")); strings.Contains(string(raw), "QUEBRA") {
			out.Issues = append(out.Issues, Issue{Severity: SeverityError, Category: CategoryRuntime, Message: "texto quebrou o jogo"})
		}
		return out, nil
	}

	for _, prefix := range []string{"", "www/"} {
		t.Run("prefixo "+prefix, func(t *testing.T) {
			gameDir, origDir := t.TempDir(), t.TempDir()
			mapRel, systemRel := prefix+"data/Map001.json", prefix+"data/System.json"
			for _, dir := range []string{gameDir, origDir} {
				mustWrite(t, filepath.Join(dir, prefix, "js/rpg_core.js"), "")
			}
			mustWrite(t, filepath.Join(origDir, mapRel), `["original 0","original 1"]`)
			mustWrite(t, filepath.Join(gameDir, mapRel), `["traduzido 0","QUEBRA"]`)
			mustWrite(t, filepath.Join(origDir, systemRel), "{}")
			mustWrite(t, filepath.Join(gameDir, systemRel), "{quebrado")

			res, err := Heal(context.Background(), gameDir, Options{OriginalDir: origDir, RunRuntime: true}, []string{mapRel, systemRel}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !res.Clean {
				t.Errorf("o jogo segue com erro: %+v", res.Report.Issues)
			}
			if got, _ := os.ReadFile(filepath.Join(gameDir, mapRel)); string(got) != `["traduzido 0","original 1"]` {
				t.Errorf("mapa = %s", got)
			}
			var healed []string
			for _, act := range res.Actions {
				healed = append(healed, act.File)
			}
			slices.Sort(healed)
			if !slices.Equal(healed, []string{mapRel, systemRel}) {
				t.Errorf("arquivos consertados = %v", healed)
			}
		})
	}
}

// O nome de arquivo de um problema de runtime pode vir da própria página do jogo:
// o conserto não pode segui-lo para fora da pasta.
func TestHealIgnoresFilesOutsideTheGame(t *testing.T) {
	root := t.TempDir()
	gameDir, origDir := filepath.Join(root, "jogo"), filepath.Join(root, "backup", "jogo")
	for _, dir := range []string{gameDir, origDir} {
		mustWrite(t, filepath.Join(dir, "js/rpg_core.js"), "")
		mustWrite(t, filepath.Join(dir, "data/System.json"), "{}")
	}
	victim := filepath.Join(root, "vitima.csv")
	mustWrite(t, victim, "[x\n1,2\n")
	mustWrite(t, filepath.Join(root, "backup", "vitima.csv"), "conteúdo do jogo\n")

	origRunner := runtimeRunner
	t.Cleanup(func() { runtimeRunner = origRunner })
	runtimeRunner = func(context.Context, string, Options) (*RuntimeResult, error) {
		return &RuntimeResult{Ran: true, Issues: []Issue{{Severity: SeverityError, Category: CategoryRuntime, File: "../vitima.csv", Message: "erro"}}}, nil
	}
	res, err := Heal(context.Background(), gameDir, Options{OriginalDir: origDir, RunRuntime: true}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "[x\n1,2\n" {
		t.Errorf("arquivo fora do jogo foi reescrito: %q", got)
	}
	if len(res.Actions) != 0 {
		t.Errorf("Actions = %+v", res.Actions)
	}
}

// O navegador roda o código do jogo: um download iniciado por ele gravaria na
// pasta de downloads do usuário.
func TestRuntimeDeniesDownloads(t *testing.T) {
	browser, err := FindBrowser("")
	if err != nil {
		t.Skip(err)
	}
	home, webRoot := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	mustWrite(t, filepath.Join(webRoot, "index.html"), `<a id="a" download="baixado.txt">x</a><p id="errorName"></p><script>
		const a = document.getElementById("a");
		a.href = URL.createObjectURL(new Blob(["conteúdo do jogo"]));
		a.click();
		console.error("clicou");
		// A tela de erro encerra o teste; antes dela, o download tem tempo de terminar.
		setTimeout(() => { document.getElementById("errorName").innerText = "fim"; }, 1000);
	</script>`)
	// O tempo conta a abertura do navegador, que no CI já passou de 20 s.
	res, err := runRuntimeInternal(context.Background(), webRoot, Options{BrowserPath: browser, Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ran {
		t.Skipf("navegador não rodou: %s", res.SkippedReason)
	}
	if !slices.ContainsFunc(res.Issues, func(it Issue) bool { return strings.Contains(it.Message, "clicou") }) {
		t.Fatalf("a página não chegou a pedir o download: %+v", res.Issues)
	}
	_ = filepath.WalkDir(home, func(path string, d os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "baixado") {
			t.Errorf("o jogo gravou %s", path)
		}
		return nil
	})
}

func TestValidateStatic_XLSX(t *testing.T) {
	makeXLSX := func(sheetXML string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("xl/worksheets/sheet1.xml")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(sheetXML))
		_ = zw.Close()
		return buf.Bytes()
	}

	writeBase := func(root string, xlsx []byte) {
		mustWrite(t, filepath.Join(root, "index.html"), "<html></html>")
		mustWrite(t, filepath.Join(root, "data/System.json"), `{"gameTitle":"Test"}`)
		mustWrite(t, filepath.Join(root, "js/plugins.js"), `var $plugins = [];`)
		if err := os.WriteFile(filepath.Join(root, "data/ExternMessage.xlsx"), xlsx, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Caso 1: XLSX válido
	okDir := t.TempDir()
	writeBase(okDir, makeXLSX(`<?xml version="1.0"?><worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Olá</t></is></c></row></sheetData></worksheet>`))
	rep, err := ValidateStatic(context.Background(), okDir, "")
	if err != nil || rep.HasErrors() {
		t.Fatalf("esperava XLSX válido sem erros, err=%v issues=%+v", err, rep.Issues)
	}

	// Caso 2: XLSX com placeholder __XTOK_ residual
	phDir := t.TempDir()
	writeBase(phDir, makeXLSX(`<?xml version="1.0"?><worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Olá __XTOK_0__</t></is></c></row></sheetData></worksheet>`))
	rep, err = ValidateStatic(context.Background(), phDir, "")
	if err != nil || !rep.HasErrors() {
		t.Fatalf("esperava erro de placeholder em XLSX, err=%v issues=%+v", err, rep.Issues)
	}

	// Caso 3: XLSX corrompido (não é ZIP)
	badDir := t.TempDir()
	writeBase(badDir, []byte("not-a-zip"))
	rep, err = ValidateStatic(context.Background(), badDir, "")
	if err != nil || !rep.HasErrors() {
		t.Fatalf("esperava erro de ZIP corrompido, err=%v issues=%+v", err, rep.Issues)
	}
}
