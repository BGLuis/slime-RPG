package native

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func icon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" ` +
		`stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

var (
	iconCheck   = icon(`<path d="M3 8.5 6.5 12 13 4.5"/>`)
	iconChevron = icon(`<path d="M4 6.5 8 10.5 12 6.5"/>`)
	iconPlay    = icon(`<path d="M5 3.5v9l7-4.5z" fill="currentColor"/>`)
	iconPause   = icon(`<path d="M5.5 3.5v9M10.5 3.5v9"/>`)
	iconFolder  = icon(`<path d="M2 12.5v-9h4l1.5 2H14v7z"/>`)
	iconAlert   = icon(`<path d="M8 2.5 14.5 13.5h-13zM8 6.5v3M8 11.6v.1"/>`)
	iconSun     = icon(`<circle cx="8" cy="8" r="2.75"/><path d="M8 1.5v1M8 13.5v1M1.5 8h1M13.5 8h1M3.4 3.4l.7.7M11.9 11.9l.7.7M3.4 12.6l.7-.7M11.9 4.1l.7-.7"/>`)
	iconMoon    = icon(`<path d="M13.5 9.5A6 6 0 0 1 6.5 2.5a6 6 0 1 0 7 7z"/>`)
)

// O slime é impresso em três passadas, como numa risografia: tinta verde, traço e
// a marca de registro. Cada uma é uma imagem para poder se encaixar sozinha.
func logoLayer(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128" fill="none">` + paths + `</svg>`))
}

func logoInk(color string) *ui.SVG {
	return logoLayer(strings.ReplaceAll(
		`<path d="M64 20C60 36 24 47 24 78C24 96 41 103 64 103C87 103 104 96 104 78C104 47 68 36 64 20Z" stroke="INK" stroke-width="5" stroke-linejoin="round"/>`+
			`<path d="M56 70.5C56 68.567 54.433 67 52.5 67C50.567 67 49 68.567 49 70.5V80.5C49 82.433 50.567 84 52.5 84C54.433 84 56 82.433 56 80.5V70.5Z" fill="INK"/>`+
			`<path d="M79 70.5C79 68.567 77.433 67 75.5 67C73.567 67 72 68.567 72 70.5V80.5C72 82.433 73.567 84 75.5 84C77.433 84 79 82.433 79 80.5V70.5Z" fill="INK"/>`,
		"INK", color))
}

var (
	logoFill     = logoLayer(`<path d="M68 24C64 40 28 51 28 82C28 100 45 107 68 107C91 107 108 100 108 82C108 51 72 40 68 24Z" fill="#05A65B"/>`)
	logoInkDark  = logoInk("#16234B")
	logoInkLight = logoInk("#F3EEE2")
	logoMark     = logoLayer(`<path d="M89 16L91.5 22.5L98 25L91.5 27.5L89 34L86.5 27.5L80 25L86.5 22.5L89 16Z" fill="#D94B30"/>`)
)

// logo desenha o slime; ink é logoInkDark ou logoInkLight, conforme o fundo.
func logo(c *ui.Context, size float32, ink *ui.SVG) ui.Element {
	return ui.Box(c).Size(size, size).Shrink(0).AccessHidden(true).Children(func() {
		for _, layer := range []*ui.SVG{logoFill, ink, logoMark} {
			ui.Image(c, layer).Absolute().Fill()
		}
	})
}

// registeringLogo encaixa as três passadas: verde e traço chegam de lados opostos e a
// marca de registro confirma no fim. Devolve true quando elas estão no lugar.
func registeringLogo(c *ui.Context, size float32, ink *ui.SVG) bool {
	const offset, plates = 10, motionRegister * 3 / 4
	settled := false
	box := ui.Box(c).Size(size, size).Shrink(0).AccessHidden(true)
	box.Children(func() {
		tl := box.Timeline("register", ui.TimelineOptions{})
		away := tl.Tween(ui.Tween{From: offset, To: 0, Duration: plates, Ease: easeOut})
		mark := tl.Tween(ui.Tween{From: 0, To: 1, Duration: motionRegister - plates, Ease: easeOut}, ui.AfterPrevious(0))
		ui.Image(c, logoFill).Absolute().Fill().Translate(-away, away/2)
		ui.Image(c, ink).Absolute().Fill().Translate(away, -away/2)
		ui.Image(c, logoMark).Absolute().Fill().Opacity(mark)
		settled = tl.Settled()
	})
	return settled
}
