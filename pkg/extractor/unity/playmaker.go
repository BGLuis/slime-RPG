package unity

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

const (
	playMakerDataFile = "data.unity3d"

	// fsmTypeString é VariableType.String do PlayMaker.
	fsmTypeString = 4
	// fsmObjectTypeName é o objectTypeName que o PlayMaker grava nas FsmArray que não
	// guardam objetos.
	fsmObjectTypeName = "UnityEngine.Object"
)

// Limites de uma lista com o mesmo texto em vários idiomas, um por posição.
const (
	maxListLanguages = 16
	// Chinês simplificado, chinês tradicional e japonês escrito só com kanji.
	maxHanPerList = 3
)

var twoWords = regexp.MustCompile(`\p{L}{2,}\s+\p{L}{2,}`)

// IsPlayMakerGame verifica se dir é a raiz (ou pasta *_Data) de um jogo Unity Mono
// com PlayMaker e os dados em data.unity3d, e devolve o caminho desse arquivo.
func IsPlayMakerGame(dir string) (dataFile string, ok bool) {
	candidates := []string{dir}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasSuffix(e.Name(), "_Data") {
				candidates = append(candidates, filepath.Join(dir, e.Name()))
			}
		}
	}
	for _, c := range candidates {
		if isRegularFile(filepath.Join(c, "Managed", "PlayMaker.dll")) && isRegularFile(filepath.Join(c, playMakerDataFile)) {
			return filepath.Join(c, playMakerDataFile), true
		}
	}
	return "", false
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// PlayMakerExtractor traduz as tabelas de texto que o jogo guarda em variáveis de
// lista (FsmArray de string) do PlayMaker, dentro de data.unity3d. A tradução ocupa o
// lugar do idioma de origem: o jogador a vê ao escolher esse idioma no jogo.
type PlayMakerExtractor struct{}

// NewPlayMakerExtractor cria um extrator para jogos com textos no PlayMaker.
func NewPlayMakerExtractor() *PlayMakerExtractor {
	return &PlayMakerExtractor{}
}

// CanHandle aceita só o data.unity3d.
func (e *PlayMakerExtractor) CanHandle(rel string) bool {
	return strings.EqualFold(filepath.Base(filepath.FromSlash(rel)), playMakerDataFile)
}

// playMakerSourceLangs são os idiomas procurados, em ordem de preferência, quando a
// origem não foi escolhida. O inglês vem antes por ser a tabela que os provedores
// traduzem melhor.
var playMakerSourceLangs = []string{"en", "ja", "zh-CN", "ko", "ru"}

// PlayMakerSourceLang devolve o idioma de origem sugerido para o data.unity3d; ok é
// false quando não há textos traduzíveis em nenhum dos idiomas procurados.
func PlayMakerSourceLang(data []byte) (lang string, ok bool) {
	found := make(map[string]bool)
	_ = walkFsmArrays(data, func(_ string, _ *ObjectEntry, _ int, arr fsmStringArray) error {
		for _, l := range playMakerSourceLangs {
			found[l] = found[l] || len(translatableIndexes(arr.values, scriptOfLang(l))) > 0
		}
		return nil
	})
	for _, l := range playMakerSourceLangs {
		if found[l] {
			return l, true
		}
	}
	return "", false
}

// walkFsmArrays chama fn para cada FsmArray de string; n é a posição dela no objeto.
// Um arquivo interno danificado só vira erro se nenhum outro tiver FsmArray.
func walkFsmArrays(data []byte, fn func(asset string, obj *ObjectEntry, n int, arr fsmStringArray) error) error {
	entries, err := ReadUnityFS(data)
	if err != nil {
		return err
	}
	var damaged error
	found := false
	for _, ent := range entries {
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			damaged = fmt.Errorf("parse %s: %w", ent.Path, err)
			continue
		}
		for _, obj := range sf.Objects {
			arrays, _, err := fsmArraysOf(obj)
			if err != nil {
				return fmt.Errorf("read %s object %d: %w", ent.Path, obj.PathID, err)
			}
			for n, arr := range arrays {
				found = true
				if err := fn(ent.Path, obj, n, arr); err != nil {
					return err
				}
			}
		}
	}
	if !found {
		return damaged
	}
	return nil
}

