package unity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/extractor/genericjson"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

// TranslatableKeys lista as chaves de destino do formato TranslationJson traduzidas pelo slime.
var TranslatableKeys = []string{
	"text",
	"TranslatedName",
	"TranslatedDescription",
	"TranslatedContents",
	"TranslatedDisplayName",
}

// SlotSpec mapeia um slot nativo de LanguageManager para o arquivo e Language ID.
type SlotSpec struct {
	FileName string
	LangID   int
}

var knownSlots = map[string]SlotSpec{
	"es":    {FileName: "es_translation.tjson", LangID: 4},
	"ru":    {FileName: "ru_translation.tjson", LangID: 2},
	"ja":    {FileName: "ja_translation.tjson", LangID: 3},
	"zh-cn": {FileName: "zh-CN_translation.tjson", LangID: 1},
}

// SlotForTargetLang resolve o slot .tjson e o Language ID numérico de ANToolkit.Localization.
func SlotForTargetLang(tgtLang, overrideSlot string) (SlotSpec, error) {
	if s := strings.TrimSpace(overrideSlot); s != "" {
		norm := strings.ToLower(strings.ReplaceAll(s, "_", "-"))
		norm = strings.TrimSuffix(norm, "_translation.tjson")
		norm = strings.TrimSuffix(norm, "-translation.tjson")
		if spec, ok := knownSlots[norm]; ok {
			return spec, nil
		}
		return SlotSpec{}, fmt.Errorf("unknown unity.slot %q (use es, ru, ja or zh-CN)", overrideSlot)
	}
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tgtLang), "_", "-"))
	switch {
	case strings.HasPrefix(norm, "ru"):
		return knownSlots["ru"], nil
	case strings.HasPrefix(norm, "ja"):
		return knownSlots["ja"], nil
	case strings.HasPrefix(norm, "zh"):
		return knownSlots["zh-cn"], nil
	default:
		// Não há slot nativo de Português em ANToolkit; usa Spanish (es_translation.tjson).
		return knownSlots["es"], nil
	}
}

// IsANToolkitGame verifica se dir é a raiz (ou pasta *_Data) de um jogo Unity Mono
// que utiliza ANToolkit.Localization.
func IsANToolkitGame(dir string) (dataDir string, ok bool) {
	if hasANToolkitAssembly(dir) {
		return dir, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), "_Data") {
			continue
		}
		cand := filepath.Join(dir, e.Name())
		if hasANToolkitAssembly(cand) {
			return cand, true
		}
	}
	return "", false
}

func hasANToolkitAssembly(dataDir string) bool {
	dll := filepath.Join(dataDir, "Managed", "Assembly-CSharp.dll")
	data, err := os.ReadFile(dll)
	if err != nil {
		return false
	}
	return bytes.Contains(data, []byte("ANToolkit.Localization")) &&
		bytes.Contains(data, []byte("TranslationJson"))
}

// Estruturas do formato ANToolkit.Localization.TranslationJson.

type translationJson struct {
	Info             translationJsonInfo           `json:"Info"`
	Dialogues        []translationJsonDialogue     `json:"Dialogues"`
	UILocalizations  []translationJsonUILoc        `json:"UILocalizations"`
	LocalizedStrings []translationLocalizedString  `json:"LocalizedStrings"`
	Missions         []translationJsonMission      `json:"Missions"`
	JournalEntries   []translationJsonJournalEntry `json:"JournalEntries"`
	Items            []translationJsonItem         `json:"Items"`
	SceneNames       []translationJsonSceneName    `json:"SceneNames"`
}

type translationJsonInfo struct {
	Language         int    `json:"Language"`
	GenerationDate   string `json:"GenerationDate"`
	GameVersion      string `json:"GameVersion"`
	TranslationCount int    `json:"TranslationCount"`
	WordCount        int    `json:"WordCount"`
	CharacterCount   int    `json:"CharacterCount"`
}

type translationJsonDialogue struct {
	Name  string                `json:"name"`
	Guid  string                `json:"guid"`
	Lines []translationJsonLine `json:"Lines"`
	Tags  []any                 `json:"Tags"`
}

