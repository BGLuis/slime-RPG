package unity

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// assetText é o texto de um TextAsset: raw[start:end] vai do tamanho dele até o último
// byte de alinhamento.
type assetText struct {
	name       string
	text       []byte
	start, end int
}

func parseTextAsset(raw []byte, littleEndian bool) (assetText, bool) {
	r := newBinReader(raw, littleEndian)
	name, err := r.readAlignedString()
	if err != nil {
		return assetText{}, false
	}
	start := r.pos
	size, err := r.readInt32()
	if err != nil || size <= 0 {
		return assetText{}, false
	}
	text, err := r.readBytes(int(size))
	if err != nil {
		return assetText{}, false
	}
	r.align(4)
	return assetText{name: name, text: text, start: start, end: r.pos}, true
}

// assetCell é uma célula de uma tabela, ou uma linha de um texto corrido: text[start:end]
// é a célula como está gravada, com as aspas.
type assetCell struct {
	id         string // "r12c3"
	column     string
	start, end int
	value      string
	quoted     bool // valor entre aspas de um arquivo .strings, sem elas
}

// assetTable é o texto de um TextAsset separado em colunas. Um texto corrido tem uma
// coluna só, com uma célula por linha.
type assetTable struct {
	// delim é ',' ou tab num CSV, '=' em linhas chave=valor, '<' num XML e 0 num texto corrido.
	delim   byte
	columns [][]assetCell
}

// minConsistentRows é a parte das linhas, em cem, que precisa ter o mesmo número de
// colunas para o texto valer como tabela.
const minConsistentRows = 80

// lineBreakingRules é o começo do nome dos TextAssets em que o TextMeshPro guarda os
// caracteres que não podem abrir ou fechar uma linha.
const lineBreakingRules = "LineBreaking "

// configLine é uma linha "parâmetro: valor", como as dos atlas do Spine.
var configLine = regexp.MustCompile(`^[a-z][A-Za-z]*:\s*\S+$`)

// tableOf devolve a tabela de um TextAsset, ou nil se ele não é texto para traduzir:
// binário, JSON ou um XML sem textos.
func tableOf(asset assetText) *assetTable {
	if strings.HasPrefix(asset.name, lineBreakingRules) || strings.HasSuffix(asset.name, ".atlas") {
		return nil
	}
	text := asset.text
	body := bytes.TrimPrefix(text, []byte("\xef\xbb\xbf"))
	offset := len(text) - len(body)
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return nil
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] == '{' || trimmed[0] == '[' {
		return nil
	}
	if trimmed[0] == '<' {
		return xmlTable(body, offset)
	}

	var rows [][]assetCell
	var delim byte
	var names []string
	for _, d := range []byte{',', '\t'} {
		if parsed, ok := splitRows(body, d); ok && isTable(parsed) {
			rows, delim, names = parsed, d, headerOf(parsed)
			break
		}
	}
	if rows == nil {
		lines := splitLines(body)
		if pairs, ok := splitPairs(body, lines); ok {
			rows, delim, names = pairs, '=', []string{"key", "value"}
		} else if isRunningText(body, lines) {
			rows = lines
		} else {
			return nil
		}
	}

	t := &assetTable{delim: delim}
	for r, row := range rows {
		for c, cell := range row {
			if r == 0 && names != nil && delim != '=' {
				continue
			}
			for len(t.columns) <= c {
				t.columns = append(t.columns, nil)
			}
			cell.id = "r" + strconv.Itoa(r) + "c" + strconv.Itoa(c)
			cell.column = "col" + strconv.Itoa(c)
			if delim == 0 {
				cell.column = "line"
			} else if c < len(names) && names[c] != "" {
				cell.column = names[c]
			}
			cell.start += offset
			cell.end += offset
			t.columns[c] = append(t.columns[c], cell)
		}
	}
	return t
}

// splitRows separa um CSV em linhas e células, com as aspas da RFC 4180; ok é false
// quando uma aspa fica sem fechar.
func splitRows(body []byte, delim byte) (rows [][]assetCell, ok bool) {
	var row []assetCell
	for pos := 0; pos < len(body); {
		cell := assetCell{start: pos}
		if body[pos] == '"' {
			var value []byte
			pos++
			for {
				quote := bytes.IndexByte(body[pos:], '"')
				if quote < 0 {
					return nil, false
				}
				value = append(value, body[pos:pos+quote]...)
				pos += quote + 1
				if pos >= len(body) || body[pos] != '"' {
					break
				}
				value = append(value, '"')
				pos++
			}
			cell.value = string(value)
		}
		rest := pos
		for pos < len(body) && body[pos] != delim && body[pos] != '\n' {
			pos++
		}
		cell.end = pos
		if cell.end > 0 && pos > cell.start && body[cell.end-1] == '\r' && (pos == len(body) || body[pos] == '\n') {
			cell.end--
		}
		if body[cell.start] != '"' {
			cell.value = string(body[cell.start:cell.end])
		} else if strings.TrimSpace(string(body[rest:cell.end])) != "" {
			return nil, false // texto depois da aspa de fechamento
		}
		row = append(row, cell)
		if pos == len(body) || body[pos] == '\n' {
			rows = append(rows, row)
			row = nil
		}
		pos++
	}
	if row != nil {
		rows = append(rows, row)
	}
	return rows, true
}

