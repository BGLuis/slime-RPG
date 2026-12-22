package validator

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
)

var (
	controlCodeRE   = regexp.MustCompile(`\\(?:[A-Za-z]+\s*\[[^\]]*\]|(?i:LANGF?END))`)
	rxMapJSON       = regexp.MustCompile(`(?i)^Map\d+\.json$`)
	rxCommonJSON    = regexp.MustCompile(`(?i)^CommonEvents\.json$`)
	rxTroopsJSON    = regexp.MustCompile(`(?i)^Troops\.json$`)
	rxFormulaDBJSON = regexp.MustCompile(`(?i)^(Skills|Items)\.json$`)
)

func validateRPGDataDir(ctx context.Context, webRoot, origWebRoot string, report *Report) {
	dataDir := filepath.Join(webRoot, "data")
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		report.Add(Issue{
			Severity: SeverityError,
			Category: CategoryJSON,
			File:     "data",
			Message:  fmt.Sprintf("não foi possível ler a pasta data/: %v", err),
		})
		return
	}

	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		rel := "data/" + entry.Name()
		raw, err := os.ReadFile(filepath.Join(dataDir, entry.Name()))
		if err != nil {
			report.Add(Issue{Severity: SeverityError, Category: CategoryJSON, File: rel, Message: err.Error()})
			continue
		}

		var parsed any
		if err := json.Unmarshal(jsonedit.StripBOM(raw), &parsed); err != nil {
			report.Add(Issue{
				Severity: SeverityError,
				Category: CategoryJSON,
				File:     rel,
				Message:  fmt.Sprintf("JSON inválido: %v", err),
			})
			continue
		}

		if xtokRE.Match(raw) {
			report.Add(Issue{
				Severity: SeverityError,
				Category: CategoryPlaceholder,
				File:     rel,
				Message:  "placeholder __XTOK_ não restaurado encontrado",
			})
		}

		var origParsed any
		if origWebRoot != "" {
			if origRaw, err := os.ReadFile(filepath.Join(origWebRoot, "data", entry.Name())); err == nil {
				_ = json.Unmarshal(jsonedit.StripBOM(origRaw), &origParsed)
			}
		}

		validateDataScriptsAndRefs(rel, entry.Name(), parsed, origParsed, report)
		if origParsed != nil {
			compareDataControlCodes(rel, parsed, origParsed, "", report)
		}
	}
}

func validateDataScriptsAndRefs(rel, base string, parsed, origParsed any, report *Report) {
	switch {
	case rxMapJSON.MatchString(base):
		m, _ := parsed.(map[string]any)
		origM, _ := origParsed.(map[string]any)
		if m == nil {
			return
		}
		events := indexEntries(m["events"])
		origEvents := map[string]any(nil)
		if origM != nil {
			origEvents = indexEntries(origM["events"])
		}
		for _, k := range sortedMapKeys(events) {
			ev, _ := events[k].(map[string]any)
			if ev == nil {
				continue
			}
			var origEv map[string]any
			if origEvents != nil {
				origEv, _ = origEvents[k].(map[string]any)
			}
			validatePagesScripts(rel, "event:"+k, ev["pages"], getPages(origEv), report)
		}
	case rxCommonJSON.MatchString(base):
		items := indexEntries(parsed)
		origItems := indexEntries(origParsed)
		for _, k := range sortedMapKeys(items) {
			ce, _ := items[k].(map[string]any)
			if ce == nil {
				continue
			}
			list, _ := ce["list"].([]any)
			var origList []any
			if origItems != nil {
				if oce, ok := origItems[k].(map[string]any); ok {
					origList, _ = oce["list"].([]any)
				}
			}
			validateCommandListScripts(rel, "commonevent:"+k, list, origList, report)
		}
	case rxTroopsJSON.MatchString(base):
		items := indexEntries(parsed)
		origItems := indexEntries(origParsed)
		for _, k := range sortedMapKeys(items) {
			tr, _ := items[k].(map[string]any)
			if tr == nil {
				continue
			}
			var origTr map[string]any
			if origItems != nil {
				origTr, _ = origItems[k].(map[string]any)
			}
			validatePagesScripts(rel, "troop:"+k, tr["pages"], getPages(origTr), report)
		}
	case rxFormulaDBJSON.MatchString(base):
		items := indexEntries(parsed)
		origItems := indexEntries(origParsed)
		for _, k := range sortedMapKeys(items) {
			it, _ := items[k].(map[string]any)
			if it == nil {
				continue
			}
			dmg, _ := it["damage"].(map[string]any)
			if dmg == nil {
				continue
			}
			formula, _ := dmg["formula"].(string)
			if strings.TrimSpace(formula) == "" {
				continue
			}
			var origFormula string
			if origItems != nil {
				if oit, ok := origItems[k].(map[string]any); ok {
					if odmg, ok := oit["damage"].(map[string]any); ok {
						origFormula, _ = odmg["formula"].(string)
					}
				}
			}
			if origFormula != "" && formula != origFormula && ValidateJS(origFormula) == nil {
				if msg := CheckTranslatedJS(origFormula, formula); msg != "" {
					report.Add(Issue{
						Severity:   SeverityError,
						Category:   CategoryScript,
						File:       rel,
						Location:   "item:" + k + "/damage.formula",
						Source:     origFormula,
						Translated: formula,
						Message:    msg,
					})
				}
			}
		}
	}
}

