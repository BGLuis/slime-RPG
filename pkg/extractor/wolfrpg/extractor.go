package wolfrpg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/BGLuis/slime-rpg/pkg/langcode"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

// Extractor é o extrator da engine WOLF RPG: mapas (.mps), eventos comuns
// (CommonEvent.dat), bancos de dados (*.dat + .project), Game.dat e scripts de
// texto (Evtext/*.txt).
type Extractor struct {
	// Dir é a raiz do jogo, usada para achar o .project de cada banco e os
	// comandos que consultam o banco pelo nome do dado.
	Dir string
	// Packed dá acesso aos arquivos que só existem dentro de contêineres .wolf
	// (o .project dos bancos e os eventos usados na busca por nome).
	Packed *Packed
	// PreserveTitle mantém o título do Game.dat: em alguns jogos trocá-lo
	// invalida os saves existentes.
	PreserveTitle bool
	// TargetFont, quando preenchida, substitui a fonte do Game.dat (ex.: para
	// exibir caracteres ocidentais). Vazia mantém a fonte do jogo.
	TargetFont string
	// RepackMode pede que a saída inclua um Data.wolf reempacotado com os
	// arquivos traduzidos, além dos arquivos soltos.
	RepackMode bool

	scanOnce sync.Once
	scan     gameScan
}

func NewExtractor() *Extractor {
	return &Extractor{}
}

// ApplyOptions aplica as opções de extração com os valores e a semântica da
// versão Python: preserve_title ("Sim"/"Não", true/false), target_font (nome da
// fonte; "(Recomendado)..." mantém a do jogo) e repack_mode ("Empacotar..." liga o
// reempacotamento).
func (e *Extractor) ApplyOptions(opts map[string]string) {
	if v, ok := opts["preserve_title"]; ok {
		switch lower := strings.ToLower(strings.TrimSpace(v)); {
		case strings.Contains(v, "Sim") || slices.Contains([]string{"true", "1", "yes", "sim"}, lower):
			e.PreserveTitle = true
		case strings.Contains(v, "Não") || slices.Contains([]string{"false", "0", "no", "nao", "não"}, lower):
			e.PreserveTitle = false
		}
	}
	if v := strings.TrimSpace(opts["target_font"]); v != "" && !strings.HasPrefix(v, "(Recomendado)") {
		e.TargetFont = v
	}
	if v := opts["repack_mode"]; strings.Contains(v, "Empacotar") || strings.EqualFold(strings.TrimSpace(v), "true") {
		e.RepackMode = true
	}
}

// Rewrite aplica ao arquivo as alterações que não dependem de tradução: hoje, a
// fonte do Game.dat. changed é falso quando nada precisa mudar.
func (e *Extractor) Rewrite(filePath string, data []byte) (out []byte, changed bool, err error) {
	if e.TargetFont == "" || strings.ToLower(filepath.Base(filePath)) != "game.dat" {
		return data, false, nil
	}
	doc, err := e.open(filePath, data)
	if err != nil || doc == nil {
		return data, false, err
	}
	return doc.save(), true, nil
}

var (
	databaseFiles = []string{"database.dat", "cdatabase.dat", "sysdatabase.dat"}
	ignoredTexts  = []string{"readme.txt", "license.txt", "patch-config.txt", "patch-config.example.txt", "game_errorlog.txt"}
)

// CanHandle verifica se o arquivo é suportado pelo extrator Wolf RPG.
func (e *Extractor) CanHandle(filePath string) bool {
	base := strings.ToLower(filepath.Base(filePath))
	switch {
	case strings.HasSuffix(base, ".mps"):
		return true
	case base == "commonevent.dat" || base == "game.dat" || slices.Contains(databaseFiles, base):
		return true
	case strings.HasSuffix(base, ".txt"):
		return !slices.Contains(ignoredTexts, base)
	}
	return false
}

// textSlot é uma string traduzível de um arquivo WOLF.
type textSlot struct {
	id   string
	text string
	kind model.SegmentKind
	// lang é o idioma do bloco em arquivos de texto com um bloco por idioma.
	lang string
	ctx  map[string]any
	set  func(string)
}

// Extract extrai os diálogos, escolhas e strings visíveis de arquivos Wolf RPG.
func (e *Extractor) Extract(filePath string, data []byte, srcLang string) ([]*model.Segment, error) {
	base := filepath.Base(filePath)
	doc, err := e.open(filePath, data)
	if err != nil || doc == nil {
		return nil, err
	}

	// Com o idioma de origem presente no arquivo, os blocos dos outros idiomas
	// ficam como estão: traduzi-los custaria várias vezes mais e passaria coreano
	// ou chinês ao tradutor como se fosse a origem.
	source := langcode.Normalize(srcLang)
	onlySource := doc.langs[source]

	var segments []*model.Segment
	doc.walk(func(s textSlot) {
		if onlySource && s.lang != "" && s.lang != source {
			return
		}
		if !IsTranslatable(s.text) || !inSourceLanguage(s.text, source) {
			return
		}
		ctx := s.ctx
		ctx["file"] = base
		seg, err := model.NewSegment(base+"#"+s.id, UnwrapRuby(s.text), s.kind, ctx, nil)
		if err == nil {
			segments = append(segments, seg)
		}
	})
	return segments, nil
}

