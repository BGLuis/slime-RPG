package json

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

// OpCodes do RPG Maker MV/MZ tratados pelo extrator (os mesmos da versão Python).
// Comentários (108/408) e rótulos (118) ficam de fora por padrão (anotações de
// desenvolvedor e saltos), exceto tags de texto conhecidas em 108/408 (ex.: <EventNotice:...>).
const (
	CodeShowText        = 401
	CodeComment         = 108
	CodeCommentMore     = 408
	CodeScrollTextLine  = 405
	CodeShowChoices     = 102
	CodeShowName        = 101 // MZ adicionou nome do locutor no parâmetro índice 4
	CodeScrollText      = 105
	CodeControlVars     = 122
	CodeSetMoveRoute    = 205
	CodeChangeName      = 320
	CodeChangeNickname  = 324
	CodeChangeProfile   = 325
	CodeScript          = 355
	CodePluginMV        = 356
	CodePluginMZ        = 357
	CodeChoiceBranch    = 402
	CodeRouteStep       = 505
	CodeScriptMore      = 655
	routeScriptStepCode = 45
)

var (
	rxMapFile     = regexp.MustCompile(`(?i)^Map\d+\.json$`)
	rxActorsFile  = regexp.MustCompile(`(?i)^Actors\.json$`)
	rxTroopsFile  = regexp.MustCompile(`(?i)^Troops\.json$`)
	rxCommonFile  = regexp.MustCompile(`(?i)^CommonEvents\.json$`)
	rxSystemFile  = regexp.MustCompile(`(?i)^System\.json$`)
	rxDbFiles     = regexp.MustCompile(`(?i)^(Classes|Skills|Items|Weapons|Armors|Enemies|States)\.json$`)
	rxMapInfos    = regexp.MustCompile(`(?i)^MapInfos\.json$`)
	rxKRDMsgFile  = regexp.MustCompile(`(?i)^msg_\d+\.json$`)
	rxKRDDBFile   = regexp.MustCompile(`(?i)^db_\d+\.json$`)
	rxKRDWordFile = regexp.MustCompile(`(?i)^word_\d+\.json$`)

	formatCodePatterns = masking.DefaultRPGPatterns()
)

// MVExtractor é o extrator especializado em arquivos JSON do RPG Maker MV e MZ.
type MVExtractor struct{}

func NewMVExtractor() *MVExtractor {
	return &MVExtractor{}
}

// CanHandle verifica se o arquivo é um formato JSON, plugins.js, CSV de eventos ou HTML de plugin
// suportado pelo RPG Maker MV/MZ.
func (e *MVExtractor) CanHandle(filePath string) bool {
	base := filepath.Base(filePath)
	return rxMapFile.MatchString(base) ||
		rxCommonFile.MatchString(base) ||
		rxActorsFile.MatchString(base) ||
		rxDbFiles.MatchString(base) ||
		rxMapInfos.MatchString(base) ||
		rxTroopsFile.MatchString(base) ||
		rxSystemFile.MatchString(base) ||
		rxKRDMsgFile.MatchString(base) ||
		rxKRDDBFile.MatchString(base) ||
		rxKRDWordFile.MatchString(base) ||
		rxPluginsFile.MatchString(base) ||
		isCSVFile(base) ||
		isXLSXFile(base) ||
		isHTMLFile(base) ||
		isCustomDataJSON(filePath)
}

// collector acumula segmentos guardando no contexto o JSON Pointer do texto,
// que o Inject usa para reescrever só aquela string.
type collector struct {
	base     string
	segments []*model.Segment
}

// add extrai a string inteira.
func (c *collector) add(id, pointer, text string, kind model.SegmentKind, ctx map[string]any) {
	if rpgtext.IsTechnicalOrCode(text, rpgtext.Dialogue) {
		return
	}
	c.addSpan(id, pointer, rpgtext.Whole(text), kind, ctx)
}

