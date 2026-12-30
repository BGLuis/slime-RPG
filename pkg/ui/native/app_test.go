package native

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/settings"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/egoist/mygo/ui"
)

const mapJSON = `{"events":[null,{"id":1,"pages":[{"list":[` +
	`{"code":401,"indent":0,"parameters":["こんにちは"]},` +
	`{"code":0,"indent":0,"parameters":[]}]}]}]}`

func writeGame(t *testing.T) (root, mapPath string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "Hero")
	data := filepath.Join(root, "www", "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	mapPath = filepath.Join(data, "Map001.json")
	for path, content := range map[string]string{
		mapPath:                            mapJSON,
		filepath.Join(data, "System.json"): `{"gameTitle":"勇者の旅"}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, mapPath
}

type fakeProvider struct {
	block   bool
	skip    []string // devolvidos sem traduzir
	entered chan struct{}
	once    sync.Once

	source, target string
}

func (f *fakeProvider) ID() string { return "google" }

func (f *fakeProvider) TranslateBatch(ctx context.Context, texts []string, source, target string) ([]string, error) {
	f.once.Do(func() {
		f.source, f.target = source, target
		close(f.entered)
	})
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = "PT[" + s + "]"
		if slices.Contains(f.skip, s) {
			out[i] = s
		}
	}
	return out, nil
}

// harness faz o papel da thread principal: executa o que as goroutines postam
// e redesenha, como Window.Update.
type harness struct {
	*ui.Tester
	t     *testing.T
	app   *app
	posts chan func()
	prov  *fakeProvider
}

// newHarness abre a janela com movimento reduzido: cada clique mostra logo o resultado, e
// só quem testa uma animação paga pelos quadros dela.
func newHarness(t *testing.T) *harness {
	return newMovingHarness(t, ui.Preferences{ReduceMotion: true})
}

func newMovingHarness(t *testing.T, prefs ui.Preferences) *harness {
	t.Helper()
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	i18n.Set(i18n.PT)
	h := &harness{t: t, posts: make(chan func(), 1024), prov: &fakeProvider{entered: make(chan struct{})}}
	dir := t.TempDir()
	h.app = newApp(deps{
		post:        func(fn func()) { h.posts <- fn },
		pickFolder:  func() (string, error) { return "", nil },
		openPath:    func(string) error { return nil },
		newProvider: func(session.ProviderParams) (provider.Provider, error) { return h.prov, nil },
		openMemory: func() (*memory.TranslationMemory, error) {
			return memory.New(filepath.Join(dir, "memory.db"))
		},
		saveLanguage: func(i18n.Lang) error { return nil },
		saveTheme:    func(string) error { return nil },
		setTitle:     func(string) {},
		closeWindow:  func() {},
	})
	h.Tester = ui.NewTesterWith(h.app.view, 1080, 720, ui.TesterOptions{Preferences: prefs})
	t.Cleanup(h.app.shutdown)
	return h
}

// settle deixa as animações terminarem: o relógio do testador só anda por Advance.
func (h *harness) settle() { h.Advance(motionScreen + motionState) }

func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	timeout := time.After(10 * time.Second)
	for !cond() {
		select {
		case fn := <-h.posts:
			fn()
			h.Frame()
		case <-timeout:
			h.t.Fatalf("tempo esgotado esperando %s; textos: %q", what, h.Texts())
		}
	}
}

func (h *harness) click(text string) {
	h.t.Helper()
	if err := h.Click(text); err != nil {
		h.t.Fatalf("clicar em %q: %v; textos: %q", text, err, h.Texts())
	}
}

// typeInto digita no campo desenhado logo abaixo do rótulo.
func (h *harness) typeInto(label, text string) {
	h.t.Helper()
	r, ok := h.Find(label)
	if !ok {
		h.t.Fatalf("campo %q não está na tela: %q", label, h.Texts())
	}
	h.ClickAt(r.X+20, r.Y+r.H+20)
	h.Type(text)
}

func (h *harness) open(path string) {
	h.t.Helper()
	h.app.openGame(path)
	h.waitFor("detecção", func() bool { return !h.app.detecting })
}

// choose troca a opção de um seletor que mostra from.
func (h *harness) choose(from, to string) {
	h.t.Helper()
	h.click(from)
	h.click(to)
}

func (h *harness) configure(root string) {
	h.t.Helper()
	h.open(root)
	h.click(i18n.T("ui_use_game"))
	h.waitFor("estimativa", func() bool { return h.app.estimate != nil })
}

// snapshot grava o quadro atual em SLIME_UI_SNAPSHOTS, para inspeção visual, nos
// dois idiomas, nos dois temas e no tamanho padrão e mínimo da janela.
func (h *harness) snapshot(name string) {
	h.t.Helper()
	dir := os.Getenv("SLIME_UI_SNAPSHOTS")
	if dir == "" {
		return
	}
	lang := i18n.Current()
	for _, l := range i18n.Supported {
		h.app.setLanguage(l)
		for theme, dark := range map[string]bool{settings.ThemeLight: false, settings.ThemeDark: true} {
			h.SetDark(dark)
			for _, size := range [][2]int{{920, 620}, {1080, 720}} {
				h.SetSize(size[0], size[1])
				h.settle()
				h.writeImage(filepath.Join(dir, fmt.Sprintf("%s-%s-%s-%d.png", name, l, theme, size[0])))
			}
		}
	}
	h.app.setLanguage(lang)
	h.SetDark(false)
	h.settle()
}

func (h *harness) writeImage(path string) {
	h.t.Helper()
	f, err := os.Create(path)
	if err != nil {
		h.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, h.Image()); err != nil {
		h.t.Fatal(err)
	}
}

func TestTranslatesChosenGameToChosenLanguage(t *testing.T) {
	h := newHarness(t)
	root, mapPath := writeGame(t)

	h.app.openGame(root)
	h.waitFor("detecção", func() bool { return !h.app.detecting })
	h.snapshot("1-jogo")
	h.click(i18n.T("ui_use_game"))
	h.waitFor("estimativa", func() bool { return h.app.estimate != nil })
	if h.app.estimate.SegmentsTotal == 0 {
		t.Fatal("a estimativa deveria contar os textos do jogo escolhido")
	}
	if !h.HasText(i18n.T("ui_stat_time")) || !h.HasText("~ 2s") {
		t.Errorf("a estimativa deveria mostrar o tempo aproximado: %q", h.Texts())
	}
	h.snapshot("2-configurar")

	h.click(langLabel("pt"))
	h.click(langLabel("es"))
	if h.app.target != "es" {
		t.Fatalf("idioma de destino = %q, quer es", h.app.target)
	}

	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	if h.app.runErr != nil {
		t.Fatal(h.app.runErr)
	}
	h.snapshot("3-resultado")
	if h.prov.source != "ja" || h.prov.target != "es" {
		t.Errorf("provedor recebeu %s → %s, quer ja → es", h.prov.source, h.prov.target)
	}
	got, err := os.ReadFile(mapPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "PT[こんにちは]") {
		t.Errorf("tradução não foi gravada no jogo: %s", got)
	}
	if !h.HasText(i18n.T("tui_result_ok")) || !h.HasText("Map001.json") && !h.HasText("www/data/Map001.json") {
		t.Errorf("resultado incompleto na tela: %q", h.Texts())
	}
}

func TestCancelAsksFirstAndLeavesGameUntouched(t *testing.T) {
	h := newHarness(t)
	h.prov.block = true
	root, mapPath := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	<-h.prov.entered
	h.waitFor("fase de tradução", func() bool { return h.app.snapshot.Phase == event.PhaseTranslating })
	h.snapshot("4-traduzindo")

	h.click(i18n.T("ui_btn_pause"))
	if !h.app.paused || !h.HasText(i18n.T("ui_btn_resume")) {
		t.Error("pausar deveria oferecer retomar")
	}
	h.waitFor("aviso de pausa", func() bool { return h.HasText("Pausado pelo usuário") })
	h.click(i18n.T("ui_btn_resume"))

	h.click(i18n.T("ui_btn_cancel"))
	if h.app.canceling {
		t.Fatal("cancelou sem confirmação")
	}
	h.snapshot("19-confirmar-cancelamento")
	h.click(i18n.T("gui_cancel_yes"))
	h.waitFor("cancelamento", func() bool { return h.app.finished })
	if !errors.Is(h.app.runErr, context.Canceled) || !h.HasText(i18n.T("tui_run_canceled")) {
		t.Errorf("erro = %v, textos = %q", h.app.runErr, h.Texts())
	}
	if got, _ := os.ReadFile(mapPath); string(got) != mapJSON {
		t.Errorf("cancelar alterou o jogo: %s", got)
	}
}

func TestProviderErrorIsShown(t *testing.T) {
	h := newHarness(t)
	root, _ := writeGame(t)
	h.app.newProvider = func(session.ProviderParams) (provider.Provider, error) {
		return nil, errors.New("sem chave")
	}
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	if h.app.screen != screenConfigure || !h.HasText("sem chave") {
		t.Errorf("erro do provedor deveria aparecer em Configurar: %q", h.Texts())
	}
}

// Sem a chave o provedor não pode ser criado: some o tempo, não a estimativa.
func TestDeepLWithoutKeyEstimatesWithoutTime(t *testing.T) {
	t.Setenv("DEEPL_API_KEY", "")
	h := newHarness(t)
	h.app.newProvider = session.NewProvider
	root, _ := writeGame(t)
	h.configure(root)

	reestimated := func(why string) {
		t.Helper()
		h.waitFor(why, func() bool { return !h.app.estimating })
		if h.app.estimate == nil || h.app.estimate.SegmentsTotal == 0 || h.app.estimateErr != nil || h.app.errMsg() != "" {
			t.Fatalf("%s: estimativa = %+v, erros %v e %q", why, h.app.estimate, h.app.estimateErr, h.app.errMsg())
		}
	}
	reestimated("Google")
	if !h.HasText(i18n.T("ui_stat_time")) {
		t.Errorf("o Google deveria ter tempo aproximado: %q", h.Texts())
	}

	h.click("DeepL")
	reestimated("DeepL sem chave")
	if h.HasText(i18n.T("ui_stat_time")) {
		t.Errorf("sem a chave não há tempo a mostrar: %q", h.Texts())
	}

	h.typeInto(i18n.T("ui_label_deepl_key"), "chave")
	reestimated("DeepL com chave")
	if !h.HasText(i18n.T("ui_stat_time")) {
		t.Errorf("preencher a chave deveria trazer o tempo: %q", h.Texts())
	}

	h.click(i18n.T("tui_provider_memory"))
	reestimated("só memória")
	if h.HasText(i18n.T("ui_stat_time")) {
		t.Errorf("só com a memória não há tempo a mostrar: %q", h.Texts())
	}
}

func TestFolderWithoutGameCannotProceed(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	h.app.openGame(dir)
	h.waitFor("detecção", func() bool { return !h.app.detecting })
	if h.HasText(i18n.T("ui_use_game")) || h.app.errMsg() == "" {
		t.Errorf("pasta sem jogo não deveria avançar: %q", h.Texts())
	}
}

// Com a janela fechada antes de o resultado aparecer, a falha só pode sair no terminal.
func TestShutdownReportsAJobThatFailed(t *testing.T) {
	failing := func(t *testing.T) *harness {
		h := newHarness(t)
		root, mapPath := writeGame(t)
		var once sync.Once
		h.app.newProvider = func(session.ProviderParams) (provider.Provider, error) {
			return occupyingProvider{h.prov, func() { once.Do(func() { occupy(t, mapPath) }) }}, nil
		}
		h.configure(root)
		h.click(i18n.T("ui_btn_translate"))
		return h
	}
	t.Run("resultado não mostrado", func(t *testing.T) {
		h := failing(t)
		for h.app.job.Snapshot().Phase != event.PhaseFinished {
			time.Sleep(time.Millisecond)
		}
		if got := stderrOf(t, h.app.shutdown); !strings.HasPrefix(got, "Interrompido: ") || strings.Count(got, "\n") != 1 {
			t.Errorf("aviso no terminal = %q", got)
		}
	})
	t.Run("resultado já mostrado", func(t *testing.T) {
		h := failing(t)
		h.waitFor("fim do job", func() bool { return h.app.finished })
		if got := stderrOf(t, h.app.shutdown); got != "" {
			t.Errorf("a janela já mostrou a falha: %q", got)
		}
	})
	t.Run("cancelado pelo usuário", func(t *testing.T) {
		h := newHarness(t)
		h.prov.block = true
		root, _ := writeGame(t)
		h.configure(root)
		h.click(i18n.T("ui_btn_translate"))
		<-h.prov.entered
		if got := stderrOf(t, h.app.shutdown); got != "" {
			t.Errorf("fechar a janela cancela a tradução, e isso não é uma falha: %q", got)
		}
	})
}

func TestShutdownWaitsForRunningJob(t *testing.T) {
	h := newHarness(t)
	h.prov.block = true
	root, _ := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	<-h.prov.entered
	h.app.shutdown()
	select {
	case <-h.app.runDone:
	default:
		t.Error("shutdown voltou com o job ainda rodando")
	}
}
