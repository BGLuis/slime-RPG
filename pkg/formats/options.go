package formats

import (
	"slices"
	"strconv"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/extractor/unity"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
)

// Chaves de opções dos extratores (job.Config.ExtractorOptions).
const (
	OptCSVColumns      = "csv.columns"         // nomes separados por vírgula
	OptCSVDelimiter    = "csv.delimiter"       // um caractere; `\t` vale tab
	OptJSONKeys        = "json.keys"           // chaves separadas por vírgula; "*" ou "all" = todas
	OptWolfPreserveTit = "wolf.preserve_title" // booleano; padrão true (não invalida saves)
	OptWolfTargetFont  = "wolf.target_font"    // nome da fonte; vazio mantém a do jogo
	OptWolfRepackMode  = "wolf.repack_mode"    // booleano; true gera Data/Data.wolf
	OptUnitySlot       = "unity.slot"          // slot .tjson: es, ru, ja, zh-CN (padrão es)
	OptUnityLocale     = "unity.locale"        // locale do bundle Unity.Localization (padrão: auto/english)
	OptUnityInclude    = "unity.include"       // classes ou campos a traduzir além dos reconhecidos
	OptUnityExclude    = "unity.exclude"       // classes ou campos a deixar de fora
)

// KnownOptions lista as chaves aceitas em ExtractorOptions.
var KnownOptions = []string{
	OptCSVColumns, OptCSVDelimiter, OptJSONKeys,
	OptWolfPreserveTit, OptWolfTargetFont, OptWolfRepackMode,
	OptUnitySlot, OptUnityLocale, OptUnityInclude, OptUnityExclude,
}

// ValidateOptions rejeita chaves desconhecidas e valores inválidos.
func ValidateOptions(opts map[string]string) error {
	for k := range opts {
		if !slices.Contains(KnownOptions, k) {
			return i18n.NewError("err_unknown_option", k, strings.Join(KnownOptions, ", "))
		}
	}
	for _, k := range []string{OptWolfPreserveTit, OptWolfRepackMode} {
		if v := opts[k]; strings.TrimSpace(v) != "" {
			if _, valid := parseBool(v); !valid {
				return i18n.NewError("err_option_bool", k, v)
			}
		}
	}
	if v := opts[OptCSVDelimiter]; v != "" {
		if _, ok := parseDelimiter(v); !ok {
			return i18n.NewError("err_option_delimiter", OptCSVDelimiter, v)
		}
	}
	if v := opts[OptUnitySlot]; strings.TrimSpace(v) != "" {
		if _, err := unity.SlotForTargetLang("", v); err != nil {
			return err
		}
	}
	return nil
}

// wolfOptions traduz as chaves wolf.* para o formato de ApplyOptions, com os
// booleanos já normalizados para "true"/"false". Valor vazio mantém o padrão.
func wolfOptions(opts map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range []string{OptWolfPreserveTit, OptWolfTargetFont, OptWolfRepackMode} {
		v := opts[k]
		if strings.TrimSpace(v) == "" {
			continue
		}
		if k != OptWolfTargetFont {
			b, _ := parseBool(v)
			v = strconv.FormatBool(b)
		}
		out[strings.TrimPrefix(k, "wolf.")] = v
	}
	return out
}

func parseBool(v string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "sim", "s", "y", "on":
		return true, true
	case "false", "0", "no", "nao", "não", "n", "off":
		return false, true
	}
	return false, false
}

// parseDelimiter aceita um único caractere ou as sequências literais `\t` e `\n`,
// como a versão Python.
func parseDelimiter(v string) (rune, bool) {
	switch v {
	case `\t`:
		return '\t', true
	case `\n`:
		return '\n', true
	}
	r := []rune(v)
	if len(r) != 1 {
		return 0, false
	}
	return r[0], true
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
