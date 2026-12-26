// Package hendrix implementa suporte nativo a jogos RPG Maker MV/MZ que utilizam
// o plugin Hendrix_Localization.js (tabela game_messages.csv na raiz ou em www/).
//
// Em vez de sobrescrever data/*.json — cujos textos e tokens \T[...] funcionam
// como chaves de lookup em runtime — o extrator adiciona uma coluna para o
// idioma de destino em game_messages.csv, registra o idioma no parâmetro
// "Languages" do plugin em js/plugins.js e duplica eventuais imagens localizadas
// em img/ para que todos os idiomas originais continuem funcionando.
package hendrix

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	csvx "github.com/BGLuis/slime-rpg/pkg/extractor/csv"
	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/langcode"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

const (
	pluginBaseName = "Hendrix_Localization"
	csvFileName    = "game_messages.csv"
)

var (
	rxSectionHeader   = regexp.MustCompile(`^\s*\[[^\]]+\]\s*$`)
	rxAssetFile       = regexp.MustCompile(`(?i)^[^\r\n]+\.(?:png|jpe?g|webp|gif|bmp|ogg|m4a|wav|mp3|mp4|webm|json|js|otf|ttf|woff2?|atlas|skel)$`)
	rxBraceVar        = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)
	rxDollarVar       = regexp.MustCompile(`\$\d+`)
	rxPercentPos      = regexp.MustCompile(`%\d+`)
	rxPrintfSpec      = regexp.MustCompile(`%[0-9]*\.?[0-9]*[sdfoxX]`)
	rxPlaceholderCell = regexp.MustCompile(`(?i)^[a-z]{2,5}_\d+$`)

	errPluginsArrayNotFound = errors.New("hendrix: $plugins array not found in plugins.js")
)

// LanguageEntry representa um item do array "Languages" do plugin Hendrix_Localization.
type LanguageEntry struct {
	Name     string `json:"Name"`
	Symbol   string `json:"Symbol"`
	Font     string `json:"Font"`
	FontSize string `json:"FontSize"`
}

// Info descreve a configuração detectada do plugin Hendrix_Localization num jogo.
type Info struct {
	Root        string
	WebRoot     string          // pasta que contém data/, js/ e game_messages.csv
	CSVRel      string          // ex.: "game_messages.csv" ou "www/game_messages.csv"
	PluginsRel  string          // ex.: "js/plugins.js" ou "www/js/plugins.js"
	PluginName  string          // nome exato em plugins.js (ex.: "PluginsV5/Hendrix_Localization")
	DefaultLang string          // parâmetro "Default Language"
	Languages   []LanguageEntry // idiomas já registrados em plugins.js
	Counts      map[string]int  // symbol -> células não vazias no CSV
	RefSymbol   string          // símbolo com maior número de entradas populadas
}

// Plan agrupa a configuração resolvida para um par (srcLang, tgtLang).
type Plan struct {
	Info         *Info
	SourceSymbol string
	Target       LanguageEntry
}

// Detect verifica se o jogo MV/MZ tem o plugin Hendrix_Localization ativo em
// js/plugins.js junto com um game_messages.csv válido e populado.
func Detect(root, dataDir string) (*Info, bool) {
	pluginsPath, webRoot := locatePluginsJS(root, dataDir)
	if pluginsPath == "" {
		return nil, false
	}
	pluginsRaw, err := os.ReadFile(pluginsPath)
	if err != nil {
		return nil, false
	}
	pluginName, langs, defaultLang, ok := parseHendrixPlugin(pluginsRaw)
	if !ok {
		return nil, false
	}

	csvPath := locateMessagesCSV(root, webRoot)
	if csvPath == "" {
		return nil, false
	}
	csvRaw, err := os.ReadFile(csvPath)
	if err != nil {
		return nil, false
	}
	records, _, err := parseCSV(csvRaw)
	if err != nil || len(records) < 2 {
		return nil, false
	}

	header := records[0]
	origIdx := indexOfHeader(header, "Original")
	if origIdx < 0 {
		return nil, false
	}

	counts := make(map[string]int)
	refSymbol := ""
	refCount := 0
	for _, lang := range langs {
		col := indexOfHeader(header, lang.Symbol)
		if col < 0 {
			continue
		}
		n := 0
		for _, row := range records[1:] {
			if origIdx < len(row) && strings.TrimSpace(row[origIdx]) != "" &&
				col < len(row) && strings.TrimSpace(row[col]) != "" {
				n++
			}
		}
		if n > 0 {
			counts[lang.Symbol] = n
			if n > refCount || (n == refCount && lang.Symbol < refSymbol) {
				refSymbol = lang.Symbol
				refCount = n
			}
		}
	}
	if refCount <= 1 {
		return nil, false
	}

	csvRel, err := filepath.Rel(root, csvPath)
	if err != nil || strings.HasPrefix(csvRel, "..") {
		return nil, false
	}
	pluginsRel, err := filepath.Rel(root, pluginsPath)
	if err != nil || strings.HasPrefix(pluginsRel, "..") {
		return nil, false
	}

	return &Info{
		Root:        root,
		WebRoot:     webRoot,
		CSVRel:      filepath.ToSlash(csvRel),
		PluginsRel:  filepath.ToSlash(pluginsRel),
		PluginName:  pluginName,
		DefaultLang: defaultLang,
		Languages:   langs,
		Counts:      counts,
		RefSymbol:   refSymbol,
	}, true
}

