package native

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

type buttonKind int

const (
	buttonPlain buttonKind = iota
	buttonPrimary
	buttonDanger
	buttonGhost
)

// button move só a face quando pressionado: se a área de clique fosse junto, soltar o
// botão perto da borda perderia o clique.
func button(c *ui.Context, text string, kind buttonKind, glyph *ui.SVG) ui.Element {
	p := colors(c)
	b := ui.ButtonBase(c).Radius(6)
	bg, fg, line := p.surface, p.text, p.strong
	switch kind {
	case buttonPrimary:
		bg, fg = p.accent, p.onAccent
	case buttonDanger:
		fg, line = p.danger, p.danger
	case buttonGhost:
		bg, line = ui.Transparent, ui.Transparent
	}
	pressed := b.Pressed() && !b.IsDisabled()
	switch {
	case b.IsDisabled():
	case kind == buttonPrimary && b.Hovered():
		bg = p.accentHover
	case b.Hovered():
		bg = p.raised
	}
	b.Children(func() {
		face := ui.Row(c).Center().Height(36).Padding(0, 16).Gap(8).Radius(6).
			Background(bg).TextColor(fg).Border(1.5, line).Transition(recolor(motionFeedback))
		if kind == buttonPrimary {
			// Pressionado, o botão encosta no papel: anda até cobrir a própria sombra.
			lift, down := float32(2), float32(0)
			if pressed {
				lift, down = 0, 2
			}
			face.Shadow(lift, lift, 0, 0, p.shadow).AnimatePose(ui.Pose{X: down, Y: down}, moving(motionFeedback))
		}
		face.Children(func() {
			if glyph != nil {
				ui.Icon(c, glyph).FontSize(16)
			}
			label(c, text).SingleLine()
		})
	})
	return b
}

func sheet(c *ui.Context) ui.Element {
	p := colors(c)
	return ui.Column(c).Padding(24).Gap(16).Radius(8).Background(p.surface).Border(1.5, p.strong).Shadow(4, 4, 0, 0, p.shadow)
}

func rule(c *ui.Context) { ui.Box(c).Height(1).Shrink(0).Background(colors(c).border) }

// unfold mostra fn enquanto shown, abrindo e fechando o espaço aos poucos para o resto
// da tela não pular. gap é o do contêiner, que sobraria em dobro com fn escondido.
func unfold(c *ui.Context, gap float32, shown bool, fn func()) {
	const ring = 4 // folga lateral para o anel de foco, que o corte esconderia
	ui.Column(c).Shrink(0).Clip().Margin(-gap, -ring, 0, -ring).
		Transition(ui.ElementTransition{Duration: motionState, Ease: easeOut, Height: true}).Children(func() {
		if shown {
			ui.Column(c.Key("shown")).Padding(gap, ring, 0, ring).Children(fn)
		}
	})
}

func fadeIn(y float32) ui.ElementTransition {
	return ui.ElementTransition{
		Duration: motionState, Ease: easeOut, ExitDuration: motionFeedback,
		Position: true, Enter: &ui.Motion{Y: y}, Exit: &ui.Motion{},
	}
}

// rise faz e subir até o lugar no quadro em que aparece junto com o elemento de fora,
// caso em que a entrada de uma transição não toca.
func rise(c *ui.Context, e ui.Element, y float32) {
	pose, shown := ui.Pose{}, ui.Local(e, "shown", func() bool { return false })
	if !*shown {
		pose, *shown = ui.Pose{Y: y}, true
		c.Invalidate()
	}
	e.AnimatePose(pose, moving(motionState))
}

func input(c *ui.Context, value *string, name string) ui.Element {
	return dressInput(c, ui.TextInput(c, value)).Height(36).Label(name)
}

func dressInput(c *ui.Context, e ui.Element) ui.Element {
	p := colors(c)
	return e.Padding(8, 12).Radius(6).Background(p.surface).Border(1, p.strong).FontSize(14)
}

func field(c *ui.Context, value *string, name, help string) ui.Element {
	var in ui.Element
	ui.Column(c).Gap(6).Children(func() {
		label(c, name)
		in = input(c, value, name)
		if help != "" {
			muted(c, help)
		}
	})
	return in
}

// selectBox mostra options e devolve true quando a escolha muda. onChrome é a versão
// para a barra do aplicativo, escura nos dois temas.
func selectBox(c *ui.Context, chosen *string, options []string, name string, onChrome bool) (ui.Element, bool) {
	p := colors(c)
	sel := ui.SelectBase(c, chosen)
	fg, line, bg, height := p.text, p.strong, p.surface, float32(36)
	if onChrome {
		fg, line, bg, height = p.onChrome, p.onChromeMuted, ui.Transparent, 30
	} else if sel.Trigger.Hovered() {
		bg = p.raised
	}
	sel.Trigger.Label(name).Height(height).Padding(0, 12).Gap(8).Justify(ui.SpaceBetween).Radius(6).
		Background(bg).TextColor(fg).Border(1, line).Transition(recolor(motionFeedback)).Children(func() {
		body(c, *chosen).SingleLine()
		ui.Icon(c, iconChevron).FontSize(14)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(4).Radius(6).Background(p.surface).Border(1.5, p.strong).
			Shadow(3, 3, 0, 0, p.shadow).TextColor(p.text)
		ui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			for _, o := range options {
				item := sel.Item(o).Padding(6, 10).Gap(8).Radius(4).AlignItems(ui.Center).Justify(ui.SpaceBetween)
				if item.Highlighted() {
					item.Background(p.wash)
				}
				item.Children(func() {
					body(c, o).SingleLine()
					if o == *chosen {
						ui.Icon(c, iconCheck).FontSize(14)
					}
				})
			}
		})
	})
	return sel.Trigger, sel.Trigger.Changed()
}

