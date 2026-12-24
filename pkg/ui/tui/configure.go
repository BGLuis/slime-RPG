package tui

import (
	"cmp"
	"os"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/ui/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// configFields reúne os campos extras da tela Configurar: opções do extrator
// detectado e, no DeepL sem DEEPL_API_KEY no ambiente, a chave da API.
func (m *Model) configFields() []job.ConfigSchemaField {
	var fields []job.ConfigSchemaField
	if m.detectedGame != nil {
		fields = append(fields, job.ExtractorSchema(string(m.detectedGame.Engine)).Fields...)
	}
	if m.providers[m.selectedProvider] == "DeepL" && os.Getenv("DEEPL_API_KEY") == "" {
		fields = append(fields, job.ProviderSchema("deepl").Fields...)
	}
	if providerIDs[m.selectedProvider] == "ollama" {
		fields = append(fields, ollamaFields()...)
	}
	return fields
}

// rowKind identifica cada linha navegável da tela Configurar.
type rowKind int

const (
	rowProvider rowKind = iota
	rowSource
	rowTarget
	rowIncremental
	rowProxies
	rowCheck
	rowField
)

type configRow struct {
	kind  rowKind
	field job.ConfigSchemaField
}

// configRows lista as linhas navegáveis com ↑↓; proxies só existem para o Google.
func (m *Model) configRows() []configRow {
	rows := []configRow{{kind: rowProvider}, {kind: rowSource}, {kind: rowTarget}, {kind: rowIncremental}}
	if providerIDs[m.selectedProvider] == "google" {
		rows = append(rows, configRow{kind: rowProxies})
	}
	rows = append(rows, configRow{kind: rowCheck})
	for _, f := range m.configFields() {
		rows = append(rows, configRow{kind: rowField, field: f})
	}
	return rows
}

func (m *Model) focusedRow() configRow {
	rows := m.configRows()
	return rows[min(m.focus, len(rows)-1)]
}

// editingText diz se o foco está num campo de texto, onde as teclas viram digitação.
func (m *Model) editingText() bool {
	r := m.focusedRow()
	return r.kind == rowField && r.field.Type != "bool"
}

func (m *Model) fieldBool(f job.ConfigSchemaField) bool {
	return cmp.Or(m.fieldValues[f.Key], f.Default) == "true"
}

// editField trata a digitação no campo em foco; devolve false se a tecla não é de edição.
func (m *Model) editField(msg tea.KeyMsg, key string) bool {
	switch msg.Type {
	case tea.KeyBackspace:
		if r := []rune(m.fieldValues[key]); len(r) > 0 {
			m.fieldValues[key] = string(r[:len(r)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		m.fieldValues[key] += string(msg.Runes)
	default:
		return false
	}
	return true
}

// changeRow altera o valor da linha: delta escolhe o vizinho nas listas e alterna as caixas.
func (m *Model) changeRow(r configRow, delta int) {
	switch r.kind {
	case rowProvider:
		n := len(m.providers)
		m.selectedProvider = (m.selectedProvider + delta + n) % n
	case rowSource:
		m.sourceLang = stepLang(m.sourceLang, delta)
	case rowTarget:
		m.targetLang = stepLang(m.targetLang, delta)
	case rowIncremental:
		m.incremental = !m.incremental
	case rowProxies:
		m.enableProxies = !m.enableProxies
	case rowCheck:
		m.validateCheck = !m.validateCheck
	case rowField:
		if r.field.Type == "bool" {
			m.fieldValues[r.field.Key] = strconv.FormatBool(!m.fieldBool(r.field))
		}
	}
}

func (m *Model) updateConfigure(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	row := m.focusedRow()
	// Num campo de texto as letras são digitadas; os atalhos de uma letra abaixo só valem fora dele.
	if m.editingText() && m.editField(msg, row.field.Key) {
		return m, nil
	}
	n := len(m.configRows())
	switch msg.String() {
	case "up", "k", "shift+tab":
		m.focus = (m.focus - 1 + n) % n
	case "down", "j", "tab":
		m.focus = (m.focus + 1) % n
	case "left", "h":
		m.changeRow(row, -1)
	case "right", "l":
		m.changeRow(row, 1)
	case " ":
		if row.kind == rowProxies || row.kind == rowCheck || row.kind == rowField {
			m.changeRow(row, 1)
		} else {
			m.incremental = !m.incremental
		}
	case "s":
		m.sourceLang = stepLang(m.sourceLang, 1)
	case "d":
		m.targetLang = stepLang(m.targetLang, 1)
	case "x":
		m.enableProxies = !m.enableProxies
	case "ctrl+enter", "enter":
		cmd, err := m.startJob()
		if err != nil {
			m.statusMsg = err.Error()
			return m, nil
		}
		m.statusMsg = ""
		m.view = ViewTranslating
		return m, cmd
	}
	m.focus = min(m.focus, len(m.configRows())-1)
	return m, m.reestimate()
}

// Abaixo desta largura a estimativa vai para baixo do formulário em vez de ficar ao lado.
const sideBySideWidth = 92

const estimateWidth = 36

func (m *Model) renderConfigure() string {
	w := m.contentWidth() - len(indent) - 1
	sideBySide := w+len(indent)+1 >= sideBySideWidth
	formW := w
	if sideBySide {
		formW = w - estimateWidth - 2
	}

	gameTitle, info := i18n.T("tui_cfg_none"), ""
	if m.detectedGame != nil {
		gameTitle = m.detectedGame.GameName
		info = i18n.T("tui_cfg_info", m.detectedGame.Engine, m.detectedGame.DataDir, m.detectedGame.FileCount)
	}
	form := append([]string{theme.StyleMuted.Render(info), ""}, m.renderConfigRows(formW-4)...)
	form = append(form, "", theme.StyleMuted.Render(i18n.T("tui_cfg_backup")))
	estW := formW
	if sideBySide {
		estW = estimateWidth
	}
	est := m.renderEstimate(estW - 4)

	title := i18n.T("tui_cfg_title") + " · " + gameTitle
	if !sideBySide {
		return indentLines(append(append(box(title, form, formW), ""), box(i18n.T("tui_est_title"), est, estW)...))
	}
	for len(est) < len(form) {
		est = append(est, "")
	}
	for len(form) < len(est) {
		form = append(form, "")
	}
	left, right := box(title, form, formW), box(i18n.T("tui_est_title"), est, estimateWidth)
	rows := make([]string, len(left))
	for i := range left {
		rows[i] = left[i] + "  " + right[i]
	}
	return indentLines(rows)
}

// renderConfigRows desenha uma linha por item navegável: rótulo à esquerda, valor à direita.
func (m *Model) renderConfigRows(inner int) []string {
	rows := m.configRows()
	labelOf := func(r configRow) string {
		switch r.kind {
		case rowProvider:
			return i18n.T("tui_cfg_service")
		case rowSource:
			return i18n.T("tui_cfg_source")
		case rowTarget:
			return i18n.T("tui_cfg_target")
		case rowIncremental:
			return i18n.T("tui_cfg_incremental")
		case rowProxies:
			return i18n.T("tui_cfg_proxies")
		case rowCheck:
			return i18n.T("tui_cfg_check")
		}
		return r.field.Label
	}
	labelW := 0
	for _, r := range rows {
		if r.kind != rowIncremental && r.kind != rowProxies && r.kind != rowCheck {
			labelW = max(labelW, ansi.StringWidth(labelOf(r)))
		}
	}
	labelW = min(labelW, inner/2)
	valueW := inner - 2 - labelW - 1
	under := strings.Repeat(" ", 2+labelW+1)

	var out []string
	for i, r := range rows {
		focused := i == min(m.focus, len(rows)-1)
		marker, label := "  ", labelOf(r)
		if focused {
			marker = theme.StyleAccent.Render(theme.SymArrow + " ")
		}
		var value, note string
		switch r.kind {
		case rowProvider:
			value = choice(m.providers[m.selectedProvider], focused)
			note = i18n.T(providerHints[m.selectedProvider])
		case rowSource:
			value = choice(langLabel(m.sourceLang), focused)
		case rowTarget:
			value = choice(langLabel(m.targetLang), focused)
		case rowIncremental:
			label = checkbox(m.incremental) + " " + label
		case rowProxies:
			label = checkbox(m.enableProxies) + " " + label
		case rowCheck:
			label = checkbox(m.validateCheck) + " " + label
		case rowField:
			switch v := m.fieldValues[r.field.Key]; {
			case r.field.Type == "bool":
				value = checkbox(m.fieldBool(r.field))
			case r.field.Type == "secret":
				value = strings.Repeat("•", len([]rune(v)))
			default:
				value = v
			}
			if focused && r.field.Type != "bool" {
				value = tail(value, valueW-1) + "▌"
			} else if value == "" {
				value = theme.StyleMuted.Render("—")
			}
			if focused {
				note = r.field.Help
			}
		}
		if focused {
			label = theme.StyleAccent.Render(truncate(label, max(inner-2, 1)))
		}
		if value == "" {
			out = append(out, marker+label)
		} else {
			out = append(out, marker+fit(label, labelW)+" "+truncate(value, valueW))
		}
		if note != "" {
			for _, l := range wrapJoin(strings.Fields(note), " ", valueW) {
				out = append(out, under+theme.StyleMuted.Render(l))
			}
		}
	}
	return out
}

// choice mostra as setas ‹ › só na linha em foco, onde ←→ trocam o valor.
func choice(v string, focused bool) string {
	if focused {
		return theme.StyleAccent.Render("‹ ") + v + theme.StyleAccent.Render(" ›")
	}
	return v
}

func checkbox(on bool) string {
	if on {
		return "[x]"
	}
	return "[ ]"
}