// NewPlan resolve a coluna-fonte e a entrada de idioma alvo para o par (srcLang, tgtLang).
func (info *Info) NewPlan(srcLang, tgtLang string) *Plan {
	target := info.resolveTarget(tgtLang)
	source := info.resolveSource(srcLang)
	return &Plan{
		Info:         info,
		SourceSymbol: source,
		Target:       target,
	}
}

func (info *Info) resolveSource(srcLang string) string {
	if sym, ok := info.matchPopulatedSymbol(srcLang); ok {
		return sym
	}
	if info.DefaultLang != "" && info.Counts[info.DefaultLang] > 1 {
		return info.DefaultLang
	}
	return info.RefSymbol
}

func (info *Info) matchPopulatedSymbol(lang string) (string, bool) {
	norm := strings.TrimSpace(lang)
	if norm == "" || strings.EqualFold(norm, "auto") {
		return "", false
	}
	minEntries := info.Counts[info.RefSymbol] / 2
	if minEntries < 2 {
		minEntries = 2
	}

	// 1. Match exato pelo símbolo (ex.: "en", "tw", "cn", "jp", "kr").
	for sym, n := range info.Counts {
		if n >= minEntries && strings.EqualFold(sym, norm) {
			return sym, true
		}
	}

	// 2. Match via código de idioma normalizado (ex.: "ja" -> "jp", "ko" -> "kr",
	// "zh-CN" -> "cn", "zh-TW" -> "tw", "en-US" -> "en").
	want := canonicalLang(norm)
	if want == "" {
		return "", false
	}
	var matches []string
	for sym, n := range info.Counts {
		if n < minEntries {
			continue
		}
		got := canonicalLang(sym)
		if got == want {
			matches = append(matches, sym)
		}
	}
	if len(matches) == 0 && !strings.Contains(want, "-") {
		for sym, n := range info.Counts {
			if n < minEntries {
				continue
			}
			gotBase, _, _ := strings.Cut(canonicalLang(sym), "-")
			if gotBase == want {
				matches = append(matches, sym)
			}
		}
	}
	sort.Strings(matches)
	if len(matches) > 0 {
		return matches[0], true
	}
	return "", false
}

func (info *Info) resolveTarget(tgtLang string) LanguageEntry {
	spec := TargetSpec(tgtLang, info.defaultFontSize())
	for _, existing := range info.Languages {
		if strings.EqualFold(existing.Symbol, spec.Symbol) || sameCanonicalTarget(existing.Symbol, tgtLang) {
			return existing
		}
	}
	return spec
}

func (info *Info) defaultFontSize() string {
	for _, l := range info.Languages {
		if strings.TrimSpace(l.FontSize) != "" {
			return l.FontSize
		}
	}
	return "26"
}

