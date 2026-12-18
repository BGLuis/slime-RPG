// Package formats une os extratores sob um contrato único e decide, a partir da
// detecção do jogo, quais arquivos cada um processa.
package formats

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	csvx "github.com/BGLuis/slime-rpg/pkg/extractor/csv"
	"github.com/BGLuis/slime-rpg/pkg/extractor/genericjson"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/hakubox"
	rpgjson "github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/json"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rvdata"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

var (
	// ErrUnsupported indica que a detecção não encontrou um formato traduzível.
	ErrUnsupported = errors.New("no supported game format found")
)

// Format é o contrato comum dos extratores. rel é o caminho relativo à raiz do
// job, com '/'.
type Format interface {
	// Name é o nome do extrator gravado no metadado (o mesmo da versão Python).
	Name() string
	Extensions() []string
	Handles(rel string) bool
	Extract(rel string, data []byte, srcLang, tgtLang string) ([]*model.Segment, error)
	Inject(rel string, data []byte, segments []*model.Segment, srcLang, tgtLang string) ([]byte, error)
	// Masker devolve o mascarador dos trechos protegidos do formato.
	Masker() *masking.Masker
}

// File é um arquivo do job.
type File struct {
	Rel    string // relativo à raiz, com '/'
	Format Format
	// Read, quando definido, lê o conteúdo de um arquivo que só existe dentro de
	// um contêiner (ex.: .wolf) e não na pasta do jogo.
	Read func() ([]byte, error)
}

// Rewriter é implementado pelos formatos que alteram arquivos mesmo sem
// segmentos traduzíveis (ex.: a fonte do Game.dat do WOLF RPG).
type Rewriter interface {
	Rewrite(rel string, data []byte) (out []byte, changed bool, err error)
}

// Plan descreve o que um job processa.
type Plan struct {
	Root   string // pasta de trabalho: entrada do workspace e base do backup e do metadado
	Format Format
	Files  []File

	packed  *wolfrpg.Packed
	wolf    *wolfrpg.Extractor
	dataRel string
	godot   *godot.Game
	hakubox *hakubox.Plan
}

// Close libera os contêineres abertos pelo plano.
func (p *Plan) Close() {
	if p.packed != nil {
		p.packed.Close()
		p.packed = nil
	}
	if p.godot != nil {
		p.godot.Close()
		p.godot = nil
	}
}

// Repack gera o Data.wolf com os arquivos traduzidos em processDir quando o
// modo de reempacotamento do WOLF RPG está ligado. Sem o modo, não faz nada.
// Devolve o caminho relativo à raiz do que foi gerado.
func (p *Plan) Repack(processDir string) (string, error) {
	if p.wolf == nil || !p.wolf.RepackMode {
		return "", nil
	}
	rel := filepath.ToSlash(filepath.Join(p.dataRel, "Data.wolf"))
	if p.packed == nil {
		return "", nil
	}
	return rel, p.packed.Repack(p.dataRel, processDir, filepath.Join(processDir, filepath.FromSlash(rel)))
}

// Rebuild regrava em processDir os contêineres (.wolf, .pck) cujos arquivos
// foram traduzidos lá: é do contêiner que o motor do jogo lê.
func (p *Plan) Rebuild(processDir string) error {
	if p.packed != nil {
		if err := p.packed.Rebuild(processDir); err != nil {
			return err
		}
	}
	if p.godot != nil {
		if err := p.godot.Rebuild(processDir); err != nil {
			return err
		}
	}
	if p.hakubox != nil {
		return p.hakubox.CloneLocalizedImages(processDir)
	}
	return nil
}

// Includes indica se o arquivo faz parte do plano.
func (p *Plan) Includes(rel string) bool {
	_, found := slices.BinarySearchFunc(p.Files, rel, func(f File, r string) int { return strings.Compare(f.Rel, r) })
	return found
}

// BackupByCopy indica os arquivos de que o backup precisa de cópia própria em
// vez de hardlink: os do plano, que a tradução reescreve, e, num jogo WOLF RPG,
// todos. O motor dele deixa de ler os arquivos que têm mais de um link: recusa
// os contêineres .wolf e trava ao carregar o save de sistema.
func (p *Plan) BackupByCopy(rel string) bool {
	return p.wolf != nil || p.Includes(rel)
}

