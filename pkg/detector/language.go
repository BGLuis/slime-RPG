package detector

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	csvx "github.com/BGLuis/slime-rpg/pkg/extractor/csv"
	"github.com/BGLuis/slime-rpg/pkg/extractor/genericjson"
	rpgmaker "github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/json"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rpgtext"
	"github.com/BGLuis/slime-rpg/pkg/extractor/rpgmaker/rvdata"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg"
	"github.com/BGLuis/slime-rpg/pkg/model"
)

// Limites, em bytes, da amostra usada para descobrir o idioma.
const (
	maxLanguageSample = 64 << 10
	// Um só arquivo com muito texto sem traduzir não pode decidir pelo jogo inteiro.
	maxLanguageSamplePerFile = maxLanguageSample / 8
	// Jogos com mapas grandes e pouco texto levariam segundos para ser lidos inteiros.
	maxLanguageRead = 8 << 20
)

// textFile é um arquivo de onde a amostra pode sair. name é o caminho que o
// extrator recebe.
type textFile struct {
	name string
	read func() ([]byte, error)
}

type extractFunc func(name string, data []byte) ([]*model.Segment, error)

func looseFile(root, rel string) textFile {
	return textFile{rel, func() ([]byte, error) { return os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) }}
}

func looseFiles(dir, ext string) []textFile {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []textFile
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ext) {
			files = append(files, looseFile(dir, e.Name()))
		}
	}
	return files
}

// sampleLanguage descobre o idioma pelos textos que o extrator traduziria. Os
// arquivos crus não servem: patches de tradução deixam o idioma original em notas,
// nomes de evento e campos extras que o jogo não mostra. Sem nenhum texto legível
// vale fallback, o idioma mais comum da engine.
func sampleLanguage(files []textFile, extract extractFunc, fallback string) (string, int) {
	var sample strings.Builder
	read := 0
	for _, f := range files {
		data, err := f.read()
		if err != nil {
			continue
		}
		segments, err := extract(f.name, data)
		if err != nil {
			continue
		}
		read += len(data)
		appendSample(&sample, segments)
		if sample.Len() >= maxLanguageSample || (read >= maxLanguageRead && sample.Len() > 0) {
			break
		}
	}

	c := countScripts(sample.String())
	if c == (scriptCounts{}) {
		return fallback, 50
	}
	// Um jogo já traduzido ainda traz textos soltos no idioma original. O peso 3
	// compensa as palavras em alfabeto latino, que usam mais letras.
	if c.latin > 3*(c.han+c.kana+c.hangul) && c.latin > c.cyrillic {
		return "en", 80
	}
	return languageOf(sample.String())
}

// appendSample espalha a amostra pelo arquivo: o começo costuma ser o sistema base
// da engine, que as traduções deixam no idioma original.
func appendSample(sample *strings.Builder, segments []*model.Segment) {
	total := 0
	for _, s := range segments {
		total += len(s.Source())
	}
	limit := sample.Len() + maxLanguageSamplePerFile
	stride := total/maxLanguageSamplePerFile + 1
	for i := 0; i < len(segments) && sample.Len() < limit; i += stride {
		sample.WriteString(rpgtext.StripNestedControlCodes(segments[i].Source()))
		sample.WriteByte('\n')
	}
}

func sampleRPGMakerLanguage(dir string) (string, int) {
	x := rpgmaker.NewMVExtractor()
	var files []textFile
	for _, f := range looseFiles(dir, ".json") {
		if x.CanHandle(f.name) {
			files = append(files, f)
		}
	}
	return sampleLanguage(files, x.Extract, "en")
}

func sampleRVDataLanguage(files []textFile) (string, int) {
	x := rvdata.NewExtractor()
	return sampleLanguage(files, func(name string, data []byte) ([]*model.Segment, error) {
		return x.Extract(name, data, "")
	}, "ja")
}

func wolfTexts(x *wolfrpg.Extractor) extractFunc {
	return func(name string, data []byte) ([]*model.Segment, error) { return x.Extract(name, data, "") }
}

