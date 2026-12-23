package job

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

// messagesBus guarda o que o job publica; hook roda na goroutine de quem publica.
type messagesBus struct {
	event.Bus
	hook func(event.PhaseChangedEvent)

	mu     sync.Mutex
	texts  []string // mensagens mostradas ao usuário
	stable []string // valores que scripts leem do JSON
}

func (b *messagesBus) PublishEvent(kind event.EventType, data any) {
	b.mu.Lock()
	switch e := data.(type) {
	case event.PhaseChangedEvent:
		b.texts = append(b.texts, e.Message)
		b.stable = append(b.stable, fmt.Sprint(kind, " ", e.Phase))
	case event.FileStatusEvent:
		b.texts = append(b.texts, e.Message)
		b.stable = append(b.stable, fmt.Sprint(kind, " ", e.File, " ", e.Status))
	case event.ProviderThrottledEvent:
		b.texts = append(b.texts, e.Message)
		b.stable = append(b.stable, fmt.Sprint(kind, " ", e.Provider))
	}
	b.mu.Unlock()
	if e, ok := data.(event.PhaseChangedEvent); ok && b.hook != nil {
		b.hook(e)
	}
}

func (b *messagesBus) run(ctx context.Context, t *testing.T, cfg Config, prov provider.Provider) {
	t.Helper()
	j := NewJob(cfg, b, newMemory(t), prov)
	b.runJob(ctx, j)
}

func (b *messagesBus) runJob(ctx context.Context, j *Job) {
	_ = j.Run(ctx)
	for _, f := range j.Snapshot().Files {
		b.texts = append(b.texts, f.Message)
	}
}

