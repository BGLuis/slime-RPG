package json

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

func isXLSXFile(filePath string) bool {
	return strings.EqualFold(filepath.Ext(filePath), ".xlsx")
}

type xlsxCell struct {
	ref      string // ex.: "C2"
	style    string // atributo s="..." preservado na injeção
	cellType string // "inlineStr", "s" ou "str"
	row      int    // 1-indexed
	col      int    // 0-indexed (A=0, B=1, ...)
	text     string
	start    int // offset do '<c' no sheetXML
	end      int // offset logo após '</c>' ou '/>' no sheetXML
}

type xlsxSheet struct {
	sheetPath string
	sheetXML  []byte
	shared    []string
	cells     []xlsxCell
	textCols  map[int]bool
	hasHeader bool
}

// extractXLSX extrai diálogos e textos de UI de planilhas Excel (.xlsx) usadas por
// plugins como ExternMessage.js em data/ExternMessage.xlsx.
func (e *MVExtractor) extractXLSX(rel string, data []byte) ([]*model.Segment, error) {
	sheet, err := parseXLSXSheet(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse xlsx %s: %w", filepath.Base(rel), err)
	}

	// Mapeia o ID (coluna A) de cada linha para compor IDs estáveis de segmento.
	rowKeys := make(map[int]string)
	for _, c := range sheet.cells {
		if c.col == 0 {
			rowKeys[c.row] = strings.TrimSpace(c.text)
		}
	}

	base := filepath.Base(rel)
	var segments []*model.Segment
	for _, c := range sheet.cells {
		if sheet.hasHeader && c.row == 1 {
			continue
		}
		if !sheet.textCols[c.col] {
			continue
		}
		key := rowKeys[c.row]
		if key == "" || strings.TrimSpace(c.text) == "" {
			continue
		}
		if strings.Contains(c.text, "CSVファイル側で有効なコマンド") {
			continue
		}

		spans := csvDialogueSpans(c.text)
		for i, sp := range spans {
			if !isTranslatableText(sp.Source) || rpgtext.IsTechnicalOrCode(sp.Source, rpgtext.Dialogue) {
				continue
			}
			id := fmt.Sprintf("%s#cell:%s:%s/span:%d", base, c.ref, key, i)
			seg, err := model.NewSegment(id, sp.Source, model.KindDialogue, map[string]any{
				"file": rel,
				"cell": c.ref,
				"span": sp,
			}, nil)
			if err == nil {
				segments = append(segments, seg)
			}
		}
	}
	return segments, nil
}

