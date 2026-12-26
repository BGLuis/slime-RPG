package unity

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

var localeAliases = map[string]string{
	"en":          "en",
	"english":     "en",
	"ja":          "ja",
	"jp":          "ja",
	"japanese":    "ja",
	"日本語":         "ja",
	"zh-cn":       "zh-cn",
	"zh_cn":       "zh-cn",
	"zh-hans":     "zh-cn",
	"simplified":  "zh-cn",
	"简体中文":        "zh-cn",
	"zh-tw":       "zh-tw",
	"zh_tw":       "zh-tw",
	"zh-hant":     "zh-tw",
	"traditional": "zh-tw",
	"繁體中文":        "zh-tw",
	"ko":          "ko",
	"kr":          "ko",
	"korean":      "ko",
	"한국어":         "ko",
	"es":          "es",
	"spanish":     "es",
	"español":     "es",
	"pt":          "pt",
	"pt-br":       "pt",
	"pt_br":       "pt",
	"portuguese":  "pt",
	"português":   "pt",
	"fr":          "fr",
	"french":      "fr",
	"de":          "de",
	"german":      "de",
	"ru":          "ru",
	"russian":     "ru",
}

var canonicalToSlimeLang = map[string]string{
	"en":    "en",
	"ja":    "ja",
	"zh-cn": "zh-CN",
	"zh-tw": "zh-TW",
	"ko":    "ko",
	"es":    "es",
	"pt":    "pt",
	"fr":    "fr",
	"de":    "de",
	"ru":    "ru",
}

// IsLocalizationGame verifica se dir (ou sua subpasta *_Data) contém bundles
// StringTable do pacote oficial Unity.Localization.
func IsLocalizationGame(dir string) (dataDir string, bundles []string, ok bool) {
	if found, matched := findLocalizationBundles(dir); matched {
		return dir, found, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, false
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), "_Data") {
			continue
		}
		cand := filepath.Join(dir, e.Name())
		if found, matched := findLocalizationBundles(cand); matched {
			return cand, found, true
		}
	}
	return "", nil, false
}

func findLocalizationBundles(dataDir string) ([]string, bool) {
	pattern := filepath.Join(dataDir, "StreamingAssets", "aa", "*", "localization-string-tables-*.bundle")
	bundles, err := filepath.Glob(pattern)
	if err != nil || len(bundles) == 0 {
		return nil, false
	}
	slices.Sort(bundles)

	// Verifica se há Unity.Localization.dll ou se o primeiro bundle legível contém StringTables.
	if _, err := os.Stat(filepath.Join(dataDir, "Managed", "Unity.Localization.dll")); err == nil {
		return bundles, true
	}
	for _, bp := range bundles {
		raw, err := os.ReadFile(bp)
		if err != nil {
			continue
		}
		if IsLocalizationBundle(raw) {
			return bundles, true
		}
		break
	}
	return nil, false
}

// IsLocalizationBundle verifica se o conteúdo binário é um UnityFS contendo ao menos uma StringTable.
func IsLocalizationBundle(data []byte) bool {
	entries, err := ReadUnityFS(data)
	if err != nil {
		return false
	}
	for _, ent := range entries {
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			continue
		}
		for _, obj := range sf.Objects {
			if obj.ClassID != classIDMonoBehaviour {
				continue
			}
			if root := typeNodeForObject(sf, obj); isStringTableType(root) {
				return true
			}
		}
	}
	return false
}

// SelectLocalizationBundle escolhe o bundle de StringTable conforme localeOpt ou srcLang.
func SelectLocalizationBundle(bundles []string, srcLang, localeOpt string) (string, error) {
	if len(bundles) == 0 {
		return "", fmt.Errorf("no localization string-table bundles found")
	}

	match := func(query string) string {
		q := normalizeLocaleKey(query)
		if q == "" {
			return ""
		}
		qCanon := canonicalLocale(q)
		for _, b := range bundles {
			tok := extractBundleLocaleToken(b)
			if tok == q {
				return b
			}
		}
		if qCanon != "" {
			for _, b := range bundles {
				tok := extractBundleLocaleToken(b)
				if canonicalLocale(tok) == qCanon {
					return b
				}
			}
		}
		for _, b := range bundles {
			tok := extractBundleLocaleToken(b)
			if strings.Contains(tok, q) {
				return b
			}
		}
		return ""
	}

	if opt := strings.TrimSpace(localeOpt); opt != "" {
		if chosen := match(opt); chosen != "" {
			return chosen, nil
		}
		avail := make([]string, 0, len(bundles))
		for _, b := range bundles {
			avail = append(avail, extractBundleLocaleToken(b))
		}
		return "", i18n.NewError("err_option_locale", localeOpt, strings.Join(avail, ", "))
	}

	if src := strings.TrimSpace(srcLang); src != "" && !strings.EqualFold(src, "auto") {
		if chosen := match(src); chosen != "" {
			return chosen, nil
		}
	}
	if chosen := match("en"); chosen != "" {
		return chosen, nil
	}
	return bundles[0], nil
}