// messagesBlock ocupa rel, na pasta de processamento, com uma pasta ou um
// arquivo, para que a gravação do job ali falhe em qualquer sistema.
func messagesBlock(t *testing.T, b *messagesBus, rel string, dir bool) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	var once sync.Once
	b.hook = func(e event.PhaseChangedEvent) {
		if e.Phase != event.PhaseCommitting {
			return
		}
		once.Do(func() {
			found, _ := filepath.Glob(filepath.Join(tmp, "slime_ws_*", "process"))
			if len(found) != 1 {
				t.Errorf("pasta de processamento = %q", found)
				return
			}
			path := filepath.Join(found[0], filepath.FromSlash(rel))
			err := os.MkdirAll(filepath.Dir(path), 0o755)
			if err == nil && dir {
				err = os.Mkdir(path, 0o755)
			} else if err == nil {
				err = os.WriteFile(path, nil, 0o644)
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
}

// messagesCheckGame é um jogo que a verificação pós-tradução reconhece, com um
// arquivo quebrado: sem backup ela não tem como consertá-lo.
func messagesCheckGame(t *testing.T) Config {
	t.Helper()
	game := filepath.Join(t.TempDir(), "Hero")
	correctionsWriteFiles(t, game, map[string]string{
		"data/System.json": "{quebrado",
		"data/Map001.json": mapJSON,
		"js/rpg_core.js":   "",
	})
	cfg := baseConfig(game)
	cfg.BackupEnabled = false
	cfg.ValidateRuntime = true
	return cfg
}

// Os nomes dos cenários entram no caminho do jogo, que aparece nas mensagens de
// erro: por isso não têm acento.
var messagesScenarios = []struct {
	name string
	want []string // chaves que provam que o cenário passou pelo caminho
	run  func(t *testing.T, b *messagesBus)

	// fromValidator marca os cenários em que a mensagem leva um texto de
	// pkg/validator, que só existe em português.
	fromValidator bool
}{
	{
		name: "new translation",
		want: []string{
			"job_scanning", "job_backup", "job_extracting", "job_file_extracted", "job_memory_lookup",
			"job_translating", "job_memory_save", "job_preparing", "job_file_done", "job_file_no_texts",
			"job_writing", "job_metadata", "job_finished",
		},
		run: func(t *testing.T, b *messagesBus) {
			b.run(t.Context(), t, baseConfig(writeGame(t)), &fakeProvider{})
		},
	},
	{
		name: "memory",
		want: []string{"job_memory_apply", "job_file_cached"},
		run: func(t *testing.T, b *messagesBus) {
			cfg, mem := baseConfig(writeGame(t)), newMemory(t)
			correctionsRun(t, cfg, mem)
			b.runJob(t.Context(), NewJob(cfg, b, mem, &fakeProvider{}))
		},
	},
	{
		name: "partial",
		want: []string{"job_file_partial"},
		run: func(t *testing.T, b *messagesBus) {
			b.run(t.Context(), t, baseConfig(writeGame(t)), &damageProvider{damage: func(s string) string {
				if s == "こんにちは" {
					return s
				}
				return "PT " + s
			}})
		},
	},
	{
		name: "incremental without metadata",
		want: []string{"job_no_metadata"},
		run: func(t *testing.T, b *messagesBus) {
			cfg := baseConfig(writeGame(t))
			cfg.Incremental = true
			b.run(t.Context(), t, cfg, &fakeProvider{})
		},
	},
	{
		name: "extraction error",
		want: []string{"job_file_extract_fail"},
		run: func(t *testing.T, b *messagesBus) {
			game := writeGame(t)
			correctionsWriteFiles(t, game, map[string]string{"www/data/Map001.json": "{quebrado"})
			b.run(t.Context(), t, baseConfig(game), &fakeProvider{})
		},
	},
	{
		name: "save error",
		want: []string{"job_file_save_fail"},
		run: func(t *testing.T, b *messagesBus) {
			messagesBlock(t, b, "www", false)
			// Só em outra pasta o job grava também os arquivos sem texto.
			cfg := baseConfig(writeGame(t))
			cfg.OutputDir = filepath.Join(t.TempDir(), "out")
			b.run(t.Context(), t, cfg, &fakeProvider{})
		},
	},
	{
		name: "metadata error",
		want: []string{"job_metadata_fail"},
		run: func(t *testing.T, b *messagesBus) {
			game := writeGame(t)
			correctionsWriteFiles(t, game, map[string]string{metadata.DirName: ""})
			b.run(t.Context(), t, baseConfig(game), &fakeProvider{})
		},
	},
	{
		name: "wolf container",
		want: []string{"job_file_font", "job_repack_fail"},
		run: func(t *testing.T, b *messagesBus) {
			game, _ := writePackedGame(t)
			cfg := baseConfig(game)
			cfg.ExtractorOptions = map[string]string{formats.OptWolfRepackMode: "true", formats.OptWolfTargetFont: "Arial"}
			messagesBlock(t, b, "Data/Data.wolf", true)
			b.run(t.Context(), t, cfg, &fakeProvider{})
		},
	},
	{
		name: "godot container",
		want: []string{"job_rebuild_fail"},
		run: func(t *testing.T, b *messagesBus) {
			game := filepath.Join(t.TempDir(), "Iria")
			correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
				godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔。"}`)},
			))})
			messagesBlock(t, b, "Game.pck.tmp", true)
			b.run(t.Context(), t, baseConfig(game), &fakeProvider{})
		},
	},
	{
		name: "language plugin",
		want: []string{"job_file_language"},
		run: func(t *testing.T, b *messagesBus) {
			game := filepath.Join(t.TempDir(), "Hero")
			correctionsWriteFiles(t, game, map[string]string{
				"index.html":                        "<html></html>",
				"package.json":                      `{"name":"hero"}`,
				"data/System.json":                  `{"gameTitle":"勇者"}`,
				"data/Hakubox-Translate-zh-CN.json": `{"勇者":"勇者","剣":"剣"}`,
				"data/Hakubox-Translate-en-US.json": `{"勇者":"Hero","剣":"Sword"}`,
				"js/plugins.js": `var $plugins =
[
{"name":"Hakubox_Translate","status":true,"description":"","parameters":{"languages":"[\"{\\\"code\\\":\\\"zh-CN\\\",\\\"label\\\":\\\"简体中文\\\"}\",\"{\\\"code\\\":\\\"en-US\\\",\\\"label\\\":\\\"English\\\"}\"]","defaultLanguageIndex":"0","defaultDevLanguage":"zh-CN"}}
];
`,
			})
			cfg := baseConfig(game)
			cfg.SourceLang = "en"
			b.run(t.Context(), t, cfg, &fakeProvider{})
		},
	},
	{
		name: "rate limit",
		want: []string{"job_throttled", "job_file_partial", "job_interrupted"},
		run: func(t *testing.T, b *messagesBus) {
			b.run(t.Context(), t, baseConfig(writeGame(t)), &fakeProvider{fail: provider.ErrRateLimited})
		},
	},
	{
		name: "pause",
		want: []string{"job_paused", "job_resumed", "job_finished"},
		run: func(t *testing.T, b *messagesBus) {
			var j *Job
			j = NewJob(baseConfig(writeGame(t)), b, newMemory(t), &damageProvider{damage: func(s string) string {
				j.Pause()
				j.Resume()
				return "PT " + s
			}})
			b.runJob(t.Context(), j)
		},
	},
	{
		name: "canceled before extraction",
		want: []string{"job_file_queued", "job_interrupted"},
		run: func(t *testing.T, b *messagesBus) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			b.run(ctx, t, baseConfig(writeGame(t)), &fakeProvider{})
		},
	},
	{
		name: "canceled check",
		want: []string{"job_check", "job_check_fail"},
		run: func(t *testing.T, b *messagesBus) {
			cfg := messagesCheckGame(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			// Com o metadado gravado só falta a verificação.
			b.hook = func(e event.PhaseChangedEvent) {
				if metadata.Load(cfg.GamePath) != nil {
					cancel()
				}
			}
			b.run(ctx, t, cfg, &fakeProvider{})
		},
	},
	{
		name:          "check errors",
		want:          []string{"job_check_errors", "job_interrupted"},
		fromValidator: true,
		run: func(t *testing.T, b *messagesBus) {
			b.run(t.Context(), t, messagesCheckGame(t), &fakeProvider{})
		},
	},
	{
		name:          "guarded text",
		want:          []string{"job_guard"},
		fromValidator: true,
		run: func(t *testing.T, b *messagesBus) {
			game := writeGame(t)
			correctionsWriteFiles(t, game, map[string]string{
				"www/img/pictures/勇者.png": "png",
				"www/js/plugins.js":       "var $plugins =\n[\n{\"name\":\"P\",\"status\":true,\"description\":\"\",\"parameters\":{\"Title Text\":\"勇者\"}}\n];\n",
			})
			b.run(t.Context(), t, baseConfig(game), &fakeProvider{})
		},
	},
}

