package godot

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// FindPacks lista os .pck do Godot na pasta do jogo (sem descer em subpastas):
// o executável exportado carrega o pacote que fica ao lado dele.
func FindPacks(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".pck") {
			continue
		}
		if p := filepath.Join(dir, e.Name()); IsPack(p) {
			out = append(out, p)
		}
	}
	return out
}

// IsGame indica se a pasta tem um jogo Godot com o pacote separado do executável.
func IsGame(dir string) bool { return len(FindPacks(dir)) > 0 }

// SampleText devolve até limit bytes dos JSON de dados dos pacotes, para a
// detecção estimar o idioma do jogo. Cada arquivo contribui só com o começo:
// muitos são dados sem texto (mapas, tiles) e não podem ocupar a amostra toda.
func SampleText(dir string, limit int) string {
	const perFile = 256
	x := NewExtractor(nil)
	g, err := OpenGame(dir, x.CanHandle)
	if err != nil {
		return ""
	}
	defer g.Close()
	var sample []byte
	for _, rel := range g.Files() {
		data, err := g.Read(rel)
		if err != nil {
			continue
		}
		sample = append(sample, data[:min(len(data), perFile, limit-len(sample))]...)
		if len(sample) >= limit {
			break
		}
	}
	return string(sample)
}

type packRef struct {
	pack  *Pack
	entry *Entry
}

// Game reúne os pacotes de um jogo. Os arquivos continuam dentro deles: são
// lidos sob demanda e nada é gravado na pasta do jogo.
type Game struct {
	root    string
	packs   []*Pack
	files   map[string]packRef // rel (caminho dentro do pacote, que é relativo à raiz do jogo) -> entrada
	handles func(rel string) bool
}

// OpenGame abre os .pck da pasta do jogo. handles escolhe os arquivos que a
// tradução pode substituir.
func OpenGame(root string, handles func(rel string) bool) (*Game, error) {
	g := &Game{root: root, files: map[string]packRef{}, handles: handles}
	for _, path := range FindPacks(root) {
		p, err := OpenPack(path)
		if err != nil {
			g.Close()
			return nil, err
		}
		g.packs = append(g.packs, p)
		for _, e := range p.Entries {
			if e.Encrypted() || !handles(e.Path) {
				continue
			}
			// O caminho vira destino de gravação na pasta do jogo e no backup.
			if !filepath.IsLocal(e.Path) {
				g.Close()
				return nil, fmt.Errorf("%s: %w: entry %q lies outside the game folder", path, ErrUnsupported, e.Path)
			}
			if _, taken := g.files[e.Path]; !taken {
				g.files[e.Path] = packRef{p, e}
			}
		}
	}
	return g, nil
}

// Close fecha os pacotes.
func (g *Game) Close() {
	for _, p := range g.packs {
		_ = p.Close()
	}
	g.packs = nil
}

// Files lista, em ordem, os arquivos traduzíveis dos pacotes.
func (g *Game) Files() []string {
	rels := make([]string, 0, len(g.files))
	for rel := range g.files {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	return rels
}

// Containers lista os pacotes abertos, relativos à raiz do jogo.
func (g *Game) Containers() []string {
	rels := make([]string, len(g.packs))
	for i, p := range g.packs {
		rels[i] = g.relOf(p)
	}
	return rels
}

// ReadersOf devolve, para cada arquivo traduzível que Read lê do pacote, a leitura dele.
func (g *Game) ReadersOf(container string) map[string]func() ([]byte, error) {
	readers := make(map[string]func() ([]byte, error))
	for rel, ref := range g.files {
		if g.relOf(ref.pack) == container {
			readers[rel] = func() ([]byte, error) { return ref.pack.Read(ref.entry) }
		}
	}
	return readers
}

func (g *Game) relOf(p *Pack) string {
	rel, err := filepath.Rel(g.root, p.Path())
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// HasLoose indica se a pasta do jogo já tem uma cópia solta do arquivo,
// deixada por uma tradução anterior: o original dela fica no backup.
func (g *Game) HasLoose(rel string) bool {
	_, err := os.Stat(filepath.Join(g.root, filepath.FromSlash(rel)))
	return err == nil
}

// Read devolve o conteúdo de um arquivo dos pacotes.
func (g *Game) Read(rel string) ([]byte, error) {
	ref, ok := g.files[rel]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return ref.pack.Read(ref.entry)
}

// Reserved devolve um teste para os textos que ficam sem tradução em todo o
// jogo: os que algum JSON guarda em posição que não se traduz
// (ReservedValues) e os literais dos scripts que o slime não traduz. Traduzir
// um deles em um lugar e não no outro desfaz a comparação que o código faz
// entre os dois (`if tag == "拘束"`) e o jogo quebra em silêncio.
//
// Os scripts .gd em texto não são traduzidos: os literais deles entram como
// estão. Um .gdc que não dá para decodificar (outra versão do tokenizador,
// criptografado) entra como bytes brutos, e qualquer trecho dele conta. As
// posições reservadas nunca são traduzidas, então ler o pacote de uma
// tradução anterior dá o mesmo resultado que ler o original.
func (g *Game) Reserved() func(s string) bool {
	exact := map[string]bool{}
	var opaque [][]byte
	for _, rel := range g.Files() {
		if isScript(rel) {
			continue
		}
		data, err := g.Read(rel)
		if err != nil {
			continue
		}
		for _, v := range ReservedValues(data) {
			exact[v] = true
		}
	}
	for _, p := range g.packs {
		for _, e := range p.Entries {
			ext := strings.ToLower(path.Ext(e.Path))
			if ext != ".gdc" && ext != ".gd" {
				continue
			}
			data, err := p.Read(e)
			if err != nil {
				continue
			}
			if ext == ".gdc" {
				if _, err := parseScript(data); err != nil {
					opaque = append(opaque, data)
				}
				continue
			}
			for _, s := range sourceStrings(string(data)) {
				exact[s] = true
			}
		}
	}
	return func(s string) bool {
		if exact[s] {
			return true
		}
		for _, b := range opaque {
			if bytes.Contains(b, []byte(s)) {
				return true
			}
		}
		return false
	}
}

// Rebuild grava em overlayDir (que espelha a raiz do jogo) cada pacote cujos
// arquivos traduzíveis diferem dos soltos: os traduzidos em overlayDir e, na
// falta deles, os que uma tradução anterior deixou em outputDir. O jogo só
// lê do pacote; os arquivos soltos servem ao slime para refazer a tradução.
func (g *Game) Rebuild(overlayDir, outputDir string) error {
	for _, p := range g.packs {
		replace := map[string][]byte{}
		for _, e := range p.Entries {
			if e.Encrypted() || !g.handles(e.Path) {
				continue
			}
			rel := filepath.FromSlash(e.Path)
			data, err := os.ReadFile(filepath.Join(overlayDir, rel))
			for _, dir := range []string{outputDir, g.root} {
				if err != nil {
					data, err = os.ReadFile(filepath.Join(dir, rel))
				}
			}
			if err != nil {
				continue
			}
			if inside, err := p.Read(e); err != nil || !bytes.Equal(inside, data) {
				replace[e.Path] = data
			}
		}
		if len(replace) == 0 {
			continue
		}
		rel, err := filepath.Rel(g.root, p.Path())
		if err != nil {
			return err
		}
		if err := writePack(p, filepath.Join(overlayDir, rel), replace); err != nil {
			return fmt.Errorf("failed to rebuild Godot pack %s: %w", rel, err)
		}
	}
	return nil
}

func writePack(p *Pack, out string, replace map[string][]byte) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	err = p.Rewrite(f, replace)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, out)
}
