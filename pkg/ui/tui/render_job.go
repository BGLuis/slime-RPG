package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
	"github.com/BGLuis/slime-rpg/pkg/ui/theme"
	tea "github.com/charmbracelet/bubbletea"
)

const maxFileRows = 8

func (m *Model) updateTranslating(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "p":
		m.togglePause()
	case "c":
		if m.cancel != nil {
			m.cancel()
		}
		if m.job != nil {
			m.job.Cancel()
		}
	}
	return m, nil
}

func (m *Model) renderTranslating() string {
	snap := m.snapshot
	w := m.contentWidth() - len(indent) - 1
	phase := string(snap.Phase)
	if m.paused {
		phase = i18n.T("tui_trans_paused", phase)
	} else if m.phaseMsg != "" {
		phase += " · " + truncate(m.phaseMsg, max(12, w-20))
	}
	mode := fmt.Sprintf("%s · %s → %s", m.providers[m.selectedProvider], snap.SourceLang, snap.TargetLang)
	lines := []string{
		theme.StyleHeader.Render(i18n.T("tui_trans_title", snap.GameName)) + "   " + mode,
		"  " + i18n.T("tui_trans_phase", phase),
		"",
	}

	pct := 0.0
	if snap.SegmentsTotal > 0 {
		pct = float64(snap.SegmentsDone) / float64(snap.SegmentsTotal)
	}
	progress := i18n.T("tui_trans_progress",
		snap.SegmentsDone, snap.SegmentsTotal, snap.SegmentsCached, snap.SegmentsNew, snap.FilesDone, snap.FilesTotal)
	lines = append(lines, theme.RenderProgressBar(pct, min(70, w-6))+fmt.Sprintf("  %d%%", int(pct*100)))
	lines = append(append(lines, wrapJoin(strings.Split(progress, " · "), " · ", w)...), "")
	if m.throttleMsg != "" {
		lines = append(lines, theme.StyleTagWarning.Render(theme.SymWarning+" "+truncate(m.throttleMsg, w-4)), "")
	}

	// Colunas: caminho | status | mensagem | feitos/total; a mensagem some em telas estreitas.
	inner := w - 4
	const statusW, countW = 11, 13
	pathW := inner - statusW - countW - 2
	msgW := 0
	if inner >= 70 {
		msgW = pathW * 2 / 5
		pathW -= msgW + 1
	}
	var rows []string
	files := orderedFiles(snap.Files)
	for i, f := range files {
		if i == maxFileRows {
			rows = append(rows, "+ "+i18n.T("tui_trans_more", len(files)-maxFileRows))
			break
		}
		row := fit(tail(f.Path, pathW), pathW) + " " + fit(string(f.Status), statusW-1) + " "
		if msgW > 0 {
			row += fit(f.Message, msgW) + " "
		}
		rows = append(rows, row+fmt.Sprintf("%*s", countW, fmt.Sprintf("%d/%d", f.Done, f.Total)))
	}
	lines = append(lines, box(i18n.T("tui_trans_files", len(snap.Files)), rows, w)...)
	return indentLines(lines)
}

// orderedFiles põe os arquivos em andamento, com problema ou recém-processados à frente dos demais.
func orderedFiles(files []job.FileProgress) []job.FileProgress {
	rank := func(st event.StatusType) int {
		switch st {
		case event.StatusProcessing:
			return 0
		case event.StatusError, event.StatusPartial:
			return 1
		case event.StatusSuccess, event.StatusCached:
			return 2
		case event.StatusWaiting:
			return 3
		}
		return 4
	}
	out := make([]job.FileProgress, 0, len(files))
	for r := 0; r <= 4; r++ {
		for _, f := range files {
			if rank(f.Status) == r {
				out = append(out, f)
			}
		}
	}
	return out
}

func (m *Model) updateResult(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// As duas teclas mexem nos arquivos do jogo que a gravação está trocando.
	if k := msg.String(); m.writing > 0 && (k == "n" || k == "v") {
		m.statusMsg = i18n.T("tui_review_writing")
		return m, nil
	}
	if k := msg.String(); m.cancelCheck != nil {
		// Outro jogo e a revisão mexem nos arquivos que a verificação ainda pode
		// estar trocando: só abrem depois que ela os devolve ao lugar.
		if k == "n" || k == "r" {
			m.cancelCheck()
			m.afterCheck = &msg
			m.statusMsg = i18n.T("tui_check_stopping")
		}
		return m, nil
	}
	switch msg.String() {
	case "n":
		m.stopJob()
		m.job, m.finished, m.runErr, m.statusMsg = nil, false, nil, ""
		m.view = ViewOpenGame
	case "r":
		if m.job != nil && m.finished {
			m.selectedSegmentIdx = 0
			m.selectedFilter = 0
			if len(m.job.SegmentsForReviewFiltered("partial")) > 0 {
				m.selectedFilter = 1
			}
			m.loadReview()
			m.view = ViewReviewing
		}
	case "v":
		if m.job != nil && m.finished {
			return m, m.startCheck()
		}
	}
	return m, nil
}

