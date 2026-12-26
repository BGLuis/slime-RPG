package native

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/BGLuis/slime-rpg/pkg/ui/theme"
	"github.com/charmbracelet/lipgloss"
	"github.com/egoist/mygo/ui"
)

var slimeTheme = newTheme()

func newTheme() *ui.Theme {
	hex := func(c lipgloss.Color) ui.Color { return ui.Hex(string(c)) }
	t := ui.DarkTheme()
	t.Background = hex(theme.BgBase)
	t.Surface, t.SurfaceHover = hex(theme.BgSurface), hex(theme.BgRaised)
	t.Border = hex(theme.BorderDefault)
	t.Text, t.TextMuted = hex(theme.TextPrimary), hex(theme.TextMuted)
	t.Accent, t.AccentHover, t.AccentPressed = hex(theme.AccentSlime), hex(theme.AccentSlimeHover), hex(theme.AccentSlime)
	t.AccentText, t.Focus = hex(theme.TextOnAccent), hex(theme.BorderFocus)
	t.Danger, t.Warning, t.Success = hex(theme.StatusError), hex(theme.StatusWarning), hex(theme.StatusSuccess)
	return t
}

func (a *app) view(c *ui.Context) {
	c.SetTheme(slimeTheme)
	t := c.Theme()
	// Da janela, e não de root: um seletor aberto recebe o Esc antes e só se fecha.
	c.OnShortcut(0, ui.KeyEscape, a.back)
	root := ui.Column(c).Fill().Background(t.Background)
	root.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
		if a.screen == screenConfigure {
			a.start()
		}
	})
	root.Children(func() {
		a.header(c)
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
}

func (a *app) header(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(14, 24).Gap(20).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, "Slime").Bold().FontSize(18).TextColor(t.Accent)
		for i, key := range []string{"ui_step_game", "ui_step_configure", "ui_step_translate"} {
			step := ui.Text(c, i18n.T(key)).TextColor(t.TextMuted)
			if screen(i) == min(a.screen, screenRun) {
				step.TextColor(t.Text).Bold()
			}
		}
		ui.Spacer(c)
		names := make([]string, len(i18n.Supported))
		for i, l := range i18n.Supported {
			names[i] = i18n.Names[l]
		}
		chosen := i18n.Names[i18n.Current()]
		if ui.Select(c, &chosen, names).Label(i18n.T("ui_label_language")).Width(140).Changed() {
			a.setLanguage(i18n.Supported[slices.Index(names, chosen)])
		}
	})
}

func card(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Column(c).Padding(20).Gap(12).Radius(10).Background(t.Surface).Border(1, t.Border)
}

func muted(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).TextColor(c.Theme().TextMuted)
}

func (a *app) errorLine(c *ui.Context) {
	if msg := a.errMsg(); msg != "" {
		ui.Text(c, msg).TextColor(c.Theme().Danger).Selectable()
	}
}

func (a *app) gameScreen(c *ui.Context) {
	t := c.Theme()
	page := ui.Column(c.Key("game")).Grow(1).Padding(24).Gap(16)
	if files := page.DroppedFiles(); len(files) > 0 {
		a.openGame(files[0])
	}
	if page.FileDragOver() {
		page.Border(2, t.Accent)
	}
	page.Children(func() {
		ui.Text(c, i18n.T("ui_which_game")).FontSize(24).Bold()
		muted(c, i18n.T("gui_open_sub"))
		ui.Row(c).Gap(8).Children(func() {
			input := ui.TextInput(c, &a.pathInput).Grow(1).
				Label(i18n.T("gui_path_placeholder")).Placeholder(i18n.T("gui_path_placeholder"))
			if input.Submitted() {
				a.openGame(a.pathInput)
			}
			ui.Button(c, i18n.T("gui_open_path")).OnClick(func() { a.openGame(a.pathInput) })
			ui.Button(c, i18n.T("ui_browse_folders")).OnClick(a.browse)
		})
		muted(c, i18n.T("ui_drop_hint"))
		if a.detected != nil && !a.detecting {
			a.extractorSelect(c)
		}
		a.errorLine(c)
		switch {
		case a.detecting:
			ui.Row(c).Gap(8).Children(func() {
				ui.Spinner(c)
				muted(c, i18n.T("gui_detecting"))
			})
		case a.hasGame():
			card(c).Children(func() {
				ui.Text(c, a.game.GameName).FontSize(18).Bold()
				muted(c, a.gameInfo())
				ui.Row(c).Children(func() {
					ui.PrimaryButton(c, i18n.T("ui_use_game")).OnClick(func() {
						a.screen, a.err = screenConfigure, nil
					})
				})
			})
		}
	})
}