// sampleWolfLanguage lê os eventos, o banco de dados e os mapas, soltos ou dentro dos
// contêineres .wolf. Ficam de fora os .txt, quase sempre manuais de plugins, e o
// CDataBase, com valores internos: as traduções deixam os dois em japonês.
func sampleWolfLanguage(gamePath, dataDir string) (string, int) {
	switch strings.ToLower(filepath.Base(dataDir)) {
	case "mapdata", "basicdata":
		dataDir = filepath.Dir(dataDir)
	}
	x := wolfrpg.NewExtractor()
	x.Dir = gamePath

	var events, maps []textFile
	add := func(f textFile) {
		switch base := strings.ToLower(path.Base(f.name)); {
		case base == "commonevent.dat" || base == "database.dat":
			events = append(events, f)
		case strings.HasSuffix(base, ".mps"):
			maps = append(maps, f)
		}
	}
	for _, sub := range []string{"BasicData", "MapData", "."} {
		dir := filepath.Join(dataDir, sub)
		rel, err := filepath.Rel(gamePath, dir)
		if err != nil {
			continue
		}
		for _, ext := range []string{".dat", ".mps"} {
			for _, f := range looseFiles(dir, ext) {
				add(looseFile(gamePath, path.Join(filepath.ToSlash(rel), f.name)))
			}
		}
	}
	if packed, err := wolfrpg.OpenPacked(gamePath, []string{dataDir}); err == nil {
		defer packed.Close()
		x.Packed = packed
		for _, rel := range packed.Pending() {
			add(textFile{rel, func() ([]byte, error) { return packed.Read(rel) }})
		}
	}
	return sampleLanguage(append(events, maps...), wolfTexts(x), "ja")
}

// sampleCSVLanguage prefere o inglês nas tabelas e pastas com vários idiomas: só lê
// outra coluna ou outro arquivo quando eles não dizem de que idioma são.
func sampleCSVLanguage(files []textFile) (string, int) {
	x := csvx.NewCSVExtractor()
	return sampleLanguage(withoutOtherLanguages(files), func(name string, data []byte) ([]*model.Segment, error) {
		return x.Extract(name, data, "en", "")
	}, "en")
}

func sampleJSONLanguage(files []textFile) (string, int) {
	x := genericjson.NewJSONExtractor()
	return sampleLanguage(withoutOtherLanguages(files), func(name string, data []byte) ([]*model.Segment, error) {
		return x.Extract(name, data, "")
	}, "en")
}

// withoutOtherLanguages tira de uma pasta com um arquivo por idioma (en.json,
// ja.json) os que não são o inglês. Um arquivo sozinho sempre fica.
func withoutOtherLanguages(files []textFile) []textFile {
	if len(files) == 1 {
		return files
	}
	var kept []textFile
	for _, f := range files {
		if csvx.IsTranslatableFile(f.name, "en") {
			kept = append(kept, f)
		}
	}
	return kept
}

func languageOf(sample string) (string, int) {
	c := countScripts(sample)
	// Restos de outro idioma não decidem: o japonês corrido tem mais kana que kanji, e
	// jogos em chinês ou coreano vindos do japonês guardam alguns textos com kana.
	japanese := (c.kana >= 3 || (c.kana > 0 && c.han+c.kana >= 5)) && c.kana*5 >= c.han
	switch {
	case c.cyrillic >= 5 && c.cyrillic > c.han+c.kana+c.hangul:
		return "ru", 92
	case c.hangul >= 5 && c.hangul > c.han+c.kana:
		return "ko", 96
	case japanese:
		return "ja", 96
	case c.han >= 5:
		return "zh-CN", 92
	default:
		return "en", 80
	}
}

type scriptCounts struct {
	han, kana, hangul, cyrillic, latin int
}

func countScripts(sample string) scriptCounts {
	var c scriptCounts
	for _, r := range sample {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			c.kana++
		case unicode.Is(unicode.Hangul, r):
			c.hangul++
		case unicode.Is(unicode.Han, r):
			c.han++
		case unicode.Is(unicode.Cyrillic, r):
			c.cyrillic++
		case unicode.Is(unicode.Latin, r):
			c.latin++
		}
	}
	return c
}
