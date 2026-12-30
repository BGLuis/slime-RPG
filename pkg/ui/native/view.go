package native

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/settings"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/egoist/mygo/ui"
)

func (a *app) view(c *ui.Context) {
	loadFonts()
	// Antes do SetTheme, o tema do contexto é o do sistema.
	dark := c.Theme().Dark
	if a.theme != "" {
		dark = a.theme == settings.ThemeDark
	}
	if dark != a.dark {
		// Um esmaecer da janela inteira passaria por cores sem contraste.
		c.DisableAnimations()
		a.dark = dark
	}
	c.SetTheme(paperTheme)
	if dark {
		c.SetTheme(indigoTheme)
	}
	if a.screen != a.shown {
		a.direction = 1
		if a.screen < a.shown {
			a.direction = -1
		}
		a.shown = a.screen
	}
	// Da janela, e não de root: um seletor aberto recebe o Esc antes e só se fecha.
	c.OnShortcut(0, ui.KeyEscape, a.back)
	root := ui.Column(c).Fill().Background(colors(c).base)
	root.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
		if a.screen == screenConfigure {
			a.start()
		}
	})
	root.Children(func() {
		a.header(c)
		ui.Box(c).Grow(1).MinHeight(0).Clip().Children(func() {
			switch a.screen {
			case screenGame:
				a.gameScreen(c)
			case screenConfigure:
				a.configureScreen(c)
			case screenRun:
				a.runScreen(c)
			case screenReview:
				a.reviewScreen(c)
			}
		})
	})
}

const pageGap = 20

// page é o corpo de uma tela. Ela entra pelo lado para onde o usuário está indo.
func (a *app) page(c *ui.Context, key string) ui.Element {
	return ui.Column(c.Key(key)).Absolute().Fill().Padding(28, 32, 24, 32).Gap(pageGap).
		Transition(ui.ElementTransition{
			Duration: motionScreen, ExitDuration: motionFeedback, Ease: easeOut, Position: true,
			Enter: &ui.Motion{X: 24 * a.direction}, Exit: &ui.Motion{},
		})
}

// currentStep identifica a aba do passo atual, que desliza de um passo a outro.
type currentStep struct{}

func (a *app) header(c *ui.Context) {
	p := colors(c)
	ui.Row(c).Height(52).Shrink(0).Padding(0, 20).Gap(20).AlignItems(ui.Center).Background(p.chrome).TextColor(p.onChrome).Children(func() {
		// Os lados dividem a sobra por igual, o que deixa os passos no centro da janela.
		ui.Row(c).Grow(1).Basis(0).Gap(8).AlignItems(ui.Center).Children(func() {
			logo(c, 30, logoInkLight)
			heading(c, "SLIME")
		})
		ui.Row(c).Gap(4).AlignSelf(ui.End).Children(func() {
			for i, key := range []string{"ui_step_game", "ui_step_configure", "ui_step_translate"} {
				a.step(c, screen(i), i18n.T(key))
			}
		})
		ui.Row(c).Grow(1).Basis(0).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() { a.preferences(c) })
	})
}

func (a *app) preferences(c *ui.Context) {
	names := make([]string, len(i18n.Supported))
	for i, l := range i18n.Supported {
		names[i] = i18n.Names[l]
	}
	chosen := i18n.Names[i18n.Current()]
	trigger, changed := selectBox(c, &chosen, names, i18n.T("ui_label_language"), true)
	trigger.Width(140)
	if changed {
		a.setLanguage(i18n.Supported[slices.Index(names, chosen)])
	}
	name, glyph := i18n.T("gui_theme_dark"), iconMoon
	if a.dark {
		name, glyph = i18n.T("gui_theme_light"), iconSun
	}
	ui.ButtonBase(c).Label(name).Tooltip(name).Size(30, 30).Radius(6).Border(1, colors(c).onChromeMuted).
		OnClick(a.toggleTheme).Children(func() { ui.Icon(c, glyph).FontSize(16) })
}

func (a *app) step(c *ui.Context, s screen, name string) {
	p, now := colors(c), min(a.screen, screenRun)
	ui.Row(c).Height(40).Padding(0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		number, text := p.onChromeMuted, p.onChromeMuted
		if s == now {
			number, text = p.registration, p.text
			ui.Box(c).Absolute().ZIndex(-1).Fill().Radius(8, 8, 0, 0).Background(p.base).
				Transition(ui.ElementTransition{Duration: motionScreen, Ease: easeOut, Position: true, Size: true, Match: currentStep{}})
		}
		if s < now {
			ui.Icon(c, iconCheck).FontSize(16).TextColor(p.accentHover)
		} else {
			styled(c, fmt.Sprint(int(s)+1), 20, 24).Font(fontDisplay).FontWeight(700).TextColor(number).AccessHidden(true)
		}
		tint(label(c, name).SingleLine(), text, motionScreen)
	})
}

