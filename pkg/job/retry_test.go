package job

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

const (
	retryMap    = "www/data/Map001.json"
	retryBroken = `{"broken": `
)

// retryRun roda o job e devolve o resumo publicado no fim e os arquivos processados.
func retryRun(t *testing.T, cfg Config, mem *memory.TranslationMemory, hook func(event.EventType, any)) (event.JobFinishedEvent, map[string]event.StatusType) {
	t.Helper()
	var summary event.JobFinishedEvent
	bus := &correctionsBus{Bus: event.NewBus()}
	defer bus.Close()
	bus.hook = func(kind event.EventType, data any) {
		if e, ok := data.(event.JobFinishedEvent); ok {
			summary = e
		}
		if hook != nil {
			hook(kind, data)
		}
	}
	j := NewJob(cfg, bus, mem, &fakeProvider{})
	if err := j.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	files := make(map[string]event.StatusType)
	for _, f := range j.Snapshot().Files {
		files[f.Path] = f.Status
	}
	return summary, files
}

// retryBlockSave devolve um hook que impede a gravação de rel a partir do primeiro
// evento aceito por when: põe uma pasta no lugar que o arquivo ocuparia na área de
// processamento.
func retryBlockSave(t *testing.T, rel string, when func(data any) bool) func(event.EventType, any) {
	t.Helper()
	tmp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tmp)
	}
	blocked := false
	return func(_ event.EventType, data any) {
		if blocked || !when(data) {
			return
		}
		blocked = true
		dirs, err := filepath.Glob(filepath.Join(tmp, "slime_ws_*", "process"))
		if err != nil || len(dirs) != 1 {
			t.Errorf("áreas de processamento = %q, %v", dirs, err)
			return
		}
		if err := os.MkdirAll(filepath.Join(dirs[0], filepath.FromSlash(rel)), 0o755); err != nil {
			t.Error(err)
		}
	}
}

func TestBrokenFileIsReportedAgainUntilItIsRepaired(t *testing.T) {
	for _, backup := range []bool{true, false} {
		game := writeGame(t)
		mapPath := filepath.Join(game, filepath.FromSlash(retryMap))
		writeFile(t, mapPath, retryBroken)
		cfg, mem := baseConfig(game), newMemory(t)
		cfg.BackupEnabled, cfg.Incremental = backup, true

		if summary, files := retryRun(t, cfg, mem, nil); summary.ExitCode == 0 || files[retryMap] != event.StatusError {
			t.Fatalf("backup=%v: primeira execução: %+v %v", backup, summary, files)
		}
		if got := metadata.Load(game).Files["www/data/Map002.json"].Status; got != metadata.StatusUnchanged {
			t.Errorf("backup=%v: arquivo sem texto = %q, esperava unchanged", backup, got)
		}

		summary, files := retryRun(t, cfg, mem, nil)
		if summary.ExitCode == 0 || summary.FilesError != 1 || len(files) != 1 || files[retryMap] != event.StatusError {
			t.Errorf("backup=%v: segunda execução: %+v %v, esperava só o erro do mapa", backup, summary, files)
		}

		writeFile(t, mapPath, mapJSON)
		summary, files = retryRun(t, cfg, mem, nil)
		if summary.ExitCode != 0 || len(files) != 1 || files[retryMap] != event.StatusSuccess {
			t.Errorf("backup=%v: depois do conserto: %+v %v", backup, summary, files)
		}
		translated := read(t, mapPath)
		if !strings.Contains(translated, "PT[こんにちは]") {
			t.Errorf("backup=%v: o mapa consertado não foi traduzido: %s", backup, translated)
		}
		if got := metadata.Load(game).Files[retryMap].Status; got != metadata.StatusSuccess {
			t.Errorf("backup=%v: status = %q, esperava success", backup, got)
		}

		edited := strings.Replace(translated, "PT[こんにちは]", "Olá", 1)
		writeFile(t, mapPath, edited)
		if _, files = retryRun(t, cfg, mem, nil); len(files) != 0 || read(t, mapPath) != edited {
			t.Errorf("backup=%v: a edição manual foi refeita: %v", backup, files)
		}
	}
}

// O sucesso de uma execução anterior não pode esconder a falha atual.
func TestFileThatBreaksAfterASuccessIsReportedAgain(t *testing.T) {
	game := writeGame(t)
	cfg, mem := baseConfig(game), newMemory(t)
	cfg.OutputDir = filepath.Join(t.TempDir(), "out")
	cfg.BackupEnabled, cfg.Incremental = false, true
	retryRun(t, cfg, mem, nil)

	writeFile(t, filepath.Join(game, filepath.FromSlash(retryMap)), retryBroken)
	for run := 1; run <= 2; run++ {
		if summary, files := retryRun(t, cfg, mem, nil); summary.ExitCode == 0 || files[retryMap] != event.StatusError {
			t.Errorf("execução %d: %+v %v, esperava o erro do mapa", run, summary, files)
		}
	}
}

