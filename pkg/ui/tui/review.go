package tui

import (
	"fmt"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/ui/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var reviewFilters = []string{"all", "partial"}

func (m *Model) loadReview() {
	if m.job == nil {
		return
	}
	m.reviewItems = m.job.SegmentsForReviewFiltered(reviewFilters[m.selectedFilter])
	m.selectedSegmentIdx = min(m.selectedSegmentIdx, max(len(m.reviewItems)-1, 0))
}

func (m *Model) selectedItem() *job.ReviewItem {
	if m.selectedSegmentIdx >= len(m.reviewItems) {
		return nil
	}
	return &m.reviewItems[m.selectedSegmentIdx]
}

func (m *Model) applyCorrection(text string, locked bool) {
	item := m.selectedItem()
	if item == nil {
		return
	}
	if err := m.job.ApplyCorrection(item.ID, text, locked); err != nil {
		m.statusMsg = err.Error()
		return
	}
	m.unwritten = true
	m.statusMsg = i18n.T("tui_review_saved")
	m.loadReview()
}

func (m *Model) updateReviewing(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.editing {
		switch msg.String() {
		case "enter":
			m.editing = false
			m.applyCorrection(m.editBuf, false)
		case "backspace":
			if r := []rune(m.editBuf); len(r) > 0 {
				m.editBuf = string(r[:len(r)-1])
			}
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				m.editBuf += string(msg.Runes)
			}
		}
		return m, nil
	}
	switch msg.String() {
	case "tab":
		m.selectedFilter = (m.selectedFilter + 1) % len(m.filterLabels)
		m.selectedSegmentIdx = 0
		m.loadReview()
	case "up", "k":
		if m.selectedSegmentIdx > 0 {
			m.selectedSegmentIdx--
		}
	case "down", "j":
		if m.selectedSegmentIdx < len(m.reviewItems)-1 {
			m.selectedSegmentIdx++
		}
	case "e":
		if item := m.selectedItem(); item != nil {
			m.editing, m.editBuf = true, item.Target
		}
	case "b":
		if item := m.selectedItem(); item != nil {
			m.applyCorrection(item.Target, true)
		}
	case "ctrl+s", "enter":
		m.view = ViewResult
		return m, m.writeCorrections()
	}
	return m, nil
}

func (m *Model) renderReviewing() string {
	w := m.contentWidth() - len(indent) - 1
	lines := []string{truncate(theme.StyleHeader.Render(i18n.T("ui_review_title"))+"   "+i18n.T("tui_review_sub"), w)}

	chips := make([]string, len(m.filterLabels))
	for i, f := range m.filterLabels {
		chips[i] = " " + f + " "
		if i == m.selectedFilter {
			chips[i] = theme.StyleAccent.Render("[" + f + "]")
		}
	}
	counter := ""
	if len(m.reviewItems) > 0 {
		counter = theme.StyleMuted.Render(fmt.Sprintf("   %d/%d", m.selectedSegmentIdx+1, len(m.reviewItems)))
	}
	lines = append(lines, strings.Join(chips, " ")+counter, "")

	if len(m.reviewItems) == 0 {
		return indentLines(append(lines, i18n.T("tui_review_empty")))
	}

	window := max(3, min(10, m.height-14))
	start := max(0, min(m.selectedSegmentIdx-window/2, len(m.reviewItems)-window))
	for i := start; i < min(start+window, len(m.reviewItems)); i++ {
		it := m.reviewItems[i]
		cursor := "  "
		if i == m.selectedSegmentIdx {
			cursor = theme.StyleAccent.Render(theme.SymArrow + " ")
		}
		tag := theme.StyleMuted.Render(fit(theme.SymBullet+" ok", 10))
		if it.Status == "partial" {
			tag = theme.StyleTagWarning.Render(fit(theme.SymBullet+" "+i18n.T("tui_tag_partial"), 9))
		}
		fileHint := ""
		if it.File != "" {
			fileHint = theme.StyleMuted.Render("[" + truncate(it.File, 18) + "] ")
		}
		avail := max(w-14-ansi.StringWidth(fileHint), 10)
		lines = append(lines, cursor+tag+" "+fileHint+truncate(oneLine(it.Source), avail))
	}

	it := m.reviewItems[m.selectedSegmentIdx]
	detail := func(label, value string) string { return label + truncate(value, w-ansi.StringWidth(label)) }
	lines = append(lines, "",
		detail(i18n.T("tui_review_file"), it.File),
		detail(i18n.T("tui_review_source"), oneLine(it.Source)))
	if m.editing {
		label := i18n.T("tui_review_target")
		lines = append(lines, label+tail(oneLine(m.editBuf), w-ansi.StringWidth(label)-1)+"▌")
	} else {
		lines = append(lines, detail(i18n.T("tui_review_target"), oneLine(it.Target)))
	}
	return indentLines(lines)
}

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", "⏎") }
