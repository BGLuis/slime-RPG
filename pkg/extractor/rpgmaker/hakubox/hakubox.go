// Package hakubox implementa suporte nativo a jogos RPG Maker MV/MZ que utilizam
// o plugin Hakubox_Translate.js (dicionários data/Hakubox-Translate-<lang>.json).
//
// Em vez de sobrescrever data/*.json — que funcionam como chaves de lookup em
// runtime — o extrator gera um arquivo de idioma adicional (ex.: pt-BR), registra
// o idioma no parâmetro "languages" de js/plugins.js e duplica eventuais imagens
// com sufixo de idioma (img/**/*_<lang>.*) para que todos os idiomas originais
// continuem funcionando ao lado do idioma traduzido.
package hakubox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

const (
	pluginName = "Hakubox_Translate"
	filePrefix = "Hakubox-Translate-"
	fileSuffix = ".json"
)

var (
	rxTranslateFile = regexp.MustCompile(`(?i)^Hakubox-Translate-([A-Za-z0-9_-]+)\.json$`)
	rxBraceVar      = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)
	rxDollarVar     = regexp.MustCompile(`\$\d+`)
	rxPercentVar    = regexp.MustCompile(`%\d+`)

	errPluginsArrayNotFound = errors.New("hakubox: $plugins array not found in plugins.js")
)

// LanguageEntry representa um item do array "languages" do plugin Hakubox_Translate.
type LanguageEntry struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Miss   string `json:"miss"`
	On     string `json:"on"`
	Off    string `json:"off"`
	Option string `json:"option"`
}

// Info descreve a configuração detectada do plugin Hakubox_Translate num jogo.
type Info struct {
	Root       string
	WebRoot    string            // pasta que contém data/ e js/ (ex.: <root> ou <root>/www)
	DataRel    string            // ex.: "data" ou "www/data"
	PluginsRel string            // ex.: "js/plugins.js" ou "www/js/plugins.js"
	DevLang    string            // idioma base em data/*.json (ex.: "zh-CN")
	Languages  []LanguageEntry   // idiomas já registrados em plugins.js
	Files      map[string]string // code -> caminho relativo à Root (ex.: "en-US" -> "data/Hakubox-Translate-en-US.json")
	Counts     map[string]int    // code -> quantidade de chaves no JSON
	RefCode    string            // código com maior número de entradas (catálogo completo de chaves)
}

// Plan agrupa os dados resolvidos para um par (srcLang, tgtLang).
type Plan struct {
	Info       *Info
	SourceLang string
	Target     LanguageEntry
	TargetRel  string // ex.: "data/Hakubox-Translate-pt-BR.json"
}

// Detect verifica se o jogo MV/MZ tem o plugin Hakubox_Translate ativo com ao
// menos um arquivo data/Hakubox-Translate-*.json populado.
func Detect(root, dataDir string) (*Info, bool) {
	pluginsPath, webRoot := locatePluginsJS(root, dataDir)
	if pluginsPath == "" {
		return nil, false
	}
	raw, err := os.ReadFile(pluginsPath)
	if err != nil {
		return nil, false
	}
	langs, devLang, ok := parseHakuboxPlugin(raw)
	if !ok {
		return nil, false
	}

	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, false
	}
	files := make(map[string]string)
	counts := make(map[string]int)
	refCode := ""
	refCount := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := rxTranslateFile.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		code := m[1]
		full := filepath.Join(dataDir, e.Name())
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		pairs, err := parseOrderedDict(data)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, full)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		files[code] = filepath.ToSlash(rel)
		counts[code] = len(pairs)
		if len(pairs) > refCount || (len(pairs) == refCount && code < refCode) {
			refCode = code
			refCount = len(pairs)
		}
	}
	// Sem ao menos um dicionário real (> 1 chave), cai no fluxo normal do RPG Maker.
	if refCount <= 1 {
		return nil, false
	}

	dataRel, err := filepath.Rel(root, dataDir)
	if err != nil || strings.HasPrefix(dataRel, "..") {
		return nil, false
	}
	pluginsRel, err := filepath.Rel(root, pluginsPath)
	if err != nil || strings.HasPrefix(pluginsRel, "..") {
		return nil, false
	}
	if devLang == "" && len(langs) > 0 {
		devLang = langs[0].Code
	}
	return &Info{
		Root:       root,
		WebRoot:    webRoot,
		DataRel:    filepath.ToSlash(dataRel),
		PluginsRel: filepath.ToSlash(pluginsRel),
		DevLang:    devLang,
		Languages:  langs,
		Files:      files,
		Counts:     counts,
		RefCode:    refCode,
	}, true
}