// renderResult recebe em room as linhas que cabem no corpo da tela.
func (m *Model) renderResult(room int) string {
	snap := m.snapshot
	w := m.contentWidth() - len(indent) - 1
	title := i18n.T("tui_result_ok")
	if m.runErr != nil {
		title = i18n.T("tui_result_fail")
	}
	lines := []string{theme.StyleHeader.Render(title)}
	if m.runErr != nil {
		mark := theme.SymCross + " "
		for _, l := range wrapJoin(strings.Fields(session.RunErrorText(m.runErr)), " ", w-4) {
			lines = append(lines, theme.StyleTagError.Render(mark+truncate(l, w-4)))
			mark = "  "
		}
	} else {
		lines = append(lines, i18n.T("tui_result_done", snap.GameName, snap.Duration.Round(10_000_000)))
	}
	lines = append(lines, "")

	counts := map[event.StatusType]int{}
	for _, f := range snap.Files {
		counts[f.Status]++
	}
	// A linha de contagens é longa; quebra nos grupos "● n rótulo" em vez de cortar.
	summary := strings.TrimSpace(i18n.T("tui_result_counts",
		theme.SymBullet, counts[event.StatusSuccess]+counts[event.StatusCached],
		theme.SymBullet, counts[event.StatusPartial],
		theme.SymBullet, counts[event.StatusError],
		theme.SymBullet, snap.SegmentsNew,
		theme.SymBullet, snap.SegmentsCached))
	lines = append(append(lines, wrapJoin(strings.Split(summary, "   "), "   ", w)...), "")

	listed := 0
	extraIssues := 0
	maxResultRows := max(maxFileRows, min(16, m.height-16))
	issues := slices.DeleteFunc(slices.Clone(snap.Files), func(f job.FileProgress) bool {
		return f.Status != event.StatusError && f.Status != event.StatusPartial && f.Outcome == ""
	})
	const below = 8 // linha em branco, caixa dos caminhos (5), linha em branco e código de saída
	noticed := slices.ContainsFunc(issues, func(f job.FileProgress) bool { return f.Outcome != "" })
	if noticed {
		maxResultRows = room - len(lines) - below
	}
	for _, f := range issues {
		tag := theme.StyleTagWarning.Render(theme.SymWarning + " " + i18n.T("tui_tag_notice"))
		switch f.Status {
		case event.StatusPartial:
			tag = theme.StyleTagWarning.Render(theme.SymWarning + " " + i18n.T("tui_tag_partial"))
		case event.StatusError:
			tag = theme.StyleTagError.Render(theme.SymCross + " " + i18n.T("tui_tag_error"))
		}
		rows := []string{" " + tag + " " + f.Path + ": " + f.Message}
		if f.Outcome != "" {
			rows = []string{" " + tag + " " + f.Path + ":"}
			for _, l := range noticeRows(f, w-3, maxResultRows-listed-1) {
				rows = append(rows, "   "+l)
			}
		}
		if listed > 0 && listed+len(rows) > maxResultRows {
			extraIssues++
			continue
		}
		listed += len(rows)
		for _, row := range rows {
			lines = append(lines, truncate(row, w))
		}
	}
	if extraIssues > 0 {
		lines = append(lines, theme.StyleMuted.Render(" + "+i18n.T("tui_trans_more", extraIssues)))
	}
	if listed > 0 && (!noticed || len(lines)+below <= room) {
		lines = append(lines, "")
	}

	labelW := min(20, (w-4)/3)
	where := func(label, path string) string { return fit(label, labelW) + "  " + tail(path, w-4-labelW-2) }
	lines = append(lines, box(i18n.T("ui_result_where"), []string{
		where(i18n.T("tui_result_ok"), snap.GamePath),
		where(i18n.T("tui_where_backup"), snap.BackupPath),
		where(i18n.T("tui_where_log"), snap.MetaPath),
	}, w)...)
	lines = append(lines, "", strings.TrimSpace(i18n.T("tui_result_exit", snap.ExitCode)))
	return indentLines(lines)
}

// noticeRows quebra em até room linhas a mensagem de um arquivo com aviso. Se ela não
// couber, cita menos classes, e só com uma citada a última linha passa de width.
func noticeRows(f job.FileProgress, width, room int) []string {
	rows := wrapJoin(strings.Fields(f.Message), " ", width)
	for shown := len(f.Unread) - 1; shown > 0 && len(rows) > room; shown-- {
		rows = wrapJoin(strings.Fields(f.MessageNaming(shown)), " ", width)
	}
	if room = max(room, 1); len(rows) > room {
		rows = append(rows[:room-1], strings.Join(rows[room-1:], " "))
	}
	return rows
}