// TargetSpec devolve a entrada padrão de idioma do Hendrix_Localization para tgtLang.
func TargetSpec(tgtLang, fontSize string) LanguageEntry {
	if strings.TrimSpace(fontSize) == "" {
		fontSize = "26"
	}
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tgtLang), "_", "-"))
	switch norm {
	case "", "pt", "pt-br":
		return LanguageEntry{Name: "Português (BR)", Symbol: "pt", Font: "", FontSize: fontSize}
	case "pt-pt":
		return LanguageEntry{Name: "Português (PT)", Symbol: "pt-PT", Font: "", FontSize: fontSize}
	case "en", "en-us":
		return LanguageEntry{Name: "English", Symbol: "en", Font: "", FontSize: fontSize}
	case "es", "es-es":
		return LanguageEntry{Name: "Español", Symbol: "es", Font: "", FontSize: fontSize}
	case "es-419", "es-mx":
		return LanguageEntry{Name: "Español (MX)", Symbol: "es-MX", Font: "", FontSize: fontSize}
	case "fr", "fr-fr":
		return LanguageEntry{Name: "Français", Symbol: "fr", Font: "", FontSize: fontSize}
	case "de", "de-de":
		return LanguageEntry{Name: "Deutsch", Symbol: "de", Font: "", FontSize: fontSize}
	case "it", "it-it":
		return LanguageEntry{Name: "Italiano", Symbol: "it", Font: "", FontSize: fontSize}
	case "ru", "ru-ru":
		return LanguageEntry{Name: "Русский", Symbol: "ru", Font: "", FontSize: fontSize}
	case "ja", "jp", "ja-jp":
		return LanguageEntry{Name: "日本語", Symbol: "jp", Font: "", FontSize: fontSize}
	case "ko", "kr", "ko-kr":
		return LanguageEntry{Name: "한국어", Symbol: "kr", Font: "", FontSize: fontSize}
	case "zh", "cn", "zh-cn":
		return LanguageEntry{Name: "简体中文", Symbol: "cn", Font: "", FontSize: fontSize}
	case "tw", "zh-tw":
		return LanguageEntry{Name: "繁體中文", Symbol: "tw", Font: "", FontSize: fontSize}
	default:
		code := strings.ReplaceAll(strings.TrimSpace(tgtLang), "_", "-")
		return LanguageEntry{Name: code, Symbol: code, Font: "", FontSize: fontSize}
	}
}

