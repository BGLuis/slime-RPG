package godot

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/BGLuis/slime-rpg/pkg/extractor/genericjson"
	"github.com/BGLuis/slime-rpg/pkg/extractor/jsonedit"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

// sourceScripts são as escritas próprias dos idiomas de origem que permitem
// separar texto de identificador sem conhecer o esquema do jogo.
var sourceScripts = map[string][]*unicode.RangeTable{
	"ja": {unicode.Han, unicode.Hiragana, unicode.Katakana},
	"zh": {unicode.Han},
	"ko": {unicode.Hangul},
	"ru": {unicode.Cyrillic},
	"uk": {unicode.Cyrillic},
}

// Extractor traduz os JSON de dados guardados nos pacotes de um jogo Godot.
// Cada jogo tem o seu esquema; quando o idioma de origem tem escrita própria,
// todas as chaves são lidas e só entra o valor escrito nela (ids como
// "dungeon_dark" ficam de fora). Nos outros idiomas vale a lista de chaves.
type Extractor struct {
	all   *genericjson.JSONExtractor
	keyed *genericjson.JSONExtractor
	// customKeys indica que a lista de chaves veio do usuário e vale também
	// para os idiomas com escrita própria.
	customKeys bool
	// Reserved reconhece os textos que ficam sem tradução em todo o jogo: os
	// que aparecem em alguma posição que não se traduz (Game.Reserved). Os
	// demais podem ser traduzidos mesmo quando o código os compara com os
	// dados, porque o motor dá a mesma tradução a textos iguais.
	Reserved func(s string) bool
}

// NewExtractor cria o extrator; keys vazio usa a regra padrão.
func NewExtractor(keys []string) *Extractor {
	all := genericjson.NewJSONExtractor()
	all.SetKeys([]string{"*"})
	keyed := genericjson.NewJSONExtractor()
	if len(keys) > 0 {
		keyed.SetKeys(keys)
	}
	return &Extractor{all: all, keyed: keyed, customKeys: len(keys) > 0}
}

// CanHandle aceita os JSON de dados e os scripts compilados; os arquivos de
// importação do editor (.godot/) não são do jogo.
func (e *Extractor) CanHandle(rel string) bool {
	if strings.HasPrefix(rel, ".godot/") {
		return false
	}
	switch strings.ToLower(path.Ext(rel)) {
	case ".json", ".gdc":
		return true
	}
	return false
}

func isScript(rel string) bool { return strings.EqualFold(path.Ext(rel), ".gdc") }

// Extract devolve os textos traduzíveis do arquivo.
func (e *Extractor) Extract(rel string, data []byte, srcLang string) ([]*model.Segment, error) {
	scripts := sourceScripts[baseLang(srcLang)]
	if isScript(rel) {
		return e.extractScript(rel, data, scripts)
	}
	x := e.keyed
	if len(scripts) > 0 && !e.customKeys {
		x = e.all
	}
	segs, err := x.Extract(rel, data, srcLang)
	if err != nil {
		return nil, err
	}
	out := segs[:0]
	for _, s := range segs {
		ptr, _ := s.ContextValue("pointer")
		if p, _ := ptr.(string); isPrivatePointer(p) {
			continue
		}
		raw, _ := s.ContextValue("key")
		if key, _ := raw.(string); isReferenceKey(key) || isSymbolKey(key) {
			continue
		}
		if len(scripts) > 0 && !hasScript(s.Source(), scripts) {
			continue
		}
		if e.Reserved != nil && e.Reserved(s.Source()) {
			continue
		}
		out = append(out, s)
	}
	if x == e.all {
		keys, err := e.extractKeys(rel, data, scripts)
		if err != nil {
			return nil, err
		}
		out = append(out, keys...)
	}
	return out, nil
}

// extractKeys devolve as chaves de objeto na escrita do idioma de origem. O
// jogo usa chave como alvo de busca ({"page": "祝福"} e {"祝福": "..."}):
// traduzida junto com os valores, recebe a mesma tradução que eles e a busca
// continua casando. Só vale com todos os valores traduzíveis; com uma lista de
// chaves, um valor que aponta para a chave pode ficar sem tradução.
func (e *Extractor) extractKeys(rel string, data []byte, scripts []*unicode.RangeTable) ([]*model.Segment, error) {
	keys, err := jsonedit.Keys(data)
	if err != nil {
		return nil, err
	}
	base := path.Base(rel)
	var out []*model.Segment
	for _, k := range keys {
		if isPrivatePointer(k.Pointer) || !hasScript(k.Key, scripts) || (e.Reserved != nil && e.Reserved(k.Key)) {
			continue
		}
		seg, err := model.NewSegment(base+"#key:"+k.Pointer, k.Key, model.KindMenu, map[string]any{
			"file":      base,
			"objectKey": k.Pointer,
		}, nil)
		if err == nil {
			out = append(out, seg)
		}
	}
	return out, nil
}