// ProbableLangForBundle infere o código de idioma provável a partir do nome do bundle.
func ProbableLangForBundle(bundlePath string) string {
	tok := extractBundleLocaleToken(bundlePath)
	if canon := canonicalLocale(tok); canon != "" {
		if lang, ok := canonicalToSlimeLang[canon]; ok {
			return lang
		}
	}
	return "en"
}

func extractBundleLocaleToken(bundlePath string) string {
	base := strings.ToLower(filepath.Base(bundlePath))
	base = strings.TrimPrefix(base, "localization-string-tables-")
	if strings.HasSuffix(base, "_assets_all.bundle") {
		base = strings.TrimSuffix(base, "_assets_all.bundle")
	} else {
		base = strings.TrimSuffix(base, ".bundle")
	}
	return base
}

func normalizeLocaleKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func canonicalLocale(s string) string {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "_", "-"))
	if canon, ok := localeAliases[norm]; ok {
		return canon
	}
	if canon, ok := localeAliases[strings.TrimSpace(strings.ToLower(s))]; ok {
		return canon
	}
	if idx := strings.IndexByte(norm, '-'); idx > 0 {
		if canon, ok := localeAliases[norm[:idx]]; ok {
			return canon
		}
	}
	return ""
}

func typeNodeForObject(sf *SerializedFile, obj *ObjectEntry) *TypeNode {
	if sf == nil || obj == nil || !sf.EnableTypeTree {
		return nil
	}
	if int(obj.TypeID) < 0 || int(obj.TypeID) >= len(sf.Types) {
		return nil
	}
	return sf.Types[obj.TypeID].Root
}

func isStringTableType(root *TypeNode) bool {
	if root == nil {
		return false
	}
	var hasLocale, hasShared, hasTableData bool
	for _, ch := range root.Children {
		switch ch.Name {
		case "m_LocaleId":
			hasLocale = true
		case "m_SharedData":
			hasShared = true
		case "m_TableData":
			if len(ch.Children) > 0 && ch.Children[0].Type == "Array" && len(ch.Children[0].Children) >= 2 {
				elem := ch.Children[0].Children[1]
				var hasID, hasLocalized bool
				for _, ec := range elem.Children {
					switch ec.Name {
					case "m_Id":
						hasID = true
					case "m_Localized":
						hasLocalized = true
					}
				}
				hasTableData = hasID && hasLocalized
			}
		}
	}
	return hasLocale && hasShared && hasTableData
}

type stringTableEntry struct {
	id        int64
	localized string
	metaRIDs  []int64
}

type parsedStringTable struct {
	prefixRaw     []byte // 28 bytes: m_GameObject (12) + m_Enabled (4) + m_Script (12)
	name          string
	localeCode    string
	sharedDataRaw []byte // 12 bytes: PPtr<$SharedTableData>
	tableMetaRIDs []int64
	entries       []stringTableEntry
	trailingRaw   []byte // ManagedReferencesRegistry preservado verbatim
}