func (a *app) errorLine(c *ui.Context, gap float32) {
	msg := a.errMsg()
	unfold(c.Key("error"), gap, msg != "", func() { notice(c, msg, noticeDanger) })
}

func (a *app) gameScreen(c *ui.Context) {
	page := a.page(c, "game")
	if files := page.DroppedFiles(); len(files) > 0 {
		a.openGame(files[0])
	}
	over := page.FileDragOver()
	page.Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			display(c, i18n.T("ui_which_game"))
			body(c, i18n.T("gui_open_sub")).TextColor(colors(c).muted)
		})
		unfold(c, pageGap, !a.hasGame() || a.detecting || over, func() { a.dropZone(c, over) })
		ui.Column(c).Gap(6).Children(func() {
			name := i18n.T("gui_path_placeholder")
			label(c, name)
			ui.Row(c).Gap(8).Children(func() {
				if input(c, &a.pathInput, name).Grow(1).Submitted() {
					a.openGame(a.pathInput)
				}
				button(c, i18n.T("gui_open_path"), buttonPlain, nil).OnClick(func() { a.openGame(a.pathInput) })
				button(c, i18n.T("ui_browse_folders"), buttonPlain, iconFolder).OnClick(a.browse)
			})
		})
		a.errorLine(c, pageGap)
		ui.Box(c).Children(func() {
			if a.detected == nil || a.detecting {
				return
			}
			a.foundGame(c.Key(a.gamePath))
		})
	})
}

func (a *app) dropZone(c *ui.Context, over bool) {
	const inset, mark = 24, 18
	p, height := colors(c), float32(208)
	if a.detected != nil && !a.detecting {
		// Divide a tela com o aviso de que não há jogo na pasta.
		height = 136
	}
	zone := ui.Box(c).Height(height).Padding(inset)
	pull, bg := float32(0), p.surface
	if over {
		pull, bg = inset-mark, p.wash
	}
	pull = zone.AnimateTo("marks", pull, moving(motionState))
	zone.Draw(func(pt *ui.Painter, r ui.Rect) {
		for _, right := range []bool{false, true} {
			for _, low := range []bool{false, true} {
				h := ui.Rect{X: r.X + pull, Y: r.Y + inset - 1, W: mark, H: 2}
				v := ui.Rect{X: r.X + inset - 1, Y: r.Y + pull, W: 2, H: mark}
				if right {
					h.X, v.X = r.X+r.W-pull-mark, r.X+r.W-inset-1
				}
				if low {
					h.Y, v.Y = r.Y+r.H-inset-1, r.Y+r.H-pull-mark
				}
				pt.Fill(h, p.registration, 0)
				pt.Fill(v, p.registration, 0)
			}
		}
	})
	zone.Children(func() {
		ui.Column(c).Height(height-2*inset).Center().Gap(10).Background(bg).Border(1.5, p.strong).
			Transition(recolor(motionState)).Children(func() {
			if a.detecting {
				ui.Spinner(c)
				body(c, i18n.T("gui_detecting"))
				return
			}
			ui.Icon(c, iconFolder).FontSize(32)
			subheading(c, i18n.T("ui_drop_hint"))
		})
	})
}

func (a *app) foundGame(c *ui.Context) {
	ui.Column(c).Gap(20).Transition(fadeIn(8)).Children(func() {
		if !a.hasGame() {
			ui.Column(c).MaxWidth(560).Children(func() { a.extractorSelect(c) })
			return
		}
		sheet(c).Row().AlignItems(ui.Stretch).Gap(48).Padding(24, 28).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				heading(c, a.game.GameName).SingleLine().Margin(0, 0, 8, 0)
				pair(c, i18n.T("gui_row_engine"), string(a.game.Engine))
				pair(c, i18n.T("gui_row_data"), a.game.DataDir)
				if a.countKnown() {
					pair(c, i18n.T("ui_stat_files"), fmt.Sprint(a.game.FileCount))
				}
				if a.game.ProbableLang != "" {
					pair(c, i18n.T("gui_row_language"), langLabel(a.game.ProbableLang))
				}
			})
			ui.Column(c).Width(300).Shrink(0).Gap(20).Justify(ui.SpaceBetween).Children(func() {
				a.extractorSelect(c)
				ui.Row(c).Children(func() {
					button(c, i18n.T("ui_use_game"), buttonPrimary, nil).OnClick(func() {
						a.screen, a.err = screenConfigure, nil
					})
				})
			})
		})
	})
}

