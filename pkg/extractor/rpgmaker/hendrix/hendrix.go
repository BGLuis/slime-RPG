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
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"

	csvx "github.com/BGLuis/slime-rpg/pkg/extractor/csv"
	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/langcode"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

const (
	pluginBaseName = "Hendrix_Localization"
	csvFileName    = "game_messages.csv"
	originalHeader = "Original"
)

var (
	rxAssetFile      = regexp.MustCompile(`(?i)^[^\r\n]+\.(?:png|jpe?g|webp|gif|bmp|ogg|m4a|wav|mp3|mp4|webm|json|js|otf|ttf|woff2?|atlas|skel)$`)
	rxBraceVar       = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)
	rxDollarVar      = regexp.MustCompile(`\$\d+`)
	rxPercentPos     = regexp.MustCompile(`%\d+`)
	rxPrintfSpec     = regexp.MustCompile(`%[0-9]*\.?[0-9]*[sdfoxX]`)
	rxMarkup         = regexp.MustCompile(`\{+[^{}]*\}+|<[^<>]*>|%[0-9]*[a-zA-Z]`)
	rxPictureCommand = regexp.MustCompile(`"code"\s*:\s*(?:231|261)\b`)
	rxDigits         = regexp.MustCompile(`^\d+$`)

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
	Counts      map[string]int  // symbol -> células com texto traduzível no CSV
	RefSymbol   string          // símbolo com maior número de textos
	Assets      map[string]bool // nomes de imagens e filmes usados pelos eventos

	originals []string // células da coluna "Original", sem títulos de seção e Assets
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
	origIdx := indexOfHeader(header, originalHeader)
	if origIdx < 0 {
		return nil, false
	}

	mostFilled := 0
	for _, lang := range langs {
		col := indexOfHeader(header, lang.Symbol)
		filled := 0
		for _, row := range records[1:] {
			if col >= 0 && col < len(row) && strings.TrimSpace(row[col]) != "" &&
				origIdx < len(row) && strings.TrimSpace(row[origIdx]) != "" {
				filled++
			}
		}
		mostFilled = max(mostFilled, filled)
	}
	if mostFilled <= 1 {
		return nil, false
	}

	assets := commandAssets(dataDir)
	var originals []string
	counts := make(map[string]int)
	for _, row := range records[1:] {
		if origIdx >= len(row) || strings.TrimSpace(row[origIdx]) == "" ||
			isSectionRow(header, row, origIdx) || assets[strings.TrimSpace(row[origIdx])] {
			continue
		}
		originals = append(originals, row[origIdx])
		for _, lang := range langs {
			if col := indexOfHeader(header, lang.Symbol); col >= 0 && col < len(row) && !isNonTranslatableValue(row[col]) {
				counts[lang.Symbol]++
			}
		}
	}
	refSymbol := ""
	for _, lang := range langs {
		if counts[lang.Symbol] > counts[refSymbol] {
			refSymbol = lang.Symbol
		}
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
		Assets:      assets,

		originals: originals,
	}, true
}

// originalText junta os textos da coluna "Original" e os conta, ou devolve "" quando a maioria
// das células guarda ali só a chave (\T[...]) ou outro valor técnico. A marcação sai
// porque contaria como letras latinas em scriptFits.
func (info *Info) originalText() (string, int) {
	var text strings.Builder
	prose := 0
	for _, cell := range info.originals {
		if !isNonTranslatableValue(cell) {
			prose++
			text.WriteString(rxMarkup.ReplaceAllString(rpgtext.StripNestedControlCodes(cell), ""))
		}
	}
	if 2*prose <= len(info.originals) {
		return "", 0
	}
	return text.String(), prose
}

