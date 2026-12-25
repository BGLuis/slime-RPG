// Package session reúne o que as interfaces compartilham para rodar
// um job: criação do provedor, abertura da Memória de Tradução e texto dos erros.
package session

import (
	"cmp"
	"context"
	"errors"
	"os"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/paths"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/provider/deepl"
	"github.com/BGLuis/slime-rpg/pkg/provider/google"
	"github.com/BGLuis/slime-rpg/pkg/provider/ollama"
	"github.com/BGLuis/slime-rpg/pkg/provider/proxy"
)

// ProviderFactory cria o provedor escolhido na tela Configurar.
type ProviderFactory func(p ProviderParams) (provider.Provider, error)

// ProviderParams reúne as opções do usuário para criar o provedor.
type ProviderParams struct {
	ID, APIKey, Model, Host, Synopsis string
	Proxies                           bool
}

// MemoryOpener abre a Memória de Tradução usada pelo job.
type MemoryOpener func() (*memory.TranslationMemory, error)

// NewProvider cria o provedor; campos vazios caem para as variáveis de ambiente.
func NewProvider(p ProviderParams) (provider.Provider, error) {
	switch memory.NormalizeEngine(p.ID) {
	case "deepl":
		key := cmp.Or(p.APIKey, os.Getenv("DEEPL_API_KEY"))
		if key == "" {
			return nil, i18n.NewError("tui_err_deepl_key")
		}
		return deepl.NewDeepLTranslator(key), nil
	case "ollama":
		model := cmp.Or(p.Model, os.Getenv("OLLAMA_MODEL"), ollama.DefaultModel)
		endpoint := cmp.Or(p.Host, os.Getenv("OLLAMA_HOST"), ollama.DefaultEndpoint)
		return ollama.NewOllamaTranslator(endpoint, model, p.Synopsis), nil
	case "google":
		pm := proxy.NewManager(p.Proxies, nil)
		pm.UsePublicSources()
		return google.NewGoogleTranslator(pm), nil
	}
	return nil, i18n.NewError("err_unknown_translator", p.ID)
}

// OpenMemory abre a Memória de Tradução padrão do usuário.
func OpenMemory() (*memory.TranslationMemory, error) {
	path, err := paths.MemoryDBPath()
	if err != nil {
		return nil, i18n.NewError("tui_err_memory_path", err)
	}
	mem, err := memory.New(path)
	if err != nil {
		return nil, i18n.NewError("tui_err_memory_open", path, err)
	}
	return mem, nil
}

// RunErrorText traduz o erro do job para a tela de resultado.
func RunErrorText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return i18n.T("tui_run_canceled")
	case errors.Is(err, job.ErrSameLanguage):
		return i18n.T("ui_err_same_language")
	case errors.Is(err, job.ErrNoFiles):
		return i18n.T("ui_est_no_files")
	case errors.Is(err, job.ErrRateLimited):
		return i18n.T("tui_run_rate_limited")
	case errors.Is(err, job.ErrProxiesLimited):
		return i18n.T("tui_run_proxies_limited")
	case errors.Is(err, provider.ErrAuthFailed):
		return i18n.T("tui_run_auth")
	case errors.Is(err, provider.ErrUnavailable), errors.Is(err, provider.ErrCircuitBreakerOpen):
		return i18n.T("tui_run_failing")
	}
	return err.Error()
}
