package validator

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
)

// healPluginsJSByIssues restaura no plugins.js apenas os valores que tiveram
// problemas reportados, comparando cada valor com o original na mesma posição.
func healPluginsJSByIssues(curData, origData []byte, issues []Issue) ([]byte, int) {
	bad := badPairs(issues)
	if len(bad) == 0 {
		return curData, 0
	}

	s := string(curData)
	start := strings.Index(s, "[")
	end := strings.LastIndex(s, "]")
	if start < 0 || end < start {
		return curData, 0
	}
	values, err := jsonedit.Strings(curData[start : end+1])
	if err != nil {
		return curData, 0
	}
	oStart := bytes.IndexByte(origData, '[')
	oEnd := bytes.LastIndexByte(origData, ']')
	if oStart < 0 || oEnd < oStart {
		return curData, 0
	}
	origByPtr, err := stringsByPointer(origData[oStart : oEnd+1])
	if err != nil {
		return curData, 0
	}

	repl := make(map[string]string)
	reverted := 0
	for _, v := range values {
		origVal, ok := origByPtr[v.Pointer]
		if !ok || origVal == v.Value {
			continue
		}
		if bad[badPair{v.Value, origVal}] {
			repl[v.Pointer] = origVal
			reverted++
			continue
		}
		// Caso de JSON aninhado em string do MZ: substitui apenas as strings internas problemáticas.
		sub, okCur := parseNestedJSON(v.Value)
		origSub, okOrig := parseNestedJSON(origVal)
		if okCur && okOrig {
			updated, n := revertNestedStrings(sub, origSub, bad)
			if n > 0 {
				if encoded, err := json.Marshal(updated); err == nil {
					repl[v.Pointer] = string(encoded)
					reverted += n
				}
			}
		}
	}
	if len(repl) == 0 {
		return curData, 0
	}
	arr, err := jsonedit.ReplaceStrings(curData[start:end+1], repl)
	if err != nil {
		return origData, 1
	}
	out := make([]byte, 0, len(curData))
	out = append(out, curData[:start]...)
	out = append(out, arr...)
	out = append(out, curData[end+1:]...)
	return out, reverted
}

func revertNestedStrings(v, orig any, bad map[badPair]bool) (any, int) {
	count := 0
	switch val := v.(type) {
	case string:
		origStr, ok := orig.(string)
		if !ok || origStr == val {
			return val, 0
		}
		if bad[badPair{val, origStr}] {
			return origStr, 1
		}
		sub, okCur := parseNestedJSON(val)
		origSub, okOrig := parseNestedJSON(origStr)
		if okCur && okOrig {
			updated, n := revertNestedStrings(sub, origSub, bad)
			if n > 0 {
				if encoded, err := json.Marshal(updated); err == nil {
					return string(encoded), n
				}
			}
		}
		return val, 0
	case []any:
		origSlice, _ := orig.([]any)
		out := make([]any, len(val))
		for i, item := range val {
			var origItem any
			if i < len(origSlice) {
				origItem = origSlice[i]
			}
			u, n := revertNestedStrings(item, origItem, bad)
			out[i] = u
			count += n
		}
		return out, count
	case map[string]any:
		origMap, _ := orig.(map[string]any)
		out := make(map[string]any, len(val))
		for k, item := range val {
			u, n := revertNestedStrings(item, origMap[k], bad)
			out[k] = u
			count += n
		}
		return out, count
	default:
		return val, 0
	}
}
