package tui

import (
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/ui/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func (m *Model) updateOpenGame(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.pathInput {
		switch msg.String() {
		case "enter":
			return m, m.openTypedPath()
		case "backspace":
			if r := []rune(m.pathBuf); len(r) > 0 {
				m.pathBuf = string(r[:len(r)-1])
			}
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				m.pathBuf += string(msg.Runes)
			}
		}
		return m, nil
	}
	switch msg.String() {
	case "up", "k":
		if m.selectedFolderIndex > 0 {
			m.selectedFolderIndex--
		}
	case "down", "j":
		if m.selectedFolderIndex < len(m.folderOptions)-1 {
			m.selectedFolderIndex++
		}
	case "enter":
		if m.hasGame() && m.selectedFolderIndex == 0 {
			m.statusMsg = ""
			return m, m.enterConfigure()
		}
		m.pathInput, m.pathBuf, m.statusMsg = true, "", ""
	}
	return m, nil
}

// openTypedPath detecta o jogo no caminho digitado e, se houver, segue para Configurar.
func (m *Model) openTypedPath() tea.Cmd {
	path := strings.TrimSpace(m.pathBuf)
	if path == "" {
		return nil
	}
	det, err := detector.Detect(path)
	if err != nil || det == nil || det.Engine == detector.EngineUnknown {
		m.statusMsg = i18n.T("tui_no_game_found", path)
		return nil
	}
	m.setGame(path, det)
	m.pathInput, m.statusMsg = false, ""
	return m.enterConfigure()
}

func (m *Model) renderOpenGame() string {
	w := m.contentWidth() - len(indent) - 1
	lines := []string{
		theme.StyleHeader.Render(i18n.T("tui_open_title")),
		theme.StyleMuted.Render(i18n.T("tui_open_sub")),
		"",
	}
	opts := make([]string, len(m.folderOptions))
	for i, opt := range m.folderOptions {
		opts[i] = "  " + opt
		if i == m.selectedFolderIndex {
			opts[i] = theme.StyleAccent.Render(theme.SymArrow+" ") + opt
		}
	}
	lines = append(lines, box(i18n.T("tui_open_box"), opts, w)...)
	lines = append(lines, "")
	if m.pathInput {
		prompt := i18n.T("tui_open_path_prompt")
		lines = append(lines, prompt+tail(m.pathBuf, w-ansi.StringWidth(prompt)-1)+"▌", "")
	}
	lines = append(lines, theme.StyleMuted.Render(truncate(i18n.T("tui_open_tip"), w)))
	return indentLines(lines)
}
