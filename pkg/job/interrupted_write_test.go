package job

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
)

// interruptWrite roda o job com um destino impossível de substituir: a gravação para
// nele, depois de trocar os arquivos anteriores.
func interruptWrite(t *testing.T, cfg Config, mem *memory.TranslationMemory, rel string) {
	t.Helper()
	out := cmp.Or(cfg.OutputDir, cfg.GamePath)
	blocked := filepath.Join(out, filepath.FromSlash(rel))
	var space int64
	saved, readErr := os.ReadFile(blocked)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		t.Fatal(readErr)
	}
	bus := &correctionsBus{Bus: event.NewBus(), hook: func(_ event.EventType, data any) {
		// Só nesta fase o contêiner já está fechado, e o Windows deixa removê-lo.
		if p, ok := data.(event.PhaseChangedEvent); ok && p.Message == i18n.T("job_writing") {
			reserved, err := os.Stat(filepath.Join(out, reserveName))
			if err = errors.Join(err, os.RemoveAll(blocked), os.MkdirAll(filepath.Join(blocked, "x"), 0o755)); err != nil {
				t.Error(err)
				return
			}
			space = reserved.Size()
		}
	}}
	t.Cleanup(bus.Close)
	if err := NewJob(cfg, bus, mem, &fakeProvider{}).Run(context.Background()); err == nil {
		t.Fatalf("a gravação deveria parar em %s", rel)
	}
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	// Num disco cheio, o metadado só cabe no espaço reservado antes da gravação.
	if info, err := os.Stat(metadata.Path(out)); err == nil && info.Size() > space {
		t.Errorf("o metadado tem %d bytes, e só %d foram reservados", info.Size(), space)
	}
	if _, err := os.Stat(filepath.Join(out, reserveName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a reserva deveria ter saído do disco: %v", err)
	}
	if readErr == nil {
		correctionsWriteFiles(t, out, map[string]string{rel: string(saved)})
	}
}

// interruptGames são os jogos dos testes: cada um tem o mesmo texto em a, b e c.
func interruptGames() map[string]struct {
	write func(t *testing.T, game string)
	check func(t *testing.T, game, want string)
} {
	rels := []string{"data/a.json", "data/b.json", "data/c.json"}
	type kind = struct {
		write func(t *testing.T, game string)
		check func(t *testing.T, game, want string)
	}
	loose := func(t *testing.T, game, want string) {
		for _, rel := range rels {
			if got := read(t, filepath.Join(game, filepath.FromSlash(rel))); got != `{"text":"`+want+`"}` {
				t.Errorf("%s = %s, quer %s", rel, got, want)
			}
		}
	}
	return map[string]kind{
		"arquivos soltos": {
			write: func(t *testing.T, game string) {
				for _, rel := range rels {
					correctionsWriteFiles(t, game, map[string]string{rel: `{"text":"祝福"}`})
				}
			},
			check: loose,
		},
		// "Game.pck" vem antes de "data/" na ordem dos nomes.
		"pacote do Godot": {
			write: func(t *testing.T, game string) {
				var files []godottest.File
				for _, rel := range rels {
					files = append(files, godottest.File{Path: rel, Data: []byte(`{"text":"祝福"}`)})
				}
				correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0, files...))})
			},
			check: func(t *testing.T, game, want string) {
				loose(t, game, want)
				for _, rel := range rels {
					correctionsCheckPack(t, game, map[string]string{rel: `{"text":"` + want + `"}`})
				}
			},
		},
	}
}

func interruptConfig(game string) Config {
	cfg := baseConfig(game)
	if _, err := os.Stat(filepath.Join(game, "Game.pck")); err != nil {
		cfg.Extractor = "json"
	}
	return cfg
}