// NewPlan resolve o arquivo-alvo e a entrada de idioma para o par (srcLang, tgtLang).
func (info *Info) NewPlan(srcLang, tgtLang string) *Plan {
	target := info.resolveTarget(tgtLang)
	targetRel := filepath.ToSlash(filepath.Join(info.DataRel, filePrefix+target.Code+fileSuffix))
	return &Plan{
		Info:       info,
		SourceLang: strings.TrimSpace(srcLang),
		Target:     target,
		TargetRel:  targetRel,
	}
}

func (info *Info) resolveTarget(tgtLang string) LanguageEntry {
	spec := TargetSpec(tgtLang)
	// Se o idioma já está cadastrado no plugin (ex.: en-US ao traduzir para "en"),
	// preserva o código e rótulos originais do jogo.
	for _, existing := range info.Languages {
		if sameLangCode(existing.Code, spec.Code) || sameLangBase(existing.Code, tgtLang) {
			return existing
		}
	}
	return spec
}

// TargetSpec devolve a entrada padrão de idioma do Hakubox_Translate para tgtLang.
func TargetSpec(tgtLang string) LanguageEntry {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tgtLang), "_", "-"))
	switch norm {
	case "", "pt", "pt-br":
		return LanguageEntry{Code: "pt-BR", Label: "Português (BR)", Miss: "Miss", On: "ON", Off: "OFF", Option: "Idioma"}
	case "pt-pt":
		return LanguageEntry{Code: "pt-PT", Label: "Português (PT)", Miss: "Miss", On: "ON", Off: "OFF", Option: "Idioma"}
	case "en", "en-us":
		return LanguageEntry{Code: "en-US", Label: "English", Miss: "Miss", On: "ON", Off: "OFF", Option: "Language"}
	case "es", "es-es":
		return LanguageEntry{Code: "es-ES", Label: "Español", Miss: "Miss", On: "ON", Off: "OFF", Option: "Idioma"}
	case "es-419", "es-mx":
		return LanguageEntry{Code: "es-MX", Label: "Español (MX)", Miss: "Miss", On: "ON", Off: "OFF", Option: "Idioma"}
	case "fr", "fr-fr":
		return LanguageEntry{Code: "fr-FR", Label: "Français", Miss: "Miss", On: "ON", Off: "OFF", Option: "Langue"}
	case "de", "de-de":
		return LanguageEntry{Code: "de-DE", Label: "Deutsch", Miss: "Miss", On: "ON", Off: "OFF", Option: "Sprache"}
	case "it", "it-it":
		return LanguageEntry{Code: "it-IT", Label: "Italiano", Miss: "Miss", On: "ON", Off: "OFF", Option: "Lingua"}
	case "ru", "ru-ru":
		return LanguageEntry{Code: "ru-RU", Label: "Русский", Miss: "Miss", On: "ON", Off: "OFF", Option: "Язык"}
	case "ja", "ja-jp":
		return LanguageEntry{Code: "ja-JP", Label: "日本語", Miss: "Miss", On: "オン", Off: "オフ", Option: "Language"}
	case "ko", "ko-kr":
		return LanguageEntry{Code: "ko-KR", Label: "한국어", Miss: "미스", On: "켜짐", Off: "꺼짐", Option: "Language"}
	case "zh", "zh-cn":
		return LanguageEntry{Code: "zh-CN", Label: "简体中文", Miss: "Miss", On: "ON", Off: "OFF", Option: "Language"}
	case "zh-tw":
		return LanguageEntry{Code: "zh-TW", Label: "繁體中文", Miss: "Miss", On: "ON", Off: "OFF", Option: "Language"}
	default:
		code := strings.ReplaceAll(strings.TrimSpace(tgtLang), "_", "-")
		return LanguageEntry{Code: code, Label: code, Miss: "Miss", On: "ON", Off: "OFF", Option: "Language"}
	}
}

