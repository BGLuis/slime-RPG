package unity

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// uiTextFields são os campos de texto dos componentes de interface da Unity. Entram
// sempre: o resto dessas bibliotecas só guarda nomes internos.
var uiTextFields = map[string]bool{
	"UnityEngine.UI.Text.m_Text":                           true,
	"UnityEngine.UI.Dropdown.m_Options.m_Options[].m_Text": true,
	"TMPro.TextMeshProUGUI.m_text":                         true,
	"TMPro.TextMeshPro.m_text":                             true,
	"TMPro.TMP_Dropdown.m_Options.m_Options[].m_Text":      true,
}

// libraryClasses são os prefixos das classes de motor e de plugins cujos textos são
// nomes internos (ossos, controles, parâmetros), mesmo quando parecem frases.
var libraryClasses = []string{
	"UnityEngine.", "UnityEditor.", "Unity.", "TMPro.", "Rewired.", "Live2D.", "Spine.",
	"HutongGames.", "PlayMakerFSM", "PlayMakerGlobals", "I2.Loc.",
}

// Palavras do nome de um campo que dizem o que ele guarda. As de identificador vencem
// as de texto: "tooltipKey" é uma chave.
var (
	idWords = wordSet("key keys id ids guid uuid path paths tag tags event events sprite sprites " +
		"icon image texture sound audio voice bgm clip anim animation animator file filename scene " +
		"prefab font color url type class method func function flag flags index trigger state layer " +
		"shader material bone param parameter variable address note notes comment comments " +
		"identifier identifiers packet")
	textWords = wordSet("text texts txt message messages msg dialog dialogs dialogue dialogues desc " +
		"descs description descriptions title caption tooltip label serif sentence sentences speech " +
		"subtitle subtitles hint hints tip tips explanation summary flavor lore question answer reply " +
		"choice choices display")
	nameWords = wordSet("name names speaker nickname")
)

func wordSet(words string) map[string]bool {
	set := make(map[string]bool)
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

// nameWordsOf separa o nome de um campo nas palavras dele, em minúsculas:
// "m_ChoiceTexts" vira m, choice e texts.
func nameWordsOf(name string) []string {
	var words []string
	runes := []rune(name)
	start := 0
	flush := func(end int) {
		if end > start {
			words = append(words, strings.ToLower(string(runes[start:end])))
		}
		start = end
	}
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush(i)
			start = i + 1
		case i > start && unicode.IsUpper(r) && !unicode.IsUpper(runes[i-1]):
			flush(i)
		case i > start && unicode.IsUpper(runes[i-1]) && unicode.IsLower(r) && i-1 > start && r != 's':
			flush(i - 1) // "HTMLText": a última maiúscula começa a palavra seguinte
		}
	}
	flush(len(runes))
	return words
}

func hasWord(words []string, set map[string]bool) bool {
	for _, w := range words {
		if set[w] {
			return true
		}
	}
	return false
}

// leafOf devolve o nome do campo no fim de uma chave "Classe.a[].b[]".
func leafOf(field string) string {
	field = strings.TrimSuffix(field, "[]")
	return field[strings.LastIndexByte(field, '.')+1:]
}

// parentOf devolve a chave sem o último campo: o struct que o contém.
func parentOf(field string) string {
	field = strings.TrimSuffix(field, "[]")
	return field[:max(strings.LastIndexByte(field, '.'), 0)]
}

// proseShare é a parte dos valores de um campo, em cem, que precisa ser frase para ele
// valer como texto sem que o nome o diga.
const proseShare = 30

// maxWordLength é o tamanho a partir do qual um valor sem espaços em alfabeto latino é
// um hash ou um segredo, e não uma palavra.
const maxWordLength = 32

// isKeyLike indica um valor com cara de identificador ou de comando: um marcador
// inteiro entre chaves ("{heroína}"), ou sem espaços e com sublinhado ou começado por
// # ou @ ("#skip"). Em alfabeto latino valem também a barra, o igual, o tamanho e o
// ponto ou a maiúscula no meio da palavra; nas outras escritas, ter tantas letras
// latinas quanto as da escrita ("pose:目隠し").
func isKeyLike(value string, script textScript) bool {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "{") && strings.HasSuffix(value, "}") && strings.Count(value, "{") == 1 {
		return true
	}
	if strings.ContainsFunc(value, unicode.IsSpace) {
		return false
	}
	if strings.ContainsAny(value, "_\\") || strings.HasPrefix(value, "#") || strings.HasPrefix(value, "@") {
		return true
	}
	if script != scriptLatin {
		latin, other := 0, 0
		for _, r := range value {
			switch {
			case r < utf8.RuneSelf && unicode.IsLetter(r):
				latin++
			case unicode.IsLetter(r):
				other++
			}
		}
		return latin >= other
	}
	if strings.ContainsAny(value, "/=") || utf8.RuneCountInString(value) >= maxWordLength {
		return true
	}
	prev := rune(0)
	for _, r := range value {
		inWord := unicode.IsLower(prev) || unicode.IsDigit(prev)
		// "card.115.name" e "upgradeTooltip"
		if inWord && unicode.IsUpper(r) || unicode.IsLetter(r) && prev == '.' {
			return true
		}
		prev = r
	}
	return false
}