// minRaggedWidth é o mínimo de colunas para uma tabela poder ter linhas com uma a
// menos: as planilhas exportam umas com o separador no fim e outras sem. Com menos
// colunas, um texto corrido com vírgulas passaria por tabela.
const minRaggedWidth = 3

// isTable indica se quase todas as linhas com conteúdo têm o mesmo número de colunas.
func isTable(rows [][]assetCell) bool {
	counts := make(map[int]int)
	filled := 0
	for _, row := range rows {
		if len(row) == 1 && strings.TrimSpace(row[0].value) == "" {
			continue
		}
		counts[len(row)]++
		filled++
	}
	width, most := 0, 0
	for n, c := range counts {
		if c > most {
			width, most = n, c
		}
	}
	if width >= minRaggedWidth {
		most += max(counts[width-1], counts[width+1])
	}
	return filled >= 2 && width >= 2 && most*100 >= minConsistentRows*filled
}

// minPairLines é a parte das linhas, em cem, que precisa ser chave=valor para o texto
// valer como uma lista delas.
const minPairLines = 80

// splitPairs separa linhas "chave=valor" em duas células; ok é false quando o texto
// não é uma lista delas. As aspas do valor fazem parte dele, menos num arquivo .strings
// ("chave" = "valor";), em que a chave também vem entre aspas.
func splitPairs(body []byte, lines [][]assetCell) (rows [][]assetCell, ok bool) {
	pairs := 0
	for _, line := range lines {
		if line == nil {
			rows = append(rows, nil)
			continue
		}
		cell := line[0]
		eq := strings.IndexByte(cell.value, '=')
		key := strings.TrimSpace(cell.value[:max(eq, 0)])
		quotedKey := len(key) >= 2 && key[0] == '"' && key[len(key)-1] == '"'
		if eq <= 0 || key == "" || (!quotedKey && strings.ContainsFunc(cell.value[:eq], unicode.IsSpace)) {
			rows = append(rows, nil)
			continue
		}
		pairs++
		value := assetCell{start: cell.start + eq + 1, end: cell.end, value: cell.value[eq+1:]}
		if from, to, ok := quotedValue(value.value); ok && quotedKey {
			value = assetCell{start: value.start + from, end: value.start + to, value: value.value[from:to], quoted: true}
		}
		rows = append(rows, []assetCell{{start: cell.start, end: cell.start + eq, value: cell.value[:eq]}, value})
	}
	filled := 0
	for _, line := range lines {
		if line != nil && strings.TrimSpace(line[0].value) != "" {
			filled++
		}
	}
	return rows, pairs >= 2 && pairs*100 >= minPairLines*filled
}

// quotedValue devolve o trecho entre as aspas de um valor escrito como "valor";.
func quotedValue(value string) (from, to int, ok bool) {
	from = len(value) - len(strings.TrimLeft(value, " \t"))
	to = len(strings.TrimRight(value, " \t;"))
	if to-from < 2 || value[from] != '"' || value[to-1] != '"' {
		return 0, 0, false
	}
	return from + 1, to - 1, true
}

// maxCodeLines é a parte das linhas, em cem, a partir da qual o texto é tratado como
// código ou configuração, e não como falas.
const maxCodeLines = 20

// isRunningText indica se as linhas são texto para ler. Um CSV malformado, um script
// ou uma lista de parâmetros têm frases dentro, mas traduzir a linha inteira os quebra.
func isRunningText(body []byte, lines [][]assetCell) bool {
	filled, code, separated := 0, 0, 0
	for _, line := range lines {
		if line == nil {
			continue
		}
		text := strings.TrimSpace(line[0].value)
		if text == "" {
			continue
		}
		filled++
		if strings.ContainsAny(text, ",\t") {
			separated++
		}
		last := text[len(text)-1]
		if strings.Contains(text, "=") || strings.IndexByte(";{}", last) >= 0 || text == "end" || text == "else" || configLine.MatchString(text) {
			code++
		}
	}
	return filled > 0 && code*100 < maxCodeLines*filled && separated*100 < minConsistentRows*filled
}

// splitLines devolve uma célula por linha, menos as de comentário. A linha acaba em
// LF, CRLF ou num CR sozinho.
func splitLines(body []byte) [][]assetCell {
	var rows [][]assetCell
	for pos := 0; pos < len(body); {
		end, next := len(body), len(body)
		if nl := bytes.IndexAny(body[pos:], "\r\n"); nl >= 0 {
			end, next = pos+nl, pos+nl+1
			if body[end] == '\r' && next < len(body) && body[next] == '\n' {
				next++
			}
		}
		cell := assetCell{start: pos, end: end}
		cell.value = string(body[cell.start:cell.end])
		line := strings.TrimSpace(cell.value)
		if strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") {
			rows = append(rows, nil)
		} else {
			rows = append(rows, []assetCell{cell})
		}
		pos = next
	}
	return rows
}

