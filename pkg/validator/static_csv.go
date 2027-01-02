package validator

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
)

// validateRPGCSVFiles verifica se CSVs dentro de data/ (ex.: data/unique/*.csv)
// são compatíveis com o parser do ExternMessage.js (que não suporta aspas dobradas ""
// dentro de células e rejeita '[' ou números puros na coluna 0 de MessageID).
func validateRPGCSVFiles(ctx context.Context, webRoot string, report *Report) {
	dataDir := filepath.Join(webRoot, "data")
	_ = filepath.WalkDir(dataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || ctx.Err() != nil {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".csv") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(webRoot, path)
		rel = filepath.ToSlash(rel)

		text := strings.ReplaceAll(string(jsonedit.StripBOM(raw)), "\r\n", "\n")
		rows := parseExternMessageCSV(text)
		reported := false
		for i, row := range rows {
			if len(row) == 0 || row[0] == "" {
				continue
			}
			id := row[0]
			if strings.ContainsRune(id, '[') {
				report.Add(Issue{
					Severity: SeverityError,
					Category: CategoryCSV,
					File:     rel,
					Location: fmt.Sprintf("row:%d", i),
					Message:  fmt.Sprintf("MessageID inválido para ExternMessage (provável aspa dupla \"\" quebrando célula CSV): %q", truncateStr(id, 60)),
				})
				reported = true
				break
			}
		}
		if !reported && strings.Contains(text, `""`) {
			report.Add(Issue{
				Severity: SeverityError,
				Category: CategoryCSV,
				File:     rel,
				Message:  `aspas dobradas "" detectadas em CSV (incompatível com parser de ExternMessage.js)`,
			})
		}
		return nil
	})
}

func truncateStr(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

// validateRPGXLSXFiles verifica se planilhas .xlsx em data/ (ex.: ExternMessage.xlsx)
// continuam sendo arquivos ZIP válidos com XML bem-formado e sem placeholders residuais.
func validateRPGXLSXFiles(ctx context.Context, webRoot string, report *Report) {
	dataDir := filepath.Join(webRoot, "data")
	_ = filepath.WalkDir(dataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || ctx.Err() != nil {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".xlsx") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(webRoot, path)
		rel = filepath.ToSlash(rel)

		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			report.Add(Issue{
				Severity: SeverityError,
				Category: CategoryCSV,
				File:     rel,
				Message:  fmt.Sprintf("XLSX inválido (ZIP corrompido): %v", err),
			})
			return nil
		}
		foundSheet := false
		for _, f := range zr.File {
			isSheet := strings.HasPrefix(f.Name, "xl/worksheets/") && strings.HasSuffix(f.Name, ".xml")
			isShared := f.Name == "xl/sharedStrings.xml"
			if !isSheet && !isShared {
				continue
			}
			if isSheet {
				foundSheet = true
			}
			rc, err := f.Open()
			if err != nil {
				report.Add(Issue{
					Severity: SeverityError,
					Category: CategoryCSV,
					File:     rel,
					Location: f.Name,
					Message:  fmt.Sprintf("não foi possível abrir planilha %s: %v", f.Name, err),
				})
				continue
			}
			data, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				report.Add(Issue{
					Severity: SeverityError,
					Category: CategoryCSV,
					File:     rel,
					Location: f.Name,
					Message:  fmt.Sprintf("erro ao ler planilha %s: %v", f.Name, err),
				})
				continue
			}
			dec := xml.NewDecoder(bytes.NewReader(data))
			for {
				if _, err := dec.Token(); err == io.EOF {
					break
				} else if err != nil {
					report.Add(Issue{
						Severity: SeverityError,
						Category: CategoryCSV,
						File:     rel,
						Location: f.Name,
						Message:  fmt.Sprintf("XML inválido na planilha %s: %v", f.Name, err),
					})
					break
				}
			}
			if xtokRE.Match(data) {
				report.Add(Issue{
					Severity: SeverityError,
					Category: CategoryPlaceholder,
					File:     rel,
					Location: f.Name,
					Message:  "placeholder __XTOK_ residual encontrado na planilha XLSX",
				})
			}
		}
		if !foundSheet {
			report.Add(Issue{
				Severity: SeverityError,
				Category: CategoryCSV,
				File:     rel,
				Message:  "nenhuma planilha xl/worksheets/*.xml encontrada no XLSX",
			})
		}
		return nil
	})
}
