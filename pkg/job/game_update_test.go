package job

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
)

func updateGame(t *testing.T) (string, Config) {
	t.Helper()
	game := filepath.Join(t.TempDir(), "Iria")
	interruptGames()["arquivos soltos"].write(t, game)
	return game, interruptConfig(game)
}

// O backup é de antes da atualização: refeita a partir dele, a tradução devolveria o
// jogo à versão antiga.
func TestFullRunsKeepAGameUpdate(t *testing.T) {
	game, cfg := updateGame(t)
	mem := newMemory(t)
	correctionsRun(t, cfg, mem)
	for _, version := range []string{"新章", "終章"} {
		correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"text":"` + version + `"}`, "data/new.json": `{"text":"` + version + `"}`})
		for i := range 3 {
			correctionsRun(t, cfg, mem)
			for _, rel := range []string{"data/a.json", "data/new.json"} {
				if got := read(t, filepath.Join(game, filepath.FromSlash(rel))); got != `{"text":"PT[`+version+`]"}` {
					t.Errorf("%s, execução %d: %s = %s", version, i+1, rel, got)
				}
			}
		}
	}
	if got := read(t, filepath.Join(game+"-ja", "data", "a.json")); got != `{"text":"祝福"}` {
		t.Errorf("o original do backup não pode mudar: %s", got)
	}
}

// Uma execução que não lê o arquivo não pode registrar o texto novo como tradução.
func TestIncrementalRunDoesNotTakeAnUpdateForItsOwnTranslation(t *testing.T) {
	game, cfg := updateGame(t)
	mem := newMemory(t)
	correctionsRun(t, cfg, mem)
	correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"text":"新章"}`})
	inc := cfg
	inc.Incremental = true
	correctionsMarkPartial(t, game, "data/b.json")
	correctionsRun(t, inc, mem)
	correctionsRun(t, cfg, mem)
	if got := read(t, filepath.Join(game, "data", "a.json")); got != `{"text":"PT[新章]"}` {
		t.Errorf("data/a.json = %s", got)
	}
}

// Restaurar o backup por uma versão nova do jogo é decisão do usuário e vale mais que
// a cópia guardada.
func TestReplacedBackupWinsOverTheKeptUpdate(t *testing.T) {
	game, cfg := updateGame(t)
	mem := newMemory(t)
	correctionsRun(t, cfg, mem)
	correctionsWriteFiles(t, game, map[string]string{"data/a.json": `{"text":"新章"}`})
	correctionsRun(t, cfg, mem)
	correctionsWriteFiles(t, game+"-ja", map[string]string{"data/a.json": `{"text":"終章"}`})
	correctionsRun(t, cfg, mem)
	if got := read(t, filepath.Join(game, "data", "a.json")); got != `{"text":"PT[終章]"}` {
		t.Errorf("data/a.json = %s", got)
	}
}

// Metadado de uma versão anterior do slime não tem source_sha256.
func TestFullRunReadsTheBackupWithOldMetadata(t *testing.T) {
	game, cfg := updateGame(t)
	mem := newMemory(t)
	correctionsRun(t, cfg, mem)
	meta := metadata.Load(game)
	for rel, f := range meta.Files {
		f.SourceSHA256 = ""
		meta.Files[rel] = f
	}
	if _, err := metadata.Save(game, meta); err != nil {
		t.Fatal(err)
	}
	correctionsLock(t, mem, map[string]string{"祝福": "Graça"})
	correctionsRun(t, cfg, mem)
	interruptGames()["arquivos soltos"].check(t, game, "Graça")
}

// Numa saída separada, o jogo de entrada nunca tem a tradução: o contêiner que uma
// incremental refaz precisa do que as execuções anteriores deixaram na saída.
func TestIncrementalRunKeepsTheContainerOfASeparateOutput(t *testing.T) {
	for _, repack := range []string{"false", "true"} {
		for _, partial := range []bool{false, true} {
			t.Run("repack="+repack+map[bool]string{false: "/nada a fazer", true: "/um arquivo"}[partial], func(t *testing.T) {
				game, _ := writePackedGame(t)
				cfg := baseConfig(game)
				cfg.OutputDir = filepath.Join(t.TempDir(), "saida")
				cfg.ExtractorOptions = map[string]string{formats.OptWolfRepackMode: repack}
				mem := newMemory(t)
				correctionsRun(t, cfg, mem)
				want := correctionsHashes(t, cfg.OutputDir)
				if partial {
					for rel := range metadata.Load(cfg.OutputDir).Files {
						correctionsMarkPartial(t, cfg.OutputDir, rel)
						break
					}
				}
				cfg.Incremental = true
				correctionsRun(t, cfg, mem)
				if got := correctionsHashes(t, cfg.OutputDir); !maps.Equal(got, want) {
					t.Error("a incremental mudou a saída já traduzida")
				}
			})
		}
	}
}