// countKnown é falso quando o extrator escolhido não é o detectado: a contagem de
// arquivos só vale para a engine que a detecção encontrou.
func (a *app) countKnown() bool { return a.game.Engine == a.detected.Engine }

func (a *app) gameInfo() string {
	if !a.countKnown() {
		return fmt.Sprintf("%s · %s", a.game.Engine, a.game.DataDir)
	}
	return i18n.T("tui_cfg_info", a.game.Engine, a.game.DataDir, a.game.FileCount)
}

func (a *app) extractorSelect(c *ui.Context) {
	labels := make([]string, len(extractorIDs))
	for i, id := range extractorIDs {
		labels[i] = i18n.T("extractor_" + cmp.Or(id, "auto"))
	}
	chosen := labels[slices.Index(extractorIDs, a.extractor)]
	ui.Column(c).Gap(6).Children(func() {
		label(c, i18n.T("ui_label_extractor"))
		if _, changed := selectBox(c, &chosen, labels, i18n.T("ui_label_extractor"), false); changed {
			a.setExtractor(extractorIDs[slices.Index(labels, chosen)])
		}
		muted(c, i18n.T("ui_extractor_hint"))
	})
}

func langLabel(code string) string {
	if slices.Contains(i18n.TranslationLanguages, code) {
		return fmt.Sprintf("%s (%s)", i18n.T("lang_"+code), code)
	}
	return code
}

func (a *app) langSelect(c *ui.Context, name string, code *string, codes []string) {
	// O detector reconhece idiomas fora da lista oferecida (ex.: zh, ko).
	if !slices.Contains(codes, *code) {
		codes = append([]string{*code}, codes...)
	}
	labels := make([]string, len(codes))
	for i, l := range codes {
		labels[i] = langLabel(l)
	}
	chosen := langLabel(*code)
	if labeledSelect(c, &chosen, labels, name) {
		*code = codes[slices.Index(labels, chosen)]
	}
}

func (a *app) configureScreen(c *ui.Context) {
	a.page(c, "configure").Children(func() {
		ui.Row(c).Grow(1).MinHeight(0).Gap(40).AlignItems(ui.Stretch).Children(func() {
			ui.Scroll(c).Grow(3).Basis(0).MinWidth(0).Children(func() {
				// Folga para o anel de foco, que a rolagem cortaria.
				ui.Column(c).Padding(0, 12, 8, 4).Gap(20).Children(func() { a.options(c) })
			})
			ui.Column(c).Grow(2).Basis(0).MinWidth(0).Padding(0, 4, 4, 0).Children(func() {
				sheet(c).Grow(1).MinHeight(0).Children(func() { a.estimatePanel(c) })
			})
		})
	})
	a.syncEstimate()
}

func (a *app) options(c *ui.Context) {
	ui.Column(c).Gap(4).Children(func() {
		display(c, a.game.GameName)
		mono(c, a.gameInfo()).TextColor(colors(c).muted)
	})
	rule(c)
	ui.Column(c).Children(func() {
		label(c, i18n.T("ui_label_service")).Margin(0, 0, 8, 0)
		segmented(c, &a.provider, i18n.T("ui_label_service"), "Google", "DeepL", "Ollama", i18n.T("tui_provider_memory"))
		muted(c, i18n.T(providerHints[a.provider])).Margin(8, 0, 0, 0)
		id := providerIDs[a.provider]
		unfold(c, 0, id != "", func() {
			ui.Column(c.Key(id)).Padding(16, 0, 4, 0).Gap(16).Transition(fadeIn(0)).Children(func() {
				switch id {
				case "google":
					toggle(c, &a.proxies, i18n.T("ui_use_proxies"), "")
				case "deepl":
					field(c, &a.apiKey, i18n.T("ui_label_deepl_key"), i18n.T("ui_deepl_key_placeholder")).Password()
				case "ollama":
					field(c.Key("model"), &a.ollamaModel, i18n.T("tui_ollama_model_label"), i18n.T("tui_ollama_model_help"))
					field(c.Key("host"), &a.ollamaHost, i18n.T("tui_ollama_host_label"), i18n.T("tui_ollama_host_help"))
				}
			})
		})
	})
	rule(c)
	ui.Row(c).Gap(16).Children(func() {
		a.langSelect(c, i18n.T("ui_label_source"), &a.source, i18n.TranslationLanguages)
		targets := slices.DeleteFunc(slices.Clone(i18n.TranslationLanguages), func(l string) bool { return l == "auto" })
		a.langSelect(c, i18n.T("ui_label_target"), &a.target, targets)
	})
	rule(c)
	toggle(c, &a.incremental, i18n.T("ui_only_changed"), "")

	for _, f := range a.schema() {
		value, set := a.fields[f.Key]
		if !set {
			value = f.Default
		}
		if f.Type == "bool" {
			on := value == "true"
			if toggle(c.Key(f.Key), &on, f.Label, f.Help).Changed() {
				a.fields[f.Key] = fmt.Sprint(on)
			}
			continue
		}
		if field(c.Key(f.Key), &value, f.Label, f.Help).Changed() {
			a.fields[f.Key] = value
		}
	}
}

