package native

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/settings"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/egoist/mygo/ui"
)

func TestChosenLanguageChangesTheWindowAndSurvivesRestart(t *testing.T) {
	t.Setenv("SLIME_SETTINGS_DB", filepath.Join(t.TempDir(), "settings.db"))
	env := map[string]string{"LANG": "pt_BR.UTF-8"}
	getenv := func(k string) string { return env[k] }

	h := newHarness(t)
	h.app.saveLanguage = saveLanguage
	title := ""
	h.app.setTitle = func(s string) { title = s }
	if got := settings.ResolveLanguage("", getenv); got != i18n.PT {
		t.Fatalf("antes da escolha o idioma seria %s, quer pt", got)
	}

	h.choose("Português", "English")
	if !h.HasText("Which game are we translating?") || h.HasText("Qual jogo vamos traduzir?") {
		t.Errorf("a janela não trocou de idioma: %q", h.Texts())
	}
	if title != i18n.TrIn(i18n.EN, "ui_title") {
		t.Errorf("título da janela = %q", title)
	}
	if got := settings.ResolveLanguage("", getenv); got != i18n.EN {
		t.Errorf("depois de reiniciar o idioma seria %s, quer en", got)
	}

	h.choose("English", "Português")
	if got := settings.ResolveLanguage("", getenv); got != i18n.PT || !h.HasText("Qual jogo vamos traduzir?") {
		t.Errorf("voltar ao português: gravado %s, textos %q", got, h.Texts())
	}
}

func TestLanguageChangesEvenWhenItCannotBeSaved(t *testing.T) {
	h := newHarness(t)
	h.app.saveLanguage = func(i18n.Lang) error { return errors.New("disco cheio") }
	h.choose("Português", "English")
	if !h.HasText("Which game are we translating?") {
		t.Errorf("a janela não trocou de idioma: %q", h.Texts())
	}
	if !slices.Contains(h.Texts(), "Could not save the preference: disco cheio") {
		t.Errorf("a falha ao gravar deveria aparecer: %q", h.Texts())
	}
}

func TestSavingTheLanguageLaterClearsOnlyItsOwnError(t *testing.T) {
	fails := func(i18n.Lang) error { return errors.New("disco cheio") }
	works := func(i18n.Lang) error { return nil }
	h := newHarness(t)
	h.app.saveLanguage = fails
	h.choose("Português", "English")
	h.app.saveLanguage = works
	h.choose("English", "Português")
	if h.app.errMsg() != "" {
		t.Errorf("a preferência foi gravada e o aviso ficou: %q", h.app.errMsg())
	}

	h.app.saveLanguage = fails
	h.choose("Português", "English")
	h.app.err = errors.New("outro erro")
	h.Frame()
	h.app.saveLanguage = works
	h.choose("English", "Português")
	if h.app.errMsg() != "outro erro" {
		t.Errorf("gravar a preferência apagou outro aviso: %q", h.app.errMsg())
	}
}

// O aviso da gravação toma o lugar do de pasta sem jogo, que ainda vale depois dele.
func TestSavingTheLanguageLaterBringsBackTheNoGameWarning(t *testing.T) {
	h := newHarness(t)
	root, _ := writeUnknownGame(t)
	h.open(root)
	h.app.saveLanguage = func(i18n.Lang) error { return errors.New("disco cheio") }
	h.choose("Português", "English")
	h.app.saveLanguage = func(i18n.Lang) error { return nil }
	h.choose("English", "Português")
	if want := i18n.T("tui_no_game_found", root); h.app.errMsg() != want {
		t.Errorf("aviso = %q, quer %q", h.app.errMsg(), want)
	}
}

func TestExtractorOptionsFollowTheLanguage(t *testing.T) {
	h := newHarness(t)
	root, _ := writeUnknownGame(t)
	h.open(root)
	h.choose("Português", "English")
	if want := "No game found"; !strings.HasPrefix(h.app.errMsg(), want) {
		t.Errorf("aviso = %q, quer em inglês", h.app.errMsg())
	}
	h.choose("Automatic", i18n.T("extractor_csv"))
	h.click("Use this game ›")
	if !h.HasText("Columns to translate") || h.HasText("Colunas a traduzir") {
		t.Errorf("os rótulos das opções não seguiram o idioma: %q", h.Texts())
	}
}