func TestIncrementalRunKeepsThePackOfASeparateOutput(t *testing.T) {
	for _, partial := range []bool{false, true} {
		g := interruptGames()["pacote do Godot"]
		game := filepath.Join(t.TempDir(), "Iria")
		g.write(t, game)
		cfg := interruptConfig(game)
		cfg.OutputDir = filepath.Join(t.TempDir(), "saida")
		mem := newMemory(t)
		correctionsRun(t, cfg, mem)
		if partial {
			correctionsMarkPartial(t, cfg.OutputDir, "data/b.json")
		}
		cfg.Incremental = true
		correctionsRun(t, cfg, mem)
		g.check(t, cfg.OutputDir, "PT[祝福]")
	}
}

// Duas chaves com o mesmo nome se escondem no jogo, e o Inject deixaria o objeto no
// original enquanto os valores que apontam para ele mudam.
func TestApplyCorrectionRefusesTheNameOfAnotherKey(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	pages := `{"id":"a","祝福":"遠い昔。","勇者":{"剣":"x"}}`
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/menu.json", Data: []byte(`{"page":"祝福"}`)},
		godottest.File{Path: "data/pages.json", Data: []byte(pages)},
	))})
	mem := newMemory(t)
	cfg := baseConfig(game)
	correctionsRun(t, cfg, mem)
	correctionsMarkPartial(t, game, "data/menu.json")
	for _, incremental := range []bool{false, true} {
		if cfg.Incremental = incremental; incremental {
			correctionsMarkPartial(t, game, "data/menu.json")
		}
		j := correctionsRun(t, cfg, mem)
		var id string
		for _, it := range j.SegmentsForReviewFiltered("all") {
			if it.Source == "祝福" {
				id = it.ID
			}
		}
		for _, taken := range []string{"id", "PT[勇者]"} {
			if err := j.ApplyCorrection(id, taken, false); !errors.Is(err, ErrNameTaken) {
				t.Errorf("incremental=%v, %q: err = %v, esperava ErrNameTaken", incremental, taken, err)
			}
			if got, _, _ := mem.Lookup(context.Background(), "ja", "pt", "google", "祝福"); got == taken {
				t.Error("a correção recusada não pode ficar na memória")
			}
		}
		// Livre: o original da outra chave já foi traduzido, e "剣" está em outro objeto.
		for _, free := range []string{"勇者", "PT[剣]", "Bênção"} {
			if err := j.ApplyCorrection(id, free, false); err != nil {
				t.Errorf("incremental=%v, %q: %v", incremental, free, err)
			}
		}
		correctionsWrite(t, j, 2)
		if got := correctionsReadPack(t, filepath.Join(game, "Game.pck"), "data/pages.json"); !strings.Contains(got, `"Bênção"`) {
			t.Errorf("data/pages.json = %s", got)
		}
	}
}