func getPages(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m["pages"]
}

func validatePagesScripts(rel, prefix string, pagesRaw, origPagesRaw any, report *Report) {
	pages, _ := pagesRaw.([]any)
	origPages, _ := origPagesRaw.([]any)
	for i, pRaw := range pages {
		p, _ := pRaw.(map[string]any)
		if p == nil {
			continue
		}
		list, _ := p["list"].([]any)
		var origList []any
		if i < len(origPages) {
			if op, ok := origPages[i].(map[string]any); ok {
				origList, _ = op["list"].([]any)
			}
		}
		validateCommandListScripts(rel, fmt.Sprintf("%s/page:%d", prefix, i), list, origList, report)
	}
}

func validateCommandListScripts(rel, prefix string, list, origList []any, report *Report) {
	blocks := collectScriptBlocks(list)
	origBlocks := collectScriptBlocks(origList)
	for i, blk := range blocks {
		if strings.TrimSpace(blk.code) == "" {
			continue
		}
		var origCode string
		if i < len(origBlocks) && origBlocks[i].loc == blk.loc {
			origCode = origBlocks[i].code
		}
		if origCode != "" && origCode == blk.code {
			continue
		}
		if origCode != "" && ValidateJS(origCode) == nil {
			if msg := CheckTranslatedJS(origCode, blk.code); msg != "" {
				report.Add(Issue{
					Severity:   SeverityError,
					Category:   CategoryScript,
					File:       rel,
					Location:   prefix + "/" + blk.loc,
					Source:     origCode,
					Translated: blk.code,
					Message:    msg,
				})
			}
		}
	}
}

type scriptBlock struct {
	loc  string
	code string
}

func collectScriptBlocks(list []any) []scriptBlock {
	var blocks []scriptBlock
	for i := 0; i < len(list); i++ {
		cmd, _ := list[i].(map[string]any)
		if cmd == nil {
			continue
		}
		codeFloat, ok := cmd["code"].(float64)
		if !ok {
			continue
		}
		code := int(codeFloat)
		params, _ := cmd["parameters"].([]any)
		if code == 355 && len(params) > 0 {
			line, _ := params[0].(string)
			var lines = []string{line}
			start := i
			for i+1 < len(list) {
				next, _ := list[i+1].(map[string]any)
				if next == nil || next["code"] != float64(655) {
					break
				}
				np, _ := next["parameters"].([]any)
				if len(np) > 0 {
					if nl, ok := np[0].(string); ok {
						lines = append(lines, nl)
					}
				}
				i++
			}
			blocks = append(blocks, scriptBlock{
				loc:  fmt.Sprintf("cmd:%d", start),
				code: strings.Join(lines, "\n"),
			})
		}
	}
	return blocks
}

func compareDataControlCodes(rel string, cur, orig any, ptr string, report *Report) {
	switch c := cur.(type) {
	case string:
		o, ok := orig.(string)
		if !ok || c == o {
			return
		}
		origCodes := normalizeCodes(controlCodeRE.FindAllString(o, -1))
		if len(origCodes) == 0 {
			return
		}
		curCodes := normalizeCodes(controlCodeRE.FindAllString(c, -1))
		for code, count := range origCodes {
			if curCodes[code] < count {
				report.Add(Issue{
					Severity:   SeverityWarning,
					Category:   CategoryControlCode,
					File:       rel,
					Location:   ptr,
					Source:     o,
					Translated: c,
					Message:    fmt.Sprintf("código de controle %s ausente ou alterado após tradução", code),
				})
				break
			}
		}
	case []any:
		o, ok := orig.([]any)
		if !ok {
			return
		}
		for i := 0; i < len(c) && i < len(o); i++ {
			compareDataControlCodes(rel, c[i], o[i], ptr+"/"+strconv.Itoa(i), report)
		}
	case map[string]any:
		o, ok := orig.(map[string]any)
		if !ok {
			return
		}
		for _, k := range sortedMapKeys(c) {
			if ov, exists := o[k]; exists {
				compareDataControlCodes(rel, c[k], ov, ptr+"/"+k, report)
			}
		}
	}
}

func normalizeCodes(list []string) map[string]int {
	m := make(map[string]int, len(list))
	for _, c := range list {
		norm := strings.ToUpper(strings.ReplaceAll(c, " ", ""))
		m[norm]++
	}
	return m
}

func indexEntries(container any) map[string]any {
	out := make(map[string]any)
	switch v := container.(type) {
	case []any:
		for i, item := range v {
			out[strconv.Itoa(i)] = item
		}
	case map[string]any:
		return v
	}
	return out
}