// injectXLSX reescreve as células de texto da primeira planilha usando
// xl/sharedStrings.xml (formato padrão do Excel). Deduplicar strings em
// sharedStrings mantém tanto sheet1.xml quanto sharedStrings.xml bem menores que
// ~1M caracteres — acima disso o DOMParser (libxml2/Blink) de builds recentes do
// NW.js no Linux pode encerrar com SIGSEGV ao carregar planilhas inlineStr grandes.
func (e *MVExtractor) injectXLSX(rel string, originalData []byte, segments []*model.Segment) ([]byte, error) {
	type spanEdit struct {
		sp     rpgtext.Span
		target string
	}
	base := filepath.Base(rel)
	editsByCell := make(map[string][]spanEdit)
	for _, s := range segments {
		if !s.IsResolved() || s.Target() == s.Source() {
			continue
		}
		if !strings.HasPrefix(s.ID(), base+"#") {
			continue
		}
		if f, ok := s.ContextValue("file"); ok && fmt.Sprintf("%v", f) != rel {
			continue
		}
		cellVal, okCell := s.ContextValue("cell")
		spVal, okSp := s.ContextValue("span")
		cellRef, okStr := cellVal.(string)
		sp, okSpan := spVal.(rpgtext.Span)
		if !okCell || !okStr || !okSp || !okSpan {
			continue
		}
		editsByCell[cellRef] = append(editsByCell[cellRef], spanEdit{sp: sp, target: s.Target()})
	}
	if len(editsByCell) == 0 {
		return originalData, nil
	}

	sheet, err := parseXLSXSheet(originalData)
	if err != nil {
		return nil, fmt.Errorf("failed to inject xlsx %s: %w", base, err)
	}

	// Preserva índices já existentes em sharedStrings.xml para não invalidar outras abas.
	shared := make([]string, len(sheet.shared))
	copy(shared, sheet.shared)
	sharedIndex := make(map[string]int, len(shared))
	for i, s := range shared {
		if _, exists := sharedIndex[s]; !exists {
			sharedIndex[s] = i
		}
	}
	intern := func(s string) int {
		if idx, ok := sharedIndex[s]; ok {
			return idx
		}
		idx := len(shared)
		shared = append(shared, s)
		sharedIndex[s] = idx
		return idx
	}

	type rawEdit struct {
		start, end int
		repl       string
	}
	var edits []rawEdit
	anyTranslated := false
	for _, c := range sheet.cells {
		list := editsByCell[c.ref]
		updated := c.text
		cellChanged := false
		if len(list) > 0 {
			sort.Slice(list, func(i, j int) bool { return list[i].sp.Start > list[j].sp.Start })
			for _, ed := range list {
				if ed.sp.Start < 0 || ed.sp.End > len(updated) || ed.sp.Start > ed.sp.End {
					continue
				}
				updated = updated[:ed.sp.Start] + ed.target + updated[ed.sp.End:]
				cellChanged = true
			}
		}
		if cellChanged {
			anyTranslated = true
		}
		// Converte células alteradas e células inlineStr para sharedStrings (t="s").
		if !cellChanged && c.cellType != "inlineStr" {
			continue
		}
		idx := intern(updated)
		edits = append(edits, rawEdit{
			start: c.start,
			end:   c.end,
			repl:  formatSharedStrCell(c.ref, c.style, idx),
		})
	}
	if !anyTranslated || len(edits) == 0 {
		return originalData, nil
	}

	sort.Slice(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	newXML := make([]byte, len(sheet.sheetXML))
	copy(newXML, sheet.sheetXML)
	for _, ed := range edits {
		if ed.start < 0 || ed.end > len(newXML) || ed.start > ed.end {
			continue
		}
		buf := make([]byte, 0, len(newXML)-(ed.end-ed.start)+len(ed.repl))
		buf = append(buf, newXML[:ed.start]...)
		buf = append(buf, ed.repl...)
		buf = append(buf, newXML[ed.end:]...)
		newXML = buf
	}

	updates := map[string][]byte{
		sheet.sheetPath:        newXML,
		"xl/sharedStrings.xml": buildSharedStringsXML(shared),
	}
	return updateXLSXZip(originalData, updates)
}

func formatSharedStrCell(ref, style string, idx int) string {
	var b strings.Builder
	b.WriteString(`<c r="`)
	b.WriteString(ref)
	b.WriteByte('"')
	if style != "" {
		b.WriteString(` s="`)
		b.WriteString(style)
		b.WriteByte('"')
	}
	b.WriteString(` t="s"><v>`)
	b.WriteString(strconv.Itoa(idx))
	b.WriteString(`</v></c>`)
	return b.String()
}

func buildSharedStringsXML(items []string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="`)
	b.WriteString(strconv.Itoa(len(items)))
	b.WriteString(`" uniqueCount="`)
	b.WriteString(strconv.Itoa(len(items)))
	b.WriteString(`">`)
	for _, s := range items {
		if needsSpacePreserve(s) {
			b.WriteString(`<si><t xml:space="preserve">`)
		} else {
			b.WriteString(`<si><t>`)
		}
		writeXMLCharData(&b, s)
		b.WriteString(`</t></si>`)
	}
	b.WriteString(`</sst>`)
	return []byte(b.String())
}

func needsSpacePreserve(s string) bool {
	if s == "" {
		return false
	}
	first, last := s[0], s[len(s)-1]
	return first == ' ' || first == '\t' || last == ' ' || last == '\t'
}

// writeXMLCharData escapa apenas &, < e > (preservando quebras de linha e aspas
// literais dentro de <t>, como o Excel faz) e remove bytes de controle inválidos em XML 1.0.
func writeXMLCharData(b *strings.Builder, s string) {
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 {
				b.WriteRune(r)
			}
		}
	}
}

