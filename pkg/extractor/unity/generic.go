package unity

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

const classIDTextAsset = 49

// GameOptions configura a leitura de um jogo Unity sem formato de localização próprio.
type GameOptions struct {
	// SourceLang é o idioma de origem; vazio ou "auto" deixa o jogo decidir.
	SourceLang string
	// Include e Exclude forçam campos a entrar ou a ficar de fora. Cada item é o nome
	// de uma classe, de um campo ("TalkData.sheets[].list[].speaker") ou só o fim dele
	// ("speaker").
	Include, Exclude []string
}

// Game é um jogo Unity já varrido: sabe quais classes e campos guardam textos e em
// quais arquivos eles estão. Depois de aberto, pode ser usado por várias goroutines.
type Game struct {
	dataDir string
	opts    GameOptions

	mu   sync.Mutex // o MetadataPool guarda as árvores que gera
	pool *MetadataPool

	scripts map[scriptKey]MonoScriptInfo
	lang    string
	src     sourceLang
	i2      bool
	i2Lang  string // idioma de origem como as tabelas do I2 o nomeiam
	fields  map[string]bool
	files   []string
}

// FindGameData devolve a pasta de dados (*_Data) de um jogo Unity em dir.
func FindGameData(dir string) (dataDir string, ok bool) {
	candidates := []string{dir}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasSuffix(e.Name(), "_Data") {
				candidates = append(candidates, filepath.Join(dir, e.Name()))
			}
		}
	}
	for _, c := range candidates {
		for _, name := range []string{"globalgamemanagers", playMakerDataFile, "mainData"} {
			if isRegularFile(filepath.Join(c, name)) {
				return c, true
			}
		}
	}
	return "", false
}

// OpenGame varre o jogo em dataDir. Um jogo sem textos legíveis abre sem arquivos.
func OpenGame(dataDir string, opts GameOptions) (*Game, error) {
	g := &Game{dataDir: dataDir, opts: opts, scripts: make(map[scriptKey]MonoScriptInfo)}
	// Sem as classes só os objetos com a árvore de tipos no arquivo são lidos.
	if pool, err := LoadMetadataPool(filepath.Join(dataDir, "Managed")); err == nil {
		g.pool = pool
	} else if pool, err := LoadIL2CPPMetadataPool(dataDir); err == nil {
		g.pool = pool
	}
	containers, err := listContainers(dataDir)
	if err != nil {
		return nil, err
	}

	sources := autoSources
	if lang := strings.TrimSpace(opts.SourceLang); lang != "" && !strings.EqualFold(lang, "auto") {
		sources = []sourceLang{sourceOf(lang)}
	}
	sc := newGameScan(sources)
	var deferred []string
	for _, path := range containers {
		if !g.scanContainer(path, sc, false) {
			deferred = append(deferred, path)
		}
	}
	// Relidos, e não guardados: os arquivos de um jogo não cabem todos na memória.
	for _, path := range deferred {
		g.scanContainer(path, sc, true)
	}
	return g, g.choose(sc)
}

// Files devolve, em ordem, os caminhos dos arquivos do jogo que têm textos.
func (g *Game) Files() []string { return g.files }

// Lang devolve o idioma de origem dos textos.
func (g *Game) Lang() string { return g.lang }

// listContainers devolve os arquivos que podem ter objetos, com os que guardam os
// scripts na frente: assim quase nenhum precisa ser lido duas vezes.
func listContainers(dataDir string) ([]string, error) {
	base, err := listBaseSerializedFiles(dataDir)
	if err != nil {
		return nil, err
	}
	rank := func(path string) int {
		name := strings.ToLower(filepath.Base(path))
		switch {
		case strings.HasPrefix(name, "globalgamemanagers"):
			return 0
		case strings.HasPrefix(name, "resources"):
			return 1
		case strings.HasPrefix(name, "sharedassets"):
			return 2
		}
		return 3
	}
	slices.SortFunc(base, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	})
	if data := filepath.Join(dataDir, playMakerDataFile); isRegularFile(data) {
		base = append(base, data)
	}

	var bundles []string
	_ = filepath.WalkDir(filepath.Join(dataDir, "StreamingAssets"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && isUnityFSFile(path) {
			bundles = append(bundles, path)
		}
		return nil
	})
	slices.Sort(bundles)
	return append(base, bundles...), nil
}

