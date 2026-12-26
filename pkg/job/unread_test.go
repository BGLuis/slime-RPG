package job

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/extractor/unity/unitytest"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

const unreadFile = "Game_Data/StreamingAssets/Languages/es_translation.tjson"

// unreadGame grava o jogo sintético sem os arquivos de remove e sem as classes de missing nas DLLs.
func unreadGame(t *testing.T, remove []string, missing ...string) string {
	t.Helper()
	game := unitytest.Game()
	for _, name := range remove {
		delete(game, "Game_Data/"+name)
	}
	for _, asm := range unitytest.Assemblies() {
		asm.Types = slices.DeleteFunc(asm.Types, func(typ unitytest.Type) bool { return slices.Contains(missing, typ.Name) })
		game["Game_Data/Managed/"+asm.Name+".dll"].Data = asm.Build()
	}
	root := filepath.Join(t.TempDir(), "Hero")
	if err := os.CopyFS(root, game); err != nil {
		t.Fatal(err)
	}
	return root
}

func unreadCheck(t *testing.T, j *Job, status event.StatusType, recorded, class string) {
	t.Helper()
	snap := j.Snapshot()
	if len(snap.Files) != 1 || snap.Files[0].Path != unreadFile {
		t.Fatalf("arquivos = %+v, esperava só %s", snap.Files, unreadFile)
	}
	f := snap.Files[0]
	if named := strings.Contains(f.Message, "Textos não lidos"); named != (class != "") || !strings.Contains(f.Message, class) {
		t.Errorf("mensagem = %q, esperava a classe %q", f.Message, class)
	}
	if f.Status != status || snap.ExitCode != 0 {
		t.Errorf("status %s e saída %d, esperava %s e 0", f.Status, snap.ExitCode, status)
	}
	meta := metadata.Load(j.cfg.GamePath)
	if meta == nil || meta.Files[unreadFile].Status != recorded {
		t.Errorf("metadado = %+v, esperava %s", meta, recorded)
	}
}

// Os textos de uma classe não lida podem faltar na tradução, e sem o aviso nada diz por quê.
func TestFileMessageNamesTheClassesThatCouldNotBeRead(t *testing.T) {
	const scenes, dialogues = "ANToolkit.Level.SceneList", "Asuna.Dialogues.Dialogue"

	t.Run("sucesso, correção e memória", func(t *testing.T) {
		cfg, mem := baseConfig(unreadGame(t, nil, scenes)), newMemory(t)
		j := correctionsRun(t, cfg, mem)
		unreadCheck(t, j, event.StatusSuccess, metadata.StatusSuccess, scenes)
		correctionsApply(t, j, "It is dark up here.", "Está escuro aqui em cima.")
		correctionsWrite(t, j, 1)
		unreadCheck(t, j, event.StatusSuccess, metadata.StatusSuccess, scenes)
		unreadCheck(t, correctionsRun(t, cfg, mem), event.StatusCached, metadata.StatusSuccess, scenes)
	})

	keep := func(text string) provider.Provider {
		return &damageProvider{damage: func(s string) string {
			if s == text {
				return s
			}
			return "PT " + s
		}}
	}
	for _, tc := range []struct {
		name     string
		remove   []string
		missing  []string
		prov     provider.Provider
		status   event.StatusType
		recorded string
		class    string
	}{
		{"parcial", nil, []string{dialogues}, keep("Credits"), event.StatusPartial, metadata.StatusPartial, dialogues},
		{"sem textos", []string{"level0", "resources.assets", "StreamingAssets/aa/StandaloneWindows64/story.bundle"}, []string{scenes},
			&fakeProvider{}, event.StatusIgnore, "", scenes},
		{"tudo lido", nil, nil, &fakeProvider{}, event.StatusSuccess, metadata.StatusSuccess, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j, err := runJob(t, baseConfig(unreadGame(t, tc.remove, tc.missing...)), newMemory(t), tc.prov)
			if err != nil {
				t.Fatal(err)
			}
			unreadCheck(t, j, tc.status, tc.recorded, tc.class)
		})
	}
}

