package validator

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
)

// healCSVFile corrige aspas incompatíveis com ExternMessage.js ("") preservando
// as traduções com aspas tipográficas e restaurando apenas linhas que ainda quebrem.
func healCSVFile(curData, origData []byte) ([]byte, string, int, bool) {
	// Se o arquivo atual tem "" que não existia no original (gerado por csv.Writer),
	// tenta primeiro substituir "" dentro de blocos :script por " e fora por “/”.
	curStr := string(curData)
	origStr := string(origData)
	if strings.Contains(curStr, `""`) && !strings.Contains(origStr, `""`) {
		fixedStr, fixedCount := fixDoubledCSVQuotes(curStr)
		if csvPassesExternMessage([]byte(fixedStr)) && !strings.Contains(fixedStr, `""`) {
			return []byte(fixedStr), fmt.Sprintf("aspas dobradas corrigidas em %d ocorrência(s)", fixedCount), fixedCount, true
		}
	}

	curClean := jsonedit.StripBOM(curData)
	origClean := jsonedit.StripBOM(origData)
	hasBOM := len(curClean) != len(curData)

	curRecs, err1 := readAllCSV(curClean)
	origRecs, err2 := readAllCSV(origClean)
	if err1 != nil || err2 != nil {
		return origData, "CSV inválido restaurado do original", 1, true
	}

	sanitized := 0
	for r := range curRecs {
		for c := range curRecs[r] {
			if strings.ContainsRune(curRecs[r][c], '"') {
				origVal := ""
				if r < len(origRecs) && c < len(origRecs[r]) {
					origVal = origRecs[r][c]
				}
				if curRecs[r][c] != origVal && !strings.ContainsRune(origVal, '"') {
					curRecs[r][c] = replaceASCIIQuotes(curRecs[r][c])
					sanitized++
				}
			}
		}
	}

	out, err := writeAllCSV(curRecs, hasBOM, origData)
	if err == nil && csvPassesExternMessage(out) && !strings.Contains(string(out), `""`) {
		return out, fmt.Sprintf("aspas incompatíveis com ExternMessage corrigidas em %d célula(s)", sanitized), sanitized, true
	}

	return origData, "CSV restaurado do original por falha de compatibilidade", len(curRecs), true
}

func fixDoubledCSVQuotes(s string) (string, int) {
	lines := strings.Split(s, "\n")
	inScript := false
	count := 0
	for i, line := range lines {
		t := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if strings.HasPrefix(strings.ToLower(t), ":script") {
			inScript = true
		} else if strings.EqualFold(t, ":end") {
			inScript = false
		}
		if !strings.Contains(line, `""`) {
			continue
		}
		if inScript {
			count += strings.Count(line, `""`)
			lines[i] = strings.ReplaceAll(line, `""`, `"`)
		} else {
			count += strings.Count(line, `""`)
			lines[i] = replaceDoubledQuotes(line)
		}
	}
	return strings.Join(lines, "\n"), count
}

func replaceDoubledQuotes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	open := true
	for i := 0; i < len(s); i++ {
		if s[i] == '"' && i+1 < len(s) && s[i+1] == '"' {
			if open {
				b.WriteRune('“')
			} else {
				b.WriteRune('”')
			}
			open = !open
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func csvPassesExternMessage(raw []byte) bool {
	text := strings.ReplaceAll(string(jsonedit.StripBOM(raw)), "\r\n", "\n")
	for _, row := range parseExternMessageCSV(text) {
		if len(row) > 0 && row[0] != "" && strings.ContainsRune(row[0], '[') {
			return false
		}
	}
	return true
}

func readAllCSV(clean []byte) ([][]string, error) {
	r := csv.NewReader(bytes.NewReader(clean))
	r.Comma = ','
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	return r.ReadAll()
}

func writeAllCSV(records [][]string, hasBOM bool, origTemplate []byte) ([]byte, error) {
	var buf bytes.Buffer
	if hasBOM {
		buf.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	crlf := bytes.Contains(origTemplate, []byte("\r\n"))
	w := csv.NewWriter(&buf)
	w.UseCRLF = crlf
	if err := w.WriteAll(records); err != nil {
		return nil, err
	}
	if len(origTemplate) > 0 {
		s := string(jsonedit.StripBOM(origTemplate))
		nl := "\n"
		if crlf {
			nl = "\r\n"
		}
		extra := 0
		for strings.HasSuffix(s, nl) {
			s = strings.TrimSuffix(s, nl)
			extra++
		}
		if extra > 1 {
			buf.WriteString(strings.Repeat(nl, extra-1))
		}
	}
	return buf.Bytes(), nil
}

func replaceASCIIQuotes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	open := true
	for _, r := range s {
		if r == '"' {
			if open {
				b.WriteRune('“')
			} else {
				b.WriteRune('”')
			}
			open = !open
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