var unityFSMagic = []byte("UnityFS\x00")

func isUnityFSFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, len(unityFSMagic))
	_, err = f.Read(head)
	return err == nil && bytes.Equal(head, unityFSMagic)
}

// serializedFilesOf devolve os SerializedFiles de um arquivo do jogo: ele mesmo ou,
// num contêiner UnityFS, os de dentro. damaged é a falha de um arquivo interno.
func serializedFilesOf(name string, data []byte) (files []*SerializedFile, damaged error, err error) {
	if !bytes.HasPrefix(data, unityFSMagic) {
		sf, err := ParseSerializedFile(name, data)
		if err != nil {
			return nil, nil, err
		}
		return []*SerializedFile{sf}, nil, nil
	}
	entries, err := ReadUnityFS(data)
	if err != nil {
		return nil, nil, err
	}
	for _, ent := range entries {
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			damaged = fmt.Errorf("parse %s: %w", ent.Path, err)
			continue
		}
		files = append(files, sf)
	}
	return files, damaged, nil
}

func fileKey(sf *SerializedFile) string {
	return strings.ToLower(filepath.Base(strings.ReplaceAll(sf.Name, "\\", "/")))
}

// scriptKeyOf devolve a chave do script de um MonoBehaviour.
func scriptKeyOf(obj *ObjectEntry) (scriptKey, bool) {
	p, err := obj.ReadMonoBehaviourScriptPPtr()
	if err != nil || p.PathID == 0 {
		return scriptKey{}, false
	}
	if p.FileID == 0 {
		return scriptKey{fileKey(obj.File), p.PathID}, true
	}
	base := externalBase(obj.File, p)
	return scriptKey{base, p.PathID}, base != ""
}

// treeOf devolve a árvore de tipos de um MonoBehaviour: a do arquivo ou a gerada das DLLs.
func (g *Game) treeOf(obj *ObjectEntry, info MonoScriptInfo) *TypeNode {
	if root := typeNodeForObject(obj.File, obj); root != nil {
		return root
	}
	if g.pool == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	root, err := g.pool.GetMonoBehaviourNode(info.Assembly, info.FullName())
	if err != nil {
		return nil
	}
	return root
}

// behaviourStrings devolve a classe de um MonoBehaviour e os textos dele; ok é false
// quando o objeto não pôde ser lido.
func (g *Game) behaviourStrings(obj *ObjectEntry) (info MonoScriptInfo, root *TypeNode, spans []textSpan, ok bool) {
	key, found := scriptKeyOf(obj)
	if !found {
		return info, nil, nil, false
	}
	info, found = g.scripts[key]
	if !found {
		return info, nil, nil, false
	}
	root = g.treeOf(obj, info)
	if root == nil {
		return info, nil, nil, false
	}
	raw, err := obj.RawBytes()
	if err != nil {
		return info, nil, nil, false
	}
	spans, err = stringsOf(root, raw, obj.File.LittleEndian)
	if strings.HasPrefix(info.FullName(), utageNamespace) {
		spans = utageTexts(spans)
	}
	return info, root, spans, err == nil
}

// fieldStat conta, por escrita, os valores de um campo em todo o jogo: quantos são,
// quantos têm cara de chave interna e quantos são frases.
type fieldStat struct {
	values [scriptCount]int
	keys   [scriptCount]int
	prose  [scriptCount]int
	stops  [len(latinLangs)]int // palavras comuns de cada idioma de alfabeto latino
}

func (st *fieldStat) add(value string) {
	script := sourceScript(value)
	if script == scriptNone {
		return
	}
	st.values[script]++
	if script == scriptLatin {
		countStopWords(value, &st.stops)
	}
	switch {
	case isKeyLike(value, script):
		st.keys[script]++
	case isProse(value, script):
		st.prose[script]++
	}
}