// NewPlan resolve a coluna-fonte e a entrada de idioma alvo para o par (srcLang, tgtLang).
// Falha quando a tabela não tem texto no idioma de origem fora da coluna de destino:
// traduzir de outro idioma sem avisar entregaria ao provedor um texto rotulado errado.
func (info *Info) NewPlan(srcLang, tgtLang string) (*Plan, error) {
	target := info.resolveTarget(tgtLang)
	original, texts := info.originalText()
	source, ok := info.resolveSource(srcLang, target.Symbol, original, texts)
	if !ok {
		var symbols []string
		for sym := range info.Counts {
			if !strings.EqualFold(sym, target.Symbol) {
				symbols = append(symbols, sym)
			}
		}
		if len(symbols) == 0 {
			symbols = []string{"-"}
		}
		sort.Strings(symbols)
		return nil, i18n.NewError("err_hendrix_no_source", srcLang, strings.Join(symbols, ", "))
	}
	return &Plan{
		Info:         info,
		SourceSymbol: source,
		Target:       target,
	}, nil
}

// resolveSource evita as colunas que uma tradução anterior criou: em "auto", elas só
// servem de origem quando nem o idioma padrão nem "Original" têm texto. texts é
// quantas células de "Original" compõem original.
func (info *Info) resolveSource(srcLang, targetSym, original string, texts int) (string, bool) {
	counts := make(map[string]int, len(info.Counts))
	fullest := ""
	for _, l := range info.Languages {
		n := info.Counts[l.Symbol]
		if n == 0 || strings.EqualFold(l.Symbol, targetSym) {
			continue
		}
		counts[l.Symbol] = n
		// No empate vence o registrado antes; os idiomas gerados entram no fim da lista.
		if n > counts[fullest] {
			fullest = l.Symbol
		}
	}

	lang := strings.TrimSpace(srcLang)
	if lang == "" || strings.EqualFold(lang, "auto") {
		if counts[info.DefaultLang] >= max(texts/2, counts[fullest]/2, 2) {
			return info.DefaultLang, true
		}
		if original != "" {
			return originalHeader, true
		}
		return fullest, fullest != ""
	}

	// Uma coluna incompleta só perde para "Original" quando a escrita prova o idioma
	// dela. Nos demais casos "Original" pode ser outra língua de mesma escrita.
	fits := original != "" && scriptFits(lang, original)
	base, _, _ := strings.Cut(canonicalLang(lang), "-")
	enough := 1
	if fits && (base == "ja" || base == "ko") {
		enough = max(texts/2, 1)
	}
	if sym, ok := matchSymbol(counts, lang, enough); ok {
		return sym, true
	}
	return originalHeader, fits
}

// matchSymbol procura a coluna do idioma lang entre as que têm ao menos minEntries células.
func matchSymbol(counts map[string]int, lang string, minEntries int) (string, bool) {
	// 1. Match exato pelo símbolo (ex.: "en", "tw", "cn", "jp", "kr").
	for sym, n := range counts {
		if n >= minEntries && strings.EqualFold(sym, lang) {
			return sym, true
		}
	}

	// 2. Match via código de idioma normalizado (ex.: "ja" -> "jp", "ko" -> "kr",
	// "zh-CN" -> "cn", "zh-TW" -> "tw", "en-US" -> "en").
	want := canonicalLang(lang)
	if want == "" {
		return "", false
	}
	var matches []string
	for sym, n := range counts {
		got := canonicalLang(sym)
		// "zh" sem região é tratado como simplificado, como em TargetSpec.
		if n >= minEntries && (got == want || got == "zh" && want == "zh-cn") {
			matches = append(matches, sym)
		}
	}
	if len(matches) == 0 && !strings.Contains(want, "-") {
		for sym, n := range counts {
			if gotBase, _, _ := strings.Cut(canonicalLang(sym), "-"); n >= minEntries && gotBase == want {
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

// scriptFits indica se a escrita de text é possível para o idioma lang. Só exclui o
// que a escrita permite excluir: não distingue inglês de espanhol.
func scriptFits(lang, text string) bool {
	var kana, han, hangul, latin, cyrillic, letters int
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			kana++
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Latin, r):
			latin++
		case unicode.Is(unicode.Cyrillic, r):
			cyrillic++
		}
		if unicode.IsLetter(r) {
			letters++
		}
	}
	base, _, _ := strings.Cut(canonicalLang(lang), "-")
	switch base {
	case "ja":
		return 2*(kana+han) > letters && 10*kana >= han
	case "zh":
		return 2*han > letters && 10*kana < han
	case "ko":
		return 2*hangul > letters
	case "ru", "uk":
		return 2*cyrillic > letters
	case "en", "pt", "es", "fr", "de", "it", "pl", "tr", "vi":
		return 2*latin > letters
	}
	return letters > 0 && 2*(kana+han+hangul) <= letters
}

// commandAssets devolve os nomes usados pelos comandos Mostrar Imagem (231) e
// Reproduzir Filme (261) em data/*.json. O plugin os extrai para o CSV, mas eles
// nomeiam arquivos: traduzidos, o jogo procuraria um arquivo que não existe.
func commandAssets(dataDir string) map[string]bool {
	assets := make(map[string]bool)
	var visit func(node any)
	visit = func(node any) {
		switch v := node.(type) {
		case []any:
			for _, item := range v {
				visit(item)
			}
		case map[string]any:
			params, _ := v["parameters"].([]any)
			arg := -1
			switch v["code"] {
			case float64(231):
				arg = 1
			case float64(261):
				arg = 0
			}
			if arg >= 0 && arg < len(params) {
				if name, ok := params[arg].(string); ok && strings.TrimSpace(name) != "" {
					assets[strings.TrimSpace(name)] = true
				}
			}
			for _, item := range v {
				visit(item)
			}
		}
	}

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		slots = make(chan struct{}, runtime.GOMAXPROCS(0))
	)
	entries, _ := os.ReadDir(dataDir)
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			raw, err := os.ReadFile(filepath.Join(dataDir, entry.Name()))
			if err != nil || !rxPictureCommand.Match(raw) {
				return
			}
			var doc any
			if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")), &doc) == nil {
				mu.Lock()
				defer mu.Unlock()
				visit(doc)
			}
		})
	}
	wg.Wait()
	return assets
}