// Chaves de opções dos extratores (job.Config.ExtractorOptions).
const (
	OptCSVColumns      = "csv.columns"         // nomes separados por vírgula
	OptCSVDelimiter    = "csv.delimiter"       // um caractere; `\t` vale tab
	OptJSONKeys        = "json.keys"           // chaves separadas por vírgula; "*" ou "all" = todas
	OptWolfPreserveTit = "wolf.preserve_title" // booleano; padrão true (não invalida saves)
	OptWolfTargetFont  = "wolf.target_font"    // nome da fonte; vazio mantém a do jogo
	OptWolfRepackMode  = "wolf.repack_mode"    // booleano; true gera Data/Data.wolf
	OptUnitySlot       = "unity.slot"          // slot .tjson: es, ru, ja, zh-CN (padrão es)
	OptUnityLocale     = "unity.locale"        // locale do bundle Unity.Localization (padrão: auto/english)
)

// KnownOptions lista as chaves aceitas em ExtractorOptions.
var KnownOptions = []string{
	OptCSVColumns, OptCSVDelimiter, OptJSONKeys,
	OptWolfPreserveTit, OptWolfTargetFont, OptWolfRepackMode,
	OptUnitySlot, OptUnityLocale,
}

// ValidateOptions rejeita chaves desconhecidas e valores inválidos.
func ValidateOptions(opts map[string]string) error {
	for k := range opts {
		if !slices.Contains(KnownOptions, k) {
			return fmt.Errorf("unknown extractor option %q (known: %s)", k, strings.Join(KnownOptions, ", "))
		}
	}
	for _, k := range []string{OptWolfPreserveTit, OptWolfRepackMode} {
		if v := opts[k]; strings.TrimSpace(v) != "" {
			if _, valid := parseBool(v); !valid {
				return fmt.Errorf("invalid %s %q: use true or false", k, v)
			}
		}
	}
	if v := opts[OptCSVDelimiter]; v != "" {
		if _, ok := parseDelimiter(v); !ok {
			return fmt.Errorf("invalid %s %q: use a single character or \\t", OptCSVDelimiter, v)
		}
	}
	if v := opts[OptUnitySlot]; strings.TrimSpace(v) != "" {
		if _, err := unity.SlotForTargetLang("", v); err != nil {
			return err
		}
	}
	return nil
}

// wolfOptions traduz as chaves wolf.* para o formato de ApplyOptions, com os
// booleanos já normalizados para "true"/"false". Valor vazio mantém o padrão.
func wolfOptions(opts map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range []string{OptWolfPreserveTit, OptWolfTargetFont, OptWolfRepackMode} {
		v := opts[k]
		if strings.TrimSpace(v) == "" {
			continue
		}
		if k != OptWolfTargetFont {
			b, _ := parseBool(v)
			v = strconv.FormatBool(b)
		}
		out[strings.TrimPrefix(k, "wolf.")] = v
	}
	return out
}

func parseBool(v string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "sim", "s", "y", "on":
		return true, true
	case "false", "0", "no", "nao", "não", "n", "off":
		return false, true
	}
	return false, false
}

