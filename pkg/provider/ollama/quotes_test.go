package ollama_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"unicode/utf8"

	"github.com/BGLuis/slime-rpg/pkg/provider/ollama"
)

func quotesTranslate(t *testing.T, source, reply string) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"response": reply})
	}))
	defer ts.Close()

	got, err := ollama.NewOllamaTranslator(ts.URL, "m", "").TranslateBatch(context.Background(), []string{source}, "ja", "pt")
	if err != nil {
		t.Fatalf("falha ao traduzir %q: %v", source, err)
	}
	if len(got) != 1 {
		t.Fatalf("esperava 1 tradução, obteve %q", got)
	}
	if !utf8.ValidString(got[0]) {
		t.Errorf("resposta %q virou UTF-8 inválido: %q", reply, got[0])
	}
	return got[0]
}

func TestQuotesAddedByModelAreRemoved(t *testing.T) {
	cases := []struct{ name, source, reply, want string }{
		{"curvas", "こんにちは", "“Olá”", "Olá"},
		{"retas", "こんにちは", `"Olá"`, "Olá"},
		{"espaço em volta", "こんにちは", " “Olá”\n", "Olá"},
		{"origem com aspas só no meio", "彼は「やあ」と言った", "“Ele disse oi”", "Ele disse oi"},
		{"par reto vazio", "こんにちは", `""`, ""},
		{"par curvo vazio", "こんにちは", "“”", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := quotesTranslate(t, tc.source, tc.reply); got != tc.want {
				t.Errorf("origem %q, resposta %q: esperava %q, obteve %q", tc.source, tc.reply, tc.want, got)
			}
		})
	}
}

func TestQuotesThatBelongToTheTextAreKept(t *testing.T) {
	cases := []struct{ name, source, reply string }{
		{"origem entre aspas retas", `"Hello"`, `"Olá"`},
		{"origem entre aspas curvas", "“Hello”", "“Olá”"},
		{"origem entre ‘’", "‘Hello’", "“Olá”"},
		{"origem entre «»", "« Bonjour »", "“Olá”"},
		{"origem entre 「」", "「こんにちは」", "“Olá”"},
		{"origem entre 『』", "『こんにちは』", `"Olá"`},
		{"origem entre aspas com espaço em volta", "　「こんにちは」\n", "“Olá”"},
		{"só uma aspa reta", "こんにちは", `"`},
		{"só uma aspa curva", "こんにちは", "“"},
		{"aspa só no começo", "こんにちは", "“Olá"},
		{"duas falas entre aspas retas", "こんにちは", `"Oi" e "tchau"`},
		{"duas falas entre aspas curvas", "こんにちは", "“Oi” e “tchau”"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := quotesTranslate(t, tc.source, tc.reply); got != tc.reply {
				t.Errorf("origem %q: esperava %q intacta, obteve %q", tc.source, tc.reply, got)
			}
		})
	}
}