// O jogo lê do contêiner, e é ele que a atualização troca: a cópia solta que ficou da
// tradução anterior não pode voltar para dentro dele.
func TestRunsKeepAnUpdatedPack(t *testing.T) {
	for _, backup := range []bool{true, false} {
		for _, separate := range []bool{false, true} {
			for _, incremental := range []bool{false, true} {
				name := map[bool]string{true: "com backup", false: "sem backup"}[backup] +
					map[bool]string{true: "/saída separada", false: "/no lugar"}[separate] +
					map[bool]string{true: "/incremental", false: "/completa"}[incremental]
				t.Run(name, func(t *testing.T) {
					game := filepath.Join(t.TempDir(), "Iria")
					interruptGames()["pacote do Godot"].write(t, game)
					cfg := interruptConfig(game)
					cfg.BackupEnabled = backup
					out := game
					if separate {
						out = filepath.Join(t.TempDir(), "saida")
						cfg.OutputDir = out
					}
					mem := newMemory(t)
					correctionsRun(t, cfg, mem)
					correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
						godottest.File{Path: "data/a.json", Data: []byte(`{"text":"新章"}`)},
						godottest.File{Path: "data/b.json", Data: []byte(`{"id":2}`)},
						godottest.File{Path: "data/c.json", Data: []byte(`{"text":"祝福"}`)},
						godottest.File{Path: "data/d.json", Data: []byte(`{"text":"終章"}`)},
					))})
					cfg.Incremental = incremental
					for range 3 {
						correctionsRun(t, cfg, mem)
						want := map[string]string{
							"data/a.json": `{"text":"PT[新章]"}`,
							"data/b.json": `{"id":2}`,
							"data/c.json": `{"text":"PT[祝福]"}`,
							"data/d.json": `{"text":"PT[終章]"}`,
						}
						// Sem backup, a tradução no lugar apaga o único original: outra
						// completa traduziria a tradução.
						if !backup && !separate && !incremental {
							delete(want, "data/c.json")
							cfg.Incremental = true
						}
						correctionsCheckPack(t, out, want)
					}
				})
			}
		}
	}
}

// Uma cópia solta editada à mão continua valendo mais que o pacote, atualizado ou não.
func TestUpdatedPackKeepsAHandEditedFile(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	interruptGames()["pacote do Godot"].write(t, game)
	cfg := interruptConfig(game)
	mem := newMemory(t)
	correctionsRun(t, cfg, mem)
	correctionsWriteFiles(t, game, map[string]string{
		"data/a.json": `{"text":"Editado"}`,
		"Game.pck":    string(godottest.Pack(0, godottest.File{Path: "data/a.json", Data: []byte(`{"text":"新章"}`)})),
	})
	correctionsRun(t, cfg, mem)
	correctionsCheckPack(t, game, map[string]string{"data/a.json": `{"text":"Editado"}`})
}

// A gravação que atualiza o pacote parou no meio: a execução seguinte ainda precisa
// ver que ele é o da atualização.
func TestInterruptedWriteKeepsAnUpdatedPack(t *testing.T) {
	for _, incremental := range []bool{false, true} {
		for _, stop := range []string{"data/b.json", "Game.pck"} {
			game := filepath.Join(t.TempDir(), "Iria")
			g := interruptGames()["pacote do Godot"]
			g.write(t, game)
			cfg := interruptConfig(game)
			mem := newMemory(t)
			correctionsRun(t, cfg, mem)
			var files []godottest.File
			for _, rel := range []string{"data/a.json", "data/b.json", "data/c.json"} {
				files = append(files, godottest.File{Path: rel, Data: []byte(`{"text":"新章"}`)})
			}
			correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0, files...))})
			interruptWrite(t, cfg, mem, stop)
			cfg.Incremental = incremental
			correctionsRun(t, cfg, mem)
			g.check(t, game, "PT[新章]")
		}
	}
}

// A correção regrava o pacote, e a execução seguinte não pode tomá-lo por uma
// atualização do jogo.
func TestCorrectedPackIsNotTakenForAnUpdate(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	g := interruptGames()["pacote do Godot"]
	g.write(t, game)
	cfg := interruptConfig(game)
	mem := newMemory(t)
	j := correctionsRun(t, cfg, mem)
	correctionsApply(t, j, "祝福", "Bênção")
	correctionsWrite(t, j, 3)
	if got := metadata.Load(game).Containers["Game.pck"]; got != metadata.SHA256File(filepath.Join(game, "Game.pck")) {
		t.Errorf("o metadado ficou com o hash antigo do pacote: %q", got)
	}
	cfg.Incremental = true
	if n := len(correctionsRun(t, cfg, mem).Snapshot().Files); n != 0 {
		t.Errorf("a incremental refez %d arquivo(s)", n)
	}
	g.check(t, game, "Bênção")
}