// headerOf devolve os nomes das colunas quando a primeira linha é um cabeçalho: a
// maioria das células dela são nomes em ASCII, e não frases.
func headerOf(rows [][]assetCell) []string {
	if len(rows) < 2 {
		return nil
	}
	names := make([]string, len(rows[0]))
	filled, labels := 0, 0
	for i, cell := range rows[0] {
		name := strings.TrimSpace(cell.value)
		if name == "" {
			continue
		}
		filled++
		if scriptOfText(name) <= scriptLatin && !twoWords.MatchString(name) {
			labels++
			names[i] = name
		}
	}
	if labels*2 <= filled {
		return nil
	}
	return names
}

// cells devolve as células traduzíveis da tabela de um TextAsset no idioma de origem.
func (t *assetTable) cells(name string, src sourceLang, opts GameOptions) []assetCell {
	stats := make(map[string]*fieldStat)
	key := func(c assetCell) string { return "TextAsset." + name + "." + c.column }
	for _, column := range t.columns {
		for _, c := range column {
			st := stats[key(c)]
			if st == nil {
				st = &fieldStat{}
				stats[key(c)] = st
			}
			st.add(c.value)
		}
	}
	accepted := acceptedFields(stats, src, opts)
	var out []assetCell
	for _, column := range t.columns {
		for _, c := range column {
			if accepted[key(c)] && inSource(c.value, src.script) {
				out = append(out, c)
			}
		}
	}
	return out
}

// scanTextAsset soma a totals os textos de um TextAsset em cada idioma de sources.
func (g *Game) scanTextAsset(obj *ObjectEntry, sources []sourceLang, totals []int) {
	raw, err := obj.RawBytes()
	if err != nil {
		return
	}
	asset, ok := parseTextAsset(raw, obj.File.LittleEndian)
	if !ok {
		return
	}
	table := tableOf(asset)
	if table == nil {
		return
	}
	for i, src := range sources {
		totals[i] += len(table.cells(asset.name, src, g.opts))
	}
}

// textAssetCells devolve o nome de um TextAsset e as células traduzíveis dele.
func (g *Game) textAssetCells(obj *ObjectEntry) (string, []assetCell) {
	raw, err := obj.RawBytes()
	if err != nil {
		return "", nil
	}
	asset, ok := parseTextAsset(raw, obj.File.LittleEndian)
	if !ok {
		return "", nil
	}
	table := tableOf(asset)
	if table == nil {
		return "", nil
	}
	return asset.name, table.cells(asset.name, g.src, g.opts)
}

// replaceTextAssetCells troca, no texto de um TextAsset, as células cujo id está em
// translations. O resto do texto fica byte a byte como estava.
func replaceTextAssetCells(raw []byte, translations map[string]string, littleEndian bool) ([]byte, bool) {
	asset, ok := parseTextAsset(raw, littleEndian)
	if !ok {
		return raw, false
	}
	table := tableOf(asset)
	if table == nil {
		return raw, false
	}
	var cells []assetCell
	for _, column := range table.columns {
		for _, c := range column {
			if tr, ok := translations[c.id]; ok && tr != c.value {
				cells = append(cells, c)
			}
		}
	}
	if len(cells) == 0 {
		return raw, false
	}
	// As colunas vêm uma depois da outra, e a troca anda pelo texto do começo ao fim.
	slices.SortFunc(cells, func(a, b assetCell) int { return cmp.Compare(a.start, b.start) })

	var text bytes.Buffer
	last := 0
	for _, c := range cells {
		text.Write(asset.text[last:c.start])
		text.WriteString(encodeCell(translations[c.id], c, asset.text[c.start:c.end], table.delim))
		last = c.end
	}
	text.Write(asset.text[last:])

	var out bytes.Buffer
	out.Write(raw[:asset.start])
	_ = binary.Write(&out, byteOrder(littleEndian), int32(text.Len()))
	out.Write(text.Bytes())
	padTo(&out, 4)
	out.Write(raw[asset.end:])
	return out.Bytes(), true
}

// encodeCell escreve a tradução como a célula original estava: entre aspas se ela
// estava, ou se a tradução traz o separador. Fora de um CSV a quebra de linha viraria
// outra linha, e por isso vira espaço, ou \n onde o formato tem esse escape.
func encodeCell(value string, c assetCell, original []byte, delim byte) string {
	switch {
	case delim == '<':
		return xmlEscaper.Replace(value)
	case c.quoted:
		return escapeQuotes(strings.NewReplacer("\r\n", `\n`, "\n", `\n`, "\r", `\n`).Replace(value))
	case delim == 0 || delim == '=':
		return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(value)
	}
	quoted := len(original) > 0 && original[0] == '"'
	if !quoted && !strings.ContainsAny(value, string(delim)+"\"\r\n") {
		return value
	}
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// escapeQuotes põe a barra antes das aspas que ainda não a têm.
func escapeQuotes(value string) string {
	var out strings.Builder
	escaped := false
	for _, r := range value {
		if r == '"' && !escaped {
			out.WriteByte('\\')
		}
		escaped = r == '\\' && !escaped
		out.WriteRune(r)
	}
	return out.String()
}