func (a *app) estimatePanel(c *ui.Context) {
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		subheading(c, i18n.T("tui_est_title"))
		if a.estimating {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c)
				muted(c, i18n.T("tui_est_calc"))
			})
		}
	})
	ui.Scroll(c).Grow(1).Basis(0).MinHeight(0).Children(func() {
		switch e := a.estimate; {
		case a.estimateErr != nil:
			label(c, i18n.T("tui_est_fail"))
			notice(c, session.RunErrorText(a.estimateErr), noticeDanger)
		case e != nil:
			// A conta anterior continua à vista, apagada, até a nova chegar.
			opacity := float32(1)
			if a.estimating {
				opacity = 0.45
			}
			numbers := ui.Column(c)
			numbers.Opacity(numbers.AnimateTo("stale", opacity, ui.Animation{Duration: motionState, Ease: easeOut, NonMotion: true}))
			numbers.Gap(12).Children(func() { a.estimateNumbers(c, e) })
		}
	})
	a.errorLine(c, 16)
	ui.Column(c).Gap(8).Children(func() {
		button(c, i18n.T("ui_btn_translate"), buttonPrimary, iconPlay).Column().AlignItems(ui.Stretch).
			Disabled(a.noFiles()).OnClick(a.start)
		button(c, i18n.T("gui_back"), buttonGhost, nil).Column().AlignItems(ui.Stretch).OnClick(a.back)
	})
}

func (a *app) estimateNumbers(c *ui.Context, e *event.EstimateEvent) {
	if a.noFiles() {
		notice(c, i18n.T("ui_est_no_files"), noticeDanger)
	}
	cached := fraction(e.SegmentsCached, e.SegmentsTotal)
	number := moving(motionState)
	ui.Row(c).Gap(10).AlignItems(ui.End).Children(func() {
		display(c, fmt.Sprint(max(e.SegmentsTotal-e.SegmentsCached, 0))).
			ContentTransition(ui.ContentTransition{Numeric: true, Animation: &number})
		body(c, i18n.T("ui_est_to_translate")).Margin(0, 0, 6, 0)
	})
	bar(c, 14, cached, cached, colors(c).accent).Label(i18n.T("tui_est_title"))
	muted(c, i18n.T("ui_est_cache", e.SegmentsCached, e.SegmentsTotal, int(cached*100)))
	ui.Column(c).Children(func() {
		pair(c, i18n.T("ui_stat_files"), i18n.T("ui_files_of", e.FilesToProcess, e.FilesTotal))
		if e.EstimatedDuration > 0 {
			pair(c, i18n.T("ui_stat_time"), "~ "+e.EstimatedDuration.Round(time.Second).String())
		}
		pair(c, i18n.T("ui_stat_backup"), e.BackupPath)
	})
}

// pair é uma linha de ficha: rótulo à esquerda, valor à direita e régua embaixo.
func pair(c *ui.Context, name, value string) {
	p := colors(c)
	ui.Row(c).Gap(16).Padding(8, 0).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		muted(c, name).Shrink(0)
		body(c, value).Grow(1).Basis(0).MinWidth(0).TextAlign(ui.End).Selectable()
	})
}

func fraction(n, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(n) / float64(total)
}

func percent(share float64) string { return fmt.Sprintf("%d%%", int(share*100)) }