// Extract extrai os textos em srcLang das FsmArray de string.
func (e *PlayMakerExtractor) Extract(rel string, data []byte, srcLang string) ([]*model.Segment, error) {
	if l := strings.TrimSpace(srcLang); l == "" || strings.EqualFold(l, "auto") {
		srcLang, _ = PlayMakerSourceLang(data)
	}
	src := scriptOfLang(srcLang)
	var segs []*model.Segment
	err := walkFsmArrays(data, func(asset string, obj *ObjectEntry, n int, arr fsmStringArray) error {
		for _, i := range translatableIndexes(arr.values, src) {
			ctx := map[string]any{"file": rel, "asset": asset, "path_id": obj.PathID, "index": i}
			seg, err := model.NewSegment(fsmSegmentID(asset, obj.PathID, n, i), arr.values[i], model.KindDialogue, ctx, nil)
			if err != nil {
				return err
			}
			segs = append(segs, seg)
		}
		return nil
	})
	return segs, err
}

// Inject grava as traduções no lugar dos textos de origem e devolve o novo data.unity3d.
func (e *PlayMakerExtractor) Inject(_ string, data []byte, segs []*model.Segment, _ string) ([]byte, error) {
	translations := make(map[string]string, len(segs))
	for _, seg := range segs {
		if seg.Target() != "" && seg.Target() != seg.Source() {
			translations[seg.ID()] = seg.Target()
		}
	}
	if len(translations) == 0 {
		return data, nil
	}
	arch, err := ReadUnityFSArchive(data)
	if err != nil {
		return nil, err
	}
	changed := false
	for idx, ent := range arch.Entries {
		if isResourceEntry(ent.Path) {
			continue
		}
		sf, err := ParseSerializedFile(ent.Path, ent.Data)
		if err != nil {
			continue
		}
		replacements := make(map[int64][]byte)
		for _, obj := range sf.Objects {
			arrays, raw, err := fsmArraysOf(obj)
			if err != nil {
				return nil, fmt.Errorf("read %s object %d: %w", ent.Path, obj.PathID, err)
			}
			modified := false
			for n := range arrays {
				for i := range arrays[n].values {
					if tr, ok := translations[fsmSegmentID(ent.Path, obj.PathID, n, i)]; ok {
						arrays[n].values[i] = tr
						modified = true
					}
				}
			}
			if modified {
				replacements[obj.PathID] = replaceFsmArrays(raw, arrays, sf.LittleEndian)
			}
		}
		if len(replacements) == 0 {
			continue
		}
		rebuilt, err := sf.Rebuild(replacements)
		if err != nil {
			return nil, fmt.Errorf("rebuild %s: %w", ent.Path, err)
		}
		arch.Entries[idx].Data = rebuilt
		changed = true
	}
	if !changed {
		return data, nil
	}
	return WriteUnityFS(arch)
}

func isResourceEntry(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".ress" || ext == ".resource"
}

func fsmSegmentID(asset string, pathID int64, array, index int) string {
	return fmt.Sprintf("%s#%d#%d#%d", asset, pathID, array, index)
}

// fsmStringArray é o campo stringValues de uma FsmArray: raw[start:end] vai da
// contagem até o último texto.
type fsmStringArray struct {
	start, end int
	values     []string
}

// fsmArraysOf devolve as FsmArray de string de um MonoBehaviour e os bytes dele.
func fsmArraysOf(obj *ObjectEntry) ([]fsmStringArray, []byte, error) {
	if obj.ClassID != classIDMonoBehaviour {
		return nil, nil, nil
	}
	raw, err := obj.RawBytes()
	if err != nil {
		return nil, nil, err
	}
	return findFsmStringArrays(raw, obj.File.LittleEndian), raw, nil
}

// findFsmStringArrays procura as FsmArray pelo trecho fixo da classe, na ordem em que
// a Unity a serializa: type, objectTypeName, floatValues, intValues, boolValues,
// stringValues, vector4Values e objectReferences. Só a lista do tipo da variável tem
// itens. Achar o trecho dispensa ler a FSM inteira, cujo formato muda com a versão do
// PlayMaker e com as ações do jogo.
func findFsmStringArrays(raw []byte, littleEndian bool) []fsmStringArray {
	bo := byteOrder(littleEndian)
	var header bytes.Buffer
	_ = binary.Write(&header, bo, int32(fsmTypeString))
	writeAlignedString(&header, bo, fsmObjectTypeName)
	header.Write(make([]byte, 3*4))

	var out []fsmStringArray
	for pos := 0; ; {
		at := bytes.Index(raw[pos:], header.Bytes())
		if at < 0 {
			return out
		}
		start := pos + at + header.Len()
		pos += at + 1
		if start%4 != 0 {
			continue
		}
		if arr, ok := readFsmStringValues(raw, start, littleEndian); ok {
			out = append(out, arr)
			pos = arr.end
		}
	}
}