func (st *fieldStat) merge(other *fieldStat) {
	for s := range scriptCount {
		st.values[s] += other.values[s]
		st.keys[s] += other.keys[s]
		st.prose[s] += other.prose[s]
	}
	for lang := range st.stops {
		st.stops[lang] += other.stops[lang]
	}
}

// in devolve quantos valores do campo estão no idioma de origem e, deles, quantos são
// chaves e quantos são frases.
func (st *fieldStat) in(src textScript) (values, keys, prose int) {
	if src == scriptKana {
		return st.values[scriptKana] + st.values[scriptHan], st.keys[scriptKana] + st.keys[scriptHan], st.prose[scriptKana] + st.prose[scriptHan]
	}
	return st.values[src], st.keys[src], st.prose[src]
}

// gameScan é o que a varredura junta antes de o idioma de origem ser decidido.
type gameScan struct {
	sources []sourceLang                     // idiomas de origem possíveis
	seen    map[string]bool                  // arquivos cujos scripts já foram lidos
	stats   map[string]*fieldStat            // campo -> valores no jogo inteiro
	fields  map[string]map[string]*fieldStat // arquivo -> campo -> valores nele
	assets  map[string][]int                 // arquivo -> textos de TextAsset em cada idioma de sources
	i2      map[string]map[string]int        // arquivo -> idioma do I2 -> textos
	i2Lang  []string                         // idiomas do I2, na ordem em que apareceram
}

func newGameScan(sources []sourceLang) *gameScan {
	return &gameScan{
		sources: sources,
		seen:    make(map[string]bool),
		stats:   make(map[string]*fieldStat),
		fields:  make(map[string]map[string]*fieldStat),
		assets:  make(map[string][]int),
		i2:      make(map[string]map[string]int),
	}
}

// scanContainer junta os textos de um arquivo do jogo. Devolve false, sem juntar nada,
// quando um script dele está num arquivo ainda não lido e final é false.
func (g *Game) scanContainer(path string, sc *gameScan, final bool) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	files, _, err := serializedFilesOf(filepath.Base(path), data)
	if err != nil {
		return true
	}
	for _, sf := range files {
		for _, obj := range sf.Objects {
			if obj.ClassID != classIDMonoScript {
				continue
			}
			if info, err := obj.ReadMonoScript(); err == nil {
				g.scripts[scriptKey{fileKey(sf), obj.PathID}] = info
			}
		}
		sc.seen[fileKey(sf)] = true
	}
	if !final {
		for _, sf := range files {
			for _, obj := range sf.Objects {
				if obj.ClassID != classIDMonoBehaviour {
					continue
				}
				if key, ok := scriptKeyOf(obj); ok && !sc.seen[key.file] {
					return false
				}
			}
		}
	}

	fields := make(map[string]*fieldStat)
	assets := make([]int, len(sc.sources))
	i2 := make(map[string]int)
	for _, sf := range files {
		for _, obj := range sf.Objects {
			switch obj.ClassID {
			case classIDTextAsset:
				g.scanTextAsset(obj, sc.sources, assets)
			case classIDMonoBehaviour:
				info, root, spans, ok := g.behaviourStrings(obj)
				if !ok {
					continue
				}
				class := info.FullName()
				if isI2Source(class) {
					sc.scanI2(root, obj, spans, i2)
					continue
				}
				for _, sp := range spans {
					key := class + "." + sp.field
					st := fields[key]
					if st == nil {
						st = &fieldStat{}
						fields[key] = st
					}
					st.add(sp.value)
				}
			}
		}
	}
	for key, st := range fields {
		total := sc.stats[key]
		if total == nil {
			total = &fieldStat{}
			sc.stats[key] = total
		}
		total.merge(st)
	}
	sc.fields[path] = fields
	sc.assets[path] = assets
	if len(i2) > 0 {
		sc.i2[path] = i2
	}
	return true
}

// minSourceShare é a parte, em relação ao idioma com mais textos, que um idioma
// preferido precisa ter para ser o de origem: um jogo japonês sempre traz alguns
// textos em inglês que o motor ou os plugins deixaram.
const minSourceShare = 5

