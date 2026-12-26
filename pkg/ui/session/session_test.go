package session

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/workspace"
)

type ollamaCall struct{ Model, System string }

// ollamaServer devolve o endereço de um Ollama falso e a última requisição recebida.
func ollamaServer(t *testing.T) (string, *ollamaCall) {
	t.Helper()
	got := &ollamaCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(got)
		_, _ = w.Write([]byte(`{"response":"ok"}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, got
}

func TestNewProviderOllamaDefaults(t *testing.T) {
	const deadHost = "http://127.0.0.1:1"
	tests := []struct {
		name              string
		params            ProviderParams
		envModel          string
		hostFromEnv       bool
		wantModel, inside string
	}{
		{name: "sem modelo usa o padrão documentado", hostFromEnv: true, wantModel: "qwen2.5"},
		{name: "sem modelo no campo usa OLLAMA_MODEL", envModel: "gemma2", hostFromEnv: true, wantModel: "gemma2"},
		{name: "campo vence OLLAMA_MODEL", params: ProviderParams{Model: "llama3"}, envModel: "gemma2", hostFromEnv: true, wantModel: "llama3"},
		{name: "endereço do campo vence OLLAMA_HOST", wantModel: "qwen2.5"},
		{name: "sinopse chega ao modelo", params: ProviderParams{Synopsis: "Um herói sem nome"}, hostFromEnv: true, wantModel: "qwen2.5", inside: "Um herói sem nome"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url, got := ollamaServer(t)
			t.Setenv("OLLAMA_MODEL", tt.envModel)
			t.Setenv("OLLAMA_HOST", deadHost)
			if tt.hostFromEnv {
				t.Setenv("OLLAMA_HOST", url)
			} else {
				tt.params.Host = url
			}
			tt.params.ID = "ollama"
			p, err := NewProvider(tt.params)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.TranslateBatch(context.Background(), []string{"oi"}, "ja", "pt"); err != nil {
				t.Fatalf("o provedor não usou o endereço esperado: %v", err)
			}
			if got.Model != tt.wantModel {
				t.Errorf("modelo = %q, quer %q", got.Model, tt.wantModel)
			}
			if !strings.Contains(got.System, tt.inside) {
				t.Errorf("instrução sem a sinopse: %q", got.System)
			}
		})
	}
}

func TestNewProviderErrors(t *testing.T) {
	tests := []struct {
		name    string
		params  ProviderParams
		envKey  string
		wantErr string
	}{
		{name: "DeepL sem chave", params: ProviderParams{ID: "deepl"}, wantErr: "DEEPL_API_KEY"},
		{name: "DeepL com a chave do campo", params: ProviderParams{ID: "deepl", APIKey: "k"}},
		{name: "DeepL com a chave do ambiente", params: ProviderParams{ID: "deepl"}, envKey: "k"},
		{name: "nome de provedor da versão Python", params: ProviderParams{ID: "DeeplTranslate", APIKey: "k"}},
		{name: "provedor desconhecido lista os aceitos", params: ProviderParams{ID: "bing"}, wantErr: "google, deepl"},
		{name: "provedor desconhecido aparece como foi digitado", params: ProviderParams{ID: "BingTranslator"}, wantErr: "BingTranslator"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DEEPL_API_KEY", tt.envKey)
			p, err := NewProvider(tt.params)
			if tt.wantErr == "" {
				if err != nil || p == nil {
					t.Fatalf("NewProvider = %v, %v", p, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("erro = %v, quer conter %q", err, tt.wantErr)
			}
		})
	}
}

// Só com o pool ligado o Google contorna um HTTP 429; desligado, o job precisa parar.
func TestNewProviderGoogleHonorsProxyChoice(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		p, err := NewProvider(ProviderParams{ID: "google", Proxies: enabled})
		if err != nil {
			t.Fatal(err)
		}
		bypass, ok := p.(interface{ CanBypassRateLimit() bool })
		if !ok {
			t.Fatal("o provedor do Google deveria informar se contorna o limite")
		}
		if got := bypass.CanBypassRateLimit(); got != enabled {
			t.Errorf("Proxies=%v: CanBypassRateLimit = %v", enabled, got)
		}
	}
}

// O circuito também abre com o servidor no ar, por exemplo um Ollama sem o modelo:
// chamar o provedor de indisponível manda o usuário olhar o lugar errado.
func TestRunErrorTextDoesNotCallAFailingProviderUnavailable(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	for l, unavailable := range map[i18n.Lang]string{i18n.PT: "indisponível", i18n.EN: "unavailable"} {
		i18n.Set(l)
		got := RunErrorText(provider.ErrCircuitBreakerOpen)
		if strings.Contains(got, unavailable) || !strings.Contains(got, "Ollama") {
			t.Errorf("%s: %q", l, got)
		}
	}
}

// As interfaces mostram estes erros como estão, e a frase precisa seguir o idioma.
func TestErrorsShownToTheUserFollowTheLanguage(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	_, extractor := formats.ForceExtractor(&detector.DetectionResult{}, "bing")
	for _, err := range []error{
		job.ErrJobAlreadyRunning, job.ErrNoGameSelected, job.ErrSameLanguage, job.ErrNoProvider, job.ErrNoFiles,
		job.ErrRateLimited, job.ErrProxiesLimited, job.ErrReviewRejected, job.ErrCorrectionRefused, job.ErrEmptyCorrection, job.ErrNameTaken,
		job.ErrGameNotWritten, job.ErrWriteCancelled, job.ErrNeedsFullRun, job.ErrGameUpdated, job.ErrContainerOutput,
		job.Config{GamePath: "jogo"}.Validate(), formats.ErrUnsupported, extractor,
		formats.ValidateOptions(map[string]string{"x": "y"}), detector.ErrDangerousPath, detector.ErrPathNotFound,
		workspace.ErrInputNotADir, memory.ErrDBClosed, memory.ErrIncompatibleSchema,
		provider.ErrRateLimited, provider.ErrAuthFailed, provider.ErrUnavailable, provider.ErrCircuitBreakerOpen,
	} {
		i18n.Set(i18n.PT)
		pt := RunErrorText(err)
		i18n.Set(i18n.EN)
		if en := RunErrorText(err); en == pt {
			t.Errorf("mesmo texto nos dois idiomas: %q", en)
		}
	}
}

func TestRunErrorTextNamesRateLimitThatOutlastsTheProxies(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	for l, enable := range map[i18n.Lang]string{i18n.PT: "ative", i18n.EN: "enable"} {
		i18n.Set(l)
		got := RunErrorText(job.ErrProxiesLimited)
		if !strings.Contains(got, "HTTP 429") || strings.Contains(got, enable) {
			t.Errorf("%s: %q", l, got)
		}
	}
}