// Um disco cheio ou um arquivo bloqueado para a gravação no meio. A execução seguinte
// não pode tomar os arquivos já trocados por originais: eles ficariam com o texto
// anterior, e nem outra tradução completa os consertaria.
func TestNextRunRepairsAnInterruptedWrite(t *testing.T) {
	for kind, g := range interruptGames() {
		for _, again := range []bool{false, true} {
			for _, incremental := range []bool{false, true} {
				name := kind + map[bool]string{false: "/primeira tradução", true: "/segunda tradução"}[again] +
					map[bool]string{false: "/completa", true: "/incremental"}[incremental]
				t.Run(name, func(t *testing.T) {
					game := filepath.Join(t.TempDir(), "Iria")
					g.write(t, game)
					mem := newMemory(t)
					cfg := interruptConfig(game)
					if again {
						correctionsRun(t, cfg, mem)
					}
					correctionsLock(t, mem, map[string]string{"祝福": "Dom"})
					interruptWrite(t, cfg, mem, "data/b.json")
					if got := read(t, filepath.Join(game, "data", "a.json")); got != `{"text":"Dom"}` {
						t.Fatalf("data/a.json deveria estar gravado: %s", got)
					}

					correctionsLock(t, mem, map[string]string{"祝福": "Graça"})
					cfg.Incremental = incremental
					correctionsRun(t, cfg, mem)
					g.check(t, game, "Graça")
				})
			}
		}
	}
}

// Quando só o contêiner falha, os arquivos soltos já têm o texto novo, mas o jogo lê
// o contêiner: a incremental seguinte precisa refazê-lo.
func TestIncrementalRunRebuildsAContainerThatWasNotWritten(t *testing.T) {
	g := interruptGames()["pacote do Godot"]
	game := filepath.Join(t.TempDir(), "Iria")
	g.write(t, game)
	mem := newMemory(t)
	cfg := interruptConfig(game)
	interruptWrite(t, cfg, mem, "Game.pck")
	cfg.Incremental = true
	correctionsRun(t, cfg, mem)
	g.check(t, game, "PT[祝福]")
}

// Sem backup, o arquivo já trocado não tem mais original e fica como está; os outros
// ainda precisam ser traduzidos.
func TestNextRunFinishesAnInterruptedWriteWithoutBackup(t *testing.T) {
	g := interruptGames()["arquivos soltos"]
	game := filepath.Join(t.TempDir(), "Iria")
	g.write(t, game)
	mem := newMemory(t)
	cfg := interruptConfig(game)
	cfg.BackupEnabled = false
	interruptWrite(t, cfg, mem, "data/b.json")
	cfg.Incremental = true
	correctionsRun(t, cfg, mem)
	g.check(t, game, "PT[祝福]")
}

// Só os arquivos trocados pela execução ganham hash novo: com ele, uma edição à mão
// num arquivo que ela não chegou a gravar passaria por tradução dela e se perderia.
func TestInterruptedWriteKeepsHandEdits(t *testing.T) {
	for _, incremental := range []bool{false, true} {
		g := interruptGames()["arquivos soltos"]
		game := filepath.Join(t.TempDir(), "Iria")
		g.write(t, game)
		mem := newMemory(t)
		cfg := interruptConfig(game)
		correctionsRun(t, cfg, mem)
		correctionsWriteFiles(t, game, map[string]string{"data/c.json": `{"text":"Editado à mão"}`})
		interruptWrite(t, cfg, mem, "data/b.json")
		cfg.Incremental = incremental
		correctionsRun(t, cfg, mem)
		if got := read(t, filepath.Join(game, "data", "c.json")); !strings.Contains(got, "Editado à mão") {
			t.Errorf("incremental=%v: a edição foi trocada: %s", incremental, got)
		}
	}
}

