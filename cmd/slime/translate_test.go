package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// O idioma de origem escolhe a memória usada e o nome do backup: sem -s vale o do jogo,
// e o -s do usuário nunca é trocado pelo detectado.
func TestTranslateSourceLanguageDefaultsToTheDetectedOne(t *testing.T) {
	setupTM(t)
	const english, japanese = "The shopkeeper opened the window.", "こんにちは、冒険を始めましょう！"
	for name, tc := range map[string]struct {
		text string
		args []string
		want string
	}{
		"jogo em inglês sem -s":  {english, nil, "en → pt"},
		"jogo em japonês sem -s": {japanese, nil, "ja → pt"},
		"-s vence a detecção":    {english, []string{"-s", "ja"}, "ja → pt"},
	} {
		t.Run(name, func(t *testing.T) {
			game := t.TempDir()
			if err := os.WriteFile(filepath.Join(game, "falas.json"), []byte(`{"text":"`+tc.text+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			var o translateOptions
			fs := flag.NewFlagSet("translate", flag.ContinueOnError)
			o.register(fs)
			if err := fs.Parse(append([]string{"-i", game, "--memory-only", "--dry-run"}, tc.args...)); err != nil {
				t.Fatal(err)
			}
			var code int
			out := captureStdout(t, func() { code = runHeadless(o) })
			if code != 0 || !strings.Contains(out, tc.want) {
				t.Errorf("código %d, esperava %q em:\n%s", code, tc.want, out)
			}
			if backup := filepath.Base(game) + "-" + tc.want[:2]; !strings.Contains(out, backup) {
				t.Errorf("esperava o backup %q em:\n%s", backup, out)
			}
		})
	}
}