// messagesTable devolve, por chave job_*, a expressão que casa com o texto dela
// já formatado. As chaves saem do fonte porque a tabela não é exportada. job_game
// fica fora: é um nome provisório, não uma mensagem, e casaria com caminhos.
func messagesTable(t *testing.T, lang i18n.Lang) map[string]string {
	t.Helper()
	table := map[string]string{}
	source := read(t, filepath.Join("..", "i18n", "pt.go"))
	for _, m := range regexp.MustCompile(`(?m)^\s*"(job_\w+)":`).FindAllStringSubmatch(source, -1) {
		if m[1] == "job_game" {
			continue
		}
		text := regexp.QuoteMeta(i18n.TrIn(lang, m[1]))
		table[m[1]] = strings.NewReplacer("%d", `\d+`, "%s", `(?s:.+)`, "%v", `(?s:.+)`).Replace(text)
	}
	if len(table) == 0 {
		t.Fatal("nenhuma chave job_* em pkg/i18n/pt.go")
	}
	return table
}

// Uma mensagem fixa no código não está na tabela inglesa e falha aqui, esteja ela
// na tabela portuguesa ou não.
func TestJobMessagesFollowTheInterfaceLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })

	other := map[i18n.Lang]i18n.Lang{i18n.EN: i18n.PT, i18n.PT: i18n.EN}
	accents := regexp.MustCompile(`[áàâãéêíóôõúçÁÀÂÃÉÊÍÓÔÕÚÇ]`)
	for _, sc := range messagesScenarios {
		t.Run(sc.name, func(t *testing.T) {
			stable := map[i18n.Lang][]string{}
			for lang, foreign := range other {
				i18n.Set(lang)
				b := &messagesBus{Bus: event.NewBus()}
				sc.run(t, b)
				b.Close()
				slices.Sort(b.stable)
				stable[lang] = b.stable

				own, wrong := messagesTable(t, lang), messagesTable(t, foreign)
				var all []string
				for _, re := range own {
					all = append(all, re)
				}
				known := regexp.MustCompile(`^(?:` + strings.Join(all, "|") + `)$`)
				for _, text := range b.texts {
					if !known.MatchString(text) {
						t.Errorf("%s: %q não é uma mensagem job_* da tabela", lang, text)
					}
					for key, re := range wrong {
						if re != own[key] && regexp.MustCompile(re).MatchString(text) {
							t.Errorf("%s: %q casa com %s em %s", lang, text, key, foreign)
						}
					}
					if lang == i18n.EN && !sc.fromValidator && accents.MatchString(text) {
						t.Errorf("%s: %q leva um trecho em português", lang, text)
					}
				}
				for _, key := range sc.want {
					if !slices.ContainsFunc(b.texts, regexp.MustCompile(own[key]).MatchString) {
						t.Errorf("%s: o cenário deveria publicar %s; mensagens: %q", lang, key, b.texts)
					}
				}
			}
			if !slices.Equal(stable[i18n.PT], stable[i18n.EN]) {
				t.Errorf("fase e status mudaram com o idioma:\npt %q\nen %q", stable[i18n.PT], stable[i18n.EN])
			}
		})
	}
}

func TestSnapshotNamesAnUndetectedGameInTheInterfaceLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	for lang, want := range map[i18n.Lang]string{i18n.PT: "Jogo", i18n.EN: "Game"} {
		i18n.Set(lang)
		if got := NewJob(Config{}, nil, nil, nil).Snapshot().GameName; got != want {
			t.Errorf("%s: GameName = %q, esperava %q", lang, got, want)
		}
	}
}
