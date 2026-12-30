package native

import (
	"time"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/paths"
	"github.com/BGLuis/slime-rpg/pkg/settings"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func saveLanguage(l i18n.Lang) error {
	path, err := paths.SettingsDBPath()
	if err != nil {
		return err
	}
	return settings.SaveLanguage(path, l)
}

func saveTheme(theme string) error {
	path, err := paths.SettingsDBPath()
	if err != nil {
		return err
	}
	return settings.SaveTheme(path, theme)
}

// Run abre a janela nativa e bloqueia até ela fechar.
func Run(initialPath string) error {
	var win *mygo.Window
	a := newApp(deps{
		post: func(fn func()) { win.Update(fn) },
		pickFolder: func() (string, error) {
			chosen, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Directory: true, Title: i18n.T("ui_which_game")})
			if err != nil || len(chosen) == 0 {
				return "", err
			}
			return chosen[0], nil
		},
		openPath:      mygo.Shell.OpenPath,
		saveLanguage:  saveLanguage,
		saveTheme:     saveTheme,
		setTitle:      func(title string) { win.SetTitle(title) },
		closeWindow:   func() { win.Close() },
		newProvider:   session.NewProvider,
		openMemory:    session.OpenMemory,
		estimateDelay: 400 * time.Millisecond,
	})
	if path, err := paths.SettingsDBPath(); err == nil {
		a.theme = settings.StoredTheme(path)
	}
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:     i18n.T("ui_title"),
			Width:     1080,
			Height:    720,
			MinWidth:  920,
			MinHeight: 620,
			Content:   ui.View(a.view),
		})
		win.OnClose(func(e *mygo.CloseEvent) {
			if !a.canClose() {
				e.PreventDefault()
				win.Invalidate()
			}
		})
		a.openGame(initialPath)
	})
	err := mygo.App.Run()
	a.shutdown()
	return err
}