// choose decide o idioma de origem, os campos traduzíveis e os arquivos que os têm.
func (g *Game) choose(sc *gameScan) error {
	if len(sc.i2) > 0 {
		return g.chooseI2(sc)
	}
	totals := make([]int, len(sc.sources))
	for i, src := range sc.sources {
		fields := acceptedFields(sc.stats, src, g.opts)
		for path := range sc.fields {
			totals[i] += countTexts(sc.fields[path], fields, src) + sc.assets[path][i]
		}
	}
	chosen := slices.IndexFunc(totals, func(n int) bool { return n > 0 && n*minSourceShare >= slices.Max(totals) })
	if chosen < 0 {
		return nil
	}
	g.src = sc.sources[chosen]
	g.lang = g.src.code()
	if len(sc.sources) == 1 {
		g.lang = strings.TrimSpace(g.opts.SourceLang)
	}

	g.fields = acceptedFields(sc.stats, g.src, g.opts)
	for path := range sc.fields {
		if countTexts(sc.fields[path], g.fields, g.src)+sc.assets[path][chosen] > 0 {
			g.files = append(g.files, path)
		}
	}
	slices.Sort(g.files)
	return nil
}

func countTexts(inFile map[string]*fieldStat, accepted map[string]bool, src sourceLang) int {
	total := 0
	for key, st := range inFile {
		if accepted[key] {
			values, keys, _ := st.in(src.script)
			total += values - keys
		}
	}
	return total
}

// languageListFilter tira dos textos de uma lista com o mesmo texto em vários idiomas
// os que não estão em src. As demais listas passam sem mudança.
func languageListFilter(spans []textSpan, src textScript) []textSpan {
	out := spans[:0:0]
	for start := 0; start < len(spans); {
		list := listOf(spans[start].path)
		end := start + 1
		for list != "" && end < len(spans) && listOf(spans[end].path) == list {
			end++
		}
		group := spans[start:end]
		if len(group) > 1 && isLanguageListOf(group) {
			for _, sp := range group {
				if scriptOfText(sp.value) == src {
					out = append(out, sp)
				}
			}
		} else {
			out = append(out, group...)
		}
		start = end
	}
	return out
}

// listOf devolve a lista de textos a que o caminho pertence, ou "" se ele não é um item.
func listOf(path string) string {
	if !strings.HasSuffix(path, "]") {
		return ""
	}
	return path[:strings.LastIndexByte(path, '[')]
}

func isLanguageListOf(group []textSpan) bool {
	values := make([]string, len(group))
	counts := make(map[textScript]int)
	for i, sp := range group {
		values[i] = sp.value
		if script := scriptOfText(sp.value); script != scriptNone {
			counts[script]++
		}
	}
	return isLanguageList(values, counts)
}

// inSource indica se o texto está no idioma de origem e não é uma chave interna.
func inSource(value string, src textScript) bool {
	script := sourceScript(value)
	if script == scriptNone || isKeyLike(value, script) {
		return false
	}
	return script == src || (src == scriptKana && script == scriptHan)
}

func segmentID(sf *SerializedFile, obj *ObjectEntry, path string) string {
	return sf.Name + "#" + strconv.FormatInt(obj.PathID, 10) + "#" + path
}