type translationJsonLine struct {
	LineID       string                  `json:"lineId"`
	OriginalText string                  `json:"originalText"`
	Text         string                  `json:"text"`
	Choices      []translationJsonChoice `json:"Choices"`
	Tags         []any                   `json:"Tags"`
}

type translationJsonChoice struct {
	ChoiceID     string `json:"choiceId"`
	OriginalText string `json:"originalText"`
	Text         string `json:"text"`
	Tags         []any  `json:"Tags"`
}

type translationJsonUILoc struct {
	Guid         string   `json:"guid"`
	Duplicates   []string `json:"duplicates"`
	OriginalText string   `json:"originalText"`
	Text         string   `json:"text"`
	Tags         []any    `json:"Tags"`
}

type translationLocalizedString struct {
	Identifier   string `json:"Identifier"`
	OriginalText string `json:"originalText"`
	Text         string `json:"text"`
}

type translationJsonMission struct {
	Id                    string                       `json:"Id"`
	Name                  string                       `json:"Name"`
	Description           string                       `json:"Description"`
	Tasks                 []translationJsonMissionTask `json:"Tasks"`
	TranslatedName        string                       `json:"TranslatedName"`
	TranslatedDescription string                       `json:"TranslatedDescription"`
	Tags                  []any                        `json:"Tags"`
}

type translationJsonMissionTask struct {
	Id                    string `json:"Id"`
	DisplayName           string `json:"DisplayName"`
	TranslatedDisplayName string `json:"TranslatedDisplayName"`
	Tags                  []any  `json:"Tags"`
}

type translationJsonJournalEntry struct {
	Id                 string `json:"Id"`
	Name               string `json:"Name"`
	Contents           string `json:"Contents"`
	TranslatedName     string `json:"TranslatedName"`
	TranslatedContents string `json:"TranslatedContents"`
	Tags               []any  `json:"Tags"`
}

type translationJsonItem struct {
	Id                    string `json:"Id"`
	Name                  string `json:"Name"`
	Description           string `json:"Description"`
	TranslatedName        string `json:"TranslatedName"`
	TranslatedDescription string `json:"TranslatedDescription"`
	Tags                  []any  `json:"Tags"`
}

type translationJsonSceneName struct {
	Id             string `json:"Id"`
	Name           string `json:"Name"`
	TranslatedName string `json:"TranslatedName"`
	Tags           []any  `json:"Tags"`
}

// ExtractTranslationJSON lê todos os SerializedFiles e bundles de dataDir e devolve
// um arquivo JSON compatível com ANToolkit.Localization.TranslationJson.
func ExtractTranslationJSON(dataDir string, langID int) ([]byte, error) {
	pool, err := LoadMetadataPool(filepath.Join(dataDir, "Managed"))
	if err != nil {
		return nil, fmt.Errorf("load Managed metadata: %w", err)
	}

	col := newAssetCollector(pool, langID)

	baseFiles, err := listBaseSerializedFiles(dataDir)
	if err != nil {
		return nil, err
	}
	baseParsed := make([]*SerializedFile, 0, len(baseFiles))
	baseIndex := make(map[string]*SerializedFile)
	for _, fp := range baseFiles {
		raw, err := os.ReadFile(fp)
		if err != nil {
			return nil, err
		}
		sf, err := ParseSerializedFile(filepath.Base(fp), raw)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", filepath.Base(fp), err)
		}
		baseParsed = append(baseParsed, sf)
		baseIndex[strings.ToLower(filepath.Base(fp))] = sf
	}
	col.processFiles(baseParsed, baseIndex)

	bundlePaths, _ := filepath.Glob(filepath.Join(dataDir, "StreamingAssets", "aa", "*", "*.bundle"))
	for _, bp := range bundlePaths {
		raw, err := os.ReadFile(bp)
		if err != nil {
			continue
		}
		entries, err := ReadUnityFS(raw)
		if err != nil {
			continue
		}
		var bFiles []*SerializedFile
		bIndex := make(map[string]*SerializedFile)
		for _, k := range baseIndex {
			_ = k
		}
		// Copia baseIndex como fallback para PPtr externos vindos de bundles.
		for k, v := range baseIndex {
			bIndex[k] = v
		}
		for _, ent := range entries {
			sf, err := ParseSerializedFile(ent.Path, ent.Data)
			if err != nil {
				continue
			}
			bFiles = append(bFiles, sf)
			bIndex[strings.ToLower(filepath.Base(ent.Path))] = sf
		}
		if len(bFiles) > 0 {
			col.processFiles(bFiles, bIndex)
		}
	}

	return col.marshal()
}