// addSpans extrai trechos de uma string; com mais de um trecho, cada um ganha um
// sufixo no id.
func (c *collector) addSpans(id, pointer string, spans []rpgtext.Span, kind model.SegmentKind, ctx func() map[string]any) {
	for i, sp := range spans {
		spanID := id
		if len(spans) > 1 {
			spanID = fmt.Sprintf("%s/%d", id, i)
		}
		c.addSpan(spanID, pointer, sp, kind, ctx())
	}
}

func (c *collector) addSpan(id, pointer string, sp rpgtext.Span, kind model.SegmentKind, ctx map[string]any) {
	if !isTranslatableText(sp.Source) {
		return
	}
	if ctx == nil {
		ctx = map[string]any{}
	}
	ctx["pointer"] = pointer
	ctx["span"] = sp
	seg, err := model.NewSegment(fmt.Sprintf("%s#%s", c.base, id), sp.Source, kind, ctx, nil)
	if err == nil {
		c.segments = append(c.segments, seg)
	}
}

// isTranslatableText descarta textos vazios ou compostos só de códigos de
// formato (ex.: escolhas "\picture[yes]" ou "\M[\V[31]]"), que não têm nada a traduzir.
func isTranslatableText(text string) bool {
	if rpgtext.IsPureControlCodes(text) {
		return false
	}
	rest := rpgtext.StripNestedControlCodes(text)
	for _, p := range formatCodePatterns {
		rest = p.ReplaceAllString(rest, "")
	}
	return strings.TrimSpace(rest) != ""
}

// Extract extrai os segmentos traduzíveis do arquivo JSON, plugins.js, CSV ou HTML.
func (e *MVExtractor) Extract(filePath string, data []byte) ([]*model.Segment, error) {
	base := filepath.Base(filePath)
	if rxPluginsFile.MatchString(base) {
		return e.extractPluginsJs(base, data)
	}
	if isCSVFile(base) {
		return e.extractUskCSV(filePath, data)
	}
	if isXLSXFile(base) {
		return e.extractXLSX(filePath, data)
	}
	if isHTMLFile(base) {
		return e.extractHTML(base, data)
	}

	var raw any
	if err := json.Unmarshal(jsonedit.StripBOM(data), &raw); err != nil {
		return nil, fmt.Errorf("failed to parse json %s: %w", base, err)
	}

	c := &collector{base: base}
	switch {
	case rxMapFile.MatchString(base):
		e.extractMap(c, raw)
	case rxCommonFile.MatchString(base):
		e.extractCommonEvents(c, raw)
	case rxTroopsFile.MatchString(base):
		e.extractTroops(c, raw)
	case rxActorsFile.MatchString(base):
		e.extractDB(c, raw, actorFields)
	case rxDbFiles.MatchString(base):
		e.extractDB(c, raw, dbFields)
	case rxMapInfos.MatchString(base):
		e.extractDB(c, raw, mapInfoFields)
	case rxSystemFile.MatchString(base), rxKRDWordFile.MatchString(base):
		e.extractSystem(c, raw)
	case rxKRDMsgFile.MatchString(base):
		e.extractKRDMsg(c, raw)
	case rxKRDDBFile.MatchString(base):
		e.extractKRDDB(c, raw)
	case isCustomDataJSON(filePath):
		e.extractCustomDataJSON(c, raw)
	}
	return c.segments, nil
}

