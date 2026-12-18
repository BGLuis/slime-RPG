package job

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/validator"
)

type countingStubProvider struct {
	calls atomic.Int32
}

func (p *countingStubProvider) ID() string { return "stub" }

func (p *countingStubProvider) TranslateBatch(_ context.Context, texts []string, _, _ string) ([]string, error) {
	p.calls.Add(1)
	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = "[PT] " + s
	}
	return out, nil
}

func TestJob_HakuboxTranslateEndToEnd(t *testing.T) {
	root := filepath.Join(t.TempDir(), "HakuboxGame")
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	origActors := `[null,{"id":1,"name":"菲雅","nickname":"","profile":""}]`
	origEN := "{\n  \"菲雅\": \"Fia\",\n  \"神秘的水晶（{current}/{max}）\": \"Mysterious Crystal ({current}/{max})\",\n  \"$2 使用了 $1。\": \"$2 used $1.\",\n  \"\\\\C[6]提示\": \"\\\\C[6]Tip\"\n}\n"
	origPlugins := `var $plugins =
[
{"name":"Hakubox_Translate","status":true,"description":"白箱翻译插件","parameters":{"languages":"[\"{\\\"code\\\":\\\"zh-CN\\\",\\\"label\\\":\\\"简体中文\\\",\\\"miss\\\":\\\"Miss\\\",\\\"on\\\":\\\"ON\\\",\\\"off\\\":\\\"OFF\\\",\\\"option\\\":\\\"Language\\\"}\",\"{\\\"code\\\":\\\"en-US\\\",\\\"label\\\":\\\"English\\\",\\\"miss\\\":\\\"Miss\\\",\\\"on\\\":\\\"ON\\\",\\\"off\\\":\\\"OFF\\\",\\\"option\\\":\\\"Language\\\"}\"]","defaultLanguageIndex":"0","defaultDevLanguage":"zh-CN"}},
{"name":"EliMZ_MobileControls","status":true,"description":"Mobile","parameters":{"allowedPlatforms":"[\"Mobile\",\"Web Browser\"]","singlePad":"{\"condition\":\"return true\"}"}}
];
`

	write("index.html", "<html></html>")
	write("package.json", `{"name":"hakubox"}`)
	write("data/System.json", `{"gameTitle":"催堕的魔法使"}`)
	write("data/Actors.json", origActors)
	write("data/Hakubox-Translate-zh-CN.json", `{"催堕的魔法使":"催堕的魔法使"}`)
	write("data/Hakubox-Translate-en-US.json", origEN)
	write("js/plugins.js", origPlugins)
	write("img/titles1/title_zh-CN.png_", "ZH")
	write("img/titles1/title_en-US.png_", "EN")

	prov := &countingStubProvider{}
	bus := event.NewBus()
	defer bus.Close()

	cfg := Config{
		GamePath:      root,
		ProviderName:  "stub",
		SourceLang:    "en",
		TargetLang:    "pt",
		BackupEnabled: true,
		Incremental:   true,
	}

	// Estimate (dry-run) deve contar apenas os segmentos do dicionário Hakubox e não criar backup.
	jEst := NewJob(cfg, bus, nil, prov)
	est, err := jEst.Estimate(context.Background())
	if err != nil {
		t.Fatalf("Estimate falhou: %v", err)
	}
	if est.FilesTotal != 2 || est.SegmentsTotal != 4 {
		t.Fatalf("Estimate inesperado: %+v", est)
	}
	if _, err := os.Stat(root + "-en"); !os.IsNotExist(err) {
		t.Fatal("Estimate não deveria ter criado pasta de backup no disco")
	}

	// Execução completa.
	j := NewJob(cfg, bus, nil, prov)
	if err := j.Run(context.Background()); err != nil {
		t.Fatalf("Job.Run falhou: %v", err)
	}
	if prov.calls.Load() == 0 {
		t.Fatal("provedor deveria ter sido chamado na primeira execução")
	}

	// 1. Arquivo pt-BR gerado com chaves chinesas originais e placeholders intactos.
	ptRaw, err := os.ReadFile(filepath.Join(root, "data/Hakubox-Translate-pt-BR.json"))
	if err != nil {
		t.Fatalf("data/Hakubox-Translate-pt-BR.json não foi criado: %v", err)
	}
	var ptMap map[string]string
	if err := json.Unmarshal(ptRaw, &ptMap); err != nil {
		t.Fatalf("pt-BR JSON inválido: %v\n%s", err, ptRaw)
	}
	if ptMap["菲雅"] != "[PT] Fia" ||
		ptMap["神秘的水晶（{current}/{max}）"] != "[PT] Mysterious Crystal ({current}/{max})" ||
		ptMap["$2 使用了 $1。"] != "[PT] $2 used $1." ||
		ptMap[`\C[6]提示`] != `[PT] \C[6]Tip` {
		t.Fatalf("traduções em pt-BR inesperadas: %+v", ptMap)
	}

	// 2. Arquivos originais de dados e outros idiomas não podem ser alterados.
	gotActors, _ := os.ReadFile(filepath.Join(root, "data/Actors.json"))
	if string(gotActors) != origActors {
		t.Errorf("data/Actors.json não deveria ter sido modificado")
	}
	gotEN, _ := os.ReadFile(filepath.Join(root, "data/Hakubox-Translate-en-US.json"))
	if string(gotEN) != origEN {
		t.Errorf("data/Hakubox-Translate-en-US.json não deveria ter sido modificado")
	}

	// 3. js/plugins.js tem pt-BR registrado e EliMZ_MobileControls intacto.
	gotPlugins, _ := os.ReadFile(filepath.Join(root, "js/plugins.js"))
	if !strings.Contains(string(gotPlugins), `\\\"code\\\":\\\"pt-BR\\\"`) ||
		!strings.Contains(string(gotPlugins), `\\\"label\\\":\\\"Português (BR)\\\"`) ||
		!strings.Contains(string(gotPlugins), `\"condition\":\"return true\"`) ||
		!strings.Contains(string(gotPlugins), `\"Web Browser\"`) {
		t.Fatalf("js/plugins.js inesperado:\n%s", gotPlugins)
	}

	// 4. Imagem localizada clonada de en-US para pt-BR.
	gotImg, err := os.ReadFile(filepath.Join(root, "img/titles1/title_pt-BR.png_"))
	if err != nil || string(gotImg) != "EN" {
		t.Fatalf("title_pt-BR.png_ = %q err=%v, esperava EN", gotImg, err)
	}

	// 5. Validação estática contra o backup original deve passar sem erros.
	rep, err := validator.ValidateStatic(context.Background(), root, root+"-en")
	if err != nil || rep.HasErrors() {
		t.Fatalf("ValidateStatic encontrou erros: err=%v issues=%+v", err, rep.Issues)
	}

	// 6. Segunda execução incremental não deve retraduzir nada.
	callsBefore := prov.calls.Load()
	j2 := NewJob(cfg, bus, nil, prov)
	if err := j2.Run(context.Background()); err != nil {
		t.Fatalf("segunda execução incremental falhou: %v", err)
	}
	if prov.calls.Load() != callsBefore {
		t.Errorf("segunda execução incremental não deveria chamar o provedor (antes=%d depois=%d)", callsBefore, prov.calls.Load())
	}
}
