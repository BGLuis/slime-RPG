package wolfrpg

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

var (
	assetExtensions = []string{
		".png", ".jpg", ".jpeg", ".bmp", ".gif",
		".ogg", ".wav", ".mp3", ".mid", ".midi", ".flac", ".aac",
	}
	mediaExtensions = append(slices.Clone(assetExtensions), ".txt", ".csv", ".dat", ".mps", ".wolf", ".project", ".sav")

	technicalPrefixes = []string{
		"data/", "system/", "graphic/", "picture/", "sound/", "bgm/", "bgs/", "se/", "mapdata/", "basicdata/", "chara/", "chipset/",
		"data\\", "system\\", "graphic\\", "picture\\", "sound\\", "bgm\\", "bgs\\", "se\\", "mapdata\\", "basicdata\\", "chara\\", "chipset\\",
	}

	reIdentifierWithUnderscore = regexp.MustCompile(`^[A-Za-z0-9]*_[A-Za-z0-9_]*$`)
	reUIPair                   = regexp.MustCompile(`^\pL+(?:\s*/\s*\pL+)+$`)
	reSlashPath                = regexp.MustCompile(`^[A-Za-z0-9_\-.]*[/\\]+[A-Za-z0-9_\-./\\]*$`)
	reMathOrSymbols            = regexp.MustCompile(`^[0-9+\-*/=<>!&|~^%()\[\]\s]+$`)
	reOnlyNumbers              = regexp.MustCompile(`^[0-9]+$`)
	reControlCode              = regexp.MustCompile(`\\[A-Za-z]+(?:\[[^\]]*\])?|\\[^A-Za-z]`)
	// O nome da tag pode trazer parâmetros colados: <CUT/X0-10/Y0-20>.
	reMarkupTag = regexp.MustCompile(`</?[A-Za-z][^<>\s]*(?:\s+[^>]*)?/?>`)
	// Pseudo-arquivos do comando Picture, que desenham formas em vez de carregar
	// uma imagem: <SQUARE>, <LINE>, <TRI-UP>, <GRADY-226-112>, <SQUARE>FRAME.
	reDrawPrimitive = regexp.MustCompile(`^<(?:SQUARE|CIRCLE|LINE|TRI|GRADX|GRADY)(?:-[^>]*)?>`)
)

func isAlphanumericWithLetterAndDigit(s string) bool {
	hasLetter := false
	hasDigit := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
		} else if r >= '0' && r <= '9' {
			hasDigit = true
		} else {
			return false
		}
	}
	return hasLetter && hasDigit
}

// IsMediaPath verifica se a string representa um arquivo de mídia.
func IsMediaPath(text string) bool {
	clean := strings.ToLower(strings.TrimSpace(text))
	for _, ext := range mediaExtensions {
		if strings.HasSuffix(clean, ext) {
			return true
		}
	}
	return false
}

// ContainsMediaPath verifica se alguma das linhas contém caminho de arquivo.
func ContainsMediaPath(text string) bool {
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		if IsMediaPath(line) {
			return true
		}
	}
	return false
}

// IsTechnicalOrCode avalia se a string é identificador técnico, fórmula ou comando interno.
func IsTechnicalOrCode(text string) bool {
	cleaned := strings.TrimSpace(text)
	if cleaned == "" || cleaned == "■" {
		return true
	}

	if IsMediaPath(cleaned) {
		return true
	}

	// Comandos internos de engine/script WOLF (ex.: <<GET_MAPEVENT_ID_FROM_NAME>>)
	if strings.HasPrefix(cleaned, "<<") && strings.Contains(cleaned, ">>") {
		return true
	}
	if reDrawPrimitive.MatchString(cleaned) {
		return true
	}

	lower := strings.ToLower(cleaned)
	if lower == "true" || lower == "false" || lower == "null" || lower == "nil" || lower == "none" {
		return true
	}

	for _, prefix := range technicalPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return true
	}

	// Expressões numéricas ou puramente simbólicas
	if reMathOrSymbols.MatchString(cleaned) || reOnlyNumbers.MatchString(cleaned) {
		return true
	}

	// Pares de interface como Yes/No ou Recruit/Remove são texto visível. Pastas
	// de recursos (Data/BGM, SE/...) já caíram nos prefixos técnicos acima.
	if reUIPair.MatchString(cleaned) {
		return false
	}

	// Identificadores curtos (ex: SE_01, bgm02, ev_flag) sem caracteres CJK nem espaços
	if len(cleaned) <= 24 && !strings.Contains(cleaned, " ") && !hasCJK(cleaned) {
		if reIdentifierWithUnderscore.MatchString(cleaned) ||
			isAlphanumericWithLetterAndDigit(cleaned) ||
			reSlashPath.MatchString(cleaned) {
			return true
		}
	}

	return false
}