// Inject reinjeta as traduções nos arquivos binários do Wolf RPG.
func (e *Extractor) Inject(filePath string, originalData []byte, segments []*model.Segment, tgtLang string) ([]byte, error) {
	base := filepath.Base(filePath)
	trMap := make(map[string]string, len(segments))
	for _, s := range segments {
		if s.IsResolved() && s.Target() != "" && s.Target() != s.Source() {
			trMap[s.ID()] = s.Target()
		}
	}
	setsFont := e.TargetFont != "" && strings.ToLower(base) == "game.dat"
	if len(trMap) == 0 && !setsFont {
		return originalData, nil
	}

	doc, err := e.open(filePath, originalData)
	if err != nil || doc == nil {
		return nil, err
	}
	changed := false
	doc.walk(func(s textSlot) {
		tr, ok := trMap[base+"#"+s.id]
		if !ok {
			return
		}
		if !doc.utf8 {
			// Fontes legadas dos jogos Shift-JIS não exibem acentos.
			tr = NormalizeWesternChars(tr)
		}
		s.set(tr)
		changed = true
	})
	if !changed && !setsFont {
		return originalData, nil
	}
	return doc.save(), nil
}

// document é um arquivo WOLF aberto: walk percorre as strings traduzíveis numa
// ordem estável (Extract e Inject geram os mesmos IDs) e save o serializa.
type document struct {
	utf8 bool
	// langs são os idiomas dos blocos de um arquivo de texto multi-idioma.
	langs map[string]bool
	walk  func(fn func(textSlot))
	save  func() []byte
}

func (e *Extractor) open(filePath string, data []byte) (*document, error) {
	base := filepath.Base(filePath)
	lower := strings.ToLower(base)
	switch {
	case strings.HasSuffix(lower, ".mps"):
		m, err := LoadWolfMap(data)
		if err != nil {
			return nil, fmt.Errorf("failed to parse wolf map %s: %w", base, err)
		}
		keys := &e.scanGame().keys
		return &document{
			utf8: m.IsUTF8,
			walk: func(fn func(textSlot)) {
				for _, ev := range m.Events {
					for _, page := range ev.Pages {
						for cmdIdx, cmd := range page.Commands {
							walkCommand(fmt.Sprintf("ev:%d/p:%d/cmd:%d", ev.ID, page.ID, cmdIdx), cmd,
								map[string]any{"event_id": ev.ID, "page_id": page.ID, "cmd_idx": cmdIdx}, keys, fn)
						}
					}
				}
			},
			save: func() []byte {
				out, err := m.Save()
				if err != nil {
					return data
				}
				return out
			},
		}, nil

	case lower == "commonevent.dat":
		ce, err := LoadWolfCommonEvents(data)
		if err != nil {
			return nil, fmt.Errorf("failed to parse %s: %w", base, err)
		}
		keys := &e.scanGame().keys
		return &document{
			utf8: ce.IsUTF8,
			walk: func(fn func(textSlot)) {
				for _, ev := range ce.Events {
					for cmdIdx, cmd := range ev.Commands {
						walkCommand(fmt.Sprintf("ce:%d/cmd:%d", ev.ID, cmdIdx), cmd,
							map[string]any{"common_event": ev.ID, "cmd_idx": cmdIdx}, keys, fn)
					}
				}
			},
			save: ce.Save,
		}, nil

	case slices.Contains(databaseFiles, lower):
		db, err := LoadWolfDatabase(data, e.project(filePath))
		if err != nil {
			return nil, fmt.Errorf("failed to parse %s: %w", base, err)
		}
		scan := e.scanGame()
		return &document{
			utf8: db.IsUTF8,
			walk: func(fn func(textSlot)) {
				for tIdx, t := range db.Types {
					// O jogo busca dados pelo nome (ex.: tipo Costume 'Hair 1'); como o
					// nome do dado não é traduzido, o valor igual a ele também não pode ser.
					keepsNames := scan.lookupTypes == nil || scan.lookupTypes[t.Name]
					fileKeys := assetColumns(t, scan.assets)
					for dIdx, d := range t.Data {
						for sIdx, val := range d.StringValues {
							if keepsNames && val == d.Name {
								continue
							}
							if fileKeys[sIdx] || scan.keys.matches(val, false) {
								continue
							}
							fn(textSlot{
								id: fmt.Sprintf("type:%d/datum:%d/str:%d", tIdx, dIdx, sIdx), text: val, kind: model.KindDB,
								ctx: map[string]any{"type_id": tIdx, "datum_id": dIdx, "string_index": sIdx},
								set: func(tr string) { d.StringValues[sIdx] = tr },
							})
						}
					}
				}
			},
			save: db.Save,
		}, nil

	case lower == "game.dat":
		g, err := LoadWolfGameDat(data)
		if errors.Is(err, ErrInvalidDatabase) && e.TargetFont == "" {
			// Game.dat de formato antigo ou cifrado: como na versão Python, não há
			// texto a traduzir e o arquivo segue intacto.
			return &document{walk: func(func(textSlot)) {}, save: func() []byte { return data }}, nil
		}
		if err != nil {
			return nil, fmt.Errorf("failed to parse %s: %w", base, err)
		}
		return &document{
			utf8: g.IsUTF8,
			walk: func(fn func(textSlot)) {
				if e.PreserveTitle {
					return
				}
				fn(textSlot{id: "game/title", text: g.Title, kind: model.KindMenu,
					ctx: map[string]any{"field": "title"}, set: func(tr string) { g.Title = tr }})
			},
			save: func() []byte {
				if e.TargetFont != "" {
					g.Font = e.TargetFont
				}
				return g.Save()
			},
		}, nil

	case strings.HasSuffix(lower, ".txt"):
		return openEvtext(data), nil
	}
	return nil, nil
}