// Inject reinjeta as traduções resolvidas substituindo apenas as strings (ou os
// trechos de string) traduzidos: formatação, ordem das chaves, números e BOM
// ficam intactos.
func (e *MVExtractor) Inject(filePath string, originalData []byte, segments []*model.Segment) ([]byte, error) {
	base := filepath.Base(filePath)
	if rxPluginsFile.MatchString(base) {
		return e.injectPluginsJs(base, originalData, segments)
	}
	if isCSVFile(base) {
		return e.injectUskCSV(filePath, originalData, segments)
	}
	if isXLSXFile(base) {
		return e.injectXLSX(filePath, originalData, segments)
	}
	if isHTMLFile(base) {
		return e.injectHTML(base, originalData, segments)
	}

	type edit struct {
		sp     rpgtext.Span
		target string
	}
	edits := make(map[string][]edit)
	nested := make(map[string][]pluginEdit)
	for _, s := range segments {
		if !s.IsResolved() || s.Target() == s.Source() || !strings.HasPrefix(s.ID(), base+"#") {
			continue
		}
		if raw, ok := s.ContextValue("pointers"); ok {
			if chain, ok := raw.([]string); ok && len(chain) > 1 {
				nested[chain[0]] = append(nested[chain[0]], newPluginEdit(s, chain[1:]))
			}
			continue
		}
		ptr, ok := s.ContextValue("pointer")
		if !ok {
			continue
		}
		sp, _ := s.ContextValue("span")
		ed := edit{target: s.Target()}
		if v, ok := sp.(rpgtext.Span); ok {
			ed.sp = v
		} else {
			ed.sp = rpgtext.Whole(s.Source())
		}
		edits[ptr.(string)] = append(edits[ptr.(string)], ed)
	}
	if len(edits) == 0 && len(nested) == 0 {
		return originalData, nil
	}

	values, err := jsonedit.Strings(originalData)
	if err != nil {
		return nil, fmt.Errorf("failed to inject json %s: %w", base, err)
	}
	original := make(map[string]string, len(values))
	for _, v := range values {
		original[v.Pointer] = v.Value
	}

	replacements := make(map[string]string, len(edits))
	for ptr, list := range edits {
		value, ok := original[ptr]
		if !ok {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].sp.Start > list[j].sp.Start })
		for _, ed := range list {
			if ed.sp.End > len(value) || ed.sp.Start > ed.sp.End {
				continue
			}
			value = value[:ed.sp.Start] + ed.sp.Encode(ed.target) + value[ed.sp.End:]
		}
		replacements[ptr] = value
	}
	for ptr, list := range nested {
		inner, ok := original[ptr]
		if !ok {
			continue
		}
		updated, err := applyPluginEdits([]byte(inner), list)
		if err != nil {
			return nil, fmt.Errorf("failed to inject json %s: %w", base, err)
		}
		replacements[ptr] = string(updated)
	}

	out, err := jsonedit.ReplaceStrings(originalData, replacements)
	if err != nil {
		return nil, fmt.Errorf("failed to inject json %s: %w", base, err)
	}
	return out, nil
}

// --- Mapas, eventos comuns e tropas ---

func (e *MVExtractor) extractMap(c *collector, raw any) {
	m, ok := raw.(map[string]any)
	if !ok {
		return
	}

	if disp, ok := m["displayName"].(string); ok {
		c.add("map:displayName", "/displayName", disp, model.KindMenu, map[string]any{"field": "displayName"})
	}

	// "events" costuma ser um array com null no índice 0, mas mapas vazios trazem
	// false/null e alguns editores gravam um objeto indexado por id.
	forEachEntry(m["events"], func(key string, evRaw any) {
		ev, ok := evRaw.(map[string]any)
		if !ok {
			return
		}
		e.extractPages(c, fmt.Sprintf("event:%s", key), "/events/"+jsonedit.EscapePointer(key), ev["pages"])
	})
}

func (e *MVExtractor) extractCommonEvents(c *collector, raw any) {
	forEachEntry(raw, func(key string, ceRaw any) {
		ce, ok := ceRaw.(map[string]any)
		if !ok {
			return
		}
		if list, ok := ce["list"].([]any); ok {
			e.extractCommandList(c, fmt.Sprintf("commonevent:%s", key), "/"+key+"/list", list)
		}
	})
}

func (e *MVExtractor) extractTroops(c *collector, raw any) {
	forEachEntry(raw, func(key string, troopRaw any) {
		troop, ok := troopRaw.(map[string]any)
		if !ok {
			return
		}
		e.extractPages(c, fmt.Sprintf("troop:%s", key), "/"+key, troop["pages"])
	})
}