// gameInfo omite a contagem de arquivos quando o extrator escolhido não é o
// detectado: ela só vale para a engine que a detecção encontrou.
func (a *app) gameInfo() string {
	if a.game.Engine != a.detected.Engine {
		return fmt.Sprintf("%s · %s", a.game.Engine, a.game.DataDir)
	}
	return i18n.T("tui_cfg_info", a.game.Engine, a.game.DataDir, a.game.FileCount)
}

func (a *app) extractorSelect(c *ui.Context) {
	labels := make([]string, len(extractorIDs))
	for i, id := range extractorIDs {
		labels[i] = i18n.T("extractor_" + cmp.Or(id, "auto"))
	}
	ui.Column(c).Gap(6).Children(func() {
		muted(c, i18n.T("ui_label_extractor"))
		ui.Row(c).Children(func() {
			chosen := labels[slices.Index(extractorIDs, a.extractor)]
			if ui.Select(c, &chosen, labels).Label(i18n.T("ui_label_extractor")).Width(360).Changed() {
				a.setExtractor(extractorIDs[slices.Index(labels, chosen)])
			}
		})
		muted(c, i18n.T("ui_extractor_hint")).FontSize(12)
	})
}

func langLabel(code string) string {
	if slices.Contains(i18n.TranslationLanguages, code) {
		return fmt.Sprintf("%s (%s)", i18n.T("lang_"+code), code)
	}
	return code
}

func (a *app) langSelect(c *ui.Context, label string, code *string, codes []string) {
	// O detector reconhece idiomas fora da lista oferecida (ex.: zh, ko).
	if !slices.Contains(codes, *code) {
		codes = append([]string{*code}, codes...)
	}
	labels := make([]string, len(codes))
	for i, l := range codes {
		labels[i] = langLabel(l)
	}
	ui.Column(c).Grow(1).Basis(0).Gap(6).Children(func() {
		muted(c, label)
		chosen := langLabel(*code)
		if ui.Select(c, &chosen, labels).Label(label).Changed() {
			*code = codes[slices.Index(labels, chosen)]
		}
	})
}

func (a *app) field(c *ui.Context, value *string, label, help string) ui.Element {
	var input ui.Element
	ui.Column(c).Gap(6).Children(func() {
		muted(c, label)
		input = ui.TextInput(c, value).Label(label)
		if help != "" {
			muted(c, help).FontSize(12)
		}
	})
	return input
}

func (a *app) configureScreen(c *ui.Context) {
	ui.Row(c.Key("configure")).Grow(1).MinHeight(0).Padding(24).Gap(16).AlignItems(ui.Stretch).Children(func() {
		ui.Scroll(c).Grow(3).Basis(0).MinWidth(0).Children(func() {
			card(c).Children(func() { a.options(c) })
		})
		card(c).Grow(2).Basis(0).MinWidth(0).Children(func() { a.estimatePanel(c) })
	})
	a.syncEstimate()
}

