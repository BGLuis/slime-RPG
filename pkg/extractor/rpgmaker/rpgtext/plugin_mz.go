package rpgtext

import (
	"regexp"
	"sort"
	"strings"
)

// --- Comando de plugin MZ (357) ---

var (
	mzTechnicalKeys = toSet(
		"switchTypeEX", "switchIdEX", "targetIdEX", "variableIdEX",
		"loop", "smooth", "volume", "reload", "autoplay", "finishSwitch",
		"fileName", "pitch", "pan", "wait", "repeat", "skippable",
		"WordWrap", "FontFace", "FontSize", "TextSpeed", "AutoColor",
		"MessageRows", "MessageWidth", "ChoiceLineHeight", "ChoiceRows",
		"switchType", "variableId", "value", "operation", "operand",
		"image", "picture", "icon", "se", "bgm", "bgs", "me", "seName", "meName",
		"windowPosition", "direction", "id", "animationType", "customPattern",
		"cellNumber", "frameNumber", "fade", "pictureNumber", "align",
		"position", "type", "mode", "easing", "color", "opacity", "blendMode",
	)
	mzTextKeys     = toSet("text", "message", "description", "title", "name", "label", "tooltip", "help", "content", "body")
	mzTextSuffixes = []string{"text", "message", "description", "title", "label", "tooltip", "help", "content", "body"}
	mzCJKRE        = regexp.MustCompile(`[\x{3040}-\x{9fff}]`)

	// "se" e "me" (efeitos sonoros) só valem como nome inteiro ou última palavra
	// (battleSe, battle_se, 決定SE): como simples sufixo, casariam com "name" e "theme".
	mzSoundEffectRE = regexp.MustCompile(`(?:^|[^\p{Lu}\p{Ll}])(?i:se|me)$|\p{Ll}[SM][Ee]$|\p{Lu}[SM]e$`)
	mzAssetFileRE   = regexp.MustCompile(`(?i)\.(?:png|jpe?g|webp|ogg|m4a|wav|mp3|webm|mp4|ttf|otf|woff2?|efkefc)$`)
)

func mzIsTextKey(key string) bool {
	k := strings.ToLower(key)
	if mzTextKeys[k] {
		return true
	}
	for _, sfx := range mzTextSuffixes {
		if strings.HasSuffix(k, sfx) {
			return true
		}
	}
	return false
}

// MZPluginTextKeys segue o PluginStrategyMZ do Python: chaves de texto ou valores
// com cara de frase (espaço, pontuação ou CJK), nunca chaves técnicas.
func MZPluginTextKeys(args map[string]any) []string {
	var keys []string
	for _, key := range sortedKeys(args) {
		if IsTechnicalMZKey(key) {
			continue
		}
		val, ok := args[key].(string)
		if !ok {
			continue
		}
		ctx := Param
		if mzIsTextKey(key) {
			ctx = Dialogue
		}
		if IsTechnicalOrCode(val, ctx) || isTechnicalMZValue(val) {
			continue
		}
		if mzIsTextKey(key) || strings.Contains(val, " ") || strings.ContainsAny(val, ".,;:!?　、。！？") || mzCJKRE.MatchString(val) {
			keys = append(keys, key)
		}
	}
	return keys
}

// IsTechnicalMZKey indica se o argumento de um comando de plugin MZ guarda um id,
// arquivo ou script, e nunca texto visível.
func IsTechnicalMZKey(key string) bool {
	if mzTechnicalKeys[key] {
		return true
	}
	name := strings.TrimSpace(key)
	if mzSoundEffectRE.MatchString(name) {
		return true
	}
	k := strings.ToLower(name)
	if k == "id" || k == "ids" || strings.HasSuffix(k, "id") || strings.HasSuffix(k, "ids") {
		return true
	}
	for _, sfx := range []string{"filename", "imagename", "picturename", "facename", "parallaxname", "fontname", "bgmname", "bgsname", "skin", "bgm", "bgs", "script", "formula", "switch", "variable"} {
		if strings.HasSuffix(k, sfx) {
			return true
		}
	}
	return false
}

func isTechnicalMZValue(val string) bool {
	t := strings.TrimSpace(val)
	if t == "" {
		return true
	}
	// Array JSON de IDs/números (ex.: "[\"82\",\"106\",\"360\"]")
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !mzCJKRE.MatchString(t) {
		return true
	}
	if mzAssetFileRE.MatchString(t) {
		return true
	}
	if mzCJKRE.MatchString(t) || strings.Contains(t, " ") {
		return false
	}
	// Paths ("voice/redlight/system_5") ou identificadores snake/camelCase ("onaniFuta")
	if strings.Contains(t, "/") || strings.Contains(t, "_") {
		return true
	}
	hasUpper, hasLower := false, false
	for i, r := range t {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				hasUpper = true
			}
		} else if r >= 'a' && r <= 'z' {
			hasLower = true
		}
	}
	return hasUpper && hasLower
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