// parseDelimiter aceita um único caractere ou as sequências literais `\t` e `\n`,
// como a versão Python.
func parseDelimiter(v string) (rune, bool) {
	switch v {
	case `\t`:
		return '\t', true
	case `\n`:
		return '\n', true
	}
	r := []rune(v)
	if len(r) != 1 {
		return 0, false
	}
	return r[0], true
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// EngineFor devolve a engine que representa o extrator forçado (-e). O RPG Maker
// mantém a variante já detectada quando há uma; senão assume MV/MZ.
func EngineFor(name string, detected detector.GameEngine) (detector.GameEngine, bool) {
	canonical, _ := ExtensionsFor(name)
	switch canonical {
	case "rpgmaker":
		switch detected {
		case detector.EngineRPGMakerMV, detector.EngineRPGMakerMZ, detector.EngineRPGMakerVXAce, detector.EngineRPGMakerXP:
			return detected, true
		}
		return detector.EngineRPGMakerMV, true
	case "wolfrpg":
		return detector.EngineWolfRPG, true
	case "antoolkit":
		return detector.EngineUnityANToolkit, true
	case "unityloc":
		return detector.EngineUnityLocalization, true
	case "godot":
		return detector.EngineGodot, true
	case "csv":
		return detector.EngineCSV, true
	case "json":
		return detector.EngineJSON, true
	}
	return detector.EngineUnknown, false
}

// ForceExtractor devolve uma cópia da detecção com o extrator imposto. Numa pasta,
// a varredura passa a cobrir a pasta inteira quando a engine detectada era outra.
func ForceExtractor(det *detector.DetectionResult, name string) (*detector.DetectionResult, error) {
	engine, ok := EngineFor(name, det.Engine)
	if !ok {
		return nil, fmt.Errorf("unknown extractor %q (use rpgmaker, wolfrpg, antoolkit, unityloc, godot, csv or json)", name)
	}
	forced := *det
	if engine != det.Engine {
		if info, err := os.Stat(det.GamePath); err == nil && info.IsDir() {
			forced.DataDir = det.GamePath
		}
		forced.Engine = engine
	}
	return &forced, nil
}

// ForDetection monta o plano para o jogo detectado. Um único arquivo vira um
// plano com raiz na pasta que o contém. opts são as ExtractorOptions do job.
func ForDetection(det *detector.DetectionResult, opts map[string]string) (*Plan, error) {
	return ForJob(det, opts, "", "")
}

// ForJob monta o plano levando em conta o par de idiomas do job (necessário
// para plugins multi-idioma como Hakubox_Translate, cujo arquivo-alvo depende
// de tgtLang e o dicionário-fonte depende de srcLang).
func ForJob(det *detector.DetectionResult, opts map[string]string, srcLang, tgtLang string) (*Plan, error) {
	if err := ValidateOptions(opts); err != nil {
		return nil, err
	}
	gamePath, err := filepath.Abs(det.GamePath)
	if err != nil {
		return nil, err
	}
	dataDir, err := filepath.Abs(det.DataDir)
	if err != nil {
		return nil, err
	}
	abs := *det
	abs.GamePath, abs.DataDir = gamePath, dataDir
	det = &abs

	info, err := os.Stat(det.GamePath)
	if err != nil {
		return nil, err
	}

	format := ForEngine(det.Engine, opts)
	if format == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, det.Engine)
	}

	if !info.IsDir() {
		root := filepath.Dir(det.GamePath)
		rel := filepath.Base(det.GamePath)
		if !format.Handles(rel) {
			return nil, fmt.Errorf("%w: %s", ErrUnsupported, rel)
		}
		if w, ok := format.(wolf); ok {
			w.x.Dir = root
		}
		return &Plan{Root: root, Format: format, Files: []File{{Rel: rel, Format: format}}}, nil
	}

	plan := &Plan{Root: det.GamePath, Format: format}
	if det.Engine == detector.EngineUnityANToolkit {
		if err := plan.addANToolkit(det, format, opts[OptUnitySlot]); err != nil {
			return nil, err
		}
		return plan, nil
	}
	if det.Engine == detector.EngineUnityLocalization {
		if err := plan.addUnityLocalization(det, format, srcLang, opts[OptUnityLocale]); err != nil {
			return nil, err
		}
		return plan, nil
	}
	if g, ok := format.(godotFormat); ok {
		if err := plan.addGodot(g); err != nil {
			return nil, err
		}
		return plan, nil
	}
	if det.Engine == detector.EngineRPGMakerMV || det.Engine == detector.EngineRPGMakerMZ {
		if hkInfo, ok := hakubox.Detect(plan.Root, det.DataDir); ok {
			plan.addHakubox(hkInfo, srcLang, tgtLang)
			return plan, nil
		}
	}
	for _, dir := range scanDirs(det) {
		plan.addTree(dir, format)
	}
	if det.Engine == detector.EngineRPGMakerMV || det.Engine == detector.EngineRPGMakerMZ {
		plan.addPluginsJS(det)
	}
	if w, ok := format.(wolf); ok {
		w.x.Dir = plan.Root
		plan.wolf = w.x
		if err := plan.addPacked(scanDirs(det), format, w.x); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(plan.Files, func(a, b File) int { return strings.Compare(a.Rel, b.Rel) })
	plan.Files = slices.CompactFunc(plan.Files, func(a, b File) bool { return a.Rel == b.Rel })
	return plan, nil
}

