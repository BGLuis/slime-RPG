package job

import (
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
)

// ConfigSchemaField define um campo de configuração dinâmica exposto por plugins de tradução.
type ConfigSchemaField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Help     string   `json:"help"`
	Type     string   `json:"type"` // "text", "secret", "select", "bool"
	Default  string   `json:"default"`
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
}

// ConfigSchema agrega os campos de configuração para a interface desenhar o formulário.
type ConfigSchema struct {
	Fields []ConfigSchemaField `json:"fields"`
}

// Config reúne as opções de execução do Job.
type Config struct {
	GamePath        string            `json:"game_path"`
	ProviderName    string            `json:"provider"`
	SourceLang      string            `json:"source_lang"`
	TargetLang      string            `json:"target_lang"`
	Incremental     bool              `json:"incremental"` // "Só o que mudou"
	EnableProxies   bool              `json:"enable_proxies"`
	BackupEnabled   bool              `json:"backup_enabled"`
	OutputDir       string            `json:"output_dir"`
	ProviderOptions map[string]string `json:"provider_options"`

	// Extractor força o extrator (rpgmaker, wolfrpg, csv, json) em vez da detecção automática.
	Extractor string `json:"extractor"`
	// ExtractorOptions configura os extratores (chaves em formats.KnownOptions; ver ExtractorSchema).
	ExtractorOptions map[string]string `json:"extractor_options"`

	// MemoryOnly traduz só com a Memória de Tradução, sem chamar o provedor (offline).
	MemoryOnly bool `json:"memory_only"`
	// SwitchEngine descarta traduções de máquina de outros provedores na memória.
	SwitchEngine bool `json:"switch_engine"`

	// Review, se definido, é chamado com a pasta de processamento depois da
	// tradução e antes de gravar no jogo. Retornar false aborta sem gravar nada.
	Review func(processDir string) bool `json:"-"`

	// RequireFiles faz Run falhar com ErrNoFiles, antes de tocar no jogo, quando o
	// extrator não acha nenhum arquivo. Um jogo sem mudanças no modo incremental
	// tem arquivos e não conta.
	RequireFiles bool `json:"-"`

	// ValidateRuntime executa um smoke test headless após gravar a tradução (MV/MZ).
	ValidateRuntime bool `json:"validate_runtime,omitempty"`
	// SceneTour exercita carregamento de mapas e cenas comuns durante ValidateRuntime.
	SceneTour bool `json:"scene_tour,omitempty"`
}

// Validate aplica as mesmas regras do JobConfig da versão Python.
func (c Config) Validate() error {
	if c.GamePath == "" {
		return ErrNoGameSelected
	}
	if c.TargetLang == "" {
		return i18n.NewError("err_no_target_lang")
	}
	if c.SourceLang != "" && c.SourceLang != "auto" && strings.EqualFold(c.SourceLang, c.TargetLang) {
		return ErrSameLanguage
	}
	return nil
}