func (a *app) runScreen(c *ui.Context) {
	a.page(c, "run").Children(func() {
		if a.finished {
			a.result(c)
		} else {
			a.progress(c)
		}
		a.fileTable(c)
		if a.finished {
			a.resultActions(c)
		}
	})
	if dialog(c, &a.askCancel, i18n.T("ui_confirm_cancel"), i18n.T("gui_cancel_note"),
		dialogButton{i18n.T("gui_cancel_no"), buttonPlain}, dialogButton{i18n.T("gui_cancel_yes"), buttonDanger}) == 1 {
		a.cancelJob()
	}
}

func (a *app) progress(c *ui.Context) {
	p, s := colors(c), a.snapshot
	phase := a.phaseMsg
	if a.canceling {
		phase = i18n.T("gui_canceling")
	}
	ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
			display(c, i18n.T("tui_trans_title", s.GameName)).SingleLine()
			body(c, phase).TextColor(p.muted)
		})
		text, glyph := i18n.T("ui_btn_pause"), iconPause
		if a.paused {
			text, glyph = i18n.T("ui_btn_resume"), iconPlay
		}
		button(c.Key("pause"), text, buttonPlain, glyph).Disabled(!a.canPause()).OnClick(a.togglePause)
		button(c.Key("cancel"), i18n.T("ui_btn_cancel"), buttonDanger, nil).Disabled(a.canceling).OnClick(func() { a.askCancel = true })
	})
	ui.Column(c).Gap(8).Children(func() {
		fresh := p.accent
		if a.paused {
			fresh = p.border
		}
		if s.SegmentsTotal == 0 {
			ui.Progress(c.Key("preparing"), -1).Height(20).Radius(3).Background(p.raised).Border(1, p.strong).Label(i18n.T("ui_step_translate"))
		} else {
			bar(c.Key("bar"), 20, fraction(s.SegmentsCached, s.SegmentsTotal), fraction(s.SegmentsDone, s.SegmentsTotal), fresh).
				Label(i18n.T("ui_step_translate"))
		}
		ui.Row(c).Gap(20).AlignItems(ui.Center).Children(func() {
			body(c, i18n.T("gui_progress", s.SegmentsDone, s.SegmentsTotal, s.FilesDone, s.FilesTotal)).SingleLine()
			ui.Spacer(c)
			legend(c, p.text, i18n.T("gui_legend_memory", s.SegmentsCached))
			legend(c, fresh, i18n.T("gui_legend_new", s.SegmentsNew))
			legend(c, p.raised, i18n.T("gui_legend_left", max(s.SegmentsTotal-s.SegmentsDone, 0)))
		})
		unfold(c, 8, s.Throttled, func() { notice(c, i18n.T("job_throttled"), noticeDanger) })
		a.errorLine(c, 8)
	})
}

func legend(c *ui.Context, color ui.Color, text string) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Size(10, 10).Background(color).Border(1, colors(c).strong)
		muted(c, text).SingleLine()
	})
}

func (a *app) result(c *ui.Context) {
	p, s := colors(c), a.snapshot
	ink := logoInkDark
	if a.dark {
		ink = logoInkLight
	}
	ui.Row(c).Gap(20).AlignItems(ui.Center).Children(func() {
		switch {
		case a.runErr != nil:
		case a.registered:
			logo(c, 84, ink)
		default:
			a.registered = registeringLogo(c, 84, ink)
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
			if a.runErr != nil {
				display(c, i18n.T("tui_result_fail")).TextColor(p.danger)
				body(c, session.RunErrorText(a.runErr)).Selectable()
				return
			}
			display(c, i18n.T("tui_result_ok"))
			body(c, i18n.T("tui_result_done", s.GameName, s.Duration.Round(100*time.Millisecond))).TextColor(p.muted)
		})
	})
	complete, partial, failed := 0, 0, 0
	for _, f := range s.Files {
		switch f.Status {
		case event.StatusSuccess, event.StatusCached, event.StatusIgnore:
			complete++
		case event.StatusPartial:
			partial++
		case event.StatusError:
			failed++
		}
	}
	ui.Row(c).Shrink(0).BorderWidth(1.5, 0, 1, 0).BorderColor(p.strong).Padding(8, 0).
		Role(ui.RoleGroup).Label(i18n.T("gui_result_counts", complete, partial, failed)).Children(func() {
		total(c, complete, "gui_total_complete", p.text)
		total(c, partial, "gui_total_partial", p.danger)
		total(c, failed, "gui_total_error", p.danger)
		total(c, s.SegmentsNew, "gui_total_new", p.text)
	})
	ui.Column(c).Shrink(0).Children(func() {
		a.place(c, i18n.T("gui_row_game"), a.game.DataDir, i18n.T("ui_btn_open_game"))
		if s.BackupPath != "" {
			a.place(c, i18n.T("tui_where_backup"), s.BackupPath, i18n.T("gui_open_backup"))
		}
	})
	unfold(c, pageGap, partial > 0 && a.reviewable, func() { notice(c, i18n.T("gui_partial_note"), noticeDanger) })
	unfold(c, pageGap, a.writing || a.writeErr != nil || a.written > 0, func() { a.writeNotice(c) })
	a.errorLine(c, pageGap)
}

