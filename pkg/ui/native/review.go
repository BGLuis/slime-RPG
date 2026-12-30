package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/egoist/mygo/ui"
)

var reviewFilters = []string{"all", "partial"}

// reviewState é o estado da tela de revisão, refeito a cada abertura.
type reviewState struct {
	filter  int
	items   []job.ReviewItem
	current int    // linha do texto que está no editor
	draft   string // texto do editor
	list    ui.ListState
	saved   bool
	err     error

	// Saída suspensa por um texto recusado: then roda se o usuário o descartar.
	askDiscard bool
	then       func()
}

func (a *app) openReview() {
	if a.writing || !a.reviewable {
		return
	}
	a.review = reviewState{}
	if len(a.job.SegmentsForReviewFiltered("partial")) > 0 {
		a.review.filter = 1
	}
	a.loadReview("")
	a.screen, a.err = screenReview, nil
}

// loadReview relê os textos do filtro e abre o texto id, ou o primeiro se ele não
// está no filtro.
func (a *app) loadReview(id string) {
	r := &a.review
	r.items = a.job.SegmentsForReviewFiltered(reviewFilters[r.filter])
	a.editRow(max(slices.IndexFunc(r.items, func(it job.ReviewItem) bool { return it.ID == id }), 0))
}

func (a *app) editRow(i int) {
	r := &a.review
	r.current, r.draft = i, ""
	if i < len(r.items) {
		r.draft = r.items[i].Target
		r.list.ScrollIntoView(i)
	}
}

func (a *app) edited() bool {
	r := &a.review
	return a.screen == screenReview && len(r.items) > 0 && r.draft != r.items[r.current].Target
}

// correct salva o texto do editor na memória; ele vai para o jogo quando a revisão
// fecha.
func (a *app) correct(locked bool) bool {
	r := &a.review
	if !locked && !a.edited() {
		return true
	}
	r.saved = false
	if r.err = a.job.ApplyCorrection(r.items[r.current].ID, r.draft, locked); r.err != nil {
		return false
	}
	a.unwritten, r.saved = true, true
	a.refreshReview()
	return true
}

// refreshReview atualiza os textos da lista, pois uma correção pode mudar também as
// outras ocorrências do texto. Quem deixou de ser parcial só sai na troca de filtro:
// antes disso a lista se moveria sob o segundo clique de um clique duplo.
func (a *app) refreshReview() {
	r := &a.review
	now := make(map[string]job.ReviewItem)
	for _, it := range a.job.SegmentsForReviewFiltered("all") {
		now[it.ID] = it
	}
	for i, it := range r.items {
		r.items[i] = now[it.ID]
	}
	r.draft = r.items[r.current].Target
}

// leaveText salva a edição em aberto e segue com then. Um texto recusado fica no
// editor, e o usuário decide se o descarta.
func (a *app) leaveText(then func()) {
	r := &a.review
	r.saved, r.err = false, nil
	if a.edited() && !a.correct(false) {
		r.askDiscard, r.then = true, then
		return
	}
	then()
}

func (a *app) discardText() {
	r := &a.review
	then := r.then
	r.then, r.err = nil, nil
	a.editRow(r.current)
	then()
}

func (a *app) chooseRow(i int) {
	a.leaveText(func() { a.editRow(i) })
}

func (a *app) chooseFilter(filter int) {
	a.leaveText(func() {
		r, id := &a.review, ""
		if len(r.items) > 0 {
			id = r.items[r.current].ID
		}
		r.filter = filter
		a.loadReview(id)
	})
}

func (a *app) closeReview() {
	a.leaveText(func() {
		a.screen, a.err = screenRun, nil
		a.review = reviewState{}
		a.writeCorrections()
	})
}

// writeCorrections leva ao jogo, em segundo plano, o que a revisão corrigiu.
func (a *app) writeCorrections() {
	if !a.unwritten {
		return
	}
	j, done := a.job, make(chan error, 1)
	a.unwritten, a.writing, a.written, a.writeErr, a.writeDone = false, true, 0, nil, done
	go func() {
		n, err := j.WriteCorrections(context.Background())
		done <- err
		close(done)
		a.post(func() {
			a.writing, a.written, a.writeErr, a.writeDone = false, n, err, nil
			// Fechar a revisão de novo tenta outra vez o que ficou pendente no job. Uma
			// correção recusada ou desfeita pela verificação não fica.
			a.unwritten = err != nil
			a.snapshot = j.Snapshot()
		})
	}()
}

// canClose diz se a janela pode fechar já. Ela só fica aberta para perguntar
// sobre um texto que a memória ou o jogo recusou.
func (a *app) canClose() bool {
	closing := false
	a.leaveText(func() { closing = true })
	if !closing {
		a.review.then = a.closeWindow
	}
	return closing
}

// finishCorrections espera a gravação em curso e leva ao jogo o que ainda falta.
func (a *app) finishCorrections() {
	var problems []string
	report := func(err error) {
		for _, line := range strings.Split(reviewErrorText(err), "\n") {
			if !slices.Contains(problems, line) {
				problems = append(problems, line)
			}
		}
	}
	if a.writeDone != nil {
		// O que ficou pendente é tentado e informado pela gravação abaixo.
		for _, err := range job.SettledProblems(<-a.writeDone) {
			report(err)
		}
	}
	if a.edited() && !a.correct(false) {
		report(a.review.err)
	}
	if _, err := a.job.WriteCorrections(context.Background()); err != nil {
		report(err)
	}
	if len(problems) > 0 {
		// A janela já fechou: o terminal é o único lugar que resta para o aviso.
		fmt.Fprintln(os.Stderr, i18n.T("tui_review_write_fail", strings.Join(problems, "\n")))
	}
}

