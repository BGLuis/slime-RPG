package formats

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/hakubox"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/hendrix"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
)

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
	hendrix *hendrix.Plan

	containers []string
}

// Close libera os contêineres abertos pelo plano. HasContainers continua valendo.
func (p *Plan) Close() {
	if p.packed != nil {
		p.packed.Close()
	}
	if p.godot != nil {
		p.godot.Close()
	}
}

// HasContainers indica se o job lê ou gera contêineres (.wolf, .pck).
func (p *Plan) HasContainers() bool {
	return p.godot != nil || (p.wolf != nil && p.wolf.RepackMode) || (p.packed != nil && p.packed.Len() > 0)
}

// Containers lista os contêineres que o plano lê, relativos à raiz. Continua valendo
// depois de Close.
func (p *Plan) Containers() []string { return p.containers }

// ReadersOf devolve, para cada arquivo do contêiner, a leitura do que está nele.
func (p *Plan) ReadersOf(container string) map[string]func() ([]byte, error) {
	switch {
	case p.godot != nil:
		return p.godot.ReadersOf(container)
	case p.packed != nil:
		return p.packed.ReadersOf(container)
	}
	return nil
}

// Repack gera o Data.wolf com os arquivos traduzidos em processDir quando o
// modo de reempacotamento do WOLF RPG está ligado. Sem o modo, não faz nada.
// Devolve o caminho relativo à raiz do que foi gerado.
func (p *Plan) Repack(processDir, outputDir string) (string, error) {
	if p.wolf == nil || !p.wolf.RepackMode {
		return "", nil
	}
	rel := filepath.ToSlash(filepath.Join(p.dataRel, "Data.wolf"))
	if p.packed == nil {
		return "", nil
	}
	return rel, p.packed.Repack(p.dataRel, processDir, outputDir, filepath.Join(processDir, filepath.FromSlash(rel)))
}

// Rebuild regrava em processDir os contêineres (.wolf, .pck) cujos arquivos
// foram traduzidos lá: é do contêiner que o motor do jogo lê. Os que esta execução
// não refez vêm de outputDir, a pasta em que a tradução é gravada.
func (p *Plan) Rebuild(processDir, outputDir string) error {
	if p.packed != nil {
		if err := p.packed.Rebuild(processDir, outputDir); err != nil {
			return err
		}
	}
	if p.godot != nil {
		if err := p.godot.Rebuild(processDir, outputDir); err != nil {
			return err
		}
	}
	if p.hakubox != nil {
		return p.hakubox.CloneLocalizedImages(processDir, outputDir)
	}
	if p.hendrix != nil {
		return p.hendrix.CloneLocalizedImages(processDir, outputDir)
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
		return nil, ErrUnsupported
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
	if u, ok := format.(*unityAssetsFormat); ok {
		if err := plan.addUnityAssets(det, u, srcLang); err != nil {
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
		if hxInfo, ok := hendrix.Detect(plan.Root, det.DataDir); ok {
			if err := plan.addHendrix(hxInfo, srcLang, tgtLang); err != nil {
				return nil, err
			}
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
	p.containers = packed.Containers()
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
		return i18n.NewError("err_no_antoolkit", ErrUnsupported)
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
	var unread []string
	p.Files = append(p.Files, File{
		Rel:    rel,
		Format: format,
		Read: func() (raw []byte, err error) {
			raw, unread, err = unity.ExtractTranslation(dataDir, spec.LangID)
			return raw, err
		},
		Unread: func() []string { return unread },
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
		return i18n.NewError("err_no_unityloc", ErrUnsupported)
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

// addUnityAssets varre o jogo Unity e inclui no plano os arquivos em que achou textos.
func (p *Plan) addUnityAssets(det *detector.DetectionResult, format *unityAssetsFormat, srcLang string) error {
	dataDir, ok := unity.FindGameData(det.DataDir)
	if !ok {
		if dataDir, ok = unity.FindGameData(p.Root); !ok {
			return i18n.NewError("err_no_unity_texts", ErrUnsupported)
		}
	}
	opts := format.opts
	opts.SourceLang = srcLang
	g, err := unity.OpenGame(dataDir, opts)
	if err != nil {
		return err
	}
	format.game, format.files = g, make(map[string]bool)
	for _, path := range g.Files() {
		rel, err := filepath.Rel(p.Root, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		rel = filepath.ToSlash(rel)
		format.files[rel] = true
		p.Files = append(p.Files, File{Rel: rel, Format: format})
	}
	if len(p.Files) == 0 {
		return i18n.NewError("err_no_unity_texts", ErrUnsupported)
	}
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

func (p *Plan) addHendrix(info *hendrix.Info, srcLang, tgtLang string) error {
	hxPlan, err := info.NewPlan(srcLang, tgtLang)
	if err != nil {
		return err
	}
	hxFmt := hendrixFormat{
		x: &hendrix.Extractor{
			CSVRel:       info.CSVRel,
			PluginsRel:   info.PluginsRel,
			PluginName:   info.PluginName,
			SourceSymbol: hxPlan.SourceSymbol,
			Target:       hxPlan.Target,
			Assets:       info.Assets,
		},
	}
	p.Format = hxFmt
	p.hendrix = hxPlan
	p.Files = []File{
		{Rel: info.CSVRel, Format: hxFmt},
		{Rel: info.PluginsRel, Format: hxFmt},
	}
	slices.SortFunc(p.Files, func(a, b File) int { return strings.Compare(a.Rel, b.Rel) })
	return nil
}

// addGodot inclui no plano os JSON e scripts dos pacotes .pck. Eles são lidos de dentro
// do pacote, a não ser que uma tradução anterior tenha deixado a cópia solta,
// cujo original está no backup.
func (p *Plan) addGodot(format godotFormat) error {
	if !godot.IsGame(p.Root) {
		return i18n.NewError("err_no_godot_pck", ErrUnsupported)
	}
	g, err := godot.OpenGame(p.Root, format.x.CanHandle)
	if err != nil {
		return err
	}
	p.godot = g
	p.containers = g.Containers()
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