// CloneLocalizedImages copia para processDir imagens que levam o símbolo do
// idioma na pasta ou no nome (ex.: img/pictures/maps/en/... -> .../pt/...,
// title_en.png -> title_pt.png), evitando 404 ou fallback para CJK em plugins
// que resolvem assets por ConfigManager.language. Nunca sobrescreve arquivos
// que já existem para o idioma alvo.
func (p *Plan) CloneLocalizedImages(processDir string) error {
	info := p.Info
	imgRoot := filepath.Join(info.WebRoot, "img")
	if st, err := os.Stat(imgRoot); err != nil || !st.IsDir() {
		return nil
	}

	refSymbols := p.imageRefPriority()
	if len(refSymbols) == 0 {
		return nil
	}
	targetSym := p.Target.Symbol

	type candidate struct {
		srcPath  string
		priority int
	}
	chosen := make(map[string]candidate)

	err := filepath.WalkDir(imgRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		relToRoot, err := filepath.Rel(info.Root, path)
		if err != nil || strings.HasPrefix(relToRoot, "..") {
			return nil
		}
		relSlash := filepath.ToSlash(relToRoot)
		for prio, ref := range refSymbols {
			if strings.EqualFold(ref, targetSym) {
				continue
			}
			destRel, matched := replaceLangToken(relSlash, ref, targetSym)
			if !matched || destRel == relSlash {
				continue
			}
			if _, err := os.Stat(filepath.Join(info.Root, filepath.FromSlash(destRel))); err == nil {
				continue
			}
			if prev, exists := chosen[destRel]; !exists || prio < prev.priority {
				chosen[destRel] = candidate{srcPath: path, priority: prio}
			}
			break
		}
		return nil
	})
	if err != nil {
		return err
	}

	for destRel, cand := range chosen {
		data, err := os.ReadFile(cand.srcPath)
		if err != nil {
			continue
		}
		destPath := filepath.Join(processDir, filepath.FromSlash(destRel))
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(destPath, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (p *Plan) imageRefPriority() []string {
	var order []string
	seen := make(map[string]bool)
	add := func(sym string) {
		if sym == "" || seen[sym] {
			return
		}
		seen[sym] = true
		order = append(order, sym)
	}

	if !isCJKLang(p.Target.Symbol) {
		for _, l := range p.Info.Languages {
			if canonicalLang(l.Symbol) == "en" {
				add(l.Symbol)
			}
		}
	}
	add(p.SourceSymbol)
	add(p.Info.DefaultLang)
	add(p.Info.RefSymbol)
	for _, l := range p.Info.Languages {
		add(l.Symbol)
	}
	return order
}

func replaceLangToken(rel, ref, target string) (string, bool) {
	dir, file := filepath.Split(rel)
	changed := false

	if dir != "" {
		parts := strings.Split(dir, "/")
		for i, part := range parts {
			if part == ref {
				parts[i] = target
				changed = true
			}
		}
		dir = strings.Join(parts, "/")
	}

	for _, sep := range []string{"_", "-"} {
		token := sep + ref + "."
		if idx := strings.Index(file, token); idx >= 0 {
			file = file[:idx] + sep + target + "." + file[idx+len(token):]
			changed = true
			break
		}
	}
	return dir + file, changed
}

// RegisterLanguage adiciona entry ao array "Languages" do plugin ativo
// Hendrix_Localization em js/plugins.js, preservando o restante do arquivo
// byte-a-byte. Se o símbolo já estiver cadastrado, retorna (pluginsJS, false, nil).
func RegisterLanguage(pluginsJS []byte, pluginName string, entry LanguageEntry) ([]byte, bool, error) {
	start, end, err := pluginsArrayBounds(pluginsJS)
	if err != nil {
		return nil, false, err
	}
	var plugins []map[string]any
	if err := json.Unmarshal(pluginsJS[start:end], &plugins); err != nil {
		return nil, false, fmt.Errorf("hendrix: failed to parse plugins.js: %w", err)
	}

	for idx, p := range plugins {
		name, _ := p["name"].(string)
		if p["status"] != true {
			continue
		}
		if pluginName != "" && name != pluginName {
			continue
		}
		if pluginName == "" && !isHendrixPluginName(name) {
			continue
		}
		params, _ := p["parameters"].(map[string]any)
		rawLangs, _ := params["Languages"].(string)
		if rawLangs == "" {
			return nil, false, fmt.Errorf("hendrix: plugin %s has empty Languages parameter", name)
		}

		var rawItems []string
		if err := json.Unmarshal([]byte(rawLangs), &rawItems); err != nil {
			return nil, false, fmt.Errorf("hendrix: failed to parse Languages array: %w", err)
		}
		for _, item := range rawItems {
			var existing LanguageEntry
			if json.Unmarshal([]byte(item), &existing) == nil && strings.EqualFold(existing.Symbol, entry.Symbol) {
				return pluginsJS, false, nil
			}
		}

		encodedEntry, err := marshalCompactNoEscape(entry)
		if err != nil {
			return nil, false, err
		}
		rawItems = append(rawItems, string(encodedEntry))
		encodedList, err := marshalCompactNoEscape(rawItems)
		if err != nil {
			return nil, false, err
		}

		ptr := fmt.Sprintf("/%d/parameters/Languages", idx)
		updatedArray, err := jsonedit.ReplaceStrings(pluginsJS[start:end], map[string]string{
			ptr: string(encodedList),
		})
		if err != nil {
			return nil, false, fmt.Errorf("hendrix: failed to update plugins.js: %w", err)
		}
		out := make([]byte, 0, len(pluginsJS)+len(updatedArray)-(end-start))
		out = append(out, pluginsJS[:start]...)
		out = append(out, updatedArray...)
		out = append(out, pluginsJS[end:]...)
		return out, true, nil
	}
	return pluginsJS, false, nil
}

// Extractor extrai e reinjeta game_messages.csv e registra o idioma em js/plugins.js.
type Extractor struct {
	CSVRel       string
	PluginsRel   string
	PluginName   string
	SourceSymbol string
	Target       LanguageEntry
}

// CanHandle indica se rel é o game_messages.csv ou o js/plugins.js deste plano.
func (e *Extractor) CanHandle(rel string) bool {
	slash := filepath.ToSlash(rel)
	if e.CSVRel != "" || e.PluginsRel != "" {
		return (e.CSVRel != "" && slash == e.CSVRel) ||
			(e.PluginsRel != "" && slash == e.PluginsRel)
	}
	return strings.EqualFold(filepath.Base(slash), csvFileName)
}

// Extract extrai os segmentos traduzíveis da coluna-fonte em game_messages.csv.
// Para js/plugins.js devolve nil (o registro do idioma é feito por Rewrite).
func (e *Extractor) Extract(rel string, data []byte) ([]*model.Segment, error) {
	if strings.EqualFold(filepath.Base(rel), "plugins.js") {
		return nil, nil
	}
	records, _, err := parseCSV(data)
	if err != nil {
		return nil, fmt.Errorf("hendrix: failed to parse %s: %w", rel, err)
	}
	if len(records) < 2 {
		return nil, nil
	}

	header := records[0]
	origIdx := indexOfHeader(header, "Original")
	srcIdx := indexOfHeader(header, e.SourceSymbol)
	if origIdx < 0 || srcIdx < 0 {
		return nil, fmt.Errorf("hendrix: columns Original/%s not found in %s", e.SourceSymbol, rel)
	}
	tgtIdx := indexOfHeader(header, e.Target.Symbol)

	base := filepath.Base(rel)
	var segs []*model.Segment
	for rowIdx := 1; rowIdx < len(records); rowIdx++ {
		row := records[rowIdx]
		if origIdx >= len(row) || srcIdx >= len(row) {
			continue
		}
		orig := row[origIdx]
		val := row[srcIdx]
		if strings.TrimSpace(orig) == "" || strings.TrimSpace(val) == "" {
			continue
		}
		if isSectionHeader(orig) {
			continue
		}
		// Preserva traduções já presentes na coluna-alvo quando ela é distinta da fonte.
		if tgtIdx >= 0 && tgtIdx != srcIdx && tgtIdx < len(row) && strings.TrimSpace(row[tgtIdx]) != "" {
			continue
		}
		if isNonTranslatableValue(val) {
			continue
		}

		seg, err := model.NewSegment(
			fmt.Sprintf("%s#row:%d/col:%d", base, rowIdx, srcIdx),
			val,
			model.KindDialogue,
			map[string]any{"row": rowIdx, "orig": orig},
			nil,
		)
		if err == nil {
			segs = append(segs, seg)
		}
	}
	return segs, nil
}

// Inject grava as traduções na coluna do idioma alvo em game_messages.csv,
// preservando as colunas originais, BOM, delimitador e quebras de linha.
// Linhas técnicas/tokens puladas no Extract recebem cópia do valor-fonte para
// que tokens \T[...] nunca apareçam crus na tela.
func (e *Extractor) Inject(rel string, data []byte, segments []*model.Segment) ([]byte, error) {
	if strings.EqualFold(filepath.Base(rel), "plugins.js") {
		out, _, err := RegisterLanguage(data, e.PluginName, e.Target)
		return out, err
	}

	records, meta, err := parseCSV(data)
	if err != nil {
		return nil, fmt.Errorf("hendrix: failed to parse %s: %w", rel, err)
	}
	if len(records) < 2 {
		return data, nil
	}

	header := records[0]
	origIdx := indexOfHeader(header, "Original")
	srcIdx := indexOfHeader(header, e.SourceSymbol)
	if origIdx < 0 || srcIdx < 0 {
		return data, nil
	}

	byRow := make(map[int]string, len(segments))
	for _, s := range segments {
		if !s.IsResolved() || s.Target() == "" {
			continue
		}
		if rv, ok := s.ContextValue("row"); ok {
			if rowIdx, ok := rv.(int); ok {
				byRow[rowIdx] = s.Target()
			}
		}
	}

	tgtIdx := ensureColumn(records, e.Target.Symbol)
	for rowIdx := 1; rowIdx < len(records); rowIdx++ {
		for len(records[rowIdx]) <= tgtIdx {
			records[rowIdx] = append(records[rowIdx], "")
		}
		if translated, ok := byRow[rowIdx]; ok {
			records[rowIdx][tgtIdx] = translated
			continue
		}
		// Em colunas recém-criadas (ou células vazias), copia valores técnicos/tokens
		// da coluna-fonte para que \T[text_XXXX] -> \v[182] não vaze sem resolução.
		if tgtIdx != srcIdx && strings.TrimSpace(records[rowIdx][tgtIdx]) == "" {
			if origIdx < len(records[rowIdx]) && srcIdx < len(records[rowIdx]) {
				orig := records[rowIdx][origIdx]
				srcVal := records[rowIdx][srcIdx]
				if strings.TrimSpace(orig) != "" &&
					!isSectionHeader(orig) &&
					strings.TrimSpace(srcVal) != "" &&
					!rxPlaceholderCell.MatchString(strings.TrimSpace(srcVal)) &&
					isNonTranslatableValue(srcVal) {
					records[rowIdx][tgtIdx] = srcVal
				}
			}
		}
	}

	return writeCSV(records, meta), nil
}

// Rewrite registra o idioma alvo em js/plugins.js (mesmo com 0 segmentos).
func (e *Extractor) Rewrite(rel string, data []byte) ([]byte, bool, error) {
	if !strings.EqualFold(filepath.Base(rel), "plugins.js") {
		return data, false, nil
	}
	return RegisterLanguage(data, e.PluginName, e.Target)
}

// MaskMatchers devolve os padrões protegidos do RPG Maker mais placeholders de
// formatação (%1, %s, $1, {var}) usados em tabelas Hendrix_Localization.
func MaskMatchers() []masking.Matcher {
	base := rpgtext.MaskMatchers()
	out := make([]masking.Matcher, 0, len(base)+4)
	out = append(out, base...)
	out = append(out, rxBraceVar, rxDollarVar, rxPercentPos, rxPrintfSpec)
	return out
}

func isSectionHeader(orig string) bool {
	trimmed := strings.TrimSpace(orig)
	if trimmed == "" {
		return false
	}
	if rxSectionHeader.MatchString(trimmed) {
		return true
	}
	// Alguns cabeçalhos do Hendrix têm quebra de linha interna, ex.: "[GARBAGE AND \nCUSTOM LINES]".
	return strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")
}

func isNonTranslatableValue(val string) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return true
	}
	if isAssetPath(trimmed) {
		return true
	}
	return rpgtext.IsTechnicalOrCode(trimmed, rpgtext.Dialogue)
}