// O backup não tem o texto que uma atualização do jogo ou uma edição à mão trouxe: um
// arquivo assim, já trocado quando a gravação parou, não pode ser refeito a partir dele.
func TestInterruptedWriteKeepsContentTheBackupDoesNotHave(t *testing.T) {
	for name, before := range map[string]string{"com texto": `{"text":"祝福"}`, "sem texto": `{"id":1}`} {
		for _, incremental := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/incremental=%v", name, incremental), func(t *testing.T) {
				g := interruptGames()["arquivos soltos"]
				game := filepath.Join(t.TempDir(), "Iria")
				g.write(t, game)
				correctionsWriteFiles(t, game, map[string]string{"data/a.json": before})
				mem := newMemory(t)
				cfg := interruptConfig(game)
				correctionsRun(t, cfg, mem)
				correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"text":"祝福","name":"新章"}`})
				interruptWrite(t, cfg, mem, "data/b.json")
				cfg.Incremental = incremental
				correctionsRun(t, cfg, mem)
				got := read(t, filepath.Join(game, "data", "a.json"))
				if !strings.Contains(got, "新章") {
					t.Errorf("o texto novo se perdeu: %s", got)
				}
				if incremental && got != `{"text":"PT[祝福]","name":"PT[新章]"}` {
					t.Errorf("a incremental não deveria traduzir a tradução: %s", got)
				}
			})
		}
	}
}

// Um arquivo que não teve texto traduzido também tem no metadado o hash do jogo, e não
// o de uma tradução: atualizado depois do backup, o conteúdo novo só existe no jogo.
func TestInterruptedWriteKeepsAnUpdatedFileThatHadNoText(t *testing.T) {
	for _, incremental := range []bool{false, true} {
		g := interruptGames()["arquivos soltos"]
		game := filepath.Join(t.TempDir(), "Iria")
		g.write(t, game)
		correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"name":"旧章","v":1}`})
		mem := newMemory(t)
		cfg := interruptConfig(game)
		cfg.ExtractorOptions = map[string]string{formats.OptJSONKeys: "text"}
		correctionsRun(t, cfg, mem)
		correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"name":"新章","v":2}`})
		correctionsRun(t, cfg, mem)
		cfg.ExtractorOptions = map[string]string{formats.OptJSONKeys: "text,name"}
		interruptWrite(t, cfg, mem, "data/b.json")
		cfg.Incremental = incremental
		correctionsRun(t, cfg, mem)
		if got := read(t, filepath.Join(game, "data", "a.json")); !strings.Contains(got, "新章") || !strings.Contains(got, `"v":2`) {
			t.Errorf("incremental=%v: a atualização se perdeu: %s", incremental, got)
		}
	}
}

// Um arquivo que perdeu os textos numa atualização não é gravado pela execução, e a
// interrupção não pode marcá-lo para ser refeito a partir do backup.
func TestInterruptedWriteLeavesFilesWithoutTextAlone(t *testing.T) {
	for _, incremental := range []bool{false, true} {
		g := interruptGames()["arquivos soltos"]
		game := filepath.Join(t.TempDir(), "Iria")
		g.write(t, game)
		mem := newMemory(t)
		cfg := interruptConfig(game)
		correctionsRun(t, cfg, mem)
		correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"id":2}`})
		correctionsRun(t, cfg, mem)
		interruptWrite(t, cfg, mem, "data/c.json")
		cfg.Incremental = incremental
		correctionsRun(t, cfg, mem)
		if got := read(t, filepath.Join(game, "data", "a.json")); got != `{"id":2}` {
			t.Errorf("incremental=%v: data/a.json = %s", incremental, got)
		}
	}
}

// Sem backup, um contêiner bloqueado pelo jogo aberto para a gravação antes de qualquer
// arquivo solto: a execução seguinte ainda lê os originais de dentro dele.
func TestNextRunWithoutBackupRecoversFromALockedContainer(t *testing.T) {
	g := interruptGames()["pacote do Godot"]
	game := filepath.Join(t.TempDir(), "Iria")
	g.write(t, game)
	mem := newMemory(t)
	cfg := interruptConfig(game)
	cfg.BackupEnabled = false
	correctionsLock(t, mem, map[string]string{"祝福": "祈り"})
	interruptWrite(t, cfg, mem, "Game.pck")
	correctionsRun(t, cfg, mem)
	g.check(t, game, "祈り")
}

// Numa pasta de saída separada, os originais continuam na entrada, com ou sem backup.
func TestNextRunRepairsAnInterruptedWriteInASeparateOutput(t *testing.T) {
	for _, incremental := range []bool{false, true} {
		game := filepath.Join(t.TempDir(), "Iria")
		g := interruptGames()["arquivos soltos"]
		g.write(t, game)
		mem := newMemory(t)
		correctionsLock(t, mem, map[string]string{"祝福": "Dom"})
		cfg := interruptConfig(game)
		cfg.OutputDir, cfg.BackupEnabled = filepath.Join(t.TempDir(), "saida"), false
		correctionsRun(t, cfg, mem)
		correctionsLock(t, mem, map[string]string{"祝福": "Luz"})
		interruptWrite(t, cfg, mem, "data/b.json")
		correctionsLock(t, mem, map[string]string{"祝福": "Graça"})
		cfg.Incremental = incremental
		correctionsRun(t, cfg, mem)
		g.check(t, cfg.OutputDir, "Graça")
	}
}

