package native

import (
	"embed"
	"io/fs"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// palette são as cores da janela, com os papéis das variáveis do Figma.
type palette struct {
	base, surface, raised, chrome     ui.Color
	wash, dangerWash                  ui.Color // fundo de seleção e de aviso
	border, strong                    ui.Color
	text, muted                       ui.Color
	onAccent, onChrome, onChromeMuted ui.Color
	accent, accentHover, registration ui.Color
	success, danger, shadow           ui.Color
}

var (
	paper = palette{
		base: ui.Hex("#F3EEE2"), surface: ui.Hex("#FAF7F0"), raised: ui.Hex("#EAE3D2"), chrome: ui.Hex("#16234B"),
		wash: ui.Hex("#D6F0E0"), dangerWash: ui.Hex("#F6DCD4"),
		border: ui.Hex("#B8BDD0"), strong: ui.Hex("#16234B"),
		text: ui.Hex("#16234B"), muted: ui.Hex("#445175"),
		onAccent: ui.Hex("#16234B"), onChrome: ui.Hex("#F3EEE2"), onChromeMuted: ui.Hex("#B8BDD0"),
		accent: ui.Hex("#05A65B"), accentHover: ui.Hex("#12B869"), registration: ui.Hex("#D94B30"),
		success: ui.Hex("#037A42"), danger: ui.Hex("#A8321B"), shadow: ui.Hex("#16234B"),
	}
	indigo = palette{
		base: ui.Hex("#121A36"), surface: ui.Hex("#1B274F"), raised: ui.Hex("#2C3863"), chrome: ui.Hex("#0B1126"),
		wash: ui.Hex("#0A3826"), dangerWash: ui.Hex("#45202A"),
		border: ui.Hex("#3B4978"), strong: ui.Hex("#99A3BF"),
		text: ui.Hex("#F3EEE2"), muted: ui.Hex("#99A3BF"),
		onAccent: ui.Hex("#16234B"), onChrome: ui.Hex("#F3EEE2"), onChromeMuted: ui.Hex("#99A3BF"),
		accent: ui.Hex("#05A65B"), accentHover: ui.Hex("#12B869"), registration: ui.Hex("#D94B30"),
		success: ui.Hex("#22C98A"), danger: ui.Hex("#F28B74"), shadow: ui.Hex("#0B1126"),
	}

	paperTheme  = newTheme(ui.LightTheme(), &paper)
	indigoTheme = newTheme(ui.DarkTheme(), &indigo)
)

const (
	fontText    = "Schibsted Grotesk"
	fontDisplay = "Barlow Condensed"
	fontMono    = "JetBrains Mono"
)

func newTheme(t *ui.Theme, p *palette) *ui.Theme {
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = p.base, p.surface, p.raised, p.raised
	t.Border, t.Text, t.TextMuted = p.border, p.text, p.muted
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = p.accent, p.accentHover, p.accent, p.onAccent
	t.InactiveAccent = p.accent
	t.Focus = p.registration
	t.Danger, t.Warning, t.Success = p.danger, p.danger, p.success
	t.Radius, t.Font = 6, fontText
	return t
}

func colors(c *ui.Context) *palette {
	if c.Theme().Dark {
		return &indigo
	}
	return &paper
}

//go:embed fonts/*.ttf
var fontFiles embed.FS

// loadFonts não fica em init: a linha de comando importa este pacote e não desenha
// texto. Sem uma das fontes, o texto sai na do sistema.
var loadFonts = sync.OnceFunc(func() {
	families := map[string]string{
		"BarlowCondensed": fontDisplay, "SchibstedGrotesk": fontText, "JetBrainsMono": fontMono,
	}
	files, _ := fs.Glob(fontFiles, "fonts/*.ttf")
	for _, name := range files {
		data, err := fontFiles.ReadFile(name)
		if err != nil {
			continue
		}
		family, _, _ := strings.Cut(path.Base(name), "-")
		_ = ui.RegisterFont(data, families[family])
	}
})

// Durações das animações, iguais às da coleção Movimento do Figma.
const (
	motionFeedback = 120 * time.Millisecond // resposta a um clique
	motionState    = 180 * time.Millisecond // algo mudou na tela
	motionScreen   = 240 * time.Millisecond // troca de tela
	motionRegister = 600 * time.Millisecond // encaixe das tintas no fim da tradução
)

var easeOut = ui.CubicBezier(0.22, 1, 0.36, 1)

func moving(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: easeOut}
}

func recolor(d time.Duration) ui.ElementTransition {
	return ui.ElementTransition{Duration: d, Ease: easeOut, Colors: true, Shadows: true}
}

// tint anima a cor do texto, que Transition troca de uma vez.
func tint(e ui.Element, color ui.Color, d time.Duration) ui.Element {
	return e.TextColor(e.AnimateColor("tint", color, moving(d)))
}

func styled(c *ui.Context, s string, size, line float32) ui.Element {
	return ui.Text(c, s).FontSize(size).LineHeight(line / size)
}

func display(c *ui.Context, s string) ui.Element {
	return styled(c, s, 40, 44).Font(fontDisplay).FontWeight(800)
}

func heading(c *ui.Context, s string) ui.Element {
	return styled(c, s, 28, 32).Font(fontDisplay).FontWeight(800)
}

func subheading(c *ui.Context, s string) ui.Element {
	return styled(c, s, 18, 26).FontWeight(700)
}

func body(c *ui.Context, s string) ui.Element { return styled(c, s, 14, 20) }

func label(c *ui.Context, s string) ui.Element { return body(c, s).FontWeight(600) }

func muted(c *ui.Context, s string) ui.Element {
	return styled(c, s, 13, 18).TextColor(colors(c).muted)
}

func mono(c *ui.Context, s string) ui.Element { return styled(c, s, 12, 16).Font(fontMono) }