// Extract devolve os textos traduzíveis de um arquivo do jogo.
func (g *Game) Extract(rel string, data []byte) ([]*model.Segment, error) {
	files, damaged, err := serializedFilesOf(filepath.Base(filepath.FromSlash(rel)), data)
	if err != nil {
		return nil, err
	}
	var segs []*model.Segment
	add := func(sf *SerializedFile, obj *ObjectEntry, path, value string, kind model.SegmentKind, field string) error {
		ctx := map[string]any{"file": rel, "asset": sf.Name, "path_id": obj.PathID, "field": field}
		seg, err := model.NewSegment(segmentID(sf, obj, path), value, kind, ctx, nil)
		if err != nil {
			return err
		}
		segs = append(segs, seg)
		return nil
	}
	for _, sf := range files {
		for _, obj := range sf.Objects {
			switch {
			case obj.ClassID == classIDTextAsset && !g.i2:
				name, cells := g.textAssetCells(obj)
				for _, c := range cells {
					if err := add(sf, obj, c.id, c.value, model.KindDialogue, "TextAsset."+name+"."+c.column); err != nil {
						return nil, err
					}
				}
			case obj.ClassID == classIDMonoBehaviour:
				info, root, spans, ok := g.behaviourStrings(obj)
				if !ok {
					continue
				}
				class := info.FullName()
				if isI2Source(class) {
					for _, t := range g.i2Texts(root, obj, spans) {
						if err := add(sf, obj, t.path, t.value, model.KindDialogue, "I2."+t.term); err != nil {
							return nil, err
						}
					}
					continue
				}
				if g.i2 {
					continue
				}
				for _, sp := range languageListFilter(spans, g.src.script) {
					key := class + "." + sp.field
					if !g.fields[key] || !inSource(sp.value, g.src.script) {
						continue
					}
					kind := model.KindDialogue
					if uiTextFields[key] {
						kind = model.KindMenu
					}
					if err := add(sf, obj, sp.path, sp.value, kind, key); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if len(segs) == 0 && damaged != nil {
		return nil, damaged
	}
	return segs, nil
}

// Inject grava as traduções no lugar dos textos de origem e devolve o novo arquivo.
func (g *Game) Inject(rel string, data []byte, segs []*model.Segment) ([]byte, error) {
	// objeto ("arquivo#pathID") -> caminho do texto -> tradução
	translations := make(map[string]map[string]string)
	for _, seg := range segs {
		if seg.Target() == "" || seg.Target() == seg.Source() {
			continue
		}
		cut := strings.LastIndexByte(seg.ID(), '#')
		if cut < 0 {
			continue
		}
		object, path := seg.ID()[:cut], seg.ID()[cut+1:]
		if translations[object] == nil {
			translations[object] = make(map[string]string)
		}
		translations[object][path] = seg.Target()
	}
	if len(translations) == 0 {
		return data, nil
	}

	name := filepath.Base(filepath.FromSlash(rel))
	if !bytes.HasPrefix(data, unityFSMagic) {
		sf, err := ParseSerializedFile(name, data)
		if err != nil {
			return nil, err
		}
		out, changed, err := g.injectFile(sf, translations)
		if err != nil || !changed {
			return data, err
		}
		return out, nil
	}

	arch, err := ReadUnityFSArchive(data)
	if err != nil {
		return nil, err
	}
	anyChanged := false
	for idx, ent := range arch.Entries {
		if isResourceEntry(ent.Path) {
			continue
		}
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			continue
		}
		out, changed, err := g.injectFile(sf, translations)
		if err != nil {
			return nil, err
		}
		if changed {
			arch.Entries[idx].Data = out
			anyChanged = true
		}
	}
	if !anyChanged {
		return data, nil
	}
	return WriteUnityFS(arch)
}

func (g *Game) injectFile(sf *SerializedFile, translations map[string]map[string]string) ([]byte, bool, error) {
	replacements := make(map[int64][]byte)
	for _, obj := range sf.Objects {
		tr := translations[sf.Name+"#"+strconv.FormatInt(obj.PathID, 10)]
		if len(tr) == 0 {
			continue
		}
		raw, err := obj.RawBytes()
		if err != nil {
			return nil, false, fmt.Errorf("read %s object %d: %w", sf.Name, obj.PathID, err)
		}
		var out []byte
		changed := false
		switch obj.ClassID {
		case classIDTextAsset:
			out, changed = replaceTextAssetCells(raw, tr, sf.LittleEndian)
		case classIDMonoBehaviour:
			if _, _, spans, ok := g.behaviourStrings(obj); ok {
				out, changed = replaceStrings(raw, spans, tr, sf.LittleEndian)
			}
		}
		if changed {
			replacements[obj.PathID] = out
		}
	}
	if len(replacements) == 0 {
		return nil, false, nil
	}
	out, err := sf.Rebuild(replacements)
	if err != nil {
		return nil, false, fmt.Errorf("rebuild %s: %w", sf.Name, err)
	}
	return out, true, nil
}