func isProse(value string, script textScript) bool {
	value = strings.TrimSpace(value)
	if script == scriptLatin || script == scriptCyrillic {
		return twoWords.MatchString(value)
	}
	// Só a pontuação separa uma frase de um nome interno escrito em chinês ou japonês:
	// os dois têm qualquer tamanho e nenhum tem espaços.
	return strings.ContainsFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("。、！？…，!?", r)
	})
}

// acceptedFields decide quais campos do jogo guardam texto no idioma de origem. Nada
// nos arquivos separa um texto de uma chave interna, e traduzir uma chave quebra o
// jogo: por isso um campo só entra pelo nome, pelo conteúdo ou por estar ao lado de um
// que entrou.
func acceptedFields(stats map[string]*fieldStat, src sourceLang, opts GameOptions) map[string]bool {
	accepted := make(map[string]bool)
	parents := make(map[string]bool)
	langColumns := make(map[string]int)
	for key := range stats {
		if columnLang(leafOf(key)) != "" {
			langColumns[parentOf(key)]++
		}
	}
	for key, st := range stats {
		if matchesAny(key, opts.Exclude) {
			continue
		}
		// Numa tabela de tradução o idioma de cada coluna é o do nome dela.
		lang := columnLang(leafOf(key))
		inTable := lang != "" && langColumns[parentOf(key)] >= minLangColumns
		if inTable && !matchesAny(key, opts.Include) {
			if values, _, _ := st.in(src.script); lang == src.base && values > 0 {
				accepted[key] = true
			}
			continue
		}
		if matchesAny(key, opts.Include) || acceptedByContent(key, st, src) {
			accepted[key] = true
			parents[parentOf(key)] = true
		}
	}
	// O nome de quem fala fica ao lado da fala, e o do item ao lado da descrição.
	for key, st := range stats {
		if accepted[key] || !parents[parentOf(key)] || matchesAny(key, opts.Exclude) || isLibraryField(key) {
			continue
		}
		words := nameWordsOf(leafOf(key))
		values, keys, _ := st.in(src.script)
		if values > keys*2 && st.speaks(src) && hasWord(words, nameWords) && !hasWord(words, idWords) && leafOf(key) != "m_Name" {
			accepted[key] = true
		}
	}
	return accepted
}

func isLibraryField(key string) bool {
	for _, prefix := range libraryClasses {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func acceptedByContent(key string, st *fieldStat, src sourceLang) bool {
	values, keys, prose := st.in(src.script)
	// Um campo em que a maioria dos valores é chave guarda chaves, diga o nome o que disser.
	if values <= keys*2 || (src.script == scriptKana && st.values[scriptKana] == 0) || !st.speaks(src) {
		return false
	}
	if uiTextFields[key] {
		return true
	}
	// m_Name é o nome do objeto no editor, e o jogo pode procurá-lo por ele.
	if isLibraryField(key) || leafOf(key) == "m_Name" {
		return false
	}
	words := nameWordsOf(leafOf(key))
	if hasWord(words, idWords) {
		return false
	}
	if hasWord(words, textWords) {
		return true
	}
	// Um nome só é texto ao lado de um texto: sozinho, costuma ser o nome interno de
	// um efeito ou de um material, que o desenvolvedor escreve como frase.
	return !hasWord(words, nameWords) && prose*100 >= proseShare*values
}

// matchesAny indica se a chave de um campo casa com um dos padrões das opções: a chave
// inteira, o começo dela (a classe ou um struct) ou o fim (o campo).
func matchesAny(key string, patterns []string) bool {
	for _, p := range patterns {
		if key == p || strings.HasPrefix(key, p+".") || strings.HasSuffix(key, "."+p) {
			return true
		}
	}
	return false
}
