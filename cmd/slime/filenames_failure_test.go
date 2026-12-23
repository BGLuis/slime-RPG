package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/engine"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

func TestFilenamesProviderExitStatus(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	i18n.Set(i18n.EN)

	for _, tc := range []struct {
		name     string
		status   int
		response string
		wantCode int
	}{
		{"provider keeps name", 200, "星", 0},
		{"provider translates name", 200, "Star", 0},
		{"provider rate limited", 429, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/api/generate" {
					http.NotFound(w, req)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"response":%q}`, tc.response)
			}))
			defer srv.Close()
			t.Setenv("OLLAMA_HOST", srv.URL)
			t.Setenv("SLIME_CONFIG_DIR", t.TempDir())
			input, output := t.TempDir(), t.TempDir()
			originals := []string{"星.txt"}
			if tc.wantCode != 0 {
				// The provider attempts one stem, although two files share it.
				originals = append(originals, "星.json")
			}
			for _, name := range originals {
				if err := os.WriteFile(filepath.Join(input, name), []byte(name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var code int
			var stderr string
			stdout := captureStdout(t, func() {
				stderr = captureFilenamesStderr(t, func() {
					code = runFilenames([]string{"-i", input, "-o", output, "-t", "ollama", "--model", "fixture"})
				})
			})
			entries, err := os.ReadDir(output)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range originals {
				if data, err := os.ReadFile(filepath.Join(input, name)); err != nil || string(data) != name {
					t.Errorf("original %s changed: %q, %v", name, data, err)
				}
			}
			if code != tc.wantCode {
				t.Errorf("exit=%d want=%d output=%v", code, tc.wantCode, entries)
			}
			if tc.wantCode == 0 {
				if len(entries) != 1 || entries[0].Name() != tc.response+".txt" || stderr != "" {
					t.Errorf("wrong success output: %v, stderr=%q", entries, stderr)
				}
			} else {
				if len(entries) != 0 || strings.Contains(stdout, "Arquivos traduzidos:") {
					t.Errorf("failed translation was written or counted: %v, stdout=%q", entries, stdout)
				}
				if !strings.Contains(stderr, "Distinct names not translated: 1;") {
					t.Errorf("stderr does not report the failed stem: %q", stderr)
				}
			}
		})
	}
}

func captureFilenamesStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := os.Stderr
	os.Stderr = w
	defer func() {
		os.Stderr = old
		w.Close()
	}()
	fn()
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

type partiallyAvailableFilenameProvider struct{}

func (partiallyAvailableFilenameProvider) ID() string { return "fixture" }

func (partiallyAvailableFilenameProvider) TranslateBatch(_ context.Context, texts []string, _, _ string) ([]string, error) {
	if len(texts) != 1 {
		return nil, nil // Return too few results so the engine retries each item.
	}
	if texts[0] == "unavailable" {
		return nil, provider.ErrUnavailable
	}
	return []string{"translated"}, nil
}

func TestFilenamesTranslatorRejectsPartialResults(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	i18n.Set(i18n.EN)
	tr := filenamesTranslator{engine: engine.New(partiallyAvailableFilenameProvider{}, engine.Options{MaxRetries: 1})}
	out, err := tr.TranslateBatch(context.Background(), []string{"available", "unavailable"}, "en", "pt")
	if out != nil || err == nil || !strings.Contains(err.Error(), "Distinct names not translated: 1;") {
		t.Fatalf("partial filename translations = %v, error = %v", out, err)
	}
}

type failingFilenameProvider struct{ err error }

func (failingFilenameProvider) ID() string { return "fixture" }

func (p failingFilenameProvider) TranslateBatch(context.Context, []string, string, string) ([]string, error) {
	return nil, p.err
}

func TestFilenamesTranslatorReportsFailureCause(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	i18n.Set(i18n.EN)
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"rate limit", provider.ErrRateLimited, "HTTP 429"},
		{"no answer", provider.ErrUnavailable, "No request to the provider succeeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := filenamesTranslator{engine: engine.New(failingFilenameProvider{tc.err}, engine.Options{MaxRetries: 1})}
			_, err := tr.TranslateBatch(context.Background(), []string{"name"}, "en", "pt")
			if err == nil || !strings.Contains(err.Error(), "Distinct names not translated: 1;") || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "VPN") {
				t.Fatalf("error = %v, want the failure count and %q, without proxy advice", err, tc.want)
			}
		})
	}
}

type refusingFilenameProvider struct{}

func (refusingFilenameProvider) ID() string { return "fixture" }

func (refusingFilenameProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{MaxItems: 1, Concurrency: 1}
}

func (refusingFilenameProvider) TranslateBatch(_ context.Context, texts []string, _, _ string) ([]string, error) {
	if texts[0] == "refused" {
		return nil, provider.ErrUnavailable
	}
	return []string{"translated"}, nil
}

func TestFilenamesTranslatorDoesNotBlameOutageForRefusedName(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	i18n.Set(i18n.EN)
	eng := engine.New(refusingFilenameProvider{}, engine.Options{MaxRetries: 1})
	_, err := filenamesTranslator{engine: eng}.TranslateBatch(context.Background(), []string{"accepted", "refused"}, "en", "pt")
	if !eng.Stats().CircuitOpen {
		t.Fatal("the refused name did not open the circuit, so this test proves nothing")
	}
	if err == nil || !strings.Contains(err.Error(), "Distinct names not translated: 1;") || strings.Contains(err.Error(), "No request") {
		t.Fatalf("error = %v, want only the failure count", err)
	}
}
