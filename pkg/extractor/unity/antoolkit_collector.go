package unity

import (
	"bytes"
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"
	"time"
)

type assetCollector struct {
	pool   *MetadataPool
	langID int

	baseScripts   map[*ObjectEntry]MonoScriptInfo
	bundleScripts map[scriptKey]MonoScriptInfo // de todos os bundles já lidos

	dialogues        []translationJsonDialogue
	seenDialogues    map[string]bool
	uiLocs           []translationJsonUILoc
	seenUILocs       map[string]bool
	localizedStrings []translationLocalizedString
	seenLocStr       map[string]bool
	missions         []translationJsonMission
	seenMissions     map[string]bool
	journals         []translationJsonJournalEntry
	seenJournals     map[string]bool
	items            []translationJsonItem
	seenItems        map[string]bool
	scenes           []translationJsonSceneName
	seenScenes       map[string]bool
	itemClassCache   map[string]bool
	withoutTree      map[string]bool // classes cuja árvore de tipos não pôde ser gerada
	objectRead       map[string]bool // classe com objetos -> se algum deles foi lido
}

// scriptKey identifica um MonoScript de um bundle sem segurar o arquivo dele na memória.
type scriptKey struct {
	file   string // nome em minúsculas, como em externalBase
	pathID int64
}

func newAssetCollector(pool *MetadataPool, langID int) *assetCollector {
	return &assetCollector{
		pool:           pool,
		langID:         langID,
		bundleScripts:  make(map[scriptKey]MonoScriptInfo),
		seenDialogues:  make(map[string]bool),
		seenUILocs:     make(map[string]bool),
		seenLocStr:     make(map[string]bool),
		seenMissions:   make(map[string]bool),
		seenJournals:   make(map[string]bool),
		seenItems:      make(map[string]bool),
		seenScenes:     make(map[string]bool),
		itemClassCache: make(map[string]bool),
		withoutTree:    make(map[string]bool),
		objectRead:     make(map[string]bool),
	}
}

func (c *assetCollector) isItemClass(asm, full string) bool {
	key := asm + "::" + full
	if v, ok := c.itemClassCache[key]; ok {
		return v
	}
	v := c.pool.DerivesFrom(asm, full, "Asuna.Items.Item")
	c.itemClassCache[key] = v
	return v
}

func (c *assetCollector) processBaseFiles(files []*SerializedFile, filesByBase map[string]*SerializedFile) {
	c.baseScripts = readScripts(files)
	c.processFiles(files, c.baseScripts, filesByBase)
}

// As chaves de scripts não ficam no coletor: cada uma segura o arquivo dela inteiro na memória.
func (c *assetCollector) processBundle(files []*SerializedFile, filesByBase map[string]*SerializedFile) {
	scripts := readScripts(files)
	maps.Copy(scripts, c.baseScripts)
	c.processFiles(files, scripts, filesByBase)
}

func (c *assetCollector) addBundleScripts(files []*SerializedFile) {
	for obj, info := range readScripts(files) {
		c.bundleScripts[scriptKey{strings.ToLower(filepath.Base(obj.File.Name)), obj.PathID}] = info
	}
}

// missesScript diz se algum objeto do bundle usa um script de um arquivo que ainda não foi lido.
func (c *assetCollector) missesScript(files []*SerializedFile, filesByBase map[string]*SerializedFile) bool {
	for _, sf := range files {
		for _, obj := range sf.Objects {
			if obj.ClassID != classIDMonoBehaviour {
				continue
			}
			p, err := obj.ReadMonoBehaviourScriptPPtr()
			if err != nil || p.PathID == 0 {
				continue
			}
			base := externalBase(sf, p)
			if base == "" || filesByBase[base] != nil {
				continue
			}
			if _, ok := c.bundleScripts[scriptKey{base, p.PathID}]; !ok {
				return true
			}
		}
	}
	return false
}

