package json

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

var (
	// Arquivos padrão do RPG Maker que nunca contêm texto visível ao jogador.
	customExcludedFiles = map[string]bool{
		"animations.json": true,
		"tilesets.json":   true,
		"package.json":    true,
	}

	// Chaves de objetos/campos técnicos ou de anotação do desenvolvedor ignoradas
	// integralmente em JSONs auxiliares dentro de data/.
	customIgnoredKeys = map[string]bool{
		"note": true, "notes": true, "memo": true, "comment": true, "comments": true,
		"made": true, "version": true, "updated": true, "created": true,
		"id": true, "key": true, "code": true,
		"bg": true, "endbg": true, "img": true, "image": true, "images": true,
		"picture": true, "base": true, "icon": true, "face": true,
		"font": true, "color": true, "align": true,
		"se": true, "bgm": true, "bgs": true, "me": true, "voice": true, "voices": true,
		"sounds": true, "audio": true, "alias": true, "files": true,
		"path": true, "file": true, "filename": true, "src": true, "url": true, "href": true,
		"items": true, "wear": true, "parts": true, "look": true, "ch": true, "chars": true,
		"seikaku": true, "sw": true, "var": true, "switch": true, "variable": true,
		"ce": true, "stage": true, "values": true,
	}

	// Chaves que carregam texto visível em JSONs auxiliares de UI/plugins.
	customTextKeys = map[string]bool{
		"name": true, "title": true, "label": true, "text": true, "head": true,
		"heading": true, "subtitle": true, "last": true, "next": true, "back": true,
		"role": true, "clear": true, "thanks": true, "prefix": true, "suffix": true,
		"description": true, "desc": true, "message": true, "messages": true,
		"caption": true, "hint": true, "help": true, "summary": true, "content": true,
	}

	// Mapas cujos valores diretos (strings ou listas de strings) são rótulos/termos de UI.
	customTextMapKeys = map[string]bool{
		"terms": true, "labels": true, "mapnames": true, "typenames": true,
		"texts": true, "messages": true, "uitext": true,
	}
)

// isCustomDataJSON reconhece arquivos JSON auxiliares dentro da pasta data/
// (ex.: data/CompanyTerms.json, www/data/Setsumei.json) excluindo arquivos
// técnicos do RPG Maker e cópias de backup do editor.
func isCustomDataJSON(filePath string) bool {
	if !strings.EqualFold(filepath.Ext(filePath), ".json") {
		return false
	}
	slash := filepath.ToSlash(filePath)
	parts := strings.Split(slash, "/")
	inDataDir := false
	for _, seg := range parts[:len(parts)-1] {
		if strings.EqualFold(seg, "data") {
			inDataDir = true
			break
		}
	}
	if !inDataDir {
		return false
	}
	base := strings.ToLower(parts[len(parts)-1])
	if customExcludedFiles[base] {
		return false
	}
	if strings.HasPrefix(base, "map_") || strings.HasPrefix(base, "test_") {
		return false
	}
	for _, marker := range []string{"コピー", " - copy", "_copy", "(copy)", "backup"} {
		if strings.Contains(base, marker) {
			return false
		}
	}
	return true
}

func (e *MVExtractor) extractCustomDataJSON(c *collector, raw any) {
	walkCustomJSON(c, "", "", raw, false)
}

func walkCustomJSON(c *collector, ptr, key string, val any, inTextMap bool) {
	switch v := val.(type) {
	case map[string]any:
		// Mapas de rótulos (ex.: CompanyTerms.terms, Setsumei.labels, ProfileText.typeNames)
		// expõem seus filhos string diretamente como texto de interface.
		childTextMap := customTextMapKeys[strings.ToLower(key)]
		for _, k := range sortedKeys(v) {
			if isIgnoredCustomKey(k) {
				continue
			}
			nextPtr := ptr + "/" + jsonedit.EscapePointer(k)
			walkCustomJSON(c, nextPtr, k, v[k], childTextMap)
		}
	case []any:
		for i, item := range v {
			nextPtr := fmt.Sprintf("%s/%d", ptr, i)
			switch item.(type) {
			case string:
				walkCustomJSON(c, nextPtr, key, item, inTextMap)
			default:
				// Objetos dentro de arrays (ex.: ProfileText.labels[{text, x, y}])
				// usam suas próprias chaves para decidir o que é texto.
				walkCustomJSON(c, nextPtr, "", item, false)
			}
		}
	case string:
		lowerKey := strings.ToLower(key)
		if !inTextMap && !customTextKeys[lowerKey] {
			return
		}
		if !isTranslatableCustomJSONString(v) {
			return
		}
		kind := model.KindMenu
		if lowerKey == "text" || lowerKey == "description" || lowerKey == "desc" || lowerKey == "message" || lowerKey == "content" || lowerKey == "summary" {
			kind = model.KindDialogue
		}
		id := strings.TrimPrefix(ptr, "/")
		c.addSpan("custom:"+id, ptr, rpgtext.Whole(v), kind, map[string]any{"field": key})
	}
}

func isIgnoredCustomKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" || strings.HasPrefix(k, "_") {
		return true
	}
	return customIgnoredKeys[k]
}

func isTranslatableCustomJSONString(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || !isTranslatableText(trimmed) {
		return false
	}
	if strings.HasPrefix(trimmed, "#") || strings.ContainsAny(trimmed, `/\`) {
		// Permite escapes do RPG Maker (\CT[...], \V[...]) quando há texto além do código,
		// mas rejeita caminhos de asset como "UI/UI-Kensa-Haikei".
		if strings.ContainsRune(trimmed, '/') {
			return false
		}
	}
	if rpgtext.IsTechnicalOrCode(trimmed, rpgtext.Param) {
		return false
	}
	if cjkRE.MatchString(trimmed) {
		return true
	}
	if strings.ContainsRune(trimmed, ' ') {
		return strings.ContainsFunc(trimmed, unicode.IsLetter)
	}
	runes := []rune(trimmed)
	if len(runes) <= 2 || !unicode.IsUpper(runes[0]) || !isAlpha(runes) || hasInternalUpper(runes) {
		return false
	}
	return true
}