func TestFileWhoseSaveFailedIsRetried(t *testing.T) {
	const plugins = "js/plugins.js"
	hakubox := filepath.Join(t.TempDir(), "Hakubox")
	correctionsWriteFiles(t, hakubox, map[string]string{
		"index.html":                        "",
		"data/System.json":                  `{"gameTitle":"勇者の旅"}`,
		"data/Hakubox-Translate-zh-CN.json": `{"你好":"你好","再见":"再见"}`,
		"data/Hakubox-Translate-en-US.json": `{"你好":"Hello there","再见":"Goodbye"}`,
		plugins:                             `var $plugins = [{"name":"Hakubox_Translate","status":true,"description":"","parameters":{"languages":"[\"{\\\"code\\\":\\\"en-US\\\",\\\"label\\\":\\\"English\\\"}\"]","defaultLanguageIndex":"0"}}];`,
	})
	for _, tc := range []struct{ name, game, source, rel, want string }{
		{"arquivo com textos", writeGame(t), "ja", retryMap, "PT[こんにちは]"},
		{"arquivo sem textos", hakubox, "en", plugins, "pt-BR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, mem := baseConfig(tc.game), newMemory(t)
			cfg.SourceLang, cfg.Incremental = tc.source, true
			path := filepath.Join(tc.game, filepath.FromSlash(tc.rel))
			before := read(t, path)

			summary, files := retryRun(t, cfg, mem, retryBlockSave(t, tc.rel, func(data any) bool {
				e, ok := data.(event.PhaseChangedEvent)
				return ok && e.Phase == event.PhaseCommitting
			}))
			if summary.ExitCode == 0 || summary.FilesError != 1 || files[tc.rel] != event.StatusError || read(t, path) != before {
				t.Fatalf("a gravação deveria falhar só em %s: %+v %v", tc.rel, summary, files)
			}

			summary, files = retryRun(t, cfg, mem, nil)
			if _, retried := files[tc.rel]; summary.ExitCode != 0 || !retried || len(files) != 1 {
				t.Errorf("a execução seguinte deveria refazer só %s: %+v %v", tc.rel, summary, files)
			}
			if got := read(t, path); !strings.Contains(got, tc.want) {
				t.Errorf("%s = %s", tc.rel, got)
			}
			if got := metadata.Load(tc.game).Files[tc.rel].Status; got != metadata.StatusSuccess {
				t.Errorf("status = %q, esperava success", got)
			}
		})
	}
}

// Uma correção que não chegou ao jogo não conta como gravada e continua pendente.
func TestCorrectionWhoseSaveFailedStaysPending(t *testing.T) {
	game := writeGame(t)
	j, bus := correctionsHooked(t, game)
	correctionsApply(t, j, "こんにちは", "Olá")
	correctionsApply(t, j, "勇者の旅", "A jornada")
	// O mapa é gravado antes do System.json: o evento dele é a hora de agir.
	bus.hook = retryBlockSave(t, "www/data/System.json", func(data any) bool {
		_, ok := data.(event.FileStatusEvent)
		return ok
	})
	if n, err := j.WriteCorrections(context.Background()); n != 1 || err == nil || !strings.Contains(err.Error(), "www/data/System.json") {
		t.Errorf("WriteCorrections = %d, %v; esperava só o mapa gravado", n, err)
	}
	bus.hook = nil
	correctionsWrite(t, j, 1)
	if got := read(t, filepath.Join(game, "www", "data", "System.json")); !strings.Contains(got, "A jornada") {
		t.Errorf("System.json = %s", got)
	}
}

// Refazer um arquivo parcial que o usuário terminou à mão traduziria a tradução e
// apagaria o trabalho dele.
func TestPartialFileFinishedByHandIsLeftAlone(t *testing.T) {
	game := filepath.Join(t.TempDir(), "texts")
	path := filepath.Join(game, "a.json")
	writeFile(t, path, `{"name":"Hello world","description":"Good morning friend"}`)
	cfg, mem := baseConfig(game), newMemory(t)
	cfg.SourceLang, cfg.Incremental = "en", true

	first := &interruptedProvider{concurrency: 1, answer: func(_ context.Context, _ int, text string) (string, error) {
		if text == "Good morning friend" {
			return "", provider.ErrRateLimited
		}
		return "PT[" + text + "]", nil
	}}
	if _, err := runJob(t, cfg, mem, first); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, esperava ErrRateLimited", err)
	}
	partial := read(t, path)
	if !strings.Contains(partial, "PT[Hello world]") || !strings.Contains(partial, "Good morning friend") ||
		metadata.Load(game).Files["a.json"].Status != metadata.StatusPartial {
		t.Fatalf("o cenário precisa de um arquivo traduzido em parte: %s", partial)
	}

	finished := strings.Replace(partial, "Good morning friend", "Bom dia, amigo", 1)
	writeFile(t, path, finished)
	again := &fakeProvider{}
	j, err := runJob(t, cfg, mem, again)
	if err != nil {
		t.Fatal(err)
	}
	if files := j.Snapshot().Files; len(files) != 0 || len(again.received()) != 0 {
		t.Errorf("arquivos refeitos = %+v, textos enviados = %q", files, again.received())
	}
	if got := read(t, path); got != finished {
		t.Errorf("o trabalho manual foi trocado: %s", got)
	}
}