func (c *assetCollector) processFiles(files []*SerializedFile, scripts map[*ObjectEntry]MonoScriptInfo, filesByBase map[string]*SerializedFile) {
	for _, sf := range files {
		for _, obj := range sf.Objects {
			if obj.ClassID != classIDMonoBehaviour {
				continue
			}
			info, ok := c.scriptOf(obj, scripts, filesByBase)
			if !ok {
				continue
			}
			full := info.FullName()

			switch {
			case full == "Asuna.Dialogues.Dialogue":
				c.collectDialogue(obj, info)
			case full == "ANToolkit.Localization.UILocalization":
				c.collectUILocalization(obj, info, scripts, filesByBase)
			case full == "ANToolkit.Localization.Translation":
				c.collectLocalizedStrings(obj, info)
			case full == "Asuna.NewMissions.NewMission":
				c.collectMission(obj, info, scripts, filesByBase)
			case full == "Asuna.Journal.JournalEntry":
				c.collectJournalEntry(obj, info)
			case full == "ANToolkit.Level.SceneList":
				c.collectSceneNames(obj, info)
			// Fora das DLLs, isItemClass não reconhece nem a própria classe base.
			case full == "Asuna.Items.Item" || c.isItemClass(info.Assembly, full):
				c.collectItem(obj, info)
			}
		}
	}
}

func readScripts(files []*SerializedFile) map[*ObjectEntry]MonoScriptInfo {
	scripts := make(map[*ObjectEntry]MonoScriptInfo)
	for _, sf := range files {
		for _, obj := range sf.Objects {
			if obj.ClassID == classIDMonoScript {
				if info, err := obj.ReadMonoScript(); err == nil {
					scripts[obj] = info
				}
			}
		}
	}
	return scripts
}

func (c *assetCollector) scriptOf(obj *ObjectEntry, scripts map[*ObjectEntry]MonoScriptInfo, filesByBase map[string]*SerializedFile) (MonoScriptInfo, bool) {
	if obj == nil || obj.ClassID != classIDMonoBehaviour {
		return MonoScriptInfo{}, false
	}
	p, err := obj.ReadMonoBehaviourScriptPPtr()
	if err != nil {
		return MonoScriptInfo{}, false
	}
	if target := ResolvePPtr(obj.File, p, filesByBase); target != nil {
		info, ok := scripts[target]
		return info, ok
	}
	info, ok := c.bundleScripts[scriptKey{externalBase(obj.File, p), p.PathID}]
	return info, ok
}

func (c *assetCollector) readObject(obj *ObjectEntry, info MonoScriptInfo) (map[string]any, error) {
	class := info.FullName()
	var root *TypeNode
	if obj.File.EnableTypeTree && int(obj.TypeID) >= 0 && int(obj.TypeID) < len(obj.File.Types) {
		root = obj.File.Types[obj.TypeID].Root
	}
	if root == nil {
		var err error
		root, err = c.pool.GetMonoBehaviourNode(info.Assembly, class)
		if err != nil {
			c.withoutTree[class] = true
			return nil, err
		}
	}
	val, err := readWith(root, obj)
	c.objectRead[class] = c.objectRead[class] || err == nil
	if err != nil {
		return nil, err
	}
	return asMap(val), nil
}

func readWith(root *TypeNode, obj *ObjectEntry) (any, error) {
	raw, err := obj.RawBytes()
	if err != nil {
		return nil, err
	}
	return ReadValue(root, newBinReader(raw, obj.File.LittleEndian))
}

func (c *assetCollector) readUIText(comp *ObjectEntry, scripts map[*ObjectEntry]MonoScriptInfo, filesByBase map[string]*SerializedFile) string {
	info, ok := c.scriptOf(comp, scripts, filesByBase)
	if !ok {
		return ""
	}
	full := info.FullName()
	switch full {
	case "TMPro.TextMeshProUGUI", "TMPro.TMP_Text", "TMPro.TextMeshPro":
		m, err := c.readObject(comp, info)
		if err == nil {
			return asString(m["m_text"])
		}
	case "UnityEngine.UI.Text":
		m, err := c.readObject(comp, info)
		if err == nil {
			return asString(m["m_Text"])
		}
	}
	return ""
}

