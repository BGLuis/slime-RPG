package validator

import "github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"

func healJSONByIssues(curData, origData []byte, issues []Issue) ([]byte, int) {
	bad := badPairs(issues)
	if len(bad) == 0 {
		return curData, 0
	}
	values, err := jsonedit.Strings(curData)
	if err != nil {
		return origData, 1
	}
	origByPtr, err := stringsByPointer(origData)
	if err != nil {
		return curData, 0
	}
	repl := make(map[string]string)
	for _, v := range values {
		if origVal, ok := origByPtr[v.Pointer]; ok && bad[badPair{v.Value, origVal}] {
			repl[v.Pointer] = origVal
		}
	}
	if len(repl) == 0 {
		return curData, 0
	}
	out, err := jsonedit.ReplaceStrings(curData, repl)
	if err != nil {
		return curData, 0
	}
	return out, len(repl)
}