// IsTranslatable verifica se o texto deve ser extraído para tradução.
func IsTranslatable(text string) bool {
	if IsTechnicalOrCode(text) || ContainsMediaPath(text) {
		return false
	}

	// Remove códigos de escape/controle (ex: \s[1], \c[2]) e tags de formatação
	// (<C>, <R>): uma string só com eles é um molde de layout, sem texto. O ruby
	// \r[texto,leitura] é desfeito antes, porque o texto dele aparece na tela.
	stripped := reMarkupTag.ReplaceAllString(reControlCode.ReplaceAllString(UnwrapRuby(text), ""), "")
	hasLetters := false
	for _, r := range stripped {
		if unicode.IsLetter(r) {
			hasLetters = true
			break
		}
	}
	if !hasLetters {
		return false
	}

	cleaned := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r", ""), "\n", ""))
	return len(cleaned) > 0
}

// sourceScripts são as escritas próprias de cada idioma de origem. O alfabeto
// latino vale para todos: siglas, nomes e termos em inglês aparecem em qualquer um.
var sourceScripts = map[string][]*unicode.RangeTable{
	"ja": {unicode.Han, unicode.Hiragana, unicode.Katakana},
	"zh": {unicode.Han},
	"ko": {unicode.Hangul},
	"ru": {unicode.Cyrillic},
	"uk": {unicode.Cyrillic},
}

// inSourceLanguage indica se text pode estar no idioma de origem: a maior parte
// das letras tem de ser de uma escrita que esse idioma usa. Jogos com vários
// idiomas guardam todos lado a lado, e japonês enviado ao tradutor como se
// fosse inglês volta corrompido.
func inSourceLanguage(text, source string) bool {
	if source == "" {
		return true
	}
	scripts := append([]*unicode.RangeTable{unicode.Latin}, sourceScripts[source]...)
	stripped := reMarkupTag.ReplaceAllString(reControlCode.ReplaceAllString(UnwrapRuby(text), ""), "")
	in, out := 0, 0
	for _, r := range stripped {
		switch {
		case !unicode.IsLetter(r) || unicode.In(r, unicode.Common, unicode.Inherited):
		case unicode.In(r, scripts...):
			in++
		default:
			out++
		}
	}
	return in >= out
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return true
		}
	}
	return false
}

// MaskMatchers devolve os códigos de controle do WOLF RPG protegidos na tradução
// (mesmos padrões da versão Python, mais os códigos sem colchetes).
// \r[base,leitura] (ruby) fica de fora: é texto visível e precisa ser traduzido.
func MaskMatchers() []masking.Matcher {
	return []masking.Matcher{
		regexp.MustCompile(`(?i)\\[cvs]\s*\[[^\]]*\]`),
		regexp.MustCompile(`(?i)\\(?:cself|self)\s*\[[^\]]*\]`),
		regexp.MustCompile(`(?i)\\font\s*\[[^\]]*\]`),
		regexp.MustCompile(`(?i)\\[wt]\s*\[[^\]]*\]`),
		regexp.MustCompile(`(?i)\\(?:[a-qs-z][a-z]{0,4}|r[a-z]{1,4})\s*\[[^\]]*\]`),
		// Códigos sem argumento (\E, \A-, \>, \^, \!) e os que o próprio jogo define
		// (\h vira um coração). Só a letra logo após a barra entra: em "\hChu" o
		// código é \h e "Chu" é fala.
		regexp.MustCompile(`\\(?:[Aa][+-]|[A-Za-z]|[<>^!.]|-\[[^\]]*\])`),
		regexp.MustCompile(`(?i)</?[a-z][a-z0-9]*(?:\s+[^>]*)?/?>`),
		regexp.MustCompile(`(?i)%[0-9]*[sdif]`),
	}
}