func (c *assetCollector) collectDialogue(obj *ObjectEntry, info MonoScriptInfo) {
	m, err := c.readObject(obj, info)
	if err != nil || asBool(m["IgnoreLocalization"]) {
		return
	}
	guid := asString(m["Guid"])
	if guid == "" || c.seenDialogues[guid] {
		return
	}
	var lines []translationJsonLine
	for _, lv := range asSlice(m["Lines"]) {
		lm := asMap(lv)
		if lm == nil || asBool(lm["IgnoreLocalization"]) {
			continue
		}
		lid := asString(lm["LineID"])
		ltxt := asString(lm["Text"])
		var choices []translationJsonChoice
		for _, cv := range asSlice(lm["persistentChoices"]) {
			cm := asMap(cv)
			if cm == nil || asBool(cm["IgnoreLocalization"]) {
				continue
			}
			cid := asString(cm["ChoiceID"])
			ctxt := asString(cm["Text"])
			if ctxt != "" || cid != "" {
				choices = append(choices, translationJsonChoice{
					ChoiceID:     cid,
					OriginalText: ctxt,
					Text:         ctxt,
					Tags:         []any{},
				})
			}
		}
		if choices == nil {
			choices = []translationJsonChoice{}
		}
		if ltxt != "" || len(choices) > 0 {
			lines = append(lines, translationJsonLine{
				LineID:       lid,
				OriginalText: ltxt,
				Text:         ltxt,
				Choices:      choices,
				Tags:         []any{},
			})
		}
	}
	if len(lines) > 0 {
		c.seenDialogues[guid] = true
		c.dialogues = append(c.dialogues, translationJsonDialogue{
			Name:  asString(m["m_Name"]),
			Guid:  guid,
			Lines: lines,
			Tags:  []any{},
		})
	}
}

func (c *assetCollector) collectUILocalization(obj *ObjectEntry, info MonoScriptInfo, scripts map[*ObjectEntry]MonoScriptInfo, filesByBase map[string]*SerializedFile) {
	m, err := c.readObject(obj, info)
	if err != nil || asBool(m["IgnoreTranslation"]) || asBool(m["isPlaceholderText"]) {
		return
	}
	guid := asString(m["guid"])
	if guid == "" || c.seenUILocs[guid] {
		return
	}
	txt := c.uiLocalizationText(obj, m, scripts, filesByBase)
	if txt != "" {
		c.seenUILocs[guid] = true
		c.uiLocs = append(c.uiLocs, translationJsonUILoc{
			Guid:         guid,
			Duplicates:   []string{},
			OriginalText: txt,
			Text:         txt,
			Tags:         []any{},
		})
	}
}

func (c *assetCollector) uiLocalizationText(obj *ObjectEntry, m map[string]any, scripts map[*ObjectEntry]MonoScriptInfo, filesByBase map[string]*SerializedFile) string {
	var txt string
	if fid, pid, ok := asPPtr(m["textMeshPro"]); ok && pid != 0 {
		txt = c.readUIText(ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase), scripts, filesByBase)
	}
	if txt == "" {
		if fid, pid, ok := asPPtr(m["uiText"]); ok && pid != 0 {
			txt = c.readUIText(ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase), scripts, filesByBase)
		}
	}
	if txt == "" {
		if fid, pid, ok := asPPtr(m["m_GameObject"]); ok && pid != 0 {
			goObj := ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase)
			if goObj != nil && goObj.ClassID == classIDGameObject {
				if comps, err := goObj.ReadGameObjectComponents(); err == nil {
					for _, cp := range comps {
						co := ResolvePPtr(goObj.File, cp, filesByBase)
						if t := c.readUIText(co, scripts, filesByBase); t != "" {
							txt = t
							break
						}
					}
				}
			}
		}
	}
	if txt == "" {
		txt = asString(m["_originalText"])
	}
	return txt
}

func (c *assetCollector) collectLocalizedStrings(obj *ObjectEntry, info MonoScriptInfo) {
	m, err := c.readObject(obj, info)
	if err != nil {
		return
	}
	for _, lv := range asSlice(m["Localized"]) {
		lm := asMap(lv)
		if lm == nil {
			continue
		}
		ident := asString(lm["Identifier"])
		orig := asString(lm["originalText"])
		if ident != "" && !c.seenLocStr[ident] {
			c.seenLocStr[ident] = true
			c.localizedStrings = append(c.localizedStrings, translationLocalizedString{
				Identifier:   ident,
				OriginalText: orig,
				Text:         orig,
			})
		}
	}
}

