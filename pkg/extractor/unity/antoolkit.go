package unity

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/genericjson"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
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
		return SlotSpec{}, i18n.NewError("err_option_slot", overrideSlot)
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

// ExtractTranslation lê todos os SerializedFiles e bundles de dataDir e devolve um
// arquivo JSON compatível com ANToolkit.Localization.TranslationJson e, em ordem
// alfabética, as classes que não puderam ser lidas: as que ficaram sem árvore de
// tipos e as que não tiveram nenhum objeto lido. Um objeto danificado é pulado sem
// aviso quando outro da classe dele foi lido.
func ExtractTranslation(dataDir string, langID int) (raw []byte, unreadable []string, err error) {
	pool, err := LoadMetadataPool(filepath.Join(dataDir, "Managed"))
	if err != nil {
		return nil, nil, fmt.Errorf("load Managed metadata: %w", err)
	}

	col := newAssetCollector(pool, langID)

	baseFiles, err := listBaseSerializedFiles(dataDir)
	if err != nil {
		return nil, nil, err
	}
	baseParsed := make([]*SerializedFile, 0, len(baseFiles))
	baseIndex := make(map[string]*SerializedFile)
	for _, fp := range baseFiles {
		raw, err := os.ReadFile(fp)
		if err != nil {
			return nil, nil, err
		}
		sf, err := ParseSerializedFile(filepath.Base(fp), raw)
		if err != nil {
			return nil, nil, fmt.Errorf("parse %s: %w", filepath.Base(fp), err)
		}
		baseParsed = append(baseParsed, sf)
		baseIndex[strings.ToLower(filepath.Base(fp))] = sf
	}
	col.processBaseFiles(baseParsed, baseIndex)

	bundlePaths, _ := filepath.Glob(filepath.Join(dataDir, "StreamingAssets", "aa", "*", "*.bundle"))
	var waiting []string
	for _, bp := range bundlePaths {
		files, index := readBundle(bp, baseIndex)
		col.addBundleScripts(files)
		if col.missesScript(files, index) {
			waiting = append(waiting, bp)
			continue
		}
		col.processBundle(files, index)
	}
	// Relidos, e não guardados: todos os bundles de um jogo não cabem na memória.
	for _, bp := range waiting {
		col.processBundle(readBundle(bp, baseIndex))
	}

	raw, err = col.marshal()
	return raw, col.classesNotRead(), err
}

// readBundle devolve os SerializedFiles de um bundle e o índice, por nome, deles e dos
// arquivos base. Um bundle ilegível não tem arquivos.
func readBundle(path string, baseIndex map[string]*SerializedFile) ([]*SerializedFile, map[string]*SerializedFile) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	entries, err := ReadUnityFS(raw)
	if err != nil {
		return nil, nil
	}
	var files []*SerializedFile
	index := maps.Clone(baseIndex)
	for _, ent := range entries {
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			continue
		}
		files = append(files, sf)
		index[strings.ToLower(filepath.Base(ent.Path))] = sf
	}
	return files, index
}

func (c *assetCollector) classesNotRead() []string {
	names := maps.Clone(c.withoutTree)
	for class, read := range c.objectRead {
		if !read {
			names[class] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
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