func parseStringTable(raw []byte, littleEndian bool) (*parsedStringTable, error) {
	if len(raw) < 28 {
		return nil, errOutOfBounds
	}
	r := newBinReader(raw, littleEndian)
	prefix, err := r.readBytes(28)
	if err != nil {
		return nil, err
	}
	name, err := r.readAlignedString()
	if err != nil {
		return nil, err
	}
	localeCode, err := r.readAlignedString()
	if err != nil {
		return nil, err
	}
	sharedRaw, err := r.readBytes(12)
	if err != nil {
		return nil, err
	}
	tableMetaCount, err := r.readInt32()
	if err != nil {
		return nil, err
	}
	if tableMetaCount < 0 || tableMetaCount > 65536 {
		return nil, fmt.Errorf("invalid StringTable metadata item count %d", tableMetaCount)
	}
	tableMetaRIDs := make([]int64, tableMetaCount)
	for i := range tableMetaRIDs {
		rid, err := r.readInt64()
		if err != nil {
			return nil, err
		}
		tableMetaRIDs[i] = rid
	}

	entryCount, err := r.readInt32()
	if err != nil {
		return nil, err
	}
	if entryCount < 0 || entryCount > 1_000_000 {
		return nil, fmt.Errorf("invalid StringTable entry count %d", entryCount)
	}
	entries := make([]stringTableEntry, entryCount)
	for i := range entries {
		id, err := r.readInt64()
		if err != nil {
			return nil, err
		}
		loc, err := r.readAlignedString()
		if err != nil {
			return nil, err
		}
		mc, err := r.readInt32()
		if err != nil {
			return nil, err
		}
		if mc < 0 || mc > 65536 {
			return nil, fmt.Errorf("invalid StringTable entry metadata item count %d", mc)
		}
		rids := make([]int64, mc)
		for j := range rids {
			rid, err := r.readInt64()
			if err != nil {
				return nil, err
			}
			rids[j] = rid
		}
		entries[i] = stringTableEntry{id: id, localized: loc, metaRIDs: rids}
	}

	trailing := append([]byte(nil), raw[r.pos:]...)
	return &parsedStringTable{
		prefixRaw:     append([]byte(nil), prefix...),
		name:          name,
		localeCode:    localeCode,
		sharedDataRaw: append([]byte(nil), sharedRaw...),
		tableMetaRIDs: tableMetaRIDs,
		entries:       entries,
		trailingRaw:   trailing,
	}, nil
}

func (st *parsedStringTable) marshal(littleEndian bool) []byte {
	var bo binary.ByteOrder = binary.BigEndian
	if littleEndian {
		bo = binary.LittleEndian
	}
	var buf bytes.Buffer
	buf.Write(st.prefixRaw)
	writeAlignedString(&buf, bo, st.name)
	writeAlignedString(&buf, bo, st.localeCode)
	buf.Write(st.sharedDataRaw)
	_ = binary.Write(&buf, bo, int32(len(st.tableMetaRIDs)))
	for _, rid := range st.tableMetaRIDs {
		_ = binary.Write(&buf, bo, rid)
	}
	_ = binary.Write(&buf, bo, int32(len(st.entries)))
	for _, e := range st.entries {
		_ = binary.Write(&buf, bo, e.id)
		writeAlignedString(&buf, bo, e.localized)
		_ = binary.Write(&buf, bo, int32(len(e.metaRIDs)))
		for _, rid := range e.metaRIDs {
			_ = binary.Write(&buf, bo, rid)
		}
	}
	buf.Write(st.trailingRaw)
	return buf.Bytes()
}

func writeAlignedString(buf *bytes.Buffer, bo binary.ByteOrder, s string) {
	b := []byte(s)
	_ = binary.Write(buf, bo, int32(len(b)))
	if len(b) > 0 {
		buf.Write(b)
		padTo(buf, 4)
	}
}

func inferStringTableKind(tableName string) model.SegmentKind {
	lower := strings.ToLower(tableName)
	switch {
	case strings.HasPrefix(lower, "ui"):
		return model.KindMenu
	case strings.HasPrefix(lower, "item"),
		strings.HasPrefix(lower, "skill"),
		strings.HasPrefix(lower, "keyword"),
		strings.HasPrefix(lower, "character"):
		return model.KindDB
	default:
		return model.KindDialogue
	}
}

// LocalizationExtractor extrai e injeta textos de bundles Unity.Localization StringTable (.bundle).
type LocalizationExtractor struct{}

// NewLocalizationExtractor cria um extrator para bundles StringTable do Unity Localization.
func NewLocalizationExtractor() *LocalizationExtractor {
	return &LocalizationExtractor{}
}

// CanHandle aceita arquivos .bundle.
func (e *LocalizationExtractor) CanHandle(rel string) bool {
	return strings.EqualFold(filepath.Ext(rel), ".bundle")
}