// O contêiner do WOLF RPG segue a mesma regra do pacote do Godot.
func TestRunsKeepAnUpdatedWolfArchive(t *testing.T) {
	for _, incremental := range []bool{false, true} {
		game, archive := writePackedGame(t)
		cfg := baseConfig(game)
		mem := newMemory(t)
		correctionsRun(t, cfg, mem)
		// A versão nova não tem mais o CommonEvent.dat antigo: vale o Game.dat no lugar.
		f, err := os.Create(archive)
		if err != nil {
			t.Fatal(err)
		}
		updated := parity(t, "DataBase.dat")
		err = dxa.Write(f, []dxa.File{
			{Path: "CommonEvent.dat", Read: func() ([]byte, error) { return updated, nil }},
			{Path: "Game.dat", Read: func() ([]byte, error) { return parity(t, "Game.dat"), nil }},
		})
		if err := errors.Join(err, f.Close()); err != nil {
			t.Fatal(err)
		}
		cfg.Incremental = incremental
		// O conteúdo novo não é um CommonEvent.dat válido: fica como veio na atualização.
		for i := range 3 {
			_, _ = runJob(t, cfg, mem, &fakeProvider{})
			if got, err := os.ReadFile(filepath.Join(game, "Data", "BasicData", "CommonEvent.dat")); err != nil || !bytes.Equal(got, updated) {
				t.Errorf("incremental=%v, execução %d: a cópia solta antiga venceu a atualização (%v)", incremental, i+1, err)
			}
		}
	}
}

func updatePack(t *testing.T, game string, files map[string]string) {
	t.Helper()
	var list []godottest.File
	for rel, content := range files {
		list = append(list, godottest.File{Path: rel, Data: []byte(content)})
	}
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0, list...))})
}

// Um arquivo novo que o extrator não lê falha em toda execução, e em nenhuma pode
// voltar à versão do backup.
func TestRunsKeepAnUpdateTheExtractorCannotRead(t *testing.T) {
	const broken = `{"text":"新章",}`
	for _, incremental := range []bool{false, true} {
		for kind, g := range interruptGames() {
			game := filepath.Join(t.TempDir(), "Iria")
			g.write(t, game)
			cfg := interruptConfig(game)
			mem := newMemory(t)
			correctionsRun(t, cfg, mem)
			if kind == "pacote do Godot" {
				updatePack(t, game, map[string]string{"data/a.json": broken, "data/b.json": `{"text":"祝福"}`})
			} else {
				correctionsWriteFiles(t, game, map[string]string{"data/a.json": broken})
			}
			cfg.Incremental = incremental
			for i := range 3 {
				_, _ = runJob(t, cfg, mem, &fakeProvider{})
				if got := read(t, filepath.Join(game, "data", "a.json")); got != broken {
					t.Errorf("%s, incremental=%v, execução %d: %s", kind, incremental, i+1, got)
				}
			}
		}
	}
}

// Uma correção em outro arquivo regrava o metadado com o hash do backup novo, e ele não
// pode deixar de valer por isso.
func TestReplacedBackupWinsAfterACorrection(t *testing.T) {
	game, cfg := updateGame(t)
	correctionsWriteFiles(t, game, map[string]string{"data/b.json": `{"text":"勇者"}`})
	mem := newMemory(t)
	j := correctionsRun(t, cfg, mem)
	correctionsWriteFiles(t, game+"-ja", map[string]string{"data/a.json": `{"text":"終章"}`})
	correctionsApply(t, j, "勇者", "Herói")
	correctionsWrite(t, j, 1)
	correctionsRun(t, cfg, mem)
	if got := read(t, filepath.Join(game, "data", "a.json")); got != `{"text":"PT[終章]"}` {
		t.Errorf("data/a.json = %s", got)
	}
}

// O texto que sai numa versão pode voltar na seguinte, igual ao do backup.
func TestRunsFollowATextThatLeavesAndComesBack(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	mem := newMemory(t)
	for _, version := range [][2]string{
		{`{"text":"祝福"}`, `{"text":"PT[祝福]"}`}, {`{"id":7}`, `{"id":7}`}, {`{"text":"祝福"}`, `{"text":"PT[祝福]"}`},
	} {
		updatePack(t, game, map[string]string{"data/a.json": version[0], "data/b.json": `{"text":"勇者"}`})
		correctionsRun(t, baseConfig(game), mem)
		correctionsCheckPack(t, game, map[string]string{"data/a.json": version[1]})
	}
}