func updateXLSXZip(zipData []byte, updates map[string][]byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, err
	}

	present := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		present[f.Name] = true
	}

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	written := make(map[string]bool, len(updates))

	writeEntry := func(hdr zip.FileHeader, content []byte) error {
		hdr.CompressedSize = 0
		hdr.CompressedSize64 = 0
		hdr.UncompressedSize = 0
		hdr.UncompressedSize64 = 0
		hdr.CRC32 = 0
		if hdr.Method != zip.Store {
			hdr.Method = zip.Deflate
		}
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}

	addingSharedStrings := !present["xl/sharedStrings.xml"] && updates["xl/sharedStrings.xml"] != nil
	for _, f := range zr.File {
		if newContent, ok := updates[f.Name]; ok {
			if err := writeEntry(f.FileHeader, newContent); err != nil {
				_ = zw.Close()
				return nil, err
			}
			written[f.Name] = true
			continue
		}
		if addingSharedStrings && (f.Name == "[Content_Types].xml" || f.Name == "xl/_rels/workbook.xml.rels") {
			rc, err := f.Open()
			if err != nil {
				_ = zw.Close()
				return nil, err
			}
			raw, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				_ = zw.Close()
				return nil, err
			}
			if f.Name == "[Content_Types].xml" {
				raw = ensureSharedStringsContentType(raw)
			} else {
				raw = ensureSharedStringsRel(raw)
			}
			if err := writeEntry(f.FileHeader, raw); err != nil {
				_ = zw.Close()
				return nil, err
			}
			continue
		}
		if err := zw.Copy(f); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}

	// Adiciona entradas novas (ex.: xl/sharedStrings.xml quando o original usava só inlineStr).
	newNames := make([]string, 0, len(updates))
	for name := range updates {
		if !written[name] {
			newNames = append(newNames, name)
		}
	}
	sort.Strings(newNames)
	for _, name := range newNames {
		hdr := zip.FileHeader{Name: name, Method: zip.Deflate}
		if err := writeEntry(hdr, updates[name]); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func ensureSharedStringsContentType(raw []byte) []byte {
	if bytes.Contains(raw, []byte("sharedStrings.xml")) {
		return raw
	}
	tag := []byte(`<Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>`)
	idx := bytes.LastIndex(raw, []byte("</Types>"))
	if idx < 0 {
		return raw
	}
	out := make([]byte, 0, len(raw)+len(tag))
	out = append(out, raw[:idx]...)
	out = append(out, tag...)
	out = append(out, raw[idx:]...)
	return out
}

func ensureSharedStringsRel(raw []byte) []byte {
	if bytes.Contains(raw, []byte("sharedStrings.xml")) {
		return raw
	}
	tag := []byte(`<Relationship Id="rIdSharedStrings" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>`)
	idx := bytes.LastIndex(raw, []byte("</Relationships>"))
	if idx < 0 {
		return raw
	}
	out := make([]byte, 0, len(raw)+len(tag))
	out = append(out, raw[:idx]...)
	out = append(out, tag...)
	out = append(out, raw[idx:]...)
	return out
}

func parseXLSXSheet(data []byte) (*xlsxSheet, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		entries[f.Name] = f
	}
	readEntry := func(name string) ([]byte, error) {
		f, ok := entries[name]
		if !ok {
			return nil, nil
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}

	bookXML, err := readEntry("xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	relsXML, err := readEntry("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, err
	}
	sheetPath := resolveFirstSheetPath(bookXML, relsXML)
	sheetXML, err := readEntry(sheetPath)
	if err != nil {
		return nil, err
	}
	if sheetXML == nil && sheetPath != "xl/worksheets/sheet1.xml" {
		sheetPath = "xl/worksheets/sheet1.xml"
		sheetXML, err = readEntry(sheetPath)
		if err != nil {
			return nil, err
		}
	}
	if sheetXML == nil {
		return nil, fmt.Errorf("worksheet %q not found", sheetPath)
	}

	var shared []string
	if ssXML, err := readEntry("xl/sharedStrings.xml"); err == nil && ssXML != nil {
		shared, err = parseSharedStrings(ssXML)
		if err != nil {
			return nil, err
		}
	}

	cells, err := scanSheetCells(sheetXML, shared)
	if err != nil {
		return nil, err
	}
	textCols, hasHeader := detectXLSXTextColumns(cells)
	return &xlsxSheet{
		sheetPath: sheetPath,
		sheetXML:  sheetXML,
		shared:    shared,
		cells:     cells,
		textCols:  textCols,
		hasHeader: hasHeader,
	}, nil
}

func resolveFirstSheetPath(bookXML, relsXML []byte) string {
	const fallback = "xl/worksheets/sheet1.xml"
	if len(bookXML) == 0 || len(relsXML) == 0 {
		return fallback
	}
	var rid string
	dec := xml.NewDecoder(bytes.NewReader(bookXML))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sheet" {
			continue
		}
		for _, a := range se.Attr {
			if a.Name.Local == "id" {
				rid = a.Value
				break
			}
		}
		if rid != "" {
			break
		}
	}
	if rid == "" {
		return fallback
	}

	dec = xml.NewDecoder(bytes.NewReader(relsXML))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		var id, target string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Target":
				target = a.Value
			}
		}
		if id == rid && target != "" {
			if strings.HasPrefix(target, "/") {
				return strings.TrimPrefix(target, "/")
			}
			return path.Clean("xl/" + target)
		}
	}
	return fallback
}

func parseSharedStrings(data []byte) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out []string
	var cur strings.Builder
	inSI, inRPh, inT := false, false, false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "rPh":
				inRPh = true
			case "t":
				if inSI && !inRPh {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				out = append(out, cur.String())
				inSI = false
			case "rPh":
				inRPh = false
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT {
				cur.Write(t)
			}
		}
	}
	return out, nil
}

