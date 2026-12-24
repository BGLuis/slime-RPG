package validator

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
)

var nonAssetKeywords = map[string]bool{
	"true": true, "false": true, "null": true, "none": true, "auto": true, "default": true,
}

func validatePluginsJS(webRoot, origWebRoot string, assets *AssetIndex, report *Report) {
	rel := "js/plugins.js"
	curPath := filepath.Join(webRoot, "js", "plugins.js")
	curRaw, err := os.ReadFile(curPath)
	if err != nil {
		return
	}
	curPlugins, err := parsePluginsArray(curRaw)
	if err != nil {
		report.Add(Issue{
			Severity: SeverityError,
			Category: CategoryJSON,
			File:     rel,
			Message:  fmt.Sprintf("plugins.js inválido: %v", err),
		})
		return
	}

	var origPlugins []map[string]any
	origByName := make(map[string]map[string]any)
	if origWebRoot != "" {
		if origRaw, err := os.ReadFile(filepath.Join(origWebRoot, "js", "plugins.js")); err == nil {
			if parsed, err := parsePluginsArray(origRaw); err == nil {
				origPlugins = parsed
				for _, p := range origPlugins {
					if name, _ := p["name"].(string); name != "" {
						origByName[name] = p
					}
				}
			}
		}
	}

	for idx, plugin := range curPlugins {
		if plugin["status"] != true {
			continue
		}
		name, _ := plugin["name"].(string)
		if name == "" {
			name = strconv.Itoa(idx)
		}
		params, _ := plugin["parameters"].(map[string]any)
		// A injeção preserva a ordem do array, então a mesma posição é o par exato;
		// o nome só serve de fallback porque um plugin pode aparecer mais de uma vez
		// com parâmetros diferentes (ex.: MOG_TitleCommands).
		origPlugin := origByName[name]
		if idx < len(origPlugins) {
			if origName, _ := origPlugins[idx]["name"].(string); origName == name {
				origPlugin = origPlugins[idx]
			}
		}
		var origParams map[string]any
		if origPlugin != nil {
			origParams, _ = origPlugin["parameters"].(map[string]any)
		}
		for _, k := range sortedMapKeys(params) {
			var origVal any
			if origParams != nil {
				origVal = origParams[k]
			}
			validatePluginValue(rel, name+"."+k, k, params[k], origVal, assets, report)
		}
	}
}

func validatePluginValue(rel, loc, key string, cur, orig any, assets *AssetIndex, report *Report) {
	switch c := cur.(type) {
	case string:
		if xtokRE.MatchString(c) {
			report.Add(Issue{
				Severity:   SeverityError,
				Category:   CategoryPlaceholder,
				File:       rel,
				Location:   loc,
				Translated: c,
				Message:    "placeholder __XTOK_ residual encontrado em parâmetro de plugin",
			})
		}

		origStr, hasOrig := orig.(string)
		if hasOrig {
			if origSub, ok := parseNestedJSON(origStr); ok {
				curSub, okCur := parseNestedJSON(c)
				if !okCur {
					report.Add(Issue{
						Severity:   SeverityError,
						Category:   CategoryJSON,
						File:       rel,
						Location:   loc,
						Source:     origStr,
						Translated: c,
						Message:    "JSON aninhado de parâmetro de plugin foi corrompido",
					})
					return
				}
				validatePluginValue(rel, loc, key, curSub, origSub, assets, report)
				return
			}
		} else if curSub, ok := parseNestedJSON(c); ok {
			validatePluginValue(rel, loc, key, curSub, nil, assets, report)
			return
		}

		// Se o valor mudou em relação ao original (ou mesmo sem original), checa scripts e assets.
		changed := hasOrig && c != origStr

		// 1. Validação de Script/Expressão JS
		if hasOrig {
			if changed && (IsScriptParamKey(key) || IsLikelyJS(origStr)) && ValidateJS(origStr) == nil {
				if msg := CheckTranslatedJS(origStr, c); msg != "" {
					report.Add(Issue{
						Severity:   SeverityError,
						Category:   CategoryScript,
						File:       rel,
						Location:   loc,
						Source:     origStr,
						Translated: c,
						Message:    msg,
					})
					return
				}
			}
		} else if IsScriptParamKey(key) && strings.TrimSpace(c) != "" {
			if err := ValidateJS(c); err != nil {
				report.Add(Issue{
					Severity:   SeverityError,
					Category:   CategoryScript,
					File:       rel,
					Location:   loc,
					Translated: c,
					Message:    fmt.Sprintf("sintaxe JavaScript inválida em parâmetro %s: %v", key, err),
				})
				return
			}
		}

		// 2. Validação de Asset (imagens/áudios/skins)
		if !assets.IsEmpty() {
			if hasOrig {
				if changed && (IsAssetParamKey(key) || assets.Exists(origStr)) && assets.Exists(origStr) && !assets.Exists(c) {
					report.Add(Issue{
						Severity:   SeverityError,
						Category:   CategoryAsset,
						File:       rel,
						Location:   loc,
						Source:     origStr,
						Translated: c,
						Message:    fmt.Sprintf("asset %q referenciado pelo parâmetro foi traduzido para %q e não existe no disco", origStr, c),
					})
					return
				}
			} else if IsAssetParamKey(key) && looksLikeAssetName(c) && !assets.Exists(c) {
				report.Add(Issue{
					Severity:   SeverityWarning,
					Category:   CategoryAsset,
					File:       rel,
					Location:   loc,
					Translated: c,
					Message:    fmt.Sprintf("arquivo de asset %q não encontrado em img/ ou audio/", c),
				})
				return
			}
		}

	case []any:
		origSlice, _ := orig.([]any)
		for i, item := range c {
			var origItem any
			if i < len(origSlice) {
				origItem = origSlice[i]
			}
			validatePluginValue(rel, fmt.Sprintf("%s[%d]", loc, i), key, item, origItem, assets, report)
		}
	case map[string]any:
		origMap, _ := orig.(map[string]any)
		for _, k := range sortedMapKeys(c) {
			var origItem any
			if origMap != nil {
				origItem = origMap[k]
			}
			validatePluginValue(rel, loc+"."+k, k, c[k], origItem, assets, report)
		}
	}
}

func looksLikeAssetName(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" || nonAssetKeywords[strings.ToLower(t)] {
		return false
	}
	if _, err := strconv.ParseFloat(t, 64); err == nil {
		return false
	}
	if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		return false
	}
	return true
}

func parsePluginsArray(data []byte) ([]map[string]any, error) {
	s := string(jsonedit.StripBOM(data))
	start := strings.Index(s, "[")
	end := strings.LastIndex(s, "]")
	if start == -1 || end < start || !strings.Contains(strings.ToLower(s[:start]), "plugins") {
		return nil, fmt.Errorf("array $plugins não encontrado")
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(s[start:end+1]), &out); err != nil {
		return nil, err
	}
	return out, nil
}