// extractScript devolve as constantes String de um script compilado escritas
// na escrita do idioma de origem. Sem escrita própria não há como separar o
// texto da interface dos identificadores do código, e o script fica como está.
func (e *Extractor) extractScript(rel string, data []byte, scripts []*unicode.RangeTable) ([]*model.Segment, error) {
	if len(scripts) == 0 {
		return nil, nil
	}
	sc, err := parseScript(data)
	if err != nil {
		return nil, err
	}
	base := path.Base(rel)
	var out []*model.Segment
	for i, c := range sc.constants {
		if c.kind != variantString || !hasScript(c.text, scripts) || (e.Reserved != nil && e.Reserved(c.text)) {
			continue
		}
		seg, err := model.NewSegment(fmt.Sprintf("%s#const:%d", base, i), c.text, model.KindMenu, map[string]any{
			"file":     base,
			"constant": i,
		}, nil)
		if err == nil {
			out = append(out, seg)
		}
	}
	return out, nil
}

// Accepts indica se target mantém os especificadores de formato de source.
func (e *Extractor) Accepts(source, target string) bool {
	return slices.Equal(formatSpecs(source), formatSpecs(target))
}

// Inject grava as traduções preservando a formatação do arquivo. Uma tradução
// que muda os especificadores de formato fica de fora: o código formata o
// texto com argumentos na ordem do original, e "%d" recebendo uma string é
// erro em tempo de execução.
func (e *Extractor) Inject(rel string, data []byte, segs []*model.Segment, tgtLang string) ([]byte, error) {
	safe := make([]*model.Segment, 0, len(segs))
	for _, s := range segs {
		if s.IsResolved() && e.Accepts(s.Source(), s.Target()) {
			safe = append(safe, s)
		}
	}
	if !isScript(rel) {
		return e.injectJSON(rel, data, safe, tgtLang)
	}
	sc, err := parseScript(data)
	if err != nil {
		return nil, err
	}
	replace := map[int]string{}
	for _, s := range safe {
		if i, ok := s.ContextValue("constant"); ok {
			if idx, ok := i.(int); ok && idx >= 0 && idx < len(sc.constants) {
				replace[idx] = s.Target()
			}
		}
	}
	if len(replace) == 0 {
		return data, nil
	}
	return sc.encode(replace)
}

func (e *Extractor) injectJSON(rel string, data []byte, segs []*model.Segment, tgtLang string) ([]byte, error) {
	values := make([]*model.Segment, 0, len(segs))
	renames := map[string]string{}
	for _, s := range segs {
		if ptr, ok := s.ContextValue("objectKey"); ok {
			if p, ok := ptr.(string); ok {
				renames[p] = s.Target()
			}
			continue
		}
		values = append(values, s)
	}
	out, err := e.all.Inject(rel, data, values, tgtLang)
	if err != nil || len(renames) == 0 {
		return out, err
	}
	keys, err := jsonedit.Keys(out)
	if err != nil {
		return nil, err
	}
	dropCollisions(keys, renames)
	return jsonedit.ReplaceKeys(out, renames)
}

// KeyTaken indica se, com source traduzido por target, uma chave do arquivo ficaria
// com o nome de outra do mesmo objeto. segs traz a tradução atual de cada texto.
func (e *Extractor) KeyTaken(data []byte, segs []*model.Segment, source, target string) bool {
	names := map[string]string{}
	var changed []string
	for _, s := range segs {
		raw, _ := s.ContextValue("objectKey")
		ptr, ok := raw.(string)
		switch {
		case !ok:
		case s.Source() == source:
			names[ptr] = target
			changed = append(changed, ptr)
		case s.IsResolved() && e.Accepts(s.Source(), s.Target()):
			names[ptr] = s.Target()
		}
	}
	if len(changed) == 0 {
		return false
	}
	keys, err := jsonedit.Keys(data)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(keys, func(k jsonedit.StringValue) bool {
		name, ok := names[k.Pointer]
		if !ok {
			name = k.Key
		}
		return name == target && slices.ContainsFunc(changed, func(ptr string) bool {
			return ptr != k.Pointer && parentPointer(ptr) == parentPointer(k.Pointer)
		})
	})
}

func parentPointer(ptr string) string { return ptr[:strings.LastIndexByte(ptr, '/')] }

