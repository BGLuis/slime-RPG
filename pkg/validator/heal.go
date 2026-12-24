package validator

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
)

// HealOptions configura a auto-recuperação cirúrgica após a detecção de falhas.
type HealOptions struct {
	OriginalDir    string
	CandidateFiles []string
	RunRuntime     bool
	SceneTour      bool
	Timeout        Options
	Log            func(string)
}

// HealAction descreve uma reversão ou correção aplicada em um arquivo.
type HealAction struct {
	File        string `json:"file"`
	Description string `json:"description"`
	Reverted    int    `json:"reverted"`
}

// HealResult resume o processo de auto-recuperação.
type HealResult struct {
	Clean   bool         `json:"clean"`
	Actions []HealAction `json:"actions"`
	Report  *Report      `json:"report"`
}

// Heal tenta corrigir automaticamente erros detectados pela validação revertendo
// apenas as partes específicas que quebraram o jogo (usando OriginalDir ou .slime/meta.json).
// Se ctx for cancelado antes do fim, os consertos já concluídos ficam no jogo e voltam
// em Actions, junto com o erro do contexto; Report é o da última verificação completa.
// candidateFiles e Actions usam caminhos relativos a gameDir, com o www/ do RPG Maker MV.
func Heal(ctx context.Context, gameDir string, opts Options, candidateFiles []string, logFn func(string)) (*HealResult, error) {
	origDir := resolveOriginalDir(gameDir, opts.OriginalDir)
	opts.OriginalDir = origDir

	rep, err := Validate(ctx, gameDir, opts)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	res := &HealResult{Report: rep}
	if !rep.HasErrors() {
		res.Clean = true
		return res, nil
	}
	if origDir == "" {
		return res, nil
	}

	webRoot := findWebRoot(gameDir)
	origWebRoot := findWebRoot(origDir)
	if webRoot == "" || origWebRoot == "" {
		return res, nil
	}

	emit := func(msg string) {
		if logFn != nil {
			logFn(msg)
		}
	}

	webDir, err := filepath.Rel(gameDir, webRoot)
	if err != nil {
		return res, err
	}
	record := func(actions []HealAction) {
		for _, act := range actions {
			act.File = path.Join(filepath.ToSlash(webDir), act.File)
			res.Actions = append(res.Actions, act)
		}
	}

	// 1. Correção cirúrgica pelos problemas estáticos já localizados.
	record(healStaticIssues(webRoot, origWebRoot, rep.Issues, emit))

	// Revalida após cura estática.
	rep, err = Validate(ctx, gameDir, opts)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return res, err
	}
	res.Report = rep
	if !rep.HasErrors() {
		res.Clean = true
		return res, nil
	}

	// 2. Se ainda houver erro de runtime (sem localização estática), isola o arquivo
	// e os trechos exatos via busca binária contra o backup original.
	if opts.RunRuntime && rep.RuntimeRan {
		candidates := make([]string, 0, len(candidateFiles))
		for _, file := range candidateFiles {
			rel, err := filepath.Rel(webDir, filepath.FromSlash(file))
			if err != nil {
				return res, err
			}
			candidates = append(candidates, rel)
		}
		record(healRuntimeByBisect(ctx, gameDir, webRoot, origWebRoot, opts, candidates, emit))
		if err := ctx.Err(); err != nil {
			return res, err
		}
		rep, err = Validate(ctx, gameDir, opts)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return res, err
		}
		res.Report = rep
	}

	res.Clean = !res.Report.HasErrors()
	return res, nil
}

func healStaticIssues(webRoot, origWebRoot string, issues []Issue, emit func(string)) []HealAction {
	var actions []HealAction
	byFile := make(map[string][]Issue)
	for _, it := range issues {
		// Num problema de runtime, File pode ser texto da própria página do jogo.
		if it.Severity != SeverityError || !filepath.IsLocal(it.File) {
			continue
		}
		byFile[it.File] = append(byFile[it.File], it)
	}

	for rel, fileIssues := range byFile {
		curPath := filepath.Join(webRoot, filepath.FromSlash(rel))
		origPath := filepath.Join(origWebRoot, filepath.FromSlash(rel))
		origData, err := os.ReadFile(origPath)
		if err != nil {
			continue
		}
		curData, err := os.ReadFile(curPath)
		if err != nil {
			continue
		}

		switch {
		case strings.EqualFold(filepath.Ext(rel), ".csv"):
			fixed, desc, count, ok := healCSVFile(curData, origData)
			if ok && !bytes.Equal(fixed, curData) {
				if os.WriteFile(curPath, fixed, 0o644) == nil {
					emit(fmt.Sprintf("Auto-correção em %s: %s", rel, desc))
					actions = append(actions, HealAction{File: rel, Description: desc, Reverted: count})
				}
			}

		case rel == "js/plugins.js":
			if hasCategory(fileIssues, CategoryJSON) {
				if os.WriteFile(curPath, origData, 0o644) == nil {
					emit("Auto-correção em js/plugins.js: restaurado original devido a JSON inválido")
					actions = append(actions, HealAction{File: rel, Description: "restaurado original (JSON inválido)", Reverted: 1})
				}
				continue
			}
			fixed, count := healPluginsJSByIssues(curData, origData, fileIssues)
			if count > 0 && !bytes.Equal(fixed, curData) {
				if os.WriteFile(curPath, fixed, 0o644) == nil {
					desc := fmt.Sprintf("%d parâmetro(s) revertido(s) ao original", count)
					emit("Auto-correção em js/plugins.js: " + desc)
					actions = append(actions, HealAction{File: rel, Description: desc, Reverted: count})
				}
			}

		case strings.HasPrefix(rel, "data/") && strings.EqualFold(filepath.Ext(rel), ".json"):
			if hasCategory(fileIssues, CategoryJSON) {
				if os.WriteFile(curPath, origData, 0o644) == nil {
					emit(fmt.Sprintf("Auto-correção em %s: restaurado original devido a JSON inválido", rel))
					actions = append(actions, HealAction{File: rel, Description: "restaurado original (JSON inválido)", Reverted: 1})
				}
				continue
			}
			fixed, count := healJSONByIssues(curData, origData, fileIssues)
			if count > 0 && !bytes.Equal(fixed, curData) {
				if os.WriteFile(curPath, fixed, 0o644) == nil {
					desc := fmt.Sprintf("%d trecho(s) revertido(s) ao original", count)
					emit(fmt.Sprintf("Auto-correção em %s: %s", rel, desc))
					actions = append(actions, HealAction{File: rel, Description: desc, Reverted: count})
				}
			}
		}
	}
	return actions
}

func hasCategory(issues []Issue, cat Category) bool {
	for _, it := range issues {
		if it.Category == cat {
			return true
		}
	}
	return false
}

// badPair identifica um valor quebrado pelo par (traduzido, original). Exigir os dois
// lados impede que um issue reverta outros valores que só coincidem com a tradução,
// como "true"/"false" repetidos em dezenas de parâmetros de plugins.
type badPair struct{ translated, source string }

func badPairs(issues []Issue) map[badPair]bool {
	bad := make(map[badPair]bool)
	for _, it := range issues {
		if it.Source != "" && it.Translated != "" && it.Source != it.Translated {
			bad[badPair{it.Translated, it.Source}] = true
		}
	}
	return bad
}

func stringsByPointer(doc []byte) (map[string]string, error) {
	values, err := jsonedit.Strings(doc)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(values))
	for _, v := range values {
		out[v.Pointer] = v.Value
	}
	return out, nil
}