func readFsmStringValues(raw []byte, start int, littleEndian bool) (fsmStringArray, bool) {
	r := newBinReader(raw, littleEndian)
	r.pos = start
	count, err := r.readCount(4)
	if err != nil || count == 0 {
		return fsmStringArray{}, false
	}
	arr := fsmStringArray{start: start, values: make([]string, count)}
	for i := range arr.values {
		if arr.values[i], err = r.readAlignedString(); err != nil {
			return fsmStringArray{}, false
		}
	}
	arr.end = r.pos
	for range 2 { // vector4Values e objectReferences
		if n, err := r.readInt32(); err != nil || n != 0 {
			return fsmStringArray{}, false
		}
	}
	return arr, true
}

func replaceFsmArrays(raw []byte, arrays []fsmStringArray, littleEndian bool) []byte {
	bo := byteOrder(littleEndian)
	var buf bytes.Buffer
	last := 0
	for _, arr := range arrays {
		buf.Write(raw[last:arr.start])
		_ = binary.Write(&buf, bo, int32(len(arr.values)))
		for _, v := range arr.values {
			writeAlignedString(&buf, bo, v)
		}
		last = arr.end
	}
	buf.Write(raw[last:])
	return buf.Bytes()
}

func byteOrder(littleEndian bool) binary.ByteOrder {
	if littleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

type textScript int

const (
	scriptNone textScript = iota
	scriptLatin
	scriptCyrillic
	scriptHan
	scriptKana
	scriptHangul
	scriptCount
)

func scriptOfLang(lang string) textScript {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-")), "-")
	switch base {
	case "ja", "jp":
		return scriptKana
	case "zh":
		return scriptHan
	case "ko":
		return scriptHangul
	case "ru", "uk":
		return scriptCyrillic
	}
	return scriptLatin
}

// scriptOfText devolve a escrita que identifica o idioma do texto: um kana basta para
// ser japonês, e um ideograma para não ser um idioma de alfabeto latino.
func scriptOfText(s string) textScript {
	found := scriptNone
	for _, r := range s {
		script := scriptNone
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			script = scriptKana
		case unicode.Is(unicode.Hangul, r):
			script = scriptHangul
		case unicode.Is(unicode.Han, r):
			script = scriptHan
		case unicode.Is(unicode.Cyrillic, r):
			script = scriptCyrillic
		case unicode.Is(unicode.Latin, r):
			script = scriptLatin
		}
		found = max(found, script)
	}
	return found
}

// translatableIndexes devolve as posições de values com texto no idioma de origem. O
// jogo guarda também listas de chaves internas (nomes de animação, resoluções) em
// FsmArray; traduzi-las quebraria o jogo, e nada no arquivo as distingue além do
// conteúdo. São aceitas duas formas: a tabela inteira num idioma e a lista curta com um
// texto por idioma.
func translatableIndexes(values []string, src textScript) []int {
	counts := make(map[textScript]int)
	byScript := make(map[textScript][]int)
	total, phrases := 0, 0
	for i, v := range values {
		script := scriptOfText(v)
		if script == scriptNone {
			continue
		}
		counts[script]++
		byScript[script] = append(byScript[script], i)
		total++
		if twoWords.MatchString(v) {
			phrases++
		}
	}
	if isLanguageList(values, counts) {
		return byScript[src]
	}

	if src == scriptKana && counts[scriptKana] > 0 {
		if (counts[scriptKana]+counts[scriptHan])*2 <= total {
			return nil
		}
		var out []int
		for i, v := range values {
			if s := scriptOfText(v); s == scriptKana || s == scriptHan {
				out = append(out, i)
			}
		}
		return out
	}
	if counts[src]*2 <= total {
		return nil
	}
	// Em alfabeto latino, só as frases separam um texto de uma chave interna.
	if src == scriptLatin && phrases*4 < counts[src] {
		return nil
	}
	return byScript[src]
}

// isLanguageList indica se cada posição de values é o mesmo texto noutro idioma.
func isLanguageList(values []string, counts map[textScript]int) bool {
	if len(counts) < 2 || len(values) > maxListLanguages || counts[scriptHan] > maxHanPerList {
		return false
	}
	for script, n := range counts {
		if script != scriptHan && n > 1 {
			return false
		}
	}
	return true
}
