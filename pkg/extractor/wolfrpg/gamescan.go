package wolfrpg

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
)

// gameScan reúne o que só se descobre lendo o jogo inteiro: uma string isolada
// não diz se é texto exibido ou uma chave que outro evento compara ou usa para
// montar o nome de um arquivo.
type gameScan struct {
	// lookupTypes são os tipos de banco que os eventos consultam pelo nome literal
	// do dado (comando 250 com nome de tipo e de dado). É nil quando não é possível
	// ter certeza; aí todos os tipos preservam os nomes.
	lookupTypes map[string]bool
	keys        logicKeys
	// assets são os nomes (sem pasta nem extensão, em minúsculas) das imagens e
	// sons do jogo, soltos ou dentro de contêineres .wolf.
	assets map[string]bool
}

// logicKeys são os textos com que as condições de string (comando 112) comparam
// variáveis. Uma string igual a um deles é palavra-chave do script ("なし",
// "リンク"): traduzi-la faz a condição falhar, porque o literal comparado fica intacto.
type logicKeys struct {
	exact   map[string]bool // modos "igual" e "diferente"
	partial []string        // modos "contém" e "começa com"
	// events são os nomes dos eventos comuns. Um argumento de chamada igual a um
	// deles é o evento que o chamado vai executar pelo nome.
	events map[string]bool
	// folders são os nomes (em minúsculas) das pastas e contêineres do jogo.
	folders map[string]bool
}

// add registra os literais de uma condição de string. Args[0] traz o número de
// casos nos 4 bits baixos; cada caso tem em Args[1+i] a variável testada, com o
// modo nos 4 bits altos (0 igual, 1 diferente, 2 contém, 3 começa com), e o
// literal em StringArgs[i]. Com o bit comparesVariable o caso compara duas
// variáveis e o literal não é usado.
func (k *logicKeys) add(cmd *WolfCommand) {
	if len(cmd.Args) == 0 {
		return
	}
	const comparesVariable = 0x01000000
	cases := int(cmd.Args[0] & 0x0F)
	for i := 0; i < cases && i < len(cmd.StringArgs) && 1+i < len(cmd.Args); i++ {
		lit, target := cmd.StringArgs[i], cmd.Args[1+i]
		if strings.TrimSpace(lit) == "" || target&comparesVariable != 0 {
			continue
		}
		if mode := target >> 28; mode <= 1 {
			if k.exact == nil {
				k.exact = map[string]bool{}
			}
			k.exact[lit] = true
		} else if !slices.Contains(k.partial, lit) && strings.ContainsFunc(lit, unicode.IsLetter) {
			k.partial = append(k.partial, lit)
		}
	}
}

// matches indica se text é uma palavra-chave comparada por alguma condição.
// callArg vale para argumentos de chamada de evento comum, onde listas de opções
// ("ドア,向8") são testadas com "contém": cada opção precisa ser, na maior parte, o
// literal comparado. Em falas e textos de banco só a igualdade conta, senão
// qualquer frase com o kanji comparado seria descartada.
func (k *logicKeys) matches(text string, callArg bool) bool {
	if k == nil {
		return false
	}
	if k.exact[text] {
		return true
	}
	if !callArg {
		return false
	}
	if k.events[text] {
		return true
	}
	options := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '、' || unicode.IsSpace(r) })
	return len(options) > 0 && !slices.ContainsFunc(options, func(opt string) bool { return !k.isOption(opt) })
}

// isPath indica se text é uma pasta do jogo ou um caminho que passa por uma
// ("MainStory", "/Chapter\cself[21]/", "Save/tmp"): o evento junta esses pedaços
// para montar o nome de um arquivo, e a pasta não muda de nome com a tradução.
func (k *logicKeys) isPath(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	if k == nil || text == "" || strings.ContainsFunc(text, unicode.IsSpace) {
		return false
	}
	for part := range strings.SplitSeq(text, "/") {
		if k.folders[part] {
			return true
		}
		// "Chapter\cself[21]" é uma pasta cujo fim vem de uma variável.
		loc := reControlCode.FindStringIndex(part)
		if loc == nil || loc[0] < minFolderPrefix {
			continue
		}
		for name := range k.folders {
			if strings.HasPrefix(name, part[:loc[0]]) {
				return true
			}
		}
	}
	return false
}

// Um prefixo curto antes da variável ("s\cself[1]") casaria com qualquer pasta.
const minFolderPrefix = 3

func (k *logicKeys) isOption(opt string) bool {
	if k.exact[opt] {
		return true
	}
	size := utf8.RuneCountInString(opt)
	return slices.ContainsFunc(k.partial, func(lit string) bool {
		return strings.Contains(opt, lit) && 2*utf8.RuneCountInString(lit) >= size
	})
}