func (a *app) reviewScreen(c *ui.Context) {
	p, r := colors(c), &a.review
	a.page(c, "review").Children(func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
				display(c, i18n.T("ui_review_title")).SingleLine()
				body(c, i18n.T("tui_review_sub")).TextColor(p.muted)
			})
			filter := r.filter
			ui.Box(c).Width(200).Shrink(0).Children(func() {
				segmented(c, &filter, i18n.T("ui_review_filter"), i18n.T("tui_filter_all"), i18n.T("tui_filter_partial")).
					OnChange(func() { a.chooseFilter(filter) })
			})
			button(c, i18n.T("gui_back"), buttonPlain, nil).OnClick(a.closeReview)
		})
		a.errorLine(c, pageGap)
		if len(r.items) == 0 {
			body(c, i18n.T("tui_review_empty"))
			a.reviewNotice(c, pageGap)
			return
		}
		ui.Row(c).Grow(1).MinHeight(0).Gap(24).AlignItems(ui.Stretch).Children(func() {
			a.reviewList(c)
			ui.Column(c).Grow(2).Basis(0).MinWidth(0).Padding(0, 4, 4, 0).Children(func() {
				sheet(c).Grow(1).MinHeight(0).Padding(20).Gap(10).Children(func() { a.reviewEditor(c) })
			})
		})
	})
	reason := ""
	if r.err != nil {
		reason = reviewErrorText(r.err)
	}
	if dialog(c, &r.askDiscard, i18n.T("ui_review_refused"), reason,
		dialogButton{i18n.T("ui_review_keep"), buttonPlain}, dialogButton{i18n.T("ui_review_discard"), buttonDanger}) == 1 {
		a.discardText()
	}
}

func (a *app) reviewList(c *ui.Context) {
	p, r := colors(c), &a.review
	selected := r.current
	r.list.Selected = &selected
	r.list.SelectionColor, r.list.SelectionTextColor = p.wash, p.text
	list := ui.List(c, &r.list, len(r.items), func(row int) {
		it := r.items[row]
		source, target := oneLine(it.Source), oneLine(it.Target)
		ui.Row(c).Height(56).Padding(0, 12).Gap(12).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				label(c, source).SingleLine()
				if target != source {
					muted(c, target).SingleLine()
				}
			})
			if it.Status == "partial" {
				tag(c, i18n.T("tui_tag_partial"), p.dangerWash, p.danger, false)
			}
			mono(c, it.File).SingleLine().TextColor(p.muted).MaxWidth(160)
		})
	})
	list.Grow(3).Basis(0).MinWidth(0).MinHeight(0).BorderWidth(1.5, 0, 0, 0).BorderColor(p.strong).
		Label(i18n.T("ui_review_title")).OnChange(func() { a.chooseRow(selected) })
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (a *app) reviewEditor(c *ui.Context) {
	p, r := colors(c), &a.review
	it := r.items[r.current]
	mono(c, fmt.Sprintf("%d / %d · %s", r.current+1, len(r.items), it.File)).TextColor(p.muted)
	target := i18n.T("ui_review_target")
	label(c, i18n.T("ui_review_source"))
	ui.Scroll(c.Key("source" + it.ID)).Grow(1).Basis(0).MinHeight(0).Children(func() {
		body(c, it.Source).Selectable()
	})
	label(c, target)
	area := dressInput(c, ui.TextArea(c.Key("target"+it.ID), &r.draft)).
		Label(target).Grow(1).Basis(0).MinHeight(0).Invalid(r.err != nil)
	if area.Changed() {
		r.saved, r.err = false, nil
	}
	a.reviewNotice(c, 10)
	muted(c, i18n.T("ui_review_autosave"))
	ui.Row(c).Gap(8).Children(func() {
		button(c, i18n.T("ui_btn_save"), buttonPrimary, nil).OnClick(func() { a.correct(false) })
		button(c, i18n.T("ui_btn_lock"), buttonPlain, nil).OnClick(func() { a.correct(true) })
	})
}

func (a *app) reviewNotice(c *ui.Context, gap float32) {
	r := &a.review
	unfold(c, gap, r.err != nil || r.saved, func() {
		switch {
		case r.err != nil:
			notice(c.Key("refused"), reviewErrorText(r.err), noticeDanger).Transition(fadeIn(4))
		case r.saved:
			notice(c.Key("saved"), i18n.T("tui_review_saved"), noticeSuccess).Transition(fadeIn(4))
		}
	})
}

// writeNotice mostra, no resultado, a gravação das correções da revisão.
func (a *app) writeNotice(c *ui.Context) {
	switch {
	case a.writing:
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c)
			body(c, i18n.T("tui_review_writing"))
		})
	case a.writeErr != nil:
		// Uma linha por arquivo: sem limite, empurraria os botões para fora da janela.
		ui.Scroll(c).MaxHeight(120).Children(func() {
			notice(c, i18n.T("tui_review_write_fail", reviewErrorText(a.writeErr)), noticeDanger)
		})
	case a.written > 0:
		notice(c, i18n.T("tui_review_written", a.written), noticeSuccess)
	}
}

// reviewErrorText explica por que uma correção não foi salva ou não chegou ao jogo.
func reviewErrorText(err error) string {
	if errors.Is(err, job.ErrNeedsFullRun) {
		return i18n.T("ui_review_full_run", i18n.T("ui_only_changed"))
	}
	return err.Error()
}