func (c *assetCollector) collectMission(obj *ObjectEntry, info MonoScriptInfo, scripts map[*ObjectEntry]MonoScriptInfo, filesByBase map[string]*SerializedFile) {
	m, err := c.readObject(obj, info)
	if err != nil {
		return
	}
	mid := asString(m["m_Name"])
	if mid == "" || c.seenMissions[mid] {
		return
	}
	tasks := []translationJsonMissionTask{}
	for _, tv := range asSlice(m["Tasks"]) {
		fid, pid, ok := asPPtr(tv)
		if !ok || pid == 0 {
			continue
		}
		tobj := ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase)
		tinfo, tok := c.scriptOf(tobj, scripts, filesByBase)
		if !tok {
			continue
		}
		tm, err := c.readObject(tobj, tinfo)
		if err != nil {
			continue
		}
		tid := asString(tm["m_Name"])
		tname := asString(tm["DefaultDisplayName"])
		if tid != "" {
			tasks = append(tasks, translationJsonMissionTask{
				Id:                    tid,
				DisplayName:           tname,
				TranslatedDisplayName: tname,
				Tags:                  []any{},
			})
		}
	}
	mname := asString(m["DisplayName"])
	mdesc := asString(m["Description"])
	c.seenMissions[mid] = true
	c.missions = append(c.missions, translationJsonMission{
		Id:                    mid,
		Name:                  mname,
		Description:           mdesc,
		Tasks:                 tasks,
		TranslatedName:        mname,
		TranslatedDescription: mdesc,
		Tags:                  []any{},
	})
}

func (c *assetCollector) collectJournalEntry(obj *ObjectEntry, info MonoScriptInfo) {
	m, err := c.readObject(obj, info)
	if err != nil {
		return
	}
	cat := strings.ReplaceAll(strings.ToLower(asString(m["Category"])), " ", "_")
	name := asString(m["Name"])
	if name == "" {
		return
	}
	jid := cat + ":" + strings.ReplaceAll(strings.ToLower(name), " ", "_")
	if c.seenJournals[jid] {
		return
	}
	contents := asString(m["Contents"])
	c.seenJournals[jid] = true
	c.journals = append(c.journals, translationJsonJournalEntry{
		Id:                 jid,
		Name:               name,
		Contents:           contents,
		TranslatedName:     name,
		TranslatedContents: contents,
		Tags:               []any{},
	})
}

func (c *assetCollector) collectSceneNames(obj *ObjectEntry, info MonoScriptInfo) {
	m, err := c.readObject(obj, info)
	if err != nil {
		return
	}
	for _, sv := range asSlice(m["Infos"]) {
		sm := asMap(sv)
		if sm == nil {
			continue
		}
		sid := asString(sm["SceneID"])
		sname := asString(sm["DisplayName"])
		if sid != "" && sname != "" && !c.seenScenes[sid] {
			c.seenScenes[sid] = true
			c.scenes = append(c.scenes, translationJsonSceneName{
				Id:             sid,
				Name:           sname,
				TranslatedName: sname,
				Tags:           []any{},
			})
		}
	}
}

func (c *assetCollector) collectItem(obj *ObjectEntry, info MonoScriptInfo) {
	m, err := c.readObject(obj, info)
	if err != nil {
		return
	}
	guid := asString(m["TranslationGuid"])
	name := asString(m["Name"])
	desc := asString(m["Description"])
	if guid == "" || (name == "" && desc == "") || c.seenItems[guid] {
		return
	}
	c.seenItems[guid] = true
	c.items = append(c.items, translationJsonItem{
		Id:                    guid,
		Name:                  name,
		Description:           desc,
		TranslatedName:        name,
		TranslatedDescription: desc,
		Tags:                  []any{},
	})
}

func (c *assetCollector) marshal() ([]byte, error) {
	lineCount := 0
	for _, d := range c.dialogues {
		lineCount += len(d.Lines)
		for _, l := range d.Lines {
			lineCount += len(l.Choices)
		}
	}
	doc := translationJson{
		Info: translationJsonInfo{
			Language:         c.langID,
			GenerationDate:   time.Now().UTC().Format(time.RFC3339),
			GameVersion:      "0.5.8-pr",
			TranslationCount: lineCount + len(c.uiLocs) + len(c.localizedStrings) + len(c.missions) + len(c.journals) + len(c.items) + len(c.scenes),
		},
		Dialogues:        nonNilSlice(c.dialogues),
		UILocalizations:  nonNilSlice(c.uiLocs),
		LocalizedStrings: nonNilSlice(c.localizedStrings),
		Missions:         nonNilSlice(c.missions),
		JournalEntries:   nonNilSlice(c.journals),
		Items:            nonNilSlice(c.items),
		SceneNames:       nonNilSlice(c.scenes),
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