func (info *Info) resolveTarget(tgtLang string) LanguageEntry {
	spec := TargetSpec(tgtLang, info.defaultFontSize())
	for _, existing := range info.Languages {
		if strings.EqualFold(existing.Symbol, strings.TrimSpace(tgtLang)) {
			return existing
		}
	}
	for _, existing := range info.Languages {
		if strings.EqualFold(TargetSpec(existing.Symbol, "").Symbol, spec.Symbol) {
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
	case "zh", "cn", "zh-cn", "zh-hans", "chs", "sc":
		return LanguageEntry{Name: "简体中文", Symbol: "cn", Font: "", FontSize: fontSize}
	case "tw", "zh-tw", "zh-hant", "tchinese", "cht", "tc":
		return LanguageEntry{Name: "繁體中文", Symbol: "tw", Font: "", FontSize: fontSize}
	default:
		// Nomes por extenso ("english", "ptbr"); com região explícita, a variante é própria.
		if known := langcode.Normalize(norm); known != "" && known != norm && !strings.Contains(norm, "-") {
			return TargetSpec(known, fontSize)
		}
		code := strings.ReplaceAll(strings.TrimSpace(tgtLang), "_", "-")
		return LanguageEntry{Name: code, Symbol: code, Font: "", FontSize: fontSize}
	}
}

// CloneLocalizedImages copia para processDir imagens que levam o símbolo do
// idioma na pasta ou no nome (ex.: img/pictures/maps/en/... -> .../pt/...,
// title_en.png -> title_pt.png), evitando 404 ou fallback para CJK em plugins
// que resolvem assets por ConfigManager.language. Nunca sobrescreve arquivos que
// já existem para o idioma alvo, no jogo ou em outputDir, onde a tradução é gravada.
func (p *Plan) CloneLocalizedImages(processDir, outputDir string) error {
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
			if _, err := os.Stat(filepath.Join(outputDir, filepath.FromSlash(destRel))); err == nil {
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

	var unusable error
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
		rawItems, langs := parseLanguages(params)
		if len(langs) == 0 {
			unusable = fmt.Errorf("hendrix: plugin %s has no usable Languages parameter", name)
			continue
		}
		for _, existing := range langs {
			if strings.EqualFold(existing.Symbol, entry.Symbol) {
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
	if unusable != nil {
		return nil, false, unusable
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
	Assets       map[string]bool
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
	origIdx := indexOfHeader(header, originalHeader)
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
		if isSectionRow(header, row, origIdx) {
			continue
		}
		// Preserva traduções já presentes na coluna-alvo quando ela é distinta da fonte.
		if tgtIdx >= 0 && tgtIdx != srcIdx && tgtIdx < len(row) && strings.TrimSpace(row[tgtIdx]) != "" {
			continue
		}
		if e.Assets[strings.TrimSpace(orig)] || isNonTranslatableValue(val) {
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
	origIdx := indexOfHeader(header, originalHeader)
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
				// Lida da própria "Original", a chave \T[...] apontaria para si mesma.
				ownKey := srcIdx == origIdx && strings.Contains(orig, `\T[`)
				if strings.TrimSpace(orig) != "" && !ownKey &&
					!isSectionRow(header, records[rowIdx], origIdx) &&
					(e.Assets[strings.TrimSpace(orig)] || isNonTranslatableValue(srcVal)) {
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

// isSectionRow reconhece os títulos que o plugin grava entre os textos, como
// "[Actors]" com "en_8235" na coluna en. Só os colchetes não bastam: há falas e
// opções escritas entre colchetes.
func isSectionRow(header, row []string, origIdx int) bool {
	orig := strings.TrimSpace(row[origIdx])
	if !strings.HasPrefix(orig, "[") || !strings.HasSuffix(orig, "]") {
		return false
	}
	for i, cell := range row {
		if i >= len(header) || header[i] == "" {
			continue
		}
		if number, ok := strings.CutPrefix(strings.TrimSpace(cell), header[i]+"_"); ok && rxDigits.MatchString(number) {
			return true
		}
	}
	return false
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
	delim := sniffDelimiter(clean)

	records, err := newCSVReader(clean, delim).ReadAll()
	if err != nil {
		return nil, csvMeta{}, err
	}
	return records, csvMeta{hasBOM: hasBOM, lineTerminator: lineTerm, delimiter: delim}, nil
}

func newCSVReader(data []byte, delim rune) *csv.Reader {
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	return r
}

// sniffDelimiter escolhe o delimitador que separa a coluna "Original" no cabeçalho.
// Contar caracteres nas primeiras linhas confundiria a pontuação dos diálogos com ele.
func sniffDelimiter(data []byte) rune {
	for _, delim := range []rune{',', ';', '\t', '|'} {
		header, err := newCSVReader(data, delim).Read()
		if err == nil && indexOfHeader(header, originalHeader) >= 0 {
			return delim
		}
	}
	return ','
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
	// Inserida logo após o cabeçalho: numa linha mais longa que ele, acrescentar no fim
	// desalinharia a coluna e gravar na posição apagaria a célula excedente.
	width := len(records[0])
	for i := range records {
		for len(records[i]) < width {
			records[i] = append(records[i], "")
		}
		cell := ""
		if i == 0 {
			cell = header
		}
		records[i] = slices.Insert(records[i], width, cell)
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
		_, parsed := parseLanguages(params)
		if len(parsed) == 0 {
			continue
		}
		def, _ := params["Default Language"].(string)
		return name, parsed, strings.TrimSpace(def), true
	}
	return "", nil, "", false
}

// parseLanguages lê o parâmetro "Languages": os itens como estão no arquivo e os
// idiomas válidos entre eles.
func parseLanguages(params map[string]any) (rawItems []string, langs []LanguageEntry) {
	raw, _ := params["Languages"].(string)
	if json.Unmarshal([]byte(raw), &rawItems) != nil {
		return nil, nil
	}
	for _, item := range rawItems {
		var entry LanguageEntry
		if json.Unmarshal([]byte(item), &entry) == nil && entry.Symbol != "" && !strings.ContainsAny(entry.Symbol, `/\`) {
			langs = append(langs, entry)
		}
	}
	return rawItems, langs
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
	case "cn", "zh-cn", "zh-hans", "chs", "sc":
		return "zh-cn"
	case "tw", "zh-tw", "zh-hant", "tchinese", "cht", "tc":
		return "zh-tw"
	case "zh":
		return "zh"
	}
	if n := langcode.Normalize(norm); n != "" {
		return n
	}
	return norm
}

func isCJKLang(code string) bool {
	base, _, _ := strings.Cut(canonicalLang(code), "-")
	return base == "ja" || base == "zh" || base == "ko"
}