// ReadSourceDict devolve o JSON {chave_original: texto_fonte} usado como entrada
// da tradução. Se srcLang corresponder a um dicionário populado (ex.: "en" ->
// Hakubox-Translate-en-US.json), usa os valores desse arquivo; se corresponder
// ao idioma base de desenvolvimento (ex.: "zh-CN"), usa as próprias chaves do
// catálogo completo como texto-fonte.
func (p *Plan) ReadSourceDict() ([]byte, error) {
	info := p.Info
	// 1. Tenta um arquivo populado que case com srcLang (ex.: en -> en-US, ja -> ja-JP).
	if code, ok := info.matchPopulatedFile(p.SourceLang); ok {
		return os.ReadFile(filepath.Join(info.Root, filepath.FromSlash(info.Files[code])))
	}

	// 2. Usa as chaves do catálogo de referência (idioma base de desenvolvimento).
	refRel, ok := info.Files[info.RefCode]
	if !ok {
		return nil, fmt.Errorf("hakubox: reference dictionary %q not found", info.RefCode)
	}
	raw, err := os.ReadFile(filepath.Join(info.Root, filepath.FromSlash(refRel)))
	if err != nil {
		return nil, err
	}
	pairs, err := parseOrderedDict(raw)
	if err != nil {
		return nil, err
	}
	devPairs := make([]kvPair, len(pairs))
	for i, kv := range pairs {
		devPairs[i] = kvPair{key: kv.key, val: kv.key}
	}
	return marshalOrderedDict(devPairs)
}

func (info *Info) matchPopulatedFile(lang string) (string, bool) {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-"))
	if norm == "" || norm == "auto" {
		return "", false
	}
	minEntries := info.Counts[info.RefCode] / 2
	if minEntries < 2 {
		minEntries = 2
	}
	// Primeiro match exato (ex.: zh-tw -> zh-TW), depois match pelo prefixo (ex.: en -> en-US).
	for code, n := range info.Counts {
		if n >= minEntries && sameLangCode(code, norm) {
			return code, true
		}
	}
	if !strings.Contains(norm, "-") {
		// Evita casar "zh" genérico com "zh-TW" quando o idioma de desenvolvimento é "zh-CN".
		if norm == "zh" && sameLangBase(info.DevLang, "zh") {
			return "", false
		}
		var matches []string
		for code, n := range info.Counts {
			if n >= minEntries && sameLangBase(code, norm) {
				matches = append(matches, code)
			}
		}
		sort.Strings(matches)
		if len(matches) > 0 {
			return matches[0], true
		}
	}
	return "", false
}