func (e *MVExtractor) extractPages(c *collector, idPrefix, ptrPrefix string, pagesRaw any) {
	pages, ok := pagesRaw.([]any)
	if !ok {
		return
	}
	for pageIdx, pageRaw := range pages {
		page, ok := pageRaw.(map[string]any)
		if !ok {
			continue
		}
		if list, ok := page["list"].([]any); ok {
			e.extractCommandList(c,
				fmt.Sprintf("%s/page:%d", idPrefix, pageIdx),
				fmt.Sprintf("%s/pages/%d/list", ptrPrefix, pageIdx),
				list)
		}
	}
}

// forEachEntry percorre um array (chave = índice) ou um objeto (chaves em ordem
// numérica); qualquer outro valor é ignorado.
func forEachEntry(container any, fn func(key string, value any)) {
	switch v := container.(type) {
	case []any:
		for i, item := range v {
			fn(strconv.Itoa(i), item)
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			ni, errI := strconv.Atoi(keys[i])
			nj, errJ := strconv.Atoi(keys[j])
			if errI == nil && errJ == nil {
				return ni < nj
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys {
			fn(k, v[k])
		}
	}
}

func (e *MVExtractor) extractCommandList(c *collector, idPrefix, ptrPrefix string, list []any) {
	for cmdIdx := 0; cmdIdx < len(list); cmdIdx++ {
		cmd, ok := list[cmdIdx].(map[string]any)
		if !ok {
			continue
		}
		codeFloat, ok := cmd["code"].(float64)
		if !ok {
			continue
		}
		code := int(codeFloat)
		params, ok := cmd["parameters"].([]any)
		if !ok || len(params) == 0 {
			continue
		}

		id := fmt.Sprintf("%s/cmd:%d", idPrefix, cmdIdx)
		ptr := fmt.Sprintf("%s/%d/parameters", ptrPrefix, cmdIdx)
		ctx := func() map[string]any { return map[string]any{"code": code} }
		param := func(i int) (string, bool) {
			if i >= len(params) {
				return "", false
			}
			s, ok := params[i].(string)
			return s, ok
		}

		switch code {
		case CodeShowText, CodeScrollTextLine:
			if text, ok := param(0); ok {
				c.addSpans(id, ptr+"/0", rpgtext.ShowTextSpans(text), model.KindDialogue, ctx)
			}
		case CodeComment, CodeCommentMore:
			if text, ok := param(0); ok {
				c.addSpans(id, ptr+"/0", rpgtext.NoteSpans(text), model.KindDialogue, ctx)
			}
		case CodeShowName:
			// O parâmetro 0 é o arquivo da face; o MZ guarda o locutor no índice 4.
			for i := 1; i < len(params); i++ {
				if text, ok := param(i); ok {
					sid := fmt.Sprintf("%s/param:%d", id, i)
					if i == 4 {
						sid = id + "/speaker"
					}
					c.addSpans(sid, fmt.Sprintf("%s/%d", ptr, i), rpgtext.ShowTextSpans(text), model.KindDialogue, ctx)
				}
			}
		case CodeChangeName, CodeChangeNickname, CodeChangeProfile:
			if text, ok := param(1); ok {
				c.addSpans(id, ptr+"/1", rpgtext.ShowTextSpans(text), model.KindDialogue, ctx)
			}
		case CodeShowChoices:
			if choices, ok := params[0].([]any); ok {
				for cIdx, cRaw := range choices {
					if text, ok := cRaw.(string); ok {
						c.addSpans(fmt.Sprintf("%s/choice:%d", id, cIdx), fmt.Sprintf("%s/0/%d", ptr, cIdx), rpgtext.ChoiceSpans(text), model.KindChoice, ctx)
					}
				}
			}
		case CodeChoiceBranch:
			if text, ok := param(1); ok {
				c.addSpans(id, ptr+"/1", rpgtext.ChoiceSpans(text), model.KindChoice, ctx)
			}
		case CodeScript:
			if text, ok := param(0); ok {
				consumed := e.extractScriptBlock(c, idPrefix, ptrPrefix, list, cmdIdx, text)
				cmdIdx += consumed
			}
		case CodeScriptMore:
			if text, ok := param(0); ok {
				c.addSpans(id, ptr+"/0", rpgtext.ScriptSpans(text), model.KindScript, ctx)
			}
		case CodePluginMV:
			if text, ok := param(0); ok {
				c.addSpans(id, ptr+"/0", rpgtext.PluginMVSpans(text), model.KindScript, ctx)
			}
		case CodePluginMZ:
			if len(params) > 3 {
				if args, ok := params[3].(map[string]any); ok {
					c.addPluginArgs(id, ptr+"/3", args, ctx)
				}
			}
		case CodeControlVars:
			if len(params) >= 5 && params[3] == float64(4) {
				if text, ok := param(4); ok {
					c.addSpans(id, ptr+"/4", rpgtext.ControlVarSpans(text), model.KindScript, ctx)
				}
			}
		case CodeSetMoveRoute:
			if len(params) > 1 {
				if route, ok := params[1].(map[string]any); ok {
					if steps, ok := route["list"].([]any); ok {
						for sIdx, stepRaw := range steps {
							if script, ok := routeScript(stepRaw); ok {
								c.addSpans(fmt.Sprintf("%s/step:%d", id, sIdx), fmt.Sprintf("%s/1/list/%d/parameters/0", ptr, sIdx), rpgtext.ScriptSpans(script), model.KindScript, ctx)
							}
						}
					}
				}
			}
		case CodeRouteStep:
			if script, ok := routeScript(params[0]); ok {
				c.addSpans(id, ptr+"/0/parameters/0", rpgtext.ScriptSpans(script), model.KindScript, ctx)
			}
		}
	}
}

// extractScriptBlock une um comando Script (355) às suas linhas de continuação
// (655) para reconhecer chamadas multilinha (ex.: $gameVariables.setValue) e
// devolve quantos comandos 655 consecutivos foram consumidos.
func (e *MVExtractor) extractScriptBlock(c *collector, idPrefix, ptrPrefix string, list []any, startIdx int, firstLine string) int {
	type scriptLine struct {
		cmdIdx int
		code   int
		start  int
		end    int
	}
	var b strings.Builder
	b.WriteString(firstLine)
	lines := []scriptLine{{cmdIdx: startIdx, code: CodeScript, start: 0, end: len(firstLine)}}

	consumed := 0
	for next := startIdx + 1; next < len(list); next++ {
		nextCmd, ok := list[next].(map[string]any)
		if !ok {
			break
		}
		codeFloat, ok := nextCmd["code"].(float64)
		if !ok || int(codeFloat) != CodeScriptMore {
			break
		}
		nextParams, ok := nextCmd["parameters"].([]any)
		if !ok || len(nextParams) == 0 {
			break
		}
		lineText, ok := nextParams[0].(string)
		if !ok {
			break
		}
		b.WriteByte('\n')
		start := b.Len()
		b.WriteString(lineText)
		lines = append(lines, scriptLine{cmdIdx: next, code: CodeScriptMore, start: start, end: b.Len()})
		consumed++
	}

	spans := rpgtext.ScriptSpans(b.String())
	if len(spans) == 0 {
		return consumed
	}

	perLine := make([][]rpgtext.Span, len(lines))
	lineIdx := 0
	for _, sp := range spans {
		for lineIdx < len(lines) && sp.Start > lines[lineIdx].end {
			lineIdx++
		}
		if lineIdx >= len(lines) || sp.Start < lines[lineIdx].start || sp.End > lines[lineIdx].end {
			continue
		}
		local := sp
		local.Start -= lines[lineIdx].start
		local.End -= lines[lineIdx].start
		perLine[lineIdx] = append(perLine[lineIdx], local)
	}

	for i, line := range lines {
		if len(perLine[i]) == 0 {
			continue
		}
		lineCode := line.code
		c.addSpans(
			fmt.Sprintf("%s/cmd:%d", idPrefix, line.cmdIdx),
			fmt.Sprintf("%s/%d/parameters/0", ptrPrefix, line.cmdIdx),
			perLine[i],
			model.KindScript,
			func() map[string]any { return map[string]any{"code": lineCode} },
		)
	}
	return consumed
}

// addPluginArgs extrai os argumentos de texto de um comando de plugin MZ. Um
// argumento struct ou lista chega como JSON serializado numa string: só as strings
// de texto dentro dele viram segmento, pelo mesmo caminho dos parâmetros struct do
// plugins.js, para o tradutor nunca receber chaves, aspas e colchetes do JSON.
func (c *collector) addPluginArgs(id, ptr string, args map[string]any, ctx func() map[string]any) {
	plain := make(map[string]any, len(args))
	for _, key := range sortedKeys(args) {
		text, isString := args[key].(string)
		sub, isJSON := nestedJSON(text)
		if !isString || !isJSON {
			plain[key] = args[key]
			continue
		}
		if rpgtext.IsTechnicalMZKey(key) {
			continue
		}
		w := pluginWalker{idPrefix: fmt.Sprintf("%s#%s/", c.base, id), kind: model.KindScript}
		w.walk([]string{ptr + "/" + jsonedit.EscapePointer(key)}, "", key, key, sub, false)
		c.segments = append(c.segments, w.segments...)
	}
	for _, key := range rpgtext.MZPluginTextKeys(plain) {
		c.addSpan(id+"/"+key, ptr+"/"+jsonedit.EscapePointer(key), rpgtext.Whole(plain[key].(string)), model.KindScript, ctx())
	}
}

// routeScript devolve o script de um passo de rota "Script" (código 45).
func routeScript(stepRaw any) (string, bool) {
	step, ok := stepRaw.(map[string]any)
	if !ok || step["code"] != float64(routeScriptStepCode) {
		return "", false
	}
	params, ok := step["parameters"].([]any)
	if !ok || len(params) == 0 {
		return "", false
	}
	script, ok := params[0].(string)
	return script, ok
}

// --- Banco de dados (Actors, Items, Skills etc.) ---

type dbField struct {
	key  string
	kind model.SegmentKind
}

var (
	actorFields = []dbField{
		{"name", model.KindDB},
		{"nickname", model.KindDB},
		{"profile", model.KindDialogue},
		{"note", model.KindDB},
	}
	dbFields = []dbField{
		{"name", model.KindDB},
		{"description", model.KindDB},
		{"message1", model.KindDialogue},
		{"message2", model.KindDialogue},
		{"message3", model.KindDialogue},
		{"message4", model.KindDialogue},
		{"note", model.KindDB},
	}
	mapInfoFields = []dbField{
		{"name", model.KindDB},
	}
)

// extractDB extrai os campos de texto de cada registro com nome. Na nota, só o
// conteúdo de tags de texto (<Desc: ...>, <Help: ...>) é traduzido.
func (e *MVExtractor) extractDB(c *collector, raw any, fields []dbField) {
	forEachEntry(raw, func(key string, itemRaw any) {
		item, ok := itemRaw.(map[string]any)
		if !ok {
			return
		}
		if name, _ := item["name"].(string); name == "" {
			return
		}
		for _, f := range fields {
			val, ok := item[f.key].(string)
			if !ok {
				continue
			}
			id := fmt.Sprintf("item:%s/field:%s", key, f.key)
			ptr := fmt.Sprintf("/%s/%s", key, f.key)
			ctx := func() map[string]any { return map[string]any{"field": f.key} }
			if f.key == "note" {
				c.addSpans(id, ptr, rpgtext.NoteSpans(val), f.kind, ctx)
				continue
			}
			c.add(id, ptr, val, f.kind, ctx())
		}
	})
}

// --- System.json ---

// Listas de System.json visíveis ao jogador. switches e variables ficam de fora:
// são nomes internos do editor.
var systemLists = []string{"elements", "skillTypes", "weaponTypes", "armorTypes", "equipTypes"}

func (e *MVExtractor) extractSystem(c *collector, raw any) {
	sys, ok := raw.(map[string]any)
	if !ok {
		return
	}

	for _, key := range []string{"gameTitle", "currencyUnit"} {
		if val, ok := sys[key].(string); ok {
			c.add(key, "/"+key, val, model.KindMenu, nil)
		}
	}
	for _, key := range systemLists {
		e.extractStringList(c, key, "/"+key, sys[key])
	}

	terms, ok := sys["terms"].(map[string]any)
	if !ok {
		return
	}
	for _, key := range []string{"basic", "commands", "params"} {
		e.extractStringList(c, "terms/"+key, "/terms/"+key, terms[key])
	}
	if messages, ok := terms["messages"].(map[string]any); ok {
		forEachEntry(messages, func(k string, vRaw any) {
			if msg, ok := vRaw.(string); ok {
				c.add("terms/messages/"+k, "/terms/messages/"+jsonedit.EscapePointer(k), msg, model.KindMenu, nil)
			}
		})
	}
}

var (
	krdDBSections = []string{"actor", "class", "item", "skill", "weapon", "armor", "enemy", "state"}
	krdDBFields   = []dbField{
		{"name", model.KindDB},
		{"nickname", model.KindDB},
		{"description", model.KindDB},
		{"description_1st", model.KindDB},
		{"description_2nd", model.KindDB},
		{"profile_1st", model.KindDialogue},
		{"profile_2nd", model.KindDialogue},
		{"message1", model.KindDialogue},
		{"message2", model.KindDialogue},
		{"message3", model.KindDialogue},
		{"message4", model.KindDialogue},
	}
)

// extractKRDMsg extrai as mensagens externas (msg_0.json, msg_1.json...) usadas pelo KRD_MZ_Multilingual.
func (e *MVExtractor) extractKRDMsg(c *collector, raw any) {
	m, ok := raw.(map[string]any)
	if !ok {
		return
	}
	for _, k := range sortedKeys(m) {
		val, ok := m[k].(string)
		if !ok {
			continue
		}
		c.addSpans("msg:"+k, "/"+jsonedit.EscapePointer(k), rpgtext.ShowTextSpans(val), model.KindDialogue, func() map[string]any {
			return map[string]any{"key": k}
		})
	}
}

// extractKRDDB extrai os registros de banco de dados externos (db_0.json, db_1.json...) do KRD_MZ_Multilingual.
func (e *MVExtractor) extractKRDDB(c *collector, raw any) {
	m, ok := raw.(map[string]any)
	if !ok {
		return
	}
	for _, section := range krdDBSections {
		items, ok := m[section].([]any)
		if !ok {
			continue
		}
		for i, itemRaw := range items {
			item, ok := itemRaw.(map[string]any)
			if !ok {
				continue
			}
			for _, f := range krdDBFields {
				val, ok := item[f.key].(string)
				if !ok {
					continue
				}
				c.add(
					fmt.Sprintf("krd:%s:%d/field:%s", section, i, f.key),
					fmt.Sprintf("/%s/%d/%s", section, i, f.key),
					val,
					f.kind,
					map[string]any{"section": section, "field": f.key},
				)
			}
		}
	}
}

func (e *MVExtractor) extractStringList(c *collector, idPrefix, ptrPrefix string, listRaw any) {
	list, ok := listRaw.([]any)
	if !ok {
		return
	}
	for i, vRaw := range list {
		if val, ok := vRaw.(string); ok {
			c.add(fmt.Sprintf("%s/%d", idPrefix, i), fmt.Sprintf("%s/%d", ptrPrefix, i), val, model.KindMenu, nil)
		}
	}
}
