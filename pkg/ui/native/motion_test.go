package native

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/settings"
	"github.com/egoist/mygo/ui"
)

// left é a posição horizontal do texto no quadro atual.
func (h *harness) left(text string) float32 {
	h.t.Helper()
	r, ok := h.Find(text)
	if !ok {
		h.t.Fatalf("%q não está na tela: %q", text, h.Texts())
	}
	return r.X
}

// A direção da entrada diz se o usuário avançou ou voltou.
func TestScreensEnterFromTheSideTheUserIsHeadingTo(t *testing.T) {
	h := newMovingHarness(t, ui.Preferences{})
	root, _ := writeGame(t)
	h.open(root)
	h.settle()
	gameTitle := i18n.T("ui_which_game")
	gameRest := h.left(gameTitle)

	h.click(i18n.T("ui_use_game"))
	h.Advance(20 * time.Millisecond)
	service := i18n.T("ui_label_service")
	entering := h.left(service)
	h.settle()
	if rest := h.left(service); entering <= rest {
		t.Errorf("ao avançar a tela deveria vir da direita: %v no começo, %v no fim", entering, rest)
	}

	h.click(i18n.T("gui_back"))
	h.Advance(20 * time.Millisecond)
	entering = h.left(gameTitle)
	h.settle()
	if rest := h.left(gameTitle); entering >= rest || rest != gameRest {
		t.Errorf("ao voltar a tela deveria vir da esquerda até %v: %v no começo, %v no fim", gameRest, entering, rest)
	}
}

func TestReducedMotionShowsTheNextScreenInPlace(t *testing.T) {
	h := newHarness(t)
	root, _ := writeGame(t)
	h.open(root)
	h.click(i18n.T("ui_use_game"))
	h.Advance(20 * time.Millisecond)
	service := i18n.T("ui_label_service")
	start := h.left(service)
	h.settle()
	if rest := h.left(service); start != rest {
		t.Errorf("com movimento reduzido nada deveria andar: %v e depois %v", start, rest)
	}
}

// Uma animação que nunca termina redesenharia a janela o tempo todo.
func TestScreensComeToRest(t *testing.T) {
	h := newMovingHarness(t, ui.Preferences{})
	root, _ := writeGame(t)
	rest := func(where string) {
		t.Helper()
		h.Advance(time.Second)
		if h.FramePending() {
			t.Errorf("%s continua pedindo quadros", where)
		}
	}
	rest("a tela inicial")
	h.open(root)
	rest("o jogo encontrado")
	h.click(i18n.T("ui_use_game"))
	h.waitFor("estimativa", func() bool { return h.app.estimate != nil && !h.app.estimating })
	rest("Configurar")
	h.click(i18n.T("ui_btn_translate"))
	h.waitFor("fim do job", func() bool { return h.app.finished })
	rest("o resultado")
	h.click(i18n.T("ui_review_title"))
	rest("a revisão")
}

func TestLogoRegistersOnceWithoutHoldingTheButtons(t *testing.T) {
	h := newMovingHarness(t, ui.Preferences{})
	root, _ := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	for !h.app.finished {
		(<-h.posts)()
	}
	h.Frame()
	h.Advance(motionScreen)
	if h.app.registered {
		t.Fatal("o encaixe deveria estar no meio")
	}
	h.click(i18n.T("ui_review_title"))
	if h.app.screen != screenReview {
		t.Error("os botões do resultado não podem esperar o logo")
	}
	h.click(i18n.T("gui_back"))
	h.Advance(motionRegister + motionScreen)
	if !h.app.registered {
		t.Fatal("o encaixe deveria ter terminado")
	}
	h.click(i18n.T("ui_review_title"))
	h.click(i18n.T("gui_back"))
	if !h.app.registered {
		t.Error("voltar da revisão não deveria repetir o encaixe")
	}
}

func TestThemeFollowsTheSystemUntilTheUserChooses(t *testing.T) {
	h := newHarness(t)
	var saved []string
	h.app.saveTheme = func(theme string) error {
		saved = append(saved, theme)
		return nil
	}
	toDark, toLight := i18n.T("gui_theme_dark"), i18n.T("gui_theme_light")
	if !h.HasText(toDark) {
		t.Fatalf("com o sistema claro a janela deveria oferecer o escuro: %q", h.Texts())
	}
	h.SetDark(true)
	if !h.HasText(toLight) || len(saved) != 0 {
		t.Fatalf("a janela deveria seguir o sistema sem gravar nada: %q, gravou %q", h.Texts(), saved)
	}
	h.click(toLight)
	if !h.HasText(toDark) || len(saved) != 1 || saved[0] != settings.ThemeLight {
		t.Fatalf("a escolha deveria valer e ser gravada: gravou %q", saved)
	}
	h.SetDark(false)
	h.SetDark(true)
	if !h.HasText(toDark) {
		t.Error("depois da escolha a janela não deveria mais seguir o sistema")
	}
}

func TestThemeChangesEvenWhenItCannotBeSaved(t *testing.T) {
	h := newHarness(t)
	h.app.saveTheme = func(string) error { return errors.New("disco cheio") }
	h.click(i18n.T("gui_theme_dark"))
	if !h.HasText(i18n.T("gui_theme_light")) || !h.HasText("disco cheio") {
		t.Errorf("o tema deveria mudar com um aviso: %q", h.Texts())
	}
	h.app.saveTheme = func(string) error { return nil }
	h.click(i18n.T("gui_theme_light"))
	h.settle()
	if h.HasText("disco cheio") {
		t.Errorf("o aviso deveria sair quando a gravação dá certo: %q", h.Texts())
	}
}

func TestThrottleNoticeLeavesWhenTheProviderIsBack(t *testing.T) {
	h := newHarness(t)
	h.prov.block = true
	root, _ := writeGame(t)
	h.configure(root)
	h.click(i18n.T("ui_btn_translate"))
	<-h.prov.entered
	want := i18n.T("job_throttled")
	h.app.snapshot.Throttled = true
	h.Frame()
	if !h.HasText(want) {
		t.Fatalf("falta o aviso de limite: %q", h.Texts())
	}
	h.snapshot("20-limite")
	h.app.snapshot.Throttled = false
	h.Frame()
	h.settle()
	if h.HasText(want) {
		t.Errorf("o aviso deveria sair: %q", h.Texts())
	}
	h.app.cancelJob()
	h.waitFor("cancelamento", func() bool { return h.app.finished })
	if !errors.Is(h.app.runErr, context.Canceled) {
		t.Errorf("erro = %v", h.app.runErr)
	}
}

func TestDragOverTheWindowBringsTheDropZoneBack(t *testing.T) {
	h := newHarness(t)
	root, _ := writeGame(t)
	h.open(root)
	hint := i18n.T("ui_drop_hint")
	if h.HasText(hint) {
		t.Fatal("com o jogo aberto a área de soltar deveria dar lugar a ele")
	}
	h.DragFiles(500, 400)
	h.settle()
	if !h.HasText(hint) {
		t.Errorf("arrastar outra pasta deveria mostrar onde soltar: %q", h.Texts())
	}
	h.snapshot("21-arrastando")
	other, _ := writeGame(t)
	h.DropFiles(500, 400, other)
	h.waitFor("detecção", func() bool { return !h.app.detecting })
	if h.app.gamePath != other {
		t.Errorf("abriu %q, quer %q", h.app.gamePath, other)
	}
}