func (a *app) options(c *ui.Context) {
	ui.Text(c, a.game.GameName).FontSize(20).Bold()
	muted(c, a.gameInfo())

	ui.Segmented(c, &a.provider, "Google", "DeepL", "Ollama", i18n.T("tui_provider_memory")).Label(i18n.T("ui_label_service"))
	muted(c, i18n.T(providerHints[a.provider])).FontSize(12)
	switch providerIDs[a.provider] {
	case "google":
		ui.Checkbox(c.Key("proxies"), &a.proxies, i18n.T("ui_use_proxies"))
	case "deepl":
		a.field(c.Key("deepl"), &a.apiKey, i18n.T("ui_label_deepl_key"), i18n.T("ui_deepl_key_placeholder")).Password()
	case "ollama":
		a.field(c.Key("model"), &a.ollamaModel, i18n.T("tui_ollama_model_label"), i18n.T("tui_ollama_model_help"))
		a.field(c.Key("host"), &a.ollamaHost, i18n.T("tui_ollama_host_label"), i18n.T("tui_ollama_host_help"))
	}

	ui.Row(c).Gap(12).Children(func() {
		a.langSelect(c, i18n.T("ui_label_source"), &a.source, i18n.TranslationLanguages)
		targets := slices.DeleteFunc(slices.Clone(i18n.TranslationLanguages), func(l string) bool { return l == "auto" })
		a.langSelect(c, i18n.T("ui_label_target"), &a.target, targets)
	})
	ui.Checkbox(c, &a.incremental, i18n.T("ui_only_changed"))

	for _, f := range a.schema() {
		value, set := a.fields[f.Key]
		if !set {
			value = f.Default
		}
		if f.Type == "bool" {
			on := value == "true"
			if ui.Checkbox(c.Key(f.Key), &on, f.Label).Changed() {
				a.fields[f.Key] = fmt.Sprint(on)
			}
			muted(c, f.Help).FontSize(12)
			continue
		}
		if a.field(c.Key(f.Key), &value, f.Label, f.Help).Changed() {
			a.fields[f.Key] = value
		}
	}
}

func (a *app) estimatePanel(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, i18n.T("tui_est_title")).FontSize(16).Bold()
	switch e := a.estimate; {
	case a.estimating:
		ui.Row(c).Gap(8).Children(func() {
			ui.Spinner(c)
			muted(c, i18n.T("tui_est_calc"))
		})
	case a.estimateErr != nil:
		ui.Text(c, i18n.T("tui_est_fail")).TextColor(t.Danger)
		ui.Text(c, session.RunErrorText(a.estimateErr)).Selectable()
	case e != nil:
		cached := fraction(e.SegmentsCached, e.SegmentsTotal)
		ui.Text(c, fmt.Sprint(max(e.SegmentsTotal-e.SegmentsCached, 0))).FontSize(36).Bold().TextColor(t.Accent)
		muted(c, i18n.T("ui_est_to_translate"))
		ui.Progress(c, cached).Label(i18n.T("tui_est_title"))
		muted(c, i18n.T("ui_est_cache", e.SegmentsCached, e.SegmentsTotal, int(cached*100)))
		pair(c, i18n.T("ui_stat_files"), i18n.T("ui_files_of", e.FilesToProcess, e.FilesTotal))
		if e.EstimatedDuration > 0 {
			pair(c, i18n.T("ui_stat_time"), "~ "+e.EstimatedDuration.Round(time.Second).String())
		}
		if a.noFiles() {
			ui.Text(c, i18n.T("ui_est_no_files")).TextColor(t.Warning)
		}
		pair(c, i18n.T("ui_stat_backup"), e.BackupPath)
	}
	ui.Spacer(c)
	a.errorLine(c)
	ui.PrimaryButton(c, i18n.T("ui_btn_translate")).Disabled(a.noFiles()).OnClick(a.start)
	ui.Button(c, i18n.T("gui_back")).OnClick(a.back)
}

func pair(c *ui.Context, label, value string) {
	ui.Column(c).Gap(2).Children(func() {
		muted(c, label).FontSize(12)
		ui.Text(c, value).Selectable()
	})
}

func fraction(n, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(n) / float64(total)
}

func (a *app) runScreen(c *ui.Context) {
	ui.Column(c.Key("run")).Grow(1).MinHeight(0).Padding(24).Gap(16).Children(func() {
		card(c).Children(func() {
			if a.finished {
				a.result(c)
			} else {
				a.progress(c)
			}
			a.errorLine(c)
		})
		a.fileTable(c)
	})
	if ui.AlertDialog(c, &a.askCancel, i18n.T("ui_btn_cancel"), i18n.T("ui_confirm_cancel"),
		i18n.T("gui_cancel_no"), i18n.T("gui_cancel_yes")) == 1 {
		a.cancelJob()
	}
}