// CloneLocalizedImages copia para processDir imagens que levam código de idioma
// no nome ou pasta (ex.: title_en-US.png_ -> title_pt-BR.png_), para que o
// método getPath() de Hakubox_Translate.js não produza 404 no novo idioma.
// Nunca sobrescreve arquivos que já existem para o idioma alvo.
func (p *Plan) CloneLocalizedImages(processDir, outputDir string) error {
	info := p.Info
	imgRoot := filepath.Join(info.WebRoot, "img")
	if st, err := os.Stat(imgRoot); err != nil || !st.IsDir() {
		return nil
	}

	refCodes := p.imageRefPriority()
	if len(refCodes) == 0 {
		return nil
	}
	targetCode := p.Target.Code

	// Mapeia caminho-destino relativo -> melhor caminho-fonte encontrado conforme prioridade.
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
		for prio, ref := range refCodes {
			if sameLangCode(ref, targetCode) {
				continue
			}
			destRel, matched := replaceLangToken(relSlash, ref, targetCode)
			if !matched || destRel == relSlash {
				continue
			}
			// Se já existe imagem específica para o idioma alvo no jogo, não sobrescreve.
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

// imageRefPriority ordena quais códigos de idioma preferir ao clonar imagens:
// para idiomas de escrita latina (pt, es, fr, etc.), prefere en-US se existir,
// depois o idioma de origem, o idioma de desenvolvimento e os demais cadastrados.
func (p *Plan) imageRefPriority() []string {
	var order []string
	seen := make(map[string]bool)
	add := func(code string) {
		if code == "" || seen[code] {
			return
		}
		seen[code] = true
		order = append(order, code)
	}

	if !isCJKLang(p.Target.Code) {
		for _, l := range p.Info.Languages {
			if sameLangBase(l.Code, "en") {
				add(l.Code)
			}
		}
	}
	if code, ok := p.Info.matchPopulatedFile(p.SourceLang); ok {
		add(code)
	}
	add(p.Info.DevLang)
	add(p.Info.RefCode)
	for _, l := range p.Info.Languages {
		add(l.Code)
	}
	return order
}

// replaceLangToken substitui o código de idioma ref por target apenas em limites
// estruturais do caminho ("/<ref>/", "_<ref>.", "-<ref>.").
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

// RegisterLanguage adiciona entry ao array "languages" do plugin Hakubox_Translate
// em js/plugins.js, preservando o restante do arquivo byte-a-byte. Se o idioma já
// estiver cadastrado, retorna (pluginsJS, false, nil).
func RegisterLanguage(pluginsJS []byte, entry LanguageEntry) ([]byte, bool, error) {
	start, end, err := pluginsArrayBounds(pluginsJS)
	if err != nil {
		return nil, false, err
	}
	var plugins []map[string]any
	if err := json.Unmarshal(pluginsJS[start:end], &plugins); err != nil {
		return nil, false, fmt.Errorf("hakubox: failed to parse plugins.js: %w", err)
	}

	for idx, p := range plugins {
		name, _ := p["name"].(string)
		if name != pluginName || p["status"] != true {
			continue
		}
		params, _ := p["parameters"].(map[string]any)
		rawLangs, _ := params["languages"].(string)
		if rawLangs == "" {
			return nil, false, fmt.Errorf("hakubox: plugin %s has empty languages parameter", pluginName)
		}

		var rawItems []string
		if err := json.Unmarshal([]byte(rawLangs), &rawItems); err != nil {
			return nil, false, fmt.Errorf("hakubox: failed to parse languages array: %w", err)
		}
		for _, item := range rawItems {
			var existing LanguageEntry
			if json.Unmarshal([]byte(item), &existing) == nil && sameLangCode(existing.Code, entry.Code) {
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

		ptr := fmt.Sprintf("/%d/parameters/languages", idx)
		updatedArray, err := jsonedit.ReplaceStrings(pluginsJS[start:end], map[string]string{
			ptr: string(encodedList),
		})
		if err != nil {
			return nil, false, fmt.Errorf("hakubox: failed to update plugins.js: %w", err)
		}
		out := make([]byte, 0, len(pluginsJS)+len(updatedArray)-(end-start))
		out = append(out, pluginsJS[:start]...)
		out = append(out, updatedArray...)
		out = append(out, pluginsJS[end:]...)
		return out, true, nil
	}
	return pluginsJS, false, nil
}

// Extractor extrai e reinjeta dicionários data/Hakubox-Translate-*.json.
type Extractor struct {
	TargetRel  string
	PluginsRel string
	Target     LanguageEntry
}

// CanHandle indica se rel é o dicionário-alvo ou o js/plugins.js deste plano.
func (e *Extractor) CanHandle(rel string) bool {
	slash := filepath.ToSlash(rel)
	if e.TargetRel != "" || e.PluginsRel != "" {
		return (e.TargetRel != "" && slash == e.TargetRel) ||
			(e.PluginsRel != "" && slash == e.PluginsRel)
	}
	return rxTranslateFile.MatchString(filepath.Base(slash))
}

// Extract extrai os valores traduzíveis de um dicionário Hakubox-Translate-*.json.
// Para js/plugins.js devolve nil (o registro de idioma é feito por Rewrite).
func (e *Extractor) Extract(rel string, data []byte) ([]*model.Segment, error) {
	if strings.EqualFold(filepath.Base(rel), "plugins.js") {
		return nil, nil
	}
	pairs, err := parseOrderedDict(data)
	if err != nil {
		return nil, fmt.Errorf("hakubox: failed to parse %s: %w", rel, err)
	}
	base := filepath.Base(rel)
	var segs []*model.Segment
	for i, kv := range pairs {
		if strings.TrimSpace(kv.val) == "" || rpgtext.IsTechnicalOrCode(kv.val, rpgtext.Dialogue) {
			continue
		}
		seg, err := model.NewSegment(
			fmt.Sprintf("%s#%d", base, i),
			kv.val,
			model.KindDialogue,
			map[string]any{"key": kv.key},
			nil,
		)
		if err == nil {
			segs = append(segs, seg)
		}
	}
	return segs, nil
}

// Inject grava os segmentos traduzidos preservando as chaves originais e a ordem do JSON.
func (e *Extractor) Inject(rel string, data []byte, segments []*model.Segment) ([]byte, error) {
	if strings.EqualFold(filepath.Base(rel), "plugins.js") {
		out, _, err := RegisterLanguage(data, e.Target)
		return out, err
	}
	pairs, err := parseOrderedDict(data)
	if err != nil {
		return nil, fmt.Errorf("hakubox: failed to parse %s: %w", rel, err)
	}
	byKey := make(map[string]string, len(segments))
	for _, s := range segments {
		if !s.IsResolved() {
			continue
		}
		if k, ok := s.ContextValue("key"); ok {
			if ks, ok := k.(string); ok {
				byKey[ks] = s.Target()
			}
		}
	}
	for i := range pairs {
		if t, ok := byKey[pairs[i].key]; ok {
			pairs[i].val = t
		}
	}
	return marshalOrderedDict(pairs)
}

// Rewrite registra o idioma alvo em js/plugins.js (mesmo com 0 segmentos).
func (e *Extractor) Rewrite(rel string, data []byte) ([]byte, bool, error) {
	if !strings.EqualFold(filepath.Base(rel), "plugins.js") {
		return data, false, nil
	}
	return RegisterLanguage(data, e.Target)
}

// MaskMatchers devolve os padrões protegidos do RPG Maker mais os placeholders
// específicos do Hakubox_Translate.js ({var}, $1, %1).
func MaskMatchers() []masking.Matcher {
	base := rpgtext.MaskMatchers()
	out := make([]masking.Matcher, 0, len(base)+3)
	out = append(out, base...)
	out = append(out, rxBraceVar, rxDollarVar, rxPercentVar)
	return out
}

type kvPair struct {
	key string
	val string
}

func parseOrderedDict(data []byte) ([]kvPair, error) {
	clean := jsonedit.StripBOM(data)
	dec := json.NewDecoder(bytes.NewReader(clean))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("expected JSON object")
	}
	var pairs []kvPair
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, ok := kTok.(string)
		if !ok {
			return nil, errors.New("expected string key")
		}
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		vs, ok := v.(string)
		if !ok {
			vs = fmt.Sprint(v)
		}
		pairs = append(pairs, kvPair{key: k, val: vs})
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return nil, err
	}
	return pairs, nil
}

func marshalOrderedDict(pairs []kvPair) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("{\n")
	for i, kv := range pairs {
		kb, err := marshalCompactNoEscape(kv.key)
		if err != nil {
			return nil, err
		}
		vb, err := marshalCompactNoEscape(kv.val)
		if err != nil {
			return nil, err
		}
		buf.WriteString("  ")
		buf.Write(kb)
		buf.WriteString(": ")
		buf.Write(vb)
		if i+1 < len(pairs) {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("}\n")
	return buf.Bytes(), nil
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

func pluginsArrayBounds(data []byte) (int, int, error) {
	content := string(data)
	start := strings.Index(content, "[")
	end := strings.LastIndex(content, "]")
	if start == -1 || end < start || !strings.Contains(strings.ToLower(content[:start]), "plugins") {
		return 0, 0, errPluginsArrayNotFound
	}
	return start, end + 1, nil
}

func parseHakuboxPlugin(data []byte) ([]LanguageEntry, string, bool) {
	start, end, err := pluginsArrayBounds(data)
	if err != nil {
		return nil, "", false
	}
	var plugins []map[string]any
	if err := json.Unmarshal(data[start:end], &plugins); err != nil {
		return nil, "", false
	}
	for _, p := range plugins {
		name, _ := p["name"].(string)
		if name != pluginName || p["status"] != true {
			continue
		}
		params, _ := p["parameters"].(map[string]any)
		rawLangs, _ := params["languages"].(string)
		if rawLangs == "" {
			return nil, "", false
		}
		var rawItems []string
		if err := json.Unmarshal([]byte(rawLangs), &rawItems); err != nil || len(rawItems) == 0 {
			return nil, "", false
		}
		var langs []LanguageEntry
		for _, item := range rawItems {
			var entry LanguageEntry
			// O código entra no caminho dos arquivos gravados.
			if json.Unmarshal([]byte(item), &entry) == nil && entry.Code != "" && !strings.ContainsAny(entry.Code, `/\`) {
				langs = append(langs, entry)
			}
		}
		if len(langs) == 0 {
			return nil, "", false
		}
		devLang, _ := params["defaultDevLanguage"].(string)
		return langs, devLang, true
	}
	return nil, "", false
}

func sameLangCode(a, b string) bool {
	na := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(a), "_", "-"))
	nb := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(b), "_", "-"))
	return na != "" && na == nb
}

func sameLangBase(code, lang string) bool {
	nc := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "_", "-"))
	nl := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-"))
	if nc == "" || nl == "" {
		return false
	}
	if nc == nl {
		return true
	}
	baseC, _, _ := strings.Cut(nc, "-")
	baseL, _, _ := strings.Cut(nl, "-")
	// Distingue zh-CN e zh-TW quando ambos especificam variante regional.
	if strings.Contains(nc, "-") && strings.Contains(nl, "-") {
		return nc == nl
	}
	return baseC == baseL
}

func isCJKLang(code string) bool {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(code, "_", "-")), "-")
	return base == "ja" || base == "zh" || base == "ko"
}