// Uma execução sem backup lê a tradução anterior. Se ela para no meio, o original
// continua no backup antigo, e é dele que a próxima com backup precisa partir.
func TestFullRunReturnsToAnOldBackupAfterAnInterruptedWriteWithoutBackup(t *testing.T) {
	g := interruptGames()["arquivos soltos"]
	game := filepath.Join(t.TempDir(), "Iria")
	g.write(t, game)
	mem := newMemory(t)
	cfg := interruptConfig(game)
	correctionsRun(t, cfg, mem)
	cfg.BackupEnabled = false
	interruptWrite(t, cfg, mem, "data/b.json")
	cfg.BackupEnabled = true
	correctionsRun(t, cfg, mem)
	g.check(t, game, "PT[祝福]")
}

// A entrada pode ser mais nova que o backup. Com a saída separada ela não muda, e o
// arquivo trocado é refeito a partir dela.
func TestIncrementalRunRepairsASeparateOutputWithAnOldBackup(t *testing.T) {
	g := interruptGames()["arquivos soltos"]
	game := filepath.Join(t.TempDir(), "Iria")
	g.write(t, game)
	mem := newMemory(t)
	cfg := interruptConfig(game)
	cfg.OutputDir = filepath.Join(t.TempDir(), "saida")
	correctionsRun(t, cfg, mem)
	correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"text":"祝福","name":"新章"}`})
	correctionsLock(t, mem, map[string]string{"祝福": "Luz"})
	interruptWrite(t, cfg, mem, "data/b.json")
	correctionsLock(t, mem, map[string]string{"祝福": "Graça"})
	cfg.Incremental = true
	correctionsRun(t, cfg, mem)
	if got := read(t, filepath.Join(cfg.OutputDir, "data", "a.json")); got != `{"text":"Graça","name":"PT[新章]"}` {
		t.Errorf("data/a.json = %s", got)
	}
}

// interruptWrite confere se o metadado cabe na reserva; com poucos arquivos, a parte
// fixa dela esconderia uma conta errada por arquivo.
func TestInterruptedWriteReservesSpaceForEveryFile(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	for i := range 60 {
		correctionsWriteFiles(t, game, map[string]string{fmt.Sprintf("data/%02d.json", i): `{"text":"祝福"}`})
	}
	mem := newMemory(t)
	cfg := interruptConfig(game)
	interruptWrite(t, cfg, mem, "data/59.json")
	correctionsRun(t, cfg, mem)
	// Numa incremental, quase todo o metadado vem da execução anterior.
	correctionsWriteFiles(t, game, map[string]string{"data/60.json": `{"text":"祝福"}`, "data/61.json": `{"text":"祝福"}`})
	cfg.Incremental = true
	interruptWrite(t, cfg, mem, "data/61.json")

	cfg = interruptConfig(game)
	cfg.OutputDir = filepath.Join(t.TempDir(), "saida")
	interruptWrite(t, cfg, mem, "data/59.json")
}

func TestWriteInterruptedBeforeTheFirstFileChangesNothing(t *testing.T) {
	g := interruptGames()["arquivos soltos"]
	game := filepath.Join(t.TempDir(), "Iria")
	g.write(t, game)
	mem := newMemory(t)
	cfg := interruptConfig(game)
	correctionsRun(t, cfg, mem)
	before := correctionsHashes(t, game)
	meta := read(t, filepath.Join(game, ".slime", "meta.json"))
	correctionsLock(t, mem, map[string]string{"祝福": "Dom"})
	interruptWrite(t, cfg, mem, "data/a.json")
	if !maps.Equal(before, correctionsHashes(t, game)) || read(t, filepath.Join(game, ".slime", "meta.json")) != meta {
		t.Error("nada foi gravado, e o jogo e o metadado deveriam estar iguais")
	}
}