func scanSheetCells(sheetXML []byte, shared []string) ([]xlsxCell, error) {
	dec := xml.NewDecoder(bytes.NewReader(sheetXML))
	var cells []xlsxCell
	curRowNum := 0
	for {
		prevOff := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "row":
			curRowNum++
			for _, a := range se.Attr {
				if a.Name.Local == "r" {
					if n, err := strconv.Atoi(a.Value); err == nil {
						curRowNum = n
					}
				}
			}
		case "c":
			var ref, cellType, style string
			for _, a := range se.Attr {
				switch a.Name.Local {
				case "r":
					ref = a.Value
				case "t":
					cellType = a.Value
				case "s":
					style = a.Value
				}
			}
			// Localiza o '<c' exato a partir de prevOff.
			relStart := bytes.Index(sheetXML[prevOff:], []byte("<c"))
			if relStart < 0 {
				continue
			}
			cellStart := int(prevOff) + relStart

			// Lê o interior de <c> até o </c> correspondente.
			depth := 1
			inIS, inRPh, inT, inV := false, false, false, false
			var tBuf, vBuf strings.Builder
			for depth > 0 {
				inner, err := dec.Token()
				if err != nil {
					return nil, err
				}
				switch it := inner.(type) {
				case xml.StartElement:
					depth++
					switch it.Name.Local {
					case "is":
						inIS = true
					case "rPh":
						inRPh = true
					case "t":
						if inIS && !inRPh {
							inT = true
						}
					case "v":
						inV = true
					}
				case xml.EndElement:
					depth--
					switch it.Name.Local {
					case "is":
						inIS = false
					case "rPh":
						inRPh = false
					case "t":
						inT = false
					case "v":
						inV = false
					}
				case xml.CharData:
					if inT {
						tBuf.Write(it)
					} else if inV {
						vBuf.Write(it)
					}
				}
			}
			cellEnd := int(dec.InputOffset())

			var text string
			switch cellType {
			case "inlineStr":
				text = tBuf.String()
			case "s":
				if idx, err := strconv.Atoi(strings.TrimSpace(vBuf.String())); err == nil && idx >= 0 && idx < len(shared) {
					text = shared[idx]
				}
			case "str":
				text = vBuf.String()
			default:
				continue
			}
			if ref == "" {
				continue
			}
			col, row := parseCellRef(ref, curRowNum)
			cells = append(cells, xlsxCell{
				ref:      ref,
				style:    style,
				cellType: cellType,
				row:      row,
				col:      col,
				text:     text,
				start:    cellStart,
				end:      cellEnd,
			})
		}
	}
	return cells, nil
}

func parseCellRef(ref string, fallbackRow int) (col, row int) {
	i := 0
	for i < len(ref) && ((ref[i] >= 'A' && ref[i] <= 'Z') || (ref[i] >= 'a' && ref[i] <= 'z')) {
		ch := ref[i]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		col = col*26 + int(ch-'A'+1)
		i++
	}
	if col > 0 {
		col--
	}
	if i < len(ref) {
		if n, err := strconv.Atoi(ref[i:]); err == nil {
			row = n
		}
	}
	if row == 0 {
		row = fallbackRow
	}
	return col, row
}

// detectXLSXTextColumns segue a convenção de ExternMessage.js:
// coluna A (0) é o ID; colunas cujo cabeçalho na linha 1 começa com "メモ" ou "memo"
// são anotações de trabalho ignoradas pelo jogo; as demais colunas com cabeçalho
// contêm os textos traduzíveis (ex.: personalidades/idiomas).
func detectXLSXTextColumns(cells []xlsxCell) (map[int]bool, bool) {
	row1 := make(map[int]string)
	maxCol := 0
	for _, c := range cells {
		if c.col > maxCol {
			maxCol = c.col
		}
		if c.row == 1 {
			row1[c.col] = strings.TrimSpace(c.text)
		}
	}

	hasMemoCol := false
	for col, h := range row1 {
		if col >= 1 && isMemoHeader(h) {
			hasMemoCol = true
			break
		}
	}
	a1 := strings.ToLower(row1[0])
	isHeaderA1 := a1 == "名前" || a1 == "id" || a1 == "key" || a1 == "name" || a1 == "guid" || a1 == "メッセージid"
	hasHeader := hasMemoCol || (isHeaderA1 && len(row1) >= 2)

	textCols := make(map[int]bool)
	if hasHeader {
		for col, h := range row1 {
			if col >= 1 && h != "" && !isMemoHeader(h) {
				textCols[col] = true
			}
		}
		if len(textCols) == 0 {
			textCols[1] = true
		}
		return textCols, true
	}

	// Sem linha de cabeçalho: trata todas as colunas após a coluna A (ou col 1).
	for col := 1; col <= maxCol; col++ {
		textCols[col] = true
	}
	if len(textCols) == 0 {
		textCols[1] = true
	}
	return textCols, false
}

func isMemoHeader(h string) bool {
	s := strings.TrimSpace(h)
	return strings.HasPrefix(s, "メモ") || strings.HasPrefix(strings.ToLower(s), "memo")
}