// O Data.wolf que o slime gera tem uma cópia de todos os arquivos, e a atualização
// troca outro contêiner: o que vem depois dele na ordem dos nomes também conta.
func TestRunsKeepAnUpdatedArchiveBesideTheRepackedOne(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Lecia")
	archive := filepath.Join(game, "Data", "Sistema.wolf")
	correctionsWriteFiles(t, game, map[string]string{"Data/Sistema.wolf": ""})
	write := func(events, image, database []byte) {
		f, err := os.Create(archive)
		if err != nil {
			t.Fatal(err)
		}
		err = dxa.Write(f, []dxa.File{
			{Path: "CommonEvent.dat", Read: func() ([]byte, error) { return events, nil }},
			{Path: "Game.dat", Read: func() ([]byte, error) { return parity(t, "Game.dat"), nil }},
			{Path: "capa.png", Read: func() ([]byte, error) { return image, nil }},
			{Path: "DataBase.dat", Read: func() ([]byte, error) { return database, nil }},
			{Path: "DataBase.project", Read: func() ([]byte, error) { return parity(t, "DataBase.project"), nil }},
		})
		if err := errors.Join(err, f.Close()); err != nil {
			t.Fatal(err)
		}
	}
	write(parity(t, "CommonEvent.dat"), []byte("capa antiga"), []byte("sem texto"))
	cfg := baseConfig(game)
	cfg.ExtractorOptions = map[string]string{formats.OptWolfRepackMode: "true"}
	mem := newMemory(t)
	correctionsRun(t, cfg, mem)
	correctionsRun(t, cfg, mem)
	updated := parity(t, "DataBase.dat")
	write(updated, []byte("capa nova"), updated)
	_, _ = runJob(t, cfg, mem, &fakeProvider{})
	if got, err := os.ReadFile(filepath.Join(game, "Data", "Sistema", "CommonEvent.dat")); err != nil || !bytes.Equal(got, updated) {
		t.Errorf("a cópia solta antiga venceu a atualização (%v)", err)
	}
	// Sem tradução na versão antiga, estes não têm cópia solta.
	repacked := filepath.Join(game, "Data", "Data.wolf")
	if got := correctionsReadWolf(t, repacked, "Sistema/capa.png"); string(got) != "capa nova" {
		t.Errorf("capa.png no Data.wolf = %q", got)
	}
	if got := correctionsReadWolf(t, repacked, "Sistema/DataBase.dat"); !bytes.Contains(got, []byte("PT[")) {
		t.Error("o texto que a atualização trouxe não foi traduzido")
	}
}

// A primeira tradução parou antes do pacote, e o jogo foi atualizado em seguida.
func TestFirstRunInterruptedStillSeesTheUpdate(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	g := interruptGames()["pacote do Godot"]
	g.write(t, game)
	cfg := interruptConfig(game)
	mem := newMemory(t)
	interruptWrite(t, cfg, mem, "data/c.json")
	updatePack(t, game, map[string]string{"data/a.json": `{"text":"新章"}`, "data/b.json": `{"text":"新章"}`, "data/c.json": `{"text":"新章"}`})
	correctionsRun(t, cfg, mem)
	g.check(t, game, "PT[新章]")
}

// Com dois pacotes, a gravação que para no segundo já trocou o primeiro: o que está
// dentro dele é a nossa tradução, e não outra atualização.
func TestInterruptedWriteDoesNotTakeAWrittenPackForAnUpdate(t *testing.T) {
	pack := func(rel, text string) string {
		return string(godottest.Pack(0, godottest.File{Path: rel, Data: []byte(`{"text":"` + text + `"}`)}))
	}
	for _, incremental := range []bool{false, true} {
		game := filepath.Join(t.TempDir(), "Iria")
		correctionsWriteFiles(t, game, map[string]string{"A.pck": pack("data/a.json", "祝福"), "B.pck": pack("data/b.json", "祝福")})
		cfg := baseConfig(game)
		mem := newMemory(t)
		correctionsRun(t, cfg, mem)
		correctionsWriteFiles(t, game, map[string]string{"A.pck": pack("data/a.json", "新章"), "B.pck": pack("data/b.json", "終章")})
		interruptWrite(t, cfg, mem, "B.pck")
		cfg.Incremental = incremental
		correctionsRun(t, cfg, mem)
		for name, want := range map[string]string{"a": "PT[新章]", "b": "PT[終章]"} {
			if got := correctionsReadPack(t, filepath.Join(game, strings.ToUpper(name)+".pck"), "data/"+name+".json"); got != `{"text":"`+want+`"}` {
				t.Errorf("incremental=%v: %s = %s", incremental, name, got)
			}
		}
	}
}

