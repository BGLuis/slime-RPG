package job

import (
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
)

// ExtractorSchema descreve as opções do extrator para as interfaces desenharem o
// formulário. name aceita o nome do extrator (-e) ou o da engine detectada; sem
// opções configuráveis devolve um schema vazio. Os textos saem no idioma da
// interface; as chaves são as de Config.ExtractorOptions.
func ExtractorSchema(name string) ConfigSchema {
	canonical, _ := formats.ExtensionsFor(name)
	switch canonical {
	case "csv":
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: formats.OptCSVColumns, Label: i18n.T("opt_csv_columns"), Type: "text",
				Help: i18n.T("opt_csv_columns_help")},
			{Key: formats.OptCSVDelimiter, Label: i18n.T("opt_csv_delimiter"), Type: "text",
				Help: i18n.T("opt_csv_delimiter_help")},
		}}
	case "json":
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: formats.OptJSONKeys, Label: i18n.T("opt_json_keys"), Type: "text",
				Help: i18n.T("opt_json_keys_help")},
		}}
	case "godot":
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: formats.OptJSONKeys, Label: i18n.T("opt_json_keys"), Type: "text",
				Help: i18n.T("opt_godot_keys_help")},
		}}
	case "wolfrpg":
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: formats.OptWolfPreserveTit, Label: i18n.T("opt_wolf_title"), Type: "bool", Default: "true",
				Help: i18n.T("opt_wolf_title_help")},
			{Key: formats.OptWolfTargetFont, Label: i18n.T("opt_wolf_font"), Type: "text",
				Help: i18n.T("opt_wolf_font_help")},
			{Key: formats.OptWolfRepackMode, Label: i18n.T("opt_wolf_repack"), Type: "bool", Default: "false",
				Help: i18n.T("opt_wolf_repack_help")},
		}}
	case "antoolkit":
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: formats.OptUnitySlot, Label: i18n.T("opt_unity_slot"), Type: "text", Default: "es",
				Help: i18n.T("opt_unity_slot_help")},
		}}
	case "unityloc":
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: formats.OptUnityLocale, Label: i18n.T("opt_unity_locale"), Type: "text", Default: "",
				Help: i18n.T("opt_unity_locale_help")},
		}}
	case "unityassets":
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: formats.OptUnityInclude, Label: i18n.T("opt_unity_include"), Type: "text",
				Help: i18n.T("opt_unity_include_help")},
			{Key: formats.OptUnityExclude, Label: i18n.T("opt_unity_exclude"), Type: "text",
				Help: i18n.T("opt_unity_exclude_help")},
		}}
	}
	return ConfigSchema{}
}

// ProviderSchema descreve as credenciais que o provedor pede na interface.
func ProviderSchema(provider string) ConfigSchema {
	if strings.EqualFold(provider, "deepl") {
		return ConfigSchema{Fields: []ConfigSchemaField{
			{Key: "api_key", Label: i18n.T("opt_deepl_key"), Type: "secret", Required: true,
				Help: i18n.T("opt_deepl_key_help")},
		}}
	}
	return ConfigSchema{}
}