// addPacked inclui no plano os arquivos que só existem dentro de contêineres
// .wolf. Eles são lidos sob demanda; a pasta do jogo não é alterada.
func (p *Plan) addPacked(dirs []string, format Format, x *wolfrpg.Extractor) error {
	packed, err := wolfrpg.OpenPacked(p.Root, dirs)
	if err != nil {
		return err
	}
	p.packed = packed
	x.Packed = packed
	if rel, err := filepath.Rel(p.Root, dirs[0]); err == nil {
		if rel != "." {
			p.dataRel = filepath.ToSlash(rel)
		}
	}
	for _, rel := range packed.Pending() {
		if format.Handles(rel) {
			p.Files = append(p.Files, File{Rel: rel, Format: format, Read: func() ([]byte, error) { return packed.Read(rel) }})
		}
	}
	return nil
}

func (p *Plan) addANToolkit(det *detector.DetectionResult, format Format, slotOverride string) error {
	dataDir := det.DataDir
	if resolved, ok := unity.IsANToolkitGame(dataDir); ok {
		dataDir = resolved
	} else if resolved, ok := unity.IsANToolkitGame(p.Root); ok {
		dataDir = resolved
	} else {
		return fmt.Errorf("%w: Assembly-CSharp.dll with ANToolkit.Localization not found", ErrUnsupported)
	}
	spec, err := unity.SlotForTargetLang("", slotOverride)
	if err != nil {
		return err
	}
	dataRel, err := filepath.Rel(p.Root, dataDir)
	if err != nil || strings.HasPrefix(dataRel, "..") {
		dataRel = ""
	}
	rel := filepath.ToSlash(filepath.Join(dataRel, "StreamingAssets", "Languages", spec.FileName))
	p.Files = append(p.Files, File{
		Rel:    rel,
		Format: format,
		Read: func() ([]byte, error) {
			return unity.ExtractTranslationJSON(dataDir, spec.LangID)
		},
	})
	return nil
}

func (p *Plan) addUnityLocalization(det *detector.DetectionResult, format Format, srcLang, localeOpt string) error {
	var bundles []string
	if _, found, ok := unity.IsLocalizationGame(det.DataDir); ok {
		bundles = found
	} else if _, found, ok := unity.IsLocalizationGame(p.Root); ok {
		bundles = found
	} else {
		return fmt.Errorf("%w: Unity.Localization StringTable bundles not found", ErrUnsupported)
	}
	bundlePath, err := unity.SelectLocalizationBundle(bundles, srcLang, localeOpt)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(p.Root, bundlePath)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("localization bundle %q outside job root %q", bundlePath, p.Root)
	}
	p.Files = append(p.Files, File{
		Rel:    filepath.ToSlash(rel),
		Format: format,
	})
	return nil
}

func (p *Plan) addHakubox(info *hakubox.Info, srcLang, tgtLang string) {
	hkPlan := info.NewPlan(srcLang, tgtLang)
	hkFmt := hakuboxFormat{
		x: &hakubox.Extractor{
			TargetRel:  hkPlan.TargetRel,
			PluginsRel: info.PluginsRel,
			Target:     hkPlan.Target,
		},
	}
	p.Format = hkFmt
	p.hakubox = hkPlan
	p.Files = []File{
		{Rel: hkPlan.TargetRel, Format: hkFmt, Read: hkPlan.ReadSourceDict},
		{Rel: info.PluginsRel, Format: hkFmt},
	}
	slices.SortFunc(p.Files, func(a, b File) int { return strings.Compare(a.Rel, b.Rel) })
}

// addGodot inclui no plano os JSON e scripts dos pacotes .pck. Eles são lidos de dentro
// do pacote, a não ser que uma tradução anterior tenha deixado a cópia solta,
// cujo original está no backup.
func (p *Plan) addGodot(format godotFormat) error {
	if !godot.IsGame(p.Root) {
		return fmt.Errorf("%w: no Godot .pck next to the executable", ErrUnsupported)
	}
	g, err := godot.OpenGame(p.Root, format.x.CanHandle)
	if err != nil {
		return err
	}
	p.godot = g
	format.x.Reserved = g.Reserved()
	for _, rel := range g.Files() {
		f := File{Rel: rel, Format: format}
		if !g.HasLoose(rel) {
			f.Read = func() ([]byte, error) { return g.Read(rel) }
		}
		p.Files = append(p.Files, f)
	}
	return nil
}