// A mensagem ocupa uma linha: um jogo com muitas classes não lidas não pode escondê-la.
func TestFileMessageLimitsTheClassesNamed(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	classes := []string{"A", "B", "C", "D", "E"}
	for lang, want := range map[i18n.Lang][]string{
		i18n.PT: {"ok", "Textos não lidos: A, B, C (classes do jogo). ok", "Textos não lidos: A, B, C e mais 1 (classes do jogo). ok", "Textos não lidos: A, B, C e mais 2 (classes do jogo). ok"},
		i18n.EN: {"ok", "Texts not read: A, B, C (game classes). ok", "Texts not read: A, B, C and 1 more (game classes). ok", "Texts not read: A, B, C and 2 more (game classes). ok"},
	} {
		i18n.Set(lang)
		for i, count := range []int{0, 3, 4, 5} {
			if got := unreadUpdate(t, event.StatusSuccess, classes[:count]).Message; got != want[i] {
				t.Errorf("%s, %d classes: %q, esperava %q", lang, count, got, want[i])
			}
		}
	}
}

// unreadUpdate exige que o evento, de onde a CLI tira a mensagem, diga o mesmo que o Snapshot.
func unreadUpdate(t *testing.T, status event.StatusType, classes []string) FileProgress {
	t.Helper()
	bus := &messagesBus{Bus: event.NewBus()}
	defer bus.Close()
	j := NewJob(Config{}, bus, nil, nil)
	j.initFiles([]formats.File{{Rel: unreadFile}})
	j.setUnread(unreadFile, classes)
	j.updateFile(unreadFile, status, "ok", 1, 1)
	f := j.Snapshot().Files[0]
	if !slices.Equal(bus.texts, []string{f.Message}) {
		t.Errorf("%s: eventos %q, esperava só %q", status, bus.texts, f.Message)
	}
	return f
}

// Um erro diz mais que as classes não lidas, e um arquivo em andamento ainda não tem resultado.
func TestOnlyAFinishedFileNamesTheClassesThatCouldNotBeRead(t *testing.T) {
	for status, named := range map[event.StatusType]bool{
		event.StatusSuccess: true, event.StatusCached: true, event.StatusPartial: true, event.StatusIgnore: true,
		event.StatusError: false, event.StatusProcessing: false, event.StatusWaiting: false,
	} {
		f := unreadUpdate(t, status, []string{"T.Lost"})
		if strings.Contains(f.Message, "T.Lost") != named || (f.Outcome != "") != named {
			t.Errorf("%s: mensagem %q e resultado %q; esperava o aviso: %v", status, f.Message, f.Outcome, named)
		}
	}
}

// A verificação pós-tradução troca a mensagem do arquivo depois da injeção.
func TestRevertedFileStillNamesTheClassesThatCouldNotBeRead(t *testing.T) {
	j := NewJob(baseConfig(t.TempDir()), nil, nil, nil)
	j.initFiles([]formats.File{{Rel: unreadFile}})
	j.setUnread(unreadFile, []string{"T.Lost"})
	j.updateFile(unreadFile, event.StatusSuccess, "ok", 1, 1)
	j.markReverted(unreadFile)
	if got := j.Snapshot().Files[0]; got.Status != event.StatusPartial || strings.Count(got.Message, "T.Lost") != 1 {
		t.Errorf("arquivo = %+v, esperava parcial com a classe citada uma vez", got)
	}
}

// A estimativa extrai os textos antes de o job ter a lista de arquivos.
func TestEstimateOfAGameWithClassesThatCannotBeRead(t *testing.T) {
	cfg := baseConfig(unreadGame(t, nil, "ANToolkit.Level.SceneList"))
	est, err := NewJob(cfg, nil, newMemory(t), &fakeProvider{}).Estimate(t.Context())
	if err != nil || est.SegmentsTotal == 0 {
		t.Errorf("Estimate = %+v, %v; esperava os textos das outras classes", est, err)
	}
}