// total mostra n, com a cor do problema só quando há algum.
func total(c *ui.Context, n int, key string, color ui.Color) {
	p := colors(c)
	if n == 0 {
		color = p.muted
	}
	ui.Row(c).Grow(1).Basis(0).Gap(8).AlignItems(ui.End).Children(func() {
		heading(c, fmt.Sprint(n)).TextColor(color)
		muted(c, i18n.T(key)).SingleLine().Margin(0, 0, 4, 0)
	})
}

func (a *app) place(c *ui.Context, name, path, open string) {
	p := colors(c)
	ui.Row(c).Gap(16).Padding(4, 0).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		muted(c, name).Width(130).Shrink(0)
		mono(c, path).Grow(1).Basis(0).MinWidth(0).SingleLine().Selectable()
		button(c, open, buttonGhost, iconFolder).OnClick(func() { a.openInFileManager(path) })
	})
}

func (a *app) resultActions(c *ui.Context) {
	ui.Row(c).Gap(8).Shrink(0).Children(func() {
		if a.reviewable {
			button(c, i18n.T("ui_review_title"), buttonPrimary, nil).Disabled(a.writing).OnClick(a.openReview)
		}
		button(c, i18n.T("ui_btn_new_game"), buttonPlain, nil).Disabled(a.writing).OnClick(a.newGame)
		button(c, i18n.T("gui_back"), buttonGhost, nil).Disabled(a.writing).OnClick(a.back)
	})
}

func (a *app) fileTable(c *ui.Context) {
	files := a.snapshot.Files
	cols := []ui.TableColumn{
		{ID: "file", Title: i18n.T("ui_col_file")},
		{ID: "status", Title: i18n.T("ui_col_status"), Width: 130},
		{ID: "message", Title: i18n.T("ui_col_message")},
		{ID: "progress", Title: i18n.T("ui_col_progress"), Width: 210, Align: ui.End},
	}
	a.files.RowHeight = 40
	ui.Table(c, &a.files, cols, len(files), func(row, col int) {
		p, f := colors(c), files[row]
		switch col {
		case 0:
			mono(c, f.Path).SingleLine()
		case 1:
			statusTag(c, f.Status)
		case 2:
			muted(c, f.Message).SingleLine()
		case 3:
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				done := fraction(f.Done, f.Total)
				bar(c, 8, 0, done, p.accent).Width(100)
				mono(c, fmt.Sprintf("%d / %d", f.Done, f.Total)).SingleLine().Width(76).TextAlign(ui.End)
			})
		}
	}).Grow(1).MinHeight(0).Label(i18n.T("ui_files_in_progress"))
}

func statusTag(c *ui.Context, status event.StatusType) {
	p := colors(c)
	bg, fg, solid := ui.Transparent, p.muted, false
	switch status {
	case event.StatusProcessing:
		fg = p.text
	case event.StatusSuccess, event.StatusCached:
		bg, fg, solid = p.wash, p.success, true
	case event.StatusPartial:
		bg, fg = p.dangerWash, p.danger
	case event.StatusError:
		bg, fg, solid = p.dangerWash, p.danger, true
	}
	tag(c, i18n.T("gui_status_"+string(status)), bg, fg, solid)
}

// tag tem indicador cheio ou vazado para o estado não depender só da cor.
func tag(c *ui.Context, text string, bg, fg ui.Color, solid bool) {
	dot := ui.Transparent
	if solid {
		dot = fg
	}
	ui.Row(c).Height(24).Shrink(0).Padding(0, 8).Gap(6).Radius(4).AlignItems(ui.Center).
		Background(bg).Transition(recolor(motionState)).Children(func() {
		ui.Box(c).Size(7, 7).Shrink(0).Radius(4).Background(dot).Border(1.5, fg).Transition(recolor(motionState))
		tint(styled(c, text, 12, 16).FontWeight(700).SingleLine(), fg, motionState)
	})
}