// walkCommand emite as strings traduzíveis de um comando de evento.
func walkCommand(prefix string, cmd *WolfCommand, base map[string]any, keys *logicKeys, fn func(textSlot)) {
	kind := model.KindDialogue
	switch cmd.CID {
	case CodeShowChoices:
		kind = model.KindChoice
	case CodePicture:
		kind = model.KindMenu
	}
	// Mensagens, escolhas e texto de Picture vão direto para a tela. Já uma string
	// atribuída a variável ou passada a um evento comum pode ser a palavra-chave que
	// uma condição compara ou um pedaço do nome de um arquivo.
	callArg := cmd.CID == CodeCallCommonEvent || cmd.CID == CodeCallCommonByName
	mayBeKey := callArg || cmd.CID == CodeSetString
	for _, sIdx := range translatableArgs(cmd) {
		if mayBeKey && (keys.matches(cmd.StringArgs[sIdx], callArg) || keys.isPath(cmd.StringArgs[sIdx])) {
			continue
		}
		ctx := make(map[string]any, len(base)+1)
		for k, v := range base {
			ctx[k] = v
		}
		ctx["cid"] = int(cmd.CID)
		fn(textSlot{
			id: fmt.Sprintf("%s/str:%d", prefix, sIdx), text: cmd.StringArgs[sIdx], kind: kind, ctx: ctx,
			set: func(tr string) { cmd.StringArgs[sIdx] = tr },
		})
	}
}

// translatableArgs devolve os índices de StringArgs que podem conter texto do
// jogador, com as mesmas regras da versão Python. Condições por texto (112) ficam
// de fora: traduzir o valor comparado quebraria a lógica do evento.
func translatableArgs(cmd *WolfCommand) []int {
	n := len(cmd.StringArgs)
	if n == 0 {
		return nil
	}
	all := func(from int) []int {
		var idx []int
		for i := from; i < n; i++ {
			idx = append(idx, i)
		}
		return idx
	}
	switch cmd.CID {
	case CodeShowMessage, CodeSetString:
		return []int{0}
	case CodeShowChoices, CodeCallCommonEvent:
		return all(0)
	case CodeCallCommonByName:
		// O primeiro argumento é o nome do evento comum chamado.
		return all(1)
	case CodePicture:
		// Só o modo "texto" (tipo 2) exibe string; nos outros o argumento é um arquivo.
		if len(cmd.Args) > 0 && (cmd.Args[0]>>4)&0x07 == 2 {
			return []int{0}
		}
	}
	return nil
}

// project lê o .project ao lado do banco de dados, que traz os nomes do esquema.
func (e *Extractor) project(filePath string) []byte {
	if e.Dir == "" {
		return nil
	}
	rel := strings.TrimSuffix(filePath, filepath.Ext(filePath)) + ".project"
	data, err := os.ReadFile(filepath.Join(e.Dir, filepath.FromSlash(rel)))
	if err != nil && e.Packed != nil {
		data, err = e.Packed.Read(rel)
	}
	if err != nil {
		return nil
	}
	return data
}

const rubyPart = `(?:(?:\\[A-Za-z]+\[[^\]]*\])|[^,\]])+`

var rubyRE = regexp.MustCompile(`(?i)\\r\s*\[\s*(` + rubyPart + `)\s*,\s*(?:(?:\\[A-Za-z]+\[[^\]]*\])|[^\]])+\s*\]`)

// UnwrapRuby troca \r[kanji,leitura] pelo kanji antes da tradução: a leitura em
// furigana não tem equivalente no idioma de destino.
func UnwrapRuby(text string) string {
	return rubyRE.ReplaceAllString(text, "$1")
}