// dropCollisions desfaz as renomeações de um objeto em que duas chaves
// terminariam com o mesmo nome: a segunda esconderia a primeira.
func dropCollisions(keys []jsonedit.StringValue, renames map[string]string) {
	names := map[string]map[string]int{}
	for _, k := range keys {
		parent := parentPointer(k.Pointer)
		name := k.Key
		if t, ok := renames[k.Pointer]; ok {
			name = t
		}
		if names[parent] == nil {
			names[parent] = map[string]int{}
		}
		names[parent][name]++
	}
	for _, k := range keys {
		parent := parentPointer(k.Pointer)
		for _, n := range names[parent] {
			if n > 1 {
				delete(renames, k.Pointer)
				break
			}
		}
	}
}

// formatSpecRE casa os especificadores do operador % do GDScript.
var formatSpecRE = regexp.MustCompile(`%(?:%|[-+ 0]*(?:[0-9]+|\*)?(?:\.(?:[0-9]+|\*)?)?[scdoxXfv])`)

func formatSpecs(s string) []string { return formatSpecRE.FindAllString(s, -1) }

// isPrivatePointer reconhece valores sob chaves iniciadas por "_", a convenção
// de comentário e metadado em JSON: o jogo não os mostra.
func isPrivatePointer(ptr string) bool {
	for _, tok := range strings.Split(ptr, "/") {
		if strings.HasPrefix(tok, "_") {
			return true
		}
	}
	return false
}

// isReferenceKey reconhece as chaves cujo valor liga um dado a outro ("tags":
// ["拘束:捕食"] casa com "pool_tags": ["拘束"] e com o nome de uma categoria).
// O valor delas nunca é traduzido e fica reservado nos outros arquivos.
func isReferenceKey(key string) bool {
	key = strings.ToLower(key)
	switch key {
	case "id", "key", "tag", "tags":
		return true
	}
	for _, suffix := range []string{"_id", "_key", "_tag", "_tags"} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

// isSymbolKey reconhece as chaves de um caractere desenhado como ícone ("glyph":
// "剣"): traduzido, viraria uma palavra num espaço de uma letra.
func isSymbolKey(key string) bool {
	switch strings.ToLower(key) {
	case "glyph", "icon":
		return true
	}
	return false
}

// ReservedValues devolve os textos de um JSON que estão em posição que não se
// traduz: valores de chaves de referência (e a categoria dos que seguem a
// convenção "categoria:item") e símbolos.
func ReservedValues(data []byte) []string {
	values, err := jsonedit.Strings(data)
	if err != nil {
		return nil
	}
	var out []string
	for _, v := range values {
		if isPrivatePointer(v.Pointer) {
			continue
		}
		if isSymbolKey(v.Key) {
			out = append(out, v.Value)
		}
		if !isReferenceKey(v.Key) {
			continue
		}
		out = append(out, v.Value)
		if head, _, ok := strings.Cut(v.Value, ":"); ok {
			out = append(out, head)
		}
	}
	return out
}

// Strings devolve todas as chaves e textos de um JSON ou as constantes de um script,
// traduzíveis ou não. Um arquivo que não pode ser lido não tem nenhum.
func Strings(rel string, data []byte) []string {
	if isScript(rel) {
		out, _ := ScriptStrings(rel, data)
		return out
	}
	values, _ := jsonedit.Strings(data)
	keys, _ := jsonedit.Keys(data)
	out := make([]string, 0, len(values)+len(keys))
	for _, v := range values {
		out = append(out, v.Value)
	}
	for _, k := range keys {
		out = append(out, k.Key)
	}
	return out
}

// hasScript indica se s tem algum caractere das escritas dadas.
func hasScript(s string, scripts []*unicode.RangeTable) bool {
	for _, r := range s {
		if unicode.IsOneOf(scripts, r) {
			return true
		}
	}
	return false
}

// baseLang reduz um código de idioma ("ja-JP", "pt_BR") ao idioma ("ja", "pt").
func baseLang(code string) string {
	code = strings.ToLower(code)
	if i := strings.IndexAny(code, "-_"); i >= 0 {
		code = code[:i]
	}
	return code
}

// bbcodeRE casa as tags do RichTextLabel do Godot ([b], [color=#fff], [/url]).
var bbcodeRE = regexp.MustCompile(`\[/?[a-z_]+(?:[= ][^\]\n]*)?\]`)

// MaskMatchers protege os códigos do JSON genérico, os especificadores de
// formato do GDScript (inclusive "%%") e o BBCode do Godot.
func MaskMatchers() []masking.Matcher {
	return append(genericjson.MaskMatchers(), formatSpecRE, bbcodeRE)
}