func isAssetPath(s string) bool {
	if strings.ContainsAny(s, "\n\r!?。！？") || strings.Contains(s, ". ") || strings.Contains(s, ": ") {
		return false
	}
	return rxAssetFile.MatchString(s)
}

type csvMeta struct {
	hasBOM         bool
	lineTerminator string
	delimiter      rune
}

func parseCSV(data []byte) ([][]string, csvMeta, error) {
	hasBOM, clean, lineTerm := csvx.SniffBOMAndLineEnding(data)
	if len(bytes.TrimSpace(clean)) == 0 {
		return nil, csvMeta{}, errors.New("empty csv")
	}
	delim := csvx.SniffDelimiter(clean)

	r := csv.NewReader(bytes.NewReader(clean))
	r.Comma = delim
	r.LazyQuotes = true
	r.FieldsPerRecord = -1

	records, err := r.ReadAll()
	if err != nil {
		return nil, csvMeta{}, err
	}
	return records, csvMeta{hasBOM: hasBOM, lineTerminator: lineTerm, delimiter: delim}, nil
}

// writeCSV grava registros em RFC 4180 preservando \n dentro das células sem
// convertê-los para \r\n: Hendrix_Localization.js só substitui '\n' por
// '{{LINEBREAK}}' em loadTranslations, deixando '\r' sobrando caso exista.
func writeCSV(records [][]string, meta csvMeta) []byte {
	var buf bytes.Buffer
	if meta.hasBOM {
		buf.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	delim := meta.delimiter
	if delim == 0 {
		delim = ','
	}
	eol := meta.lineTerminator
	if eol == "" {
		eol = "\n"
	}

	for _, row := range records {
		for i, field := range row {
			if i > 0 {
				buf.WriteRune(delim)
			}
			needsQuote := strings.ContainsRune(field, delim) || strings.ContainsAny(field, "\"\r\n")
			if needsQuote {
				buf.WriteByte('"')
				buf.WriteString(strings.ReplaceAll(field, `"`, `""`))
				buf.WriteByte('"')
			} else {
				buf.WriteString(field)
			}
		}
		buf.WriteString(eol)
	}
	return buf.Bytes()
}

func ensureColumn(records [][]string, header string) int {
	if idx := indexOfHeader(records[0], header); idx >= 0 {
		return idx
	}
	width := len(records[0])
	for i := range records {
		for len(records[i]) < width {
			records[i] = append(records[i], "")
		}
		if i == 0 {
			records[i] = append(records[i], header)
		} else {
			records[i] = append(records[i], "")
		}
	}
	return width
}

func indexOfHeader(header []string, name string) int {
	for i, h := range header {
		if h == name {
			return i
		}
	}
	return -1
}

func locatePluginsJS(root, dataDir string) (pluginsPath, webRoot string) {
	candidates := [][2]string{
		{filepath.Join(filepath.Dir(dataDir), "js", "plugins.js"), filepath.Dir(dataDir)},
		{filepath.Join(root, "js", "plugins.js"), root},
		{filepath.Join(root, "www", "js", "plugins.js"), filepath.Join(root, "www")},
	}
	for _, c := range candidates {
		if info, err := os.Stat(c[0]); err == nil && !info.IsDir() {
			return c[0], c[1]
		}
	}
	return "", ""
}

func locateMessagesCSV(root, webRoot string) string {
	candidates := []string{
		filepath.Join(webRoot, csvFileName),
		filepath.Join(root, csvFileName),
		filepath.Join(root, "www", csvFileName),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func pluginsArrayBounds(data []byte) (int, int, error) {
	content := string(data)
	start := strings.Index(content, "[")
	end := strings.LastIndex(content, "]")
	if start == -1 || end < start || !strings.Contains(strings.ToLower(content[:start]), "plugins") {
		return 0, 0, errPluginsArrayNotFound
	}
	return start, end + 1, nil
}

func isHendrixPluginName(name string) bool {
	base := filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	return base == pluginBaseName
}

func parseHendrixPlugin(data []byte) (pluginName string, langs []LanguageEntry, defaultLang string, ok bool) {
	start, end, err := pluginsArrayBounds(data)
	if err != nil {
		return "", nil, "", false
	}
	var plugins []map[string]any
	if err := json.Unmarshal(data[start:end], &plugins); err != nil {
		return "", nil, "", false
	}
	for _, p := range plugins {
		name, _ := p["name"].(string)
		if !isHendrixPluginName(name) || p["status"] != true {
			continue
		}
		params, _ := p["parameters"].(map[string]any)
		rawLangs, _ := params["Languages"].(string)
		if rawLangs == "" {
			continue
		}
		var rawItems []string
		if err := json.Unmarshal([]byte(rawLangs), &rawItems); err != nil || len(rawItems) == 0 {
			continue
		}
		var parsed []LanguageEntry
		for _, item := range rawItems {
			var entry LanguageEntry
			if json.Unmarshal([]byte(item), &entry) == nil && entry.Symbol != "" && !strings.ContainsAny(entry.Symbol, `/\`) {
				parsed = append(parsed, entry)
			}
		}
		if len(parsed) == 0 {
			continue
		}
		def, _ := params["Default Language"].(string)
		return name, parsed, strings.TrimSpace(def), true
	}
	return "", nil, "", false
}

func marshalCompactNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// canonicalLang normaliza códigos ISO e abreviações comuns do Hendrix (jp, kr, cn, tw).
func canonicalLang(code string) string {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "_", "-"))
	switch norm {
	case "jp", "ja-jp":
		return "ja"
	case "kr", "ko-kr":
		return "ko"
	case "cn", "zh-cn", "zh-hans":
		return "zh-cn"
	case "tw", "zh-tw", "zh-hant":
		return "zh-tw"
	case "zh":
		return "zh"
	}
	if n := langcode.Normalize(norm); n != "" {
		return n
	}
	return norm
}

func sameCanonicalTarget(existingSym, tgtLang string) bool {
	if strings.TrimSpace(tgtLang) == "" {
		return false
	}
	a := canonicalLang(existingSym)
	b := canonicalLang(tgtLang)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if strings.Contains(a, "-") && strings.Contains(b, "-") {
		return a == b
	}
	baseA, _, _ := strings.Cut(a, "-")
	baseB, _, _ := strings.Cut(b, "-")
	return baseA == baseB
}

func isCJKLang(code string) bool {
	base, _, _ := strings.Cut(canonicalLang(code), "-")
	return base == "ja" || base == "zh" || base == "ko"
}