// Extract extrai todas as entradas não vazias de m_TableData das StringTables no bundle.
func (e *LocalizationExtractor) Extract(rel string, data []byte, _ string) ([]*model.Segment, error) {
	arch, err := ReadUnityFSArchive(data)
	if err != nil {
		return nil, err
	}

	var segs []*model.Segment
	// Um bundle sem nenhuma tabela legível, mas com um arquivo interno que falhou,
	// está danificado: sem o erro ele passaria por um bundle sem textos.
	var damaged error
	tables := 0
	for _, ent := range arch.Entries {
		ext := strings.ToLower(filepath.Ext(ent.Path))
		if ext == ".ress" || ext == ".resource" {
			continue
		}
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			damaged = fmt.Errorf("parse %s: %w", ent.Path, err)
			continue
		}
		for _, obj := range sf.Objects {
			if obj.ClassID != classIDMonoBehaviour {
				continue
			}
			if !isStringTableType(typeNodeForObject(sf, obj)) {
				continue
			}
			raw, err := obj.RawBytes()
			if err != nil {
				return nil, fmt.Errorf("read StringTable %d: %w", obj.PathID, err)
			}
			st, err := parseStringTable(raw, sf.LittleEndian)
			if err != nil {
				return nil, fmt.Errorf("parse StringTable %d: %w", obj.PathID, err)
			}
			tables++
			kind := inferStringTableKind(st.name)
			for _, item := range st.entries {
				if strings.TrimSpace(item.localized) == "" {
					continue
				}
				segID := fmt.Sprintf("%s#%d", st.name, item.id)
				ctx := map[string]any{
					"file":     rel,
					"table":    st.name,
					"locale":   st.localeCode,
					"entry_id": item.id,
				}
				seg, err := model.NewSegment(segID, item.localized, kind, ctx, nil)
				if err != nil {
					return nil, err
				}
				segs = append(segs, seg)
			}
		}
	}
	if tables == 0 && damaged != nil {
		return nil, damaged
	}
	return segs, nil
}

// Inject grava as traduções de segs nas StringTables do bundle e devolve o novo .bundle UnityFS.
func (e *LocalizationExtractor) Inject(_ string, data []byte, segs []*model.Segment, _ string) ([]byte, error) {
	translations := make(map[string]string, len(segs))
	for _, seg := range segs {
		if seg.Target() != "" {
			translations[seg.ID()] = seg.Target()
		}
	}
	if len(translations) == 0 {
		return data, nil
	}

	arch, err := ReadUnityFSArchive(data)
	if err != nil {
		return nil, err
	}

	var damaged error
	tables := 0
	anyChanged := false
	for idx, ent := range arch.Entries {
		ext := strings.ToLower(filepath.Ext(ent.Path))
		if ext == ".ress" || ext == ".resource" {
			continue
		}
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			damaged = fmt.Errorf("parse %s: %w", ent.Path, err)
			continue
		}
		replacements := make(map[int64][]byte)
		for _, obj := range sf.Objects {
			if obj.ClassID != classIDMonoBehaviour {
				continue
			}
			if !isStringTableType(typeNodeForObject(sf, obj)) {
				continue
			}
			raw, err := obj.RawBytes()
			if err != nil {
				return nil, fmt.Errorf("read StringTable %d: %w", obj.PathID, err)
			}
			st, err := parseStringTable(raw, sf.LittleEndian)
			if err != nil {
				return nil, fmt.Errorf("parse StringTable %d: %w", obj.PathID, err)
			}
			tables++
			modified := false
			for i := range st.entries {
				segID := fmt.Sprintf("%s#%d", st.name, st.entries[i].id)
				if tr, ok := translations[segID]; ok && tr != st.entries[i].localized {
					st.entries[i].localized = tr
					modified = true
				}
			}
			if modified {
				replacements[obj.PathID] = st.marshal(sf.LittleEndian)
			}
		}
		if len(replacements) > 0 {
			rebuilt, err := sf.Rebuild(replacements)
			if err != nil {
				return nil, fmt.Errorf("rebuild %s: %w", ent.Path, err)
			}
			arch.Entries[idx].Data = rebuilt
			anyChanged = true
		}
	}

	if tables == 0 && damaged != nil {
		return nil, damaged
	}
	if !anyChanged {
		return data, nil
	}
	return WriteUnityFS(arch)
}

// LocalizationMaskMatchers devolve os matchers que protegem tags rich-text do TextMeshPro
// (incluindo atributos entre aspas) e placeholders do Smart Strings / string.Format.
func LocalizationMaskMatchers() []masking.Matcher {
	return []masking.Matcher{
		regexp.MustCompile(`(?i)</?[a-zA-Z][a-zA-Z0-9_\-]*(?:=[^\s>]+)?(?:\s+[^>]*)?/?>`),
		regexp.MustCompile(`\{[a-zA-Z0-9_]+(?::[^{}]+)?\}`),
		regexp.MustCompile(`%[0-9]*\.?[0-9]*[sdfoxX]`),
	}
}
