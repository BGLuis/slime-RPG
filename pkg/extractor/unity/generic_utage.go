package unity

import (
	"strconv"
	"strings"
)

// O Utage, motor de visual novel, guarda cada planilha do roteiro como linhas de
// células (StringGrid.rows[].strings[]): a primeira linha dá nome às colunas, e nas
// demais os comandos, os nomes de arquivo e os rótulos de salto ficam ao lado das falas.

const (
	utageNamespace   = "Utage."
	utageGridField   = "rows[].strings[]"
	utageCellsMarker = "].strings["
)

// utageTexts deixa, das células de uma planilha do Utage, só as das colunas de texto
// (Text, NameText), com o nome da coluna no campo. Traduzir outra célula quebra o
// roteiro: o nome do personagem em Arg1 é também a chave da imagem dele.
func utageTexts(spans []textSpan) []textSpan {
	type grid struct {
		headerRow int
		columns   map[int]string
	}
	grids := make(map[string]*grid)
	out := spans[:0:0]
	for _, sp := range spans {
		if !strings.HasSuffix(sp.field, utageGridField) {
			out = append(out, sp)
			continue
		}
		name, row, col, ok := utageCell(sp.path)
		if !ok {
			continue
		}
		g := grids[name]
		if g == nil {
			g = &grid{headerRow: row, columns: make(map[int]string)}
			grids[name] = g
		}
		if row == g.headerRow {
			g.columns[col] = strings.TrimSpace(sp.value)
			continue
		}
		if column := g.columns[col]; hasWord(nameWordsOf(column), textWords) {
			sp.field += "." + column
			out = append(out, sp)
		}
	}
	return out
}

// utageCell separa o caminho de uma célula, "…rows[12].strings[7]", na planilha, na
// linha e na coluna.
func utageCell(path string) (grid string, row, col int, ok bool) {
	cut := strings.LastIndex(path, utageCellsMarker)
	open := strings.LastIndexByte(path[:max(cut, 0)], '[')
	if cut < 0 || open < 0 || !strings.HasSuffix(path, "]") {
		return "", 0, 0, false
	}
	row, errRow := strconv.Atoi(path[open+1 : cut])
	col, errCol := strconv.Atoi(path[cut+len(utageCellsMarker) : len(path)-1])
	return path[:open], row, col, errRow == nil && errCol == nil
}