// Poucos valores coincidindo com nomes de arquivo podem ser acaso (a heroína e o
// sprite dela costumam ter o mesmo nome).
const minAssetColumnValues = 5

// assetColumns devolve os índices de string de t em que todos os valores são nomes
// de imagens ou sons do jogo: a coluna guarda a chave com que os eventos montam o
// caminho do arquivo ("Picture/" + nome + ".png"), e não texto exibido.
func assetColumns(t *WolfDatabaseType, assets map[string]bool) map[int]bool {
	if len(assets) == 0 {
		return nil
	}
	values := map[int]map[string]bool{}
	mixed := map[int]bool{}
	for _, d := range t.Data {
		for sIdx, val := range d.StringValues {
			name := strings.ToLower(strings.TrimSpace(val))
			if name == "" || mixed[sIdx] {
				continue
			}
			if !assets[name] {
				mixed[sIdx] = true
				continue
			}
			if values[sIdx] == nil {
				values[sIdx] = map[string]bool{}
			}
			values[sIdx][name] = true
		}
	}
	cols := map[int]bool{}
	for sIdx, names := range values {
		if !mixed[sIdx] && len(names) >= minAssetColumnValues {
			cols[sIdx] = true
		}
	}
	return cols
}

// addFolders registra cada pasta do caminho dir, relativo e separado por barras.
func addFolders(folders map[string]bool, dir string) {
	for part := range strings.SplitSeq(strings.ToLower(dir), "/") {
		if part != "" && part != "." {
			folders[part] = true
		}
	}
}

func addAsset(assets map[string]bool, name string) {
	name = strings.ToLower(name)
	if ext := path.Ext(name); slices.Contains(assetExtensions, ext) {
		assets[strings.TrimSuffix(name, ext)] = true
	}
}

// scanGame lê uma vez os eventos e a lista de arquivos do jogo. Contêineres de
// mídia têm só a tabela de arquivos lida, nunca o conteúdo.
func (e *Extractor) scanGame() *gameScan {
	e.scanOnce.Do(func() {
		if e.Dir == "" {
			return
		}
		found := map[string]bool{}
		assets := map[string]bool{}
		// O motor cria a pasta Save na primeira execução: ela pode ainda não existir.
		folders := map[string]bool{"save": true}
		scanned := 0
		visit := func(cmds []*WolfCommand) {
			for _, cmd := range cmds {
				switch cmd.CID {
				case CodeDatabase:
					if len(cmd.StringArgs) >= 3 && cmd.StringArgs[1] != "" && cmd.StringArgs[2] != "" {
						found[cmd.StringArgs[1]] = true
					}
				case CodeStringCondition:
					e.scan.keys.add(cmd)
				}
			}
		}
		type source struct {
			name string
			read func() ([]byte, error)
		}
		var sources []source
		_ = filepath.WalkDir(e.Dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := strings.ToLower(d.Name())
			if d.IsDir() {
				if p != e.Dir {
					folders[name] = true
				}
				return nil
			}
			sources = append(sources, source{name, func() ([]byte, error) { return os.ReadFile(p) }})
			if strings.HasSuffix(name, ".wolf") {
				if a, err := dxa.Open(p, nil); err == nil {
					folders[strings.TrimSuffix(name, ".wolf")] = true
					for _, entry := range a.Entries {
						addAsset(assets, path.Base(entry.Path))
						addFolders(folders, path.Dir(entry.Path))
					}
					_ = a.Close()
				}
			} else {
				addAsset(assets, name)
			}
			return nil
		})
		if e.Packed != nil {
			for _, rel := range e.Packed.Pending() {
				sources = append(sources, source{strings.ToLower(filepath.Base(rel)), func() ([]byte, error) { return e.Packed.Read(rel) }})
			}
		}
		failed := false
		for _, src := range sources {
			switch {
			case src.name == "commonevent.dat":
				data, err := src.read()
				ce, perr := LoadWolfCommonEvents(data)
				if err != nil || perr != nil {
					failed = true
				} else {
					scanned++
					e.scan.keys.events = map[string]bool{}
					for _, ev := range ce.Events {
						if ev.Name != "" {
							e.scan.keys.events[ev.Name] = true
						}
						visit(ev.Commands)
					}
				}
			case strings.HasSuffix(src.name, ".mps"):
				data, err := src.read()
				m, perr := LoadWolfMap(data)
				if err != nil || perr != nil {
					failed = true
				} else {
					scanned++
					for _, ev := range m.Events {
						for _, p := range ev.Pages {
							visit(p.Commands)
						}
					}
				}
			}
		}
		e.scan.assets = assets
		e.scan.keys.folders = folders
		if !failed && scanned > 0 {
			e.scan.lookupTypes = found
		}
	})
	return &e.scan
}