// Atualizado com a revisão aberta, o pacote não pode ser refeito com as cópias soltas
// da versão anterior: a correção espera, na memória, a próxima tradução.
func TestWriteCorrectionsWaitsWhenThePackWasUpdated(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	updatePack(t, game, map[string]string{"data/a.json": `{"text":"祝福"}`, "data/b.json": `{"text":"勇者"}`})
	mem := newMemory(t)
	j := correctionsRun(t, baseConfig(game), mem)
	updatePack(t, game, map[string]string{"data/a.json": `{"text":"新章"}`, "data/b.json": `{"text":"勇者"}`})
	correctionsApply(t, j, "勇者", "Herói")
	if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrGameUpdated) {
		t.Errorf("err = %v, esperava ErrGameUpdated", err)
	}
	correctionsCheckPack(t, game, map[string]string{"data/a.json": `{"text":"新章"}`})
	cfg := baseConfig(game)
	cfg.Incremental = true
	correctionsRun(t, cfg, mem)
	correctionsCheckPack(t, game, map[string]string{"data/a.json": `{"text":"PT[新章]"}`, "data/b.json": `{"text":"Herói"}`})
}

// O arquivo que a incremental pulou é conferido contra a versão atualizada dele.
func TestCorrectionReachesASkippedFileThatWasUpdated(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	mem := newMemory(t)
	cfg := baseConfig(game)
	for _, name := range []string{"勇者", "新章"} {
		updatePack(t, game, map[string]string{"data/a.json": `{"text":"祝福","n":"` + name + `"}`, "data/b.json": `{"text":"祝福"}`})
		correctionsRun(t, cfg, mem)
	}
	correctionsMarkPartial(t, game, "data/b.json")
	cfg.Incremental = true
	j := correctionsRun(t, cfg, mem)
	correctionsApply(t, j, "祝福", "Bênção")
	correctionsWrite(t, j, 2)
	correctionsCheckPack(t, game, map[string]string{"data/a.json": `{"text":"Bênção","n":"PT[新章]"}`, "data/b.json": `{"text":"Bênção"}`})
}

// Comparado com o backup antigo, um script que a atualização mudou parece quebrado pela
// tradução, e o conserto devolveria ao jogo o da versão anterior.
func TestTheCheckComparesWithTheUpdatedGame(t *testing.T) {
	event := func(code, text string) string {
		return `{"events":[null,{"id":1,"pages":[{"list":[{"code":355,"indent":0,"parameters":["` + code + `"]},{"code":401,"indent":0,"parameters":["` + text + `"]},{"code":0,"indent":0,"parameters":[]}]}]}]}`
	}
	t.Setenv("SLIME_BROWSER", filepath.Join(t.TempDir(), "nenhum"))
	game := filepath.Join(t.TempDir(), "Hero")
	correctionsWriteFiles(t, game, map[string]string{
		"data/System.json": systemJSON, "js/rpg_core.js": "",
		"data/Map002.json": event("if (true) { $gameSwitches.setValue(1, false); }", ""),
		"data/Map001.json": event("if (true) { $gameSwitches.setValue(1, false); }", "祝福"),
	})
	mem := newMemory(t)
	cfg := baseConfig(game)
	cfg.ValidateRuntime = true
	_, _ = runJob(t, cfg, mem, &fakeProvider{})
	correctionsWriteFiles(t, game, map[string]string{
		"data/Map002.json": event("$gameVariables.setValue(1, 7);", ""),
		"data/Map001.json": event("$gameVariables.setValue(1, 7);", "新章"),
	})
	for i := range 3 {
		_, _ = runJob(t, cfg, mem, &fakeProvider{})
		for name, text := range map[string]string{"Map001.json": "PT[新章]", "Map002.json": ""} {
			if got := read(t, filepath.Join(game, "data", name)); got != event("$gameVariables.setValue(1, 7);", text) {
				t.Errorf("execução %d: %s = %s", i+1, name, got)
			}
		}
	}
}