func listBaseSerializedFiles(dataDir string) ([]string, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, ".ress") || strings.HasSuffix(lower, ".resource") {
			continue
		}
		if lower == "globalgamemanagers" || strings.HasSuffix(lower, ".assets") || strings.HasPrefix(lower, "level") {
			out = append(out, filepath.Join(dataDir, name))
		}
	}
	return out, nil
}

type assetCollector struct {
	pool   *MetadataPool
	langID int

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
}

func newAssetCollector(pool *MetadataPool, langID int) *assetCollector {
	return &assetCollector{
		pool:           pool,
		langID:         langID,
		seenDialogues:  make(map[string]bool),
		seenUILocs:     make(map[string]bool),
		seenLocStr:     make(map[string]bool),
		seenMissions:   make(map[string]bool),
		seenJournals:   make(map[string]bool),
		seenItems:      make(map[string]bool),
		seenScenes:     make(map[string]bool),
		itemClassCache: make(map[string]bool),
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

func (c *assetCollector) processFiles(files []*SerializedFile, filesByBase map[string]*SerializedFile) {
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

	getScript := func(obj *ObjectEntry) (MonoScriptInfo, bool) {
		if obj == nil || obj.ClassID != classIDMonoBehaviour {
			return MonoScriptInfo{}, false
		}
		p, err := obj.ReadMonoBehaviourScriptPPtr()
		if err != nil {
			return MonoScriptInfo{}, false
		}
		target := ResolvePPtr(obj.File, p, filesByBase)
		if target == nil {
			return MonoScriptInfo{}, false
		}
		info, ok := scripts[target]
		return info, ok
	}

	readObject := func(obj *ObjectEntry, info MonoScriptInfo) (map[string]any, error) {
		var root *TypeNode
		if obj.File.EnableTypeTree && int(obj.TypeID) >= 0 && int(obj.TypeID) < len(obj.File.Types) {
			root = obj.File.Types[obj.TypeID].Root
		}
		if root == nil {
			var err error
			root, err = c.pool.GetMonoBehaviourNode(info.Assembly, info.FullName())
			if err != nil {
				return nil, err
			}
		}
		raw, err := obj.RawBytes()
		if err != nil {
			return nil, err
		}
		val, err := ReadValue(root, newBinReader(raw, obj.File.LittleEndian))
		if err != nil {
			return nil, err
		}
		return asMap(val), nil
	}

	readUIText := func(comp *ObjectEntry) string {
		info, ok := getScript(comp)
		if !ok {
			return ""
		}
		full := info.FullName()
		switch full {
		case "TMPro.TextMeshProUGUI", "TMPro.TMP_Text", "TMPro.TextMeshPro":
			m, err := readObject(comp, info)
			if err == nil {
				return asString(m["m_text"])
			}
		case "UnityEngine.UI.Text":
			m, err := readObject(comp, info)
			if err == nil {
				return asString(m["m_Text"])
			}
		}
		return ""
	}

	for _, sf := range files {
		for _, obj := range sf.Objects {
			if obj.ClassID != classIDMonoBehaviour {
				continue
			}
			info, ok := getScript(obj)
			if !ok {
				continue
			}
			full := info.FullName()

			switch {
			case full == "Asuna.Dialogues.Dialogue":
				m, err := readObject(obj, info)
				if err != nil || asBool(m["IgnoreLocalization"]) {
					continue
				}
				guid := asString(m["Guid"])
				if guid == "" || c.seenDialogues[guid] {
					continue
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

			case full == "ANToolkit.Localization.UILocalization":
				m, err := readObject(obj, info)
				if err != nil || asBool(m["IgnoreTranslation"]) || asBool(m["isPlaceholderText"]) {
					continue
				}
				guid := asString(m["guid"])
				if guid == "" || c.seenUILocs[guid] {
					continue
				}
				var txt string
				if fid, pid, ok := asPPtr(m["textMeshPro"]); ok && pid != 0 {
					txt = readUIText(ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase))
				}
				if txt == "" {
					if fid, pid, ok := asPPtr(m["uiText"]); ok && pid != 0 {
						txt = readUIText(ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase))
					}
				}
				if txt == "" {
					if fid, pid, ok := asPPtr(m["m_GameObject"]); ok && pid != 0 {
						goObj := ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase)
						if goObj != nil && goObj.ClassID == classIDGameObject {
							if comps, err := goObj.ReadGameObjectComponents(); err == nil {
								for _, cp := range comps {
									co := ResolvePPtr(goObj.File, cp, filesByBase)
									if t := readUIText(co); t != "" {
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

			case full == "ANToolkit.Localization.Translation":
				m, err := readObject(obj, info)
				if err != nil {
					continue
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

			case full == "Asuna.NewMissions.NewMission":
				m, err := readObject(obj, info)
				if err != nil {
					continue
				}
				mid := asString(m["m_Name"])
				if mid == "" || c.seenMissions[mid] {
					continue
				}
				tasks := []translationJsonMissionTask{}
				for _, tv := range asSlice(m["Tasks"]) {
					fid, pid, ok := asPPtr(tv)
					if !ok || pid == 0 {
						continue
					}
					tobj := ResolvePPtr(obj.File, PPtr{FileID: fid, PathID: pid}, filesByBase)
					tinfo, tok := getScript(tobj)
					if !tok {
						continue
					}
					tm, err := readObject(tobj, tinfo)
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

			case full == "Asuna.Journal.JournalEntry":
				m, err := readObject(obj, info)
				if err != nil {
					continue
				}
				cat := strings.ReplaceAll(strings.ToLower(asString(m["Category"])), " ", "_")
				name := asString(m["Name"])
				if name == "" {
					continue
				}
				jid := cat + ":" + strings.ReplaceAll(strings.ToLower(name), " ", "_")
				if c.seenJournals[jid] {
					continue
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

			case full == "ANToolkit.Level.SceneList":
				m, err := readObject(obj, info)
				if err != nil {
					continue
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

			case c.isItemClass(info.Assembly, full):
				m, err := readObject(obj, info)
				if err != nil {
					continue
				}
				guid := asString(m["TranslationGuid"])
				name := asString(m["Name"])
				desc := asString(m["Description"])
				if guid == "" || (name == "" && desc == "") || c.seenItems[guid] {
					continue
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
		}
	}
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

// Extractor adapta o formato .tjson do ANToolkit para o contrato formats.Format.
type Extractor struct {
	json *genericjson.JSONExtractor
}

// NewExtractor cria um extrator configurado para as chaves traduzíveis do TranslationJson.
func NewExtractor() *Extractor {
	jx := genericjson.NewJSONExtractor()
	jx.SetKeys(TranslatableKeys)
	return &Extractor{json: jx}
}

// CanHandle aceita arquivos .tjson.
func (e *Extractor) CanHandle(rel string) bool {
	return strings.EqualFold(filepath.Ext(rel), ".tjson")
}

// Extract extrai os segmentos traduzíveis de um TranslationJson.
func (e *Extractor) Extract(rel string, data []byte, srcLang string) ([]*model.Segment, error) {
	return e.json.Extract(rel, data, srcLang)
}

// Inject grava as traduções de volta nos campos de destino do TranslationJson.
func (e *Extractor) Inject(rel string, data []byte, segs []*model.Segment, tgtLang string) ([]byte, error) {
	return e.json.Inject(rel, data, segs, tgtLang)
}

// MaskMatchers devolve os matchers que protegem tags rich-text da Unity e variáveis.
func MaskMatchers() []masking.Matcher {
	return genericjson.MaskMatchers()
}