func labeledSelect(c *ui.Context, chosen *string, options []string, name string) bool {
	changed := false
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(6).Children(func() {
		label(c, name)
		_, changed = selectBox(c, chosen, options, name, false)
	})
	return changed
}

// segmented tem uma peça só, que desliza até a opção escolhida.
func segmented(c *ui.Context, selected *int, name string, options ...string) ui.Element {
	p := colors(c)
	parts := ui.SegmentedBase(c, selected, len(options))
	share := 100 / float32(len(options))
	parts.Track.Label(name).Height(39).AlignItems(ui.Stretch).Radius(6).Clip().Background(p.surface).Border(1.5, p.strong)
	parts.Track.Children(func() {
		ui.Box(c).Absolute().ZIndex(-1).Left(0).Top(0).Bottom(0).WidthPercent(share).Background(p.text).IgnoreInput(true).
			AnimatePose(ui.Pose{XPercent: 100 * float32(*selected)}, moving(motionState))
		for i, o := range options {
			fg := p.text
			if i == *selected {
				fg = p.base
			}
			seg := parts.Segment(i).Grow(1).Basis(0).MinWidth(0).Padding(0, 12).FocusRingOffset(-4)
			seg.Children(func() {
				tint(label(c, o).SingleLine(), fg, motionState)
			})
		}
	})
	return parts.Track
}

func toggle(c *ui.Context, on *bool, name, help string) ui.Element {
	p := colors(c)
	s := ui.SwitchBase(c, on).Gap(10).AlignItems(ui.Start).Radius(6)
	s.Children(func() {
		track, knob, x := p.surface, p.strong, float32(0)
		if *on {
			track, knob, x = p.accent, p.onAccent, 16
		}
		ui.Box(c).Size(36, 20).Shrink(0).Radius(10).Background(track).Border(1.5, p.strong).
			Transition(recolor(motionFeedback)).Children(func() {
			ui.Box(c).Absolute().Left(2.5).Top(2.5).Size(12, 12).Radius(6).Background(knob).
				Transition(recolor(motionFeedback)).AnimatePose(ui.Pose{X: x}, moving(motionFeedback))
		})
		ui.Column(c).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			body(c, name)
			if help != "" {
				muted(c, help)
			}
		})
	})
	return s
}

type noticeKind int

const (
	noticeDanger noticeKind = iota
	noticeSuccess
)

func notice(c *ui.Context, text string, kind noticeKind) ui.Element {
	p := colors(c)
	bg, fg, glyph := p.dangerWash, p.danger, iconAlert
	if kind == noticeSuccess {
		bg, fg, glyph = p.wash, p.success, iconCheck
	}
	n := ui.Row(c).Shrink(0).Padding(10, 16).Gap(10).Radius(6).Background(bg).AlignItems(ui.Start)
	n.Children(func() {
		ui.Icon(c, glyph).FontSize(20).TextColor(fg).Shrink(0)
		body(c, text).Grow(1).Basis(0).MinWidth(0).Selectable()
	})
	return n
}

// bar mostra, sobre o mesmo trilho, a parte que veio da memória e a traduzida agora.
// As peças têm o tamanho do trilho e só são deslocadas, o que dispensa refazer a tela a
// cada quadro.
func bar(c *ui.Context, height float32, memory, done float64, fresh ui.Color) ui.Element {
	p := colors(c)
	return ui.Box(c).Role(ui.RoleProgress).Value(percent(done)).Height(height).Shrink(0).Radius(3).Clip().
		Background(p.raised).Border(1, p.strong).Children(func() {
		for _, part := range []struct {
			share float64
			color ui.Color
		}{{done, fresh}, {memory, p.text}} {
			ui.Box(c).Absolute().Fill().Background(part.color).Transition(recolor(motionState)).
				AnimatePose(ui.Pose{XPercent: 100 * float32(min(part.share, 1)-1)}, moving(motionState))
		}
	})
}

// dialog pergunta algo sobre a tela e devolve o índice do botão clicado, ou -1. O
// primeiro botão é o seguro: tem o foco, e Esc ou um clique fora equivalem a ele.
func dialog(c *ui.Context, open *bool, title, message string, buttons ...dialogButton) int {
	p, chosen := colors(c), -1
	ui.DialogBase(c, open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(11, 17, 38, 0.6)).Transition(ui.ElementTransition{
			Duration: motionState, ExitDuration: motionFeedback, Ease: easeOut, Colors: true, Enter: &ui.Motion{}, Exit: &ui.Motion{},
		})
		panel.Role(ui.RoleAlertDialog).Label(title).Width(440).Column().Padding(24).Gap(12).Radius(8).
			Background(p.surface).Border(1.5, p.strong).Shadow(4, 4, 0, 0, p.shadow)
		rise(c, panel, 8)
		subheading(c, title)
		if message != "" {
			body(c, message).TextColor(p.muted)
		}
		ui.Row(c).Wrap().Gap(8).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			for i, b := range slices.Backward(buttons) {
				btn := button(c, b.text, b.kind, nil)
				if i == 0 {
					btn.AutoFocus()
				}
				if btn.Clicked() {
					chosen = i
				}
			}
		})
	})
	if chosen >= 0 {
		*open = false
	}
	return chosen
}

type dialogButton struct {
	text string
	kind buttonKind
}