// ForEngine devolve o formato da engine detectada, já configurado com opts.
func ForEngine(engine detector.GameEngine, opts map[string]string) Format {
	switch engine {
	case detector.EngineRPGMakerMV, detector.EngineRPGMakerMZ:
		return rpgMaker{x: rpgjson.NewMVExtractor()}
	case detector.EngineRPGMakerVXAce, detector.EngineRPGMakerXP:
		return rvData{x: rvdata.NewExtractor()}
	case detector.EngineWolfRPG:
		x := wolfrpg.NewExtractor()
		x.PreserveTitle = true
		x.ApplyOptions(wolfOptions(opts))
		return wolf{x: x}
	case detector.EngineUnityANToolkit:
		return antoolkitFormat{x: unity.NewExtractor()}
	case detector.EngineUnityLocalization:
		return unityLocFormat{x: unity.NewLocalizationExtractor()}
	case detector.EngineGodot:
		return godotFormat{x: godot.NewExtractor(splitList(opts[OptJSONKeys]))}
	case detector.EngineCSV:
		x := csvx.NewCSVExtractor()
		x.Columns = splitList(opts[OptCSVColumns])
		if d, ok := parseDelimiter(opts[OptCSVDelimiter]); ok {
			x.Delimiter = d
		}
		return csvFormat{x: x}
	case detector.EngineJSON:
		x := genericjson.NewJSONExtractor()
		if keys := splitList(opts[OptJSONKeys]); len(keys) > 0 {
			x.SetKeys(keys)
		}
		return jsonFormat{x: x}
	}
	return nil
}

// scanDirs devolve as pastas varridas. No WOLF RPG a detecção pode apontar para
// Data/MapData; os eventos comuns e o banco de dados ficam em Data/BasicData.
func scanDirs(det *detector.DetectionResult) []string {
	dir := det.DataDir
	if det.Engine == detector.EngineWolfRPG {
		switch strings.ToLower(filepath.Base(dir)) {
		case "mapdata", "basicdata":
			dir = filepath.Dir(dir)
		}
	}
	return []string{dir}
}

func (p *Plan) addTree(dir string, format Format) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(p.Root, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if format.Handles(rel) {
			p.Files = append(p.Files, File{Rel: rel, Format: format})
		}
		return nil
	})
}

// addPluginsJS inclui o js/plugins.js do MV/MZ, que fica fora da pasta data.
// Só entra se estiver dentro da raiz do job.
func (p *Plan) addPluginsJS(det *detector.DetectionResult) {
	candidates := []string{
		filepath.Join(filepath.Dir(det.DataDir), "js", "plugins.js"),
		filepath.Join(p.Root, "js", "plugins.js"),
		filepath.Join(p.Root, "www", "js", "plugins.js"),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err != nil || info.IsDir() {
			continue
		}
		rel, err := filepath.Rel(p.Root, c)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		p.Files = append(p.Files, File{Rel: filepath.ToSlash(rel), Format: p.Format})
		return
	}
}

type rpgMaker struct{ x *rpgjson.MVExtractor }

func (rpgMaker) Name() string              { return "rpgmaker" }
func (rpgMaker) Extensions() []string      { return []string{"json", "js", "csv"} }
func (f rpgMaker) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f rpgMaker) Extract(rel string, data []byte, _, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data)
}
func (f rpgMaker) Inject(rel string, data []byte, segs []*model.Segment, _, _ string) ([]byte, error) {
	return f.x.Inject(rel, data, segs)
}
func (rpgMaker) Masker() *masking.Masker { return masking.NewMaskerWith(rpgtext.MaskMatchers()...) }

type hakuboxFormat struct{ x *hakubox.Extractor }

func (hakuboxFormat) Name() string              { return "rpgmaker" }
func (hakuboxFormat) Extensions() []string      { return []string{"json", "js"} }
func (f hakuboxFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f hakuboxFormat) Extract(rel string, data []byte, _, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data)
}
func (f hakuboxFormat) Inject(rel string, data []byte, segs []*model.Segment, _, _ string) ([]byte, error) {
	return f.x.Inject(rel, data, segs)
}
func (f hakuboxFormat) Rewrite(rel string, data []byte) ([]byte, bool, error) {
	return f.x.Rewrite(rel, data)
}
func (hakuboxFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(hakubox.MaskMatchers()...)
}

type rvData struct{ x *rvdata.Extractor }

