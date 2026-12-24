package validator

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
)

// runtimeRunner executa o smoke test headless; existe como variável de pacote
// para permitir testes unitários determinísticos de healRuntimeByBisect.
var runtimeRunner = runRuntimeInternal

func errorIssueSignatures(issues []Issue) map[string]bool {
	sigs := make(map[string]bool)
	for _, it := range issues {
		if it.Severity == SeverityError {
			sigs[string(it.Category)+"|"+it.File+"|"+it.Message] = true
		}
	}
	return sigs
}

func hasNewErrorIssues(issues []Issue, baseline map[string]bool) bool {
	for _, it := range issues {
		if it.Severity == SeverityError && !baseline[string(it.Category)+"|"+it.File+"|"+it.Message] {
			return true
		}
	}
	return false
}

// healRuntimeByBisect usa busca binária nos arquivos modificados (e dentro do arquivo
// culpado) para isolar erros que só aparecem durante o boot headless. Com ctx cancelado
// todo teste falha: a busca para, os arquivos em teste voltam ao conteúdo recebido e os
// culpados já confirmados ficam com o original.
func healRuntimeByBisect(ctx context.Context, gameDir, webRoot, origWebRoot string, opts Options, candidateFiles []string, emit func(string)) []HealAction {
	if emit == nil {
		emit = func(string) {}
	}
	candidates := collectChangedCandidates(webRoot, origWebRoot, candidateFiles)
	if len(candidates) == 0 {
		return nil
	}

	type pair struct {
		rel  string
		cur  []byte
		orig []byte
	}
	files := make([]pair, 0, len(candidates))
	for _, rel := range candidates {
		c, err1 := os.ReadFile(filepath.Join(webRoot, filepath.FromSlash(rel)))
		o, err2 := os.ReadFile(filepath.Join(origWebRoot, filepath.FromSlash(rel)))
		if err1 == nil && err2 == nil && !bytes.Equal(c, o) {
			files = append(files, pair{rel: rel, cur: c, orig: o})
		}
	}
	if len(files) == 0 {
		return nil
	}

	applyMask := func(useOrig []bool) {
		for i, f := range files {
			data := f.cur
			if useOrig[i] {
				data = f.orig
			}
			_ = os.WriteFile(filepath.Join(webRoot, filepath.FromSlash(f.rel)), data, 0o644)
		}
	}

	// Mede os erros pré-existentes no estado original (ex.: 404 de assets mobile
	// que não existem no build desktop) para isolar apenas erros novos da tradução.
	allOrig := make([]bool, len(files))
	for i := range allOrig {
		allOrig[i] = true
	}
	applyMask(allOrig)
	rtOrig, err := runtimeRunner(ctx, webRoot, opts)
	if err != nil || rtOrig == nil || !rtOrig.Ran || ctx.Err() != nil {
		applyMask(make([]bool, len(files)))
		return nil
	}
	baseline := errorIssueSignatures(rtOrig.Issues)

	testClean := func(useOrig []bool) bool {
		applyMask(useOrig)
		rt, err := runtimeRunner(ctx, webRoot, opts)
		return err == nil && rt != nil && rt.Ran && !hasNewErrorIssues(rt.Issues, baseline)
	}

	// Se o estado traduzido só reproduz erros já presentes no original, restaura
	// a tradução e não desfaz nada sem evidência.
	if testClean(make([]bool, len(files))) && ctx.Err() == nil {
		emit("Auto-correção runtime: erro também ocorre nos arquivos originais; traduções preservadas")
		return nil
	}

	// Isola o menor conjunto de arquivos culpados usando busca binária iterativa.
	culprits := make([]bool, len(files))
	for first := true; ; first = false {
		if !first && testClean(culprits) {
			break
		}
		var active []int
		for i, c := range culprits {
			if !c {
				active = append(active, i)
			}
		}
		if len(active) == 0 {
			break
		}
		lo, hi := 0, len(active)-1
		for lo < hi && ctx.Err() == nil {
			mid := (lo + hi) / 2
			probe := append([]bool(nil), culprits...)
			for k := 0; k <= mid; k++ {
				probe[active[k]] = true
			}
			if testClean(probe) {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		if ctx.Err() != nil {
			break
		}
		culprits[active[lo]] = true
	}

	var actions []HealAction
	applyMask(culprits)
	for i, isCulprit := range culprits {
		if !isCulprit {
			continue
		}
		f := files[i]
		// Tenta cura granular dentro do arquivo culpado (CSV ou JSON strings) antes de deixar inteiro revertido.
		desc := "arquivo revertido ao original por erro em runtime"
		reverted := 1
		if strings.HasSuffix(strings.ToLower(f.rel), ".json") || f.rel == "js/plugins.js" {
			if n, ok := bisectJSONStrings(ctx, webRoot, f.rel, f.cur, f.orig, opts, baseline); ok {
				desc = fmt.Sprintf("%d string(s) isolada(s) e revertida(s) por busca binária", n)
				reverted = n
			}
		}
		if ctx.Err() != nil {
			// A busca dentro do arquivo não terminou: ele fica inteiro revertido.
			desc, reverted = "arquivo revertido ao original por erro em runtime", 1
			_ = os.WriteFile(filepath.Join(webRoot, filepath.FromSlash(f.rel)), f.orig, 0o644)
		}
		emit(fmt.Sprintf("Auto-correção runtime em %s: %s", f.rel, desc))
		actions = append(actions, HealAction{File: f.rel, Description: desc, Reverted: reverted})
	}
	return actions
}

func bisectJSONStrings(ctx context.Context, webRoot, rel string, curData, origData []byte, opts Options, baseline map[string]bool) (int, bool) {
	if rel != "js/plugins.js" && !strings.HasSuffix(strings.ToLower(rel), ".json") {
		return 0, false
	}
	curSlice, origSlice := curData, origData
	prefix, suffix := []byte(nil), []byte(nil)
	if rel == "js/plugins.js" {
		cs, ce := bytes.IndexByte(curData, '['), bytes.LastIndexByte(curData, ']')
		osIdx, oeIdx := bytes.IndexByte(origData, '['), bytes.LastIndexByte(origData, ']')
		if cs < 0 || ce < cs || osIdx < 0 || oeIdx < osIdx {
			return 0, false
		}
		prefix, suffix = curData[:cs], curData[ce+1:]
		curSlice, origSlice = curData[cs:ce+1], origData[osIdx:oeIdx+1]
	}

	curVals, err1 := jsonedit.Strings(curSlice)
	origVals, err2 := jsonedit.Strings(origSlice)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	origByPtr := make(map[string]string, len(origVals))
	for _, v := range origVals {
		origByPtr[v.Pointer] = v.Value
	}
	type diff struct {
		ptr, cur, orig string
	}
	var diffs []diff
	for _, v := range curVals {
		if ov, ok := origByPtr[v.Pointer]; ok && ov != v.Value {
			diffs = append(diffs, diff{ptr: v.Pointer, cur: v.Value, orig: ov})
		}
	}
	if len(diffs) <= 1 {
		return len(diffs), len(diffs) == 1
	}

	targetPath := filepath.Join(webRoot, filepath.FromSlash(rel))
	testSubset := func(revertMask []bool) bool {
		repl := make(map[string]string)
		for i, d := range diffs {
			if revertMask[i] {
				repl[d.ptr] = d.orig
			}
		}
		body := curSlice
		if len(repl) > 0 {
			var err error
			body, err = jsonedit.ReplaceStrings(curSlice, repl)
			if err != nil {
				return false
			}
		}
		full := body
		if prefix != nil {
			full = append(append(append([]byte(nil), prefix...), body...), suffix...)
		}
		if os.WriteFile(targetPath, full, 0o644) != nil {
			return false
		}
		rt, err := runtimeRunner(ctx, webRoot, opts)
		return err == nil && rt != nil && rt.Ran && !hasNewErrorIssues(rt.Issues, baseline)
	}

	reverted := make([]bool, len(diffs))
	for {
		if ctx.Err() != nil {
			return 0, false
		}
		if testSubset(reverted) {
			break
		}
		var active []int
		for i, r := range reverted {
			if !r {
				active = append(active, i)
			}
		}
		if len(active) == 0 {
			return 0, false
		}
		lo, hi := 0, len(active)-1
		for lo < hi && ctx.Err() == nil {
			mid := (lo + hi) / 2
			probe := append([]bool(nil), reverted...)
			for k := 0; k <= mid; k++ {
				probe[active[k]] = true
			}
			if testSubset(probe) {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		reverted[active[lo]] = true
	}

	count := 0
	for _, r := range reverted {
		if r {
			count++
		}
	}
	return count, count > 0
}

func collectChangedCandidates(webRoot, origWebRoot string, explicit []string) []string {
	if len(explicit) > 0 {
		var out []string
		for _, rel := range explicit {
			out = append(out, filepath.ToSlash(rel))
		}
		return out
	}
	var out []string
	if _, err := os.Stat(filepath.Join(webRoot, "js", "plugins.js")); err == nil {
		out = append(out, "js/plugins.js")
	}
	_ = filepath.WalkDir(filepath.Join(webRoot, "data"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".csv" && ext != ".json" {
			return nil
		}
		rel, _ := filepath.Rel(webRoot, p)
		rel = filepath.ToSlash(rel)
		if _, err := os.Stat(filepath.Join(origWebRoot, filepath.FromSlash(rel))); err == nil {
			out = append(out, rel)
		}
		return nil
	})
	return out
}
