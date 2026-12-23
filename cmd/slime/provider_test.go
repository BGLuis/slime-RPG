package main

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// As opções da linha de comando precisam chegar ao provedor, inclusive com os
// nomes de provedor da versão Python.
func TestNewProviderReceivesCLIOptions(t *testing.T) {
	var got struct{ Model, System string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"response":"ok"}`))
	}))
	defer srv.Close()
	t.Setenv("OLLAMA_HOST", srv.URL)
	t.Setenv("OLLAMA_MODEL", "gemma2")

	args := []string{"-t", "ollamaTranslator", "--model", "llama3", "--synopsis", "Um herói sem nome"}
	_, o, err := resolveDispatch("slime", "translate", args, true, flag.ContinueOnError)
	if err != nil {
		t.Fatal(err)
	}
	p, err := newProvider(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.TranslateBatch(context.Background(), []string{"oi"}, "ja", "pt"); err != nil {
		t.Fatal(err)
	}
	if got.Model != "llama3" || !strings.Contains(got.System, "Um herói sem nome") {
		t.Errorf("provedor recebeu modelo %q e instrução %q", got.Model, got.System)
	}
}

func TestProviderParamsProxies(t *testing.T) {
	tests := []struct {
		name string
		args []string
		use  string
		want bool
	}{
		{name: "ligado por padrão", want: true},
		{name: "--no-proxy desliga", args: []string{"--no-proxy"}},
		{name: "USE_PROXY_POOL=false desliga", use: "false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("USE_PROXY_POOL", tt.use)
			t.Setenv("DISABLE_PROXY_POOL", "")
			_, o, err := resolveDispatch("slime", "translate", tt.args, true, flag.ContinueOnError)
			if err != nil {
				t.Fatal(err)
			}
			if got := providerParams(o).Proxies; got != tt.want {
				t.Errorf("Proxies = %v, quer %v", got, tt.want)
			}
		})
	}
}