func TestEscapeClosesTheOpenSelectorInsteadOfGoingBack(t *testing.T) {
	h := newHarness(t)
	root, _ := writeGame(t)
	h.configure(root)
	h.click("Português")
	h.Key(0, ui.KeyEscape)
	if h.app.screen != screenConfigure || h.HasText("English") {
		t.Errorf("Esc deveria só fechar o seletor: tela %v, textos %q", h.app.screen, h.Texts())
	}
	h.Key(0, ui.KeyEscape)
	if h.app.screen != screenGame {
		t.Errorf("com o seletor fechado Esc deveria voltar: tela %v", h.app.screen)
	}
}

// O aviso fica na tela até o usuário resolver o problema: trocado o idioma, ele
// precisa continuar legível.
func TestWarningOnTheScreenFollowsTheLanguage(t *testing.T) {
	// No Windows o caminho absoluto leva a letra da unidade.
	missing, err := filepath.Abs("/nao/existe")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		show   func(t *testing.T, h *harness)
		pt, en string
	}{
		"DeepL sem chave": {
			show: func(t *testing.T, h *harness) {
				t.Setenv("DEEPL_API_KEY", "")
				h.app.newProvider = session.NewProvider
				root, _ := writeGame(t)
				h.configure(root)
				h.click("DeepL")
				h.click(i18n.T("ui_btn_translate"))
			},
			pt: "DeepL sem chave: defina DEEPL_API_KEY ou preencha a chave em Configurar",
			en: "DeepL has no key: set DEEPL_API_KEY or fill in the key in Configure",
		},
		"idiomas iguais": {
			show: func(t *testing.T, h *harness) {
				root, _ := writeGame(t)
				h.configure(root)
				h.app.source = h.app.target
				h.Frame()
				h.waitFor("estimativa", func() bool { return h.app.estimateErr != nil })
				h.click(i18n.T("ui_btn_translate"))
			},
			pt: "Escolha idiomas de origem e destino diferentes.",
			en: "Choose different source and target languages.",
		},
		"memória na estimativa": {
			show: func(t *testing.T, h *harness) {
				t.Setenv("SLIME_MEMORY_DB", t.TempDir())
				h.app.openMemory = session.OpenMemory
				root, _ := writeGame(t)
				h.open(root)
				h.click(i18n.T("ui_use_game"))
				h.waitFor("estimativa", func() bool { return h.app.estimateErr != nil })
			},
			pt: "erro ao abrir banco de memória ",
			en: "could not open the memory database ",
		},
		"caminho que não existe": {
			show: func(t *testing.T, h *harness) {
				h.open(missing)
			},
			pt: "Não foi possível abrir " + missing + ": o caminho não existe",
			en: "Could not open " + missing + ": the path does not exist",
		},
		"pasta que o sistema não abre": {
			show: func(t *testing.T, h *harness) {
				h.app.openPath = func(string) error { return errors.New("no handler") }
				h.app.openInFileManager("/jogo")
				h.waitFor("aviso", func() bool { return h.app.err != nil })
			},
			pt: "Não foi possível abrir /jogo: no handler",
			en: "Could not open /jogo: no handler",
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			tc.show(t, h)
			shows := func(start string) bool {
				return slices.ContainsFunc(h.Texts(), func(s string) bool { return strings.HasPrefix(s, start) })
			}
			if !shows(tc.pt) {
				t.Fatalf("o aviso deveria aparecer: %q", h.Texts())
			}
			h.choose("Português", "English")
			if !shows(tc.en) || shows(tc.pt) {
				t.Errorf("o aviso não seguiu o idioma: %q", h.Texts())
			}
			h.choose("English", "Português")
			if !shows(tc.pt) {
				t.Errorf("o aviso não voltou ao português: %q", h.Texts())
			}
		})
	}
}