func (a *app) progress(c *ui.Context) {
	s := a.snapshot
	ui.Text(c, i18n.T("tui_trans_title", s.GameName)).FontSize(20).Bold()
	phase := a.phaseMsg
	if a.canceling {
		phase = i18n.T("gui_canceling")
	}
	muted(c, phase)
	value := fraction(s.SegmentsDone, s.SegmentsTotal)
	if s.SegmentsTotal == 0 {
		value = -1
	}
	ui.Progress(c, value).Label(i18n.T("ui_step_translate"))
	ui.Text(c, i18n.T("tui_trans_progress", s.SegmentsDone, s.SegmentsTotal, s.SegmentsCached, s.SegmentsNew, s.FilesDone, s.FilesTotal))
	if a.throttleMsg != "" {
		ui.Text(c, a.throttleMsg).TextColor(c.Theme().Warning)
	}
	ui.Row(c).Gap(8).Children(func() {
		label := i18n.T("ui_btn_pause")
		if a.paused {
			label = i18n.T("ui_btn_resume")
		}
		ui.Button(c.Key("pause"), label).Disabled(!a.canPause()).OnClick(a.togglePause)
		ui.Button(c.Key("cancel"), i18n.T("ui_btn_cancel")).Disabled(a.canceling).OnClick(func() { a.askCancel = true })
	})
}

func (a *app) result(c *ui.Context) {
	t, s := c.Theme(), a.snapshot
	if a.runErr != nil {
		ui.Text(c, i18n.T("tui_result_fail")).FontSize(20).Bold().TextColor(t.Danger)
		ui.Text(c, session.RunErrorText(a.runErr)).Selectable()
	} else {
		ui.Text(c, i18n.T("tui_result_ok")).FontSize(20).Bold().TextColor(t.Success)
		muted(c, i18n.T("tui_result_done", s.GameName, s.Duration.Round(100*time.Millisecond)))
	}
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
	ui.Text(c, i18n.T("gui_result_counts", complete, partial, failed))
	if s.BackupPath != "" {
		pair(c, i18n.T("tui_where_backup"), s.BackupPath)
	}
	a.writeNotice(c)
	ui.Row(c).Gap(8).Children(func() {
		ui.PrimaryButton(c, i18n.T("ui_btn_open_game")).OnClick(func() { a.openInFileManager(a.game.DataDir) })
		if s.BackupPath != "" {
			ui.Button(c, i18n.T("gui_open_backup")).OnClick(func() { a.openInFileManager(s.BackupPath) })
		}
		if a.reviewable {
			ui.Button(c, i18n.T("ui_review_title")).Disabled(a.writing).OnClick(a.openReview)
		}
		ui.Button(c, i18n.T("gui_back")).Disabled(a.writing).OnClick(a.back)
		ui.Button(c, i18n.T("ui_btn_new_game")).Disabled(a.writing).OnClick(a.newGame)
	})
}

func (a *app) fileTable(c *ui.Context) {
	t, files := c.Theme(), a.snapshot.Files
	cols := []ui.TableColumn{
		{ID: "file", Title: i18n.T("ui_col_file")},
		{ID: "status", Title: i18n.T("ui_col_status"), Width: 120},
		{ID: "message", Title: i18n.T("ui_col_message")},
		{ID: "progress", Title: i18n.T("ui_col_progress"), Width: 110, Align: ui.End},
	}
	ui.Table(c, &a.files, cols, len(files), func(row, col int) {
		f := files[row]
		switch col {
		case 0:
			ui.Text(c, f.Path).SingleLine()
		case 1:
			status := ui.Text(c, i18n.T("gui_status_"+string(f.Status))).SingleLine()
			switch f.Status {
			case event.StatusSuccess, event.StatusCached:
				status.TextColor(t.Success)
			case event.StatusPartial:
				status.TextColor(t.Warning)
			case event.StatusError:
				status.TextColor(t.Danger)
			default:
				status.TextColor(t.TextMuted)
			}
		case 2:
			muted(c, f.Message).SingleLine()
		case 3:
			ui.Text(c, fmt.Sprintf("%d / %d", f.Done, f.Total)).SingleLine()
		}
	}).Grow(1).MinHeight(0).Label(i18n.T("ui_files_in_progress"))
}