func (rvData) Name() string              { return "rpgmaker" }
func (rvData) Extensions() []string      { return []string{"rvdata2", "rvdata", "rxdata"} }
func (f rvData) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f rvData) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f rvData) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (rvData) Masker() *masking.Masker { return masking.NewMaskerWith(rpgtext.MaskMatchers()...) }

type wolf struct{ x *wolfrpg.Extractor }

func (wolf) Name() string              { return "wolfrpg" }
func (wolf) Extensions() []string      { return []string{"mps", "dat", "txt"} }
func (f wolf) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f wolf) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f wolf) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (f wolf) Rewrite(rel string, data []byte) ([]byte, bool, error) { return f.x.Rewrite(rel, data) }
func (wolf) Masker() *masking.Masker                                 { return masking.NewMaskerWith(wolfrpg.MaskMatchers()...) }

// WolfOptions devolve o extrator WOLF RPG para configurar PreserveTitle, TargetFont
// e RepackMode; nil para os outros formatos.
func WolfOptions(f Format) *wolfrpg.Extractor {
	if w, ok := f.(wolf); ok {
		return w.x
	}
	return nil
}

type csvFormat struct{ x *csvx.CSVExtractor }

func (csvFormat) Name() string              { return "csv" }
func (csvFormat) Extensions() []string      { return []string{"csv"} }
func (f csvFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }

// Extract ignora arquivos de outro idioma num conjunto en.csv/es.csv/pt.csv.
func (f csvFormat) Extract(rel string, data []byte, src, tgt string) ([]*model.Segment, error) {
	if !csvx.IsTranslatableFile(filepath.Base(rel), src) {
		return nil, nil
	}
	return f.x.Extract(rel, data, src, tgt)
}
func (f csvFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (csvFormat) Masker() *masking.Masker { return masking.NewMasker(csvx.MaskPatterns()) }

type jsonFormat struct{ x *genericjson.JSONExtractor }

func (jsonFormat) Name() string              { return "json" }
func (jsonFormat) Extensions() []string      { return []string{"json"} }
func (f jsonFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f jsonFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f jsonFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (jsonFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(genericjson.MaskMatchers()...)
}

type antoolkitFormat struct{ x *unity.Extractor }

func (antoolkitFormat) Name() string              { return "antoolkit" }
func (antoolkitFormat) Extensions() []string      { return []string{"tjson"} }
func (f antoolkitFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f antoolkitFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f antoolkitFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (antoolkitFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(unity.MaskMatchers()...)
}

type unityLocFormat struct{ x *unity.LocalizationExtractor }

func (unityLocFormat) Name() string              { return "unityloc" }
func (unityLocFormat) Extensions() []string      { return []string{"bundle"} }
func (f unityLocFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f unityLocFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f unityLocFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (unityLocFormat) Masker() *masking.Masker {
	return masking.NewMaskerWith(unity.LocalizationMaskMatchers()...)
}

type godotFormat struct{ x *godot.Extractor }

func (godotFormat) Name() string              { return "godot" }
func (godotFormat) Extensions() []string      { return []string{"json"} }
func (f godotFormat) Handles(rel string) bool { return f.x.CanHandle(rel) }
func (f godotFormat) Extract(rel string, data []byte, src, _ string) ([]*model.Segment, error) {
	return f.x.Extract(rel, data, src)
}
func (f godotFormat) Inject(rel string, data []byte, segs []*model.Segment, _, tgt string) ([]byte, error) {
	return f.x.Inject(rel, data, segs, tgt)
}
func (godotFormat) Masker() *masking.Masker { return masking.NewMaskerWith(godot.MaskMatchers()...) }

// ExtensionsFor devolve o nome canônico e as extensões de um extrator da versão
// Python (files_types), usados ao adotar uma tradução legada.
func ExtensionsFor(name string) (string, []string) {
	switch strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(name)) {
	case "rpgmaker":
		return "rpgmaker", []string{"json", "rvdata2", "js"}
	case "wolfrpg", "wolf":
		return "wolfrpg", []string{"mps", "dat", "project", "txt"}
	case "antoolkit", "unity", "unityantoolkit":
		return "antoolkit", []string{"tjson"}
	case "unityloc", "unitylocalization":
		return "unityloc", []string{"bundle"}
	case "godot":
		return "godot", []string{"json"}
	case "csv":
		return "csv", []string{"csv"}
	case "json":
		return "json", []string{"json"}
	}
	return "", nil
}
