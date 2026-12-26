package job

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot"
	"github.com/BGLuis/slime-rpg/pkg/extractor/godot/godottest"
	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

func correctionsRun(t *testing.T, cfg Config, mem *memory.TranslationMemory) *Job {
	t.Helper()
	j, err := runJob(t, cfg, mem, &fakeProvider{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return j
}

func correctionsApply(t *testing.T, j *Job, source, target string) {
	t.Helper()
	for _, it := range j.SegmentsForReviewFiltered("all") {
		if it.Source == source {
			if err := j.ApplyCorrection(it.ID, target, false); err != nil {
				t.Fatalf("ApplyCorrection: %v", err)
			}
			return
		}
	}
	t.Fatalf("a revisão não lista %q", source)
}

func correctionsWrite(t *testing.T, j *Job, want int) {
	t.Helper()
	if n, err := j.WriteCorrections(context.Background()); err != nil || n != want {
		t.Fatalf("WriteCorrections = %d, %v; esperava %d arquivo(s) sem erro", n, err, want)
	}
}

func correctionsHashes(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == metadata.DirName {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		out[filepath.ToSlash(rel)] = hashFile(t, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func correctionsWriteFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A correção chega ao arquivo do jogo e continua lá na execução incremental
// seguinte, que é a padrão. Nenhum outro arquivo muda, nem o registro dele.
func TestWriteCorrectionsPutsTheTextInTheGame(t *testing.T) {
	const mapRel = "www/data/Map001.json"
	for _, tc := range []struct {
		name   string
		config func(*Config)
	}{
		{"no lugar, com backup", func(*Config) {}},
		{"no lugar, sem backup", func(c *Config) { c.BackupEnabled = false }},
		{"em outra pasta", func(c *Config) { c.OutputDir = filepath.Join(filepath.Dir(c.GamePath), "out") }},
		{"em outra pasta, sem backup", func(c *Config) {
			c.OutputDir = filepath.Join(filepath.Dir(c.GamePath), "out")
			c.BackupEnabled = false
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := writeGame(t)
			cfg := baseConfig(game)
			tc.config(&cfg)
			out := game
			if cfg.OutputDir != "" {
				out = cfg.OutputDir
			}
			mem := newMemory(t)
			j := correctionsRun(t, cfg, mem)
			before, metaBefore := correctionsHashes(t, out), metadata.Load(out)
			reviewed := len(j.SegmentsForReview())

			correctionsApply(t, j, "こんにちは", "Oi, viajante!")
			correctionsWrite(t, j, 1)

			got := read(t, filepath.Join(out, filepath.FromSlash(mapRel)))
			if !strings.Contains(got, `"Oi, viajante!"`) || !strings.Contains(got, `"PT[勝利！]"`) {
				t.Errorf("mapa sem a correção ou sem a outra fala traduzida: %s", got)
			}
			after, metaAfter := correctionsHashes(t, out), metadata.Load(out)
			if metaAfter.Files[mapRel].TranslatedSHA256 != metadata.SHA256File(filepath.Join(out, filepath.FromSlash(mapRel))) {
				t.Error("o metadado do mapa não descreve o arquivo gravado")
			}
			delete(before, mapRel)
			delete(after, mapRel)
			if !maps.Equal(before, after) {
				t.Errorf("arquivos sem correção mudaram:\nantes  %x\ndepois %x", before, after)
			}
			for rel, f := range metaBefore.Files {
				if g := metaAfter.Files[rel]; rel != mapRel && (g.Status != f.Status || g.TranslatedSHA256 != f.TranslatedSHA256) {
					t.Errorf("registro de %s mudou: %+v -> %+v", rel, f, g)
				}
			}
			if n := len(j.SegmentsForReview()); n != reviewed {
				t.Errorf("a revisão listava %d segmentos e passou a listar %d", reviewed, n)
			}

			correctionsApply(t, j, "勝利！", "Vencemos!")
			correctionsWrite(t, j, 1)

			cfg.Incremental = true
			prov := &fakeProvider{}
			if _, err := runJob(t, cfg, mem, prov); err != nil {
				t.Fatal(err)
			}
			got = read(t, filepath.Join(out, filepath.FromSlash(mapRel)))
			if !strings.Contains(got, `"Oi, viajante!"`) || !strings.Contains(got+read(t, filepath.Join(out, "www/data/System.json")), `"Vencemos!"`) {
				t.Errorf("as correções sumiram depois da execução incremental: %s", got)
			}
			if prov.calls != 0 {
				t.Errorf("a execução incremental retraduziu %q", prov.received())
			}
		})
	}
}

func TestWriteCorrectionsWithoutPendingCorrectionsTouchesNothing(t *testing.T) {
	game := writeGame(t)
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	correctionsApply(t, j, "こんにちは", "Oi")
	correctionsWrite(t, j, 1)

	metaPath := metadata.Path(game)
	if err := os.Remove(metaPath); err != nil {
		t.Fatal(err)
	}
	correctionsWrite(t, j, 0)
	if _, err := os.Stat(metaPath); err == nil {
		t.Error("sem correção pendente nada deveria ser gravado")
	}
}

func TestApplyCorrectionReportsAMemoryThatCannotBeWritten(t *testing.T) {
	game := writeGame(t)
	mem := newMemory(t)
	j := correctionsRun(t, baseConfig(game), mem)
	it := j.SegmentsForReviewFiltered("all")[0]
	if err := mem.Close(); err != nil {
		t.Fatal(err)
	}

	if err := j.ApplyCorrection(it.ID, "texto perdido", false); !errors.Is(err, memory.ErrDBClosed) {
		t.Errorf("err = %v, esperava ErrDBClosed", err)
	}
	if got := j.SegmentsForReviewFiltered("all")[0].Target; got != it.Target {
		t.Errorf("sem gravar na memória o segmento não pode mudar: %q", got)
	}
	correctionsWrite(t, j, 0)
}

// A memória descarta em silêncio um texto vazio e uma revisão sobre um texto
// travado: a interface diria "salvo" sem ter salvado.
func TestApplyCorrectionNeverLosesTheTextSilently(t *testing.T) {
	game := writeGame(t)
	mem := newMemory(t)
	j := correctionsRun(t, baseConfig(game), mem)
	it := j.SegmentsForReviewFiltered("all")[0]

	if err := j.ApplyCorrection(it.ID, "", false); !errors.Is(err, ErrEmptyCorrection) {
		t.Errorf("correção vazia: err = %v", err)
	}
	if err := j.ApplyCorrection(it.ID, "travado", true); err != nil {
		t.Fatal(err)
	}
	if err := j.ApplyCorrection(it.ID, "editado depois", false); err != nil {
		t.Fatal(err)
	}
	if got, _, err := mem.Lookup(context.Background(), "ja", "pt", "google", it.Source); err != nil || got != "editado depois" {
		t.Errorf("memória = %q, %v; esperava a última edição", got, err)
	}
}

func correctionsReadPack(t *testing.T, pck, rel string) string {
	t.Helper()
	p, err := godot.OpenPack(pck)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	e, ok := p.Lookup(rel)
	if !ok {
		t.Fatalf("%s sumiu do pacote", rel)
	}
	data, err := p.Read(e)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// O jogo Godot lê do .pck: a correção precisa entrar nele sem desfazer os
// outros arquivos.
func TestWriteCorrectionsRebuildsThePackWithoutUndoingOtherFiles(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/a/story.json", Data: []byte(`{"text":"遠い昔。"}`)},
		godottest.File{Path: "data/b/story.json", Data: []byte(`{"text":"勇者がいた。"}`)},
	))})
	cfg := baseConfig(game)
	cfg.BackupEnabled = false
	j := correctionsRun(t, cfg, newMemory(t))
	before := correctionsHashes(t, game)

	// Os dois arquivos se chamam story.json: a correção não pode trocar de arquivo.
	correctionsApply(t, j, "勇者がいた。", "Havia um herói.")
	correctionsWrite(t, j, 1)

	pck := filepath.Join(game, "Game.pck")
	if got := correctionsReadPack(t, pck, "data/b/story.json"); got != `{"text":"Havia um herói."}` {
		t.Errorf("correção ausente do pacote: %s", got)
	}
	if got := correctionsReadPack(t, pck, "data/a/story.json"); got != `{"text":"PT[遠い昔。]"}` {
		t.Errorf("a tradução do outro arquivo foi desfeita: %s", got)
	}
	if after := correctionsHashes(t, game); after["data/a/story.json"] != before["data/a/story.json"] {
		t.Error("o arquivo solto sem correção mudou")
	}
}

// O contêiner é refeito a partir do jogo de entrada, que numa saída separada não
// tem as outras traduções: gravar as desfaria.
func TestWriteCorrectionsRefusesAContainerInASeparateOutput(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔。"}`)},
	))})
	cfg := baseConfig(game)
	cfg.OutputDir = filepath.Join(filepath.Dir(game), "out")
	j := correctionsRun(t, cfg, newMemory(t))
	before, meta := correctionsHashes(t, cfg.OutputDir), read(t, metadata.Path(cfg.OutputDir))
	correctionsApply(t, j, "遠い昔。", "Há muito tempo.")
	if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrContainerOutput) {
		t.Errorf("err = %v, esperava ErrContainerOutput", err)
	}
	if !maps.Equal(before, correctionsHashes(t, cfg.OutputDir)) || meta != read(t, metadata.Path(cfg.OutputDir)) {
		t.Error("a recusa não pode mudar a saída nem o metadado")
	}
}

// correctionsSkippedGodot traduz um jogo Godot e roda de novo só data/menu.json, cujo
// texto "祝福" é também chave de data/pages.json. between roda entre as duas execuções.
func correctionsSkippedGodot(t *testing.T, between func(game string, mem *memory.TranslationMemory)) (j *Job, game string, mem *memory.TranslationMemory) {
	t.Helper()
	game = filepath.Join(t.TempDir(), "Iria")
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/menu.json", Data: []byte(`{"page":"祝福"}`)},
		godottest.File{Path: "data/other.json", Data: []byte(`{"text":"勇者がいた。"}`)},
		godottest.File{Path: "data/pages.json", Data: []byte(`{"祝福":"遠い昔。"}`)},
	))})
	cfg := baseConfig(game)
	mem = newMemory(t)
	correctionsRun(t, cfg, mem)
	correctionsMarkPartial(t, game, "data/menu.json")
	if between != nil {
		between(game, mem)
	}
	cfg.Incremental = true
	j = correctionsRun(t, cfg, mem)
	if files := j.Snapshot().Files; len(files) != 1 || files[0].Path != "data/menu.json" {
		t.Fatalf("a incremental deveria refazer só data/menu.json: %+v", files)
	}
	return j, game, mem
}

func correctionsCheckPack(t *testing.T, game string, want map[string]string) {
	t.Helper()
	for rel, text := range want {
		if got := correctionsReadPack(t, filepath.Join(game, "Game.pck"), rel); got != text {
			t.Errorf("%s = %s, quer %s", rel, got, text)
		}
	}
}

func TestGodotCorrectionReachesTheFilesTheRunSkipped(t *testing.T) {
	j, game, mem := correctionsSkippedGodot(t, nil)
	before := correctionsHashes(t, game)
	for _, text := range []string{"Bênção", "Graça"} {
		correctionsApply(t, j, "祝福", text)
		correctionsWrite(t, j, 2)
		correctionsCheckPack(t, game, map[string]string{
			"data/menu.json":  `{"page":"` + text + `"}`,
			"data/pages.json": `{"` + text + `":"PT[遠い昔。]"}`,
			"data/other.json": `{"text":"PT[勇者がいた。]"}`,
		})
	}
	if correctionsHashes(t, game)["data/other.json"] != before["data/other.json"] {
		t.Error("o arquivo sem o texto corrigido mudou")
	}
	cfg := baseConfig(game)
	cfg.Incremental = true
	if files := correctionsRun(t, cfg, mem).Snapshot().Files; len(files) != 0 {
		t.Errorf("não sobrou nada para a próxima incremental: %+v", files)
	}
}

// O programa pode fechar antes da gravação: a incremental seguinte precisa refazer
// também os arquivos pulados, ou a chave deixaria de casar com o valor.
func TestUnwrittenGodotCorrectionReachesTheSkippedFilesInTheNextRun(t *testing.T) {
	j, game, mem := correctionsSkippedGodot(t, nil)
	correctionsApply(t, j, "祝福", "Bênção")
	cfg := baseConfig(game)
	cfg.Incremental = true
	correctionsRun(t, cfg, mem)
	correctionsCheckPack(t, game, map[string]string{
		"data/menu.json":  `{"page":"Bênção"}`,
		"data/pages.json": `{"Bênção":"PT[遠い昔。]"}`,
	})
}

// Sem saber refazer data/pages.json como está no jogo, gravar a correção trocaria
// outros textos dele ou quebraria a busca pela chave: ela espera, na memória, uma
// tradução completa.
func TestGodotCorrectionWaitsForAFullRunWhenASkippedFileCannotBeRebuilt(t *testing.T) {
	for name, between := range map[string]func(t *testing.T, game string, mem *memory.TranslationMemory){
		"memória mudada": func(t *testing.T, _ string, mem *memory.TranslationMemory) {
			if err := mem.LockTerm(context.Background(), "ja", "pt", "manual", "遠い昔。", "Há muito tempo."); err != nil {
				t.Fatal(err)
			}
		},
		"arquivo editado": func(t *testing.T, game string, _ *memory.TranslationMemory) {
			correctionsWriteFiles(t, game, map[string]string{"data/pages.json": `{"PT[祝福]":"Era uma vez."}`})
		},
		"arquivo sem o texto editado": func(t *testing.T, game string, _ *memory.TranslationMemory) {
			correctionsWriteFiles(t, game, map[string]string{"data/other.json": `{"text":"PT[祝福]"}`})
		},
	} {
		t.Run(name, func(t *testing.T) {
			j, game, mem := correctionsSkippedGodot(t, func(game string, mem *memory.TranslationMemory) { between(t, game, mem) })
			before := correctionsHashes(t, game)
			correctionsApply(t, j, "祝福", "Bênção")
			if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrNeedsFullRun) {
				t.Errorf("err = %v, esperava ErrNeedsFullRun", err)
			}
			cfg := baseConfig(game)
			cfg.Incremental = true
			correctionsRun(t, cfg, mem)
			if !maps.Equal(before, correctionsHashes(t, game)) {
				t.Error("nem a recusa nem a incremental seguinte podem mudar só parte dos arquivos")
			}
		})
	}
	t.Run("a tradução completa muda os dois", func(t *testing.T) {
		j, game, mem := correctionsSkippedGodot(t, func(_ string, mem *memory.TranslationMemory) {
			if err := mem.LockTerm(context.Background(), "ja", "pt", "manual", "遠い昔。", "Há muito tempo."); err != nil {
				t.Fatal(err)
			}
		})
		correctionsApply(t, j, "祝福", "Bênção")
		correctionsRun(t, baseConfig(game), mem)
		correctionsCheckPack(t, game, map[string]string{
			"data/menu.json":  `{"page":"Bênção"}`,
			"data/pages.json": `{"Bênção":"Há muito tempo."}`,
		})
	})
}

// Com o backup criado só depois de uma tradução sem backup, o "original" de
// data/pages.json já é a tradução, no todo ou em parte: o texto em comum não aparece
// nele, e gravar a correção só no arquivo novo quebraria a busca pela chave.
func TestGodotCorrectionWaitsForAFullRunWhenTheBackupIsATranslation(t *testing.T) {
	for name, between := range map[string]func(t *testing.T, cfg Config, mem *memory.TranslationMemory){
		"backup na execução do arquivo novo": func(*testing.T, Config, *memory.TranslationMemory) {},
		"tradução completa com backup": func(t *testing.T, cfg Config, mem *memory.TranslationMemory) {
			cfg.BackupEnabled = true
			correctionsRun(t, cfg, mem)
		},
		"tradução terminada com backup": func(t *testing.T, cfg Config, mem *memory.TranslationMemory) {
			correctionsWriteFiles(t, cfg.GamePath, map[string]string{"data/pages.json": `{"Bencao":"遠い昔。"}`})
			meta := metadata.Load(cfg.GamePath)
			meta.Files["data/pages.json"] = metadata.File{
				TranslatedSHA256: metadata.SHA256File(filepath.Join(cfg.GamePath, "data", "pages.json")),
				Status:           metadata.StatusPartial,
				SourceSHA256:     meta.Files["data/pages.json"].SourceSHA256,
			}
			if _, err := metadata.Save(cfg.GamePath, meta); err != nil {
				t.Fatal(err)
			}
			cfg.BackupEnabled, cfg.Incremental = true, true
			correctionsRun(t, cfg, mem)
		},
	} {
		t.Run(name, func(t *testing.T) {
			game := filepath.Join(t.TempDir(), "Iria")
			pages := godottest.File{Path: "data/pages.json", Data: []byte(`{"祝福":"遠い昔。"}`)}
			correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0, pages))})
			mem := newMemory(t)
			correctionsLock(t, mem, map[string]string{"祝福": "Bencao", "遠い昔。": "Ha muito tempo."})
			cfg := baseConfig(game)
			cfg.BackupEnabled = false
			correctionsRun(t, cfg, mem)
			between(t, cfg, mem)

			correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
				godottest.File{Path: "data/new.json", Data: []byte(`{"page":"祝福"}`)}, pages))})
			cfg.BackupEnabled, cfg.Incremental = true, true
			j := correctionsRun(t, cfg, mem)
			if files := j.Snapshot().Files; len(files) != 1 || files[0].Path != "data/new.json" {
				t.Fatalf("a incremental deveria traduzir só data/new.json: %+v", files)
			}
			before := correctionsHashes(t, game)
			correctionsApply(t, j, "祝福", "Graca")
			if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrNeedsFullRun) {
				t.Errorf("err = %v, esperava ErrNeedsFullRun", err)
			}
			correctionsRun(t, cfg, mem)
			if !maps.Equal(before, correctionsHashes(t, game)) {
				t.Error("nem a recusa nem a incremental seguinte podem mudar só parte dos arquivos")
			}
		})
	}
}

func correctionsLock(t *testing.T, mem *memory.TranslationMemory, terms map[string]string) {
	t.Helper()
	for source, target := range terms {
		if err := mem.LockTerm(context.Background(), "ja", "pt", "manual", source, target); err != nil {
			t.Fatal(err)
		}
	}
}

// Um arquivo que o usuário mandou deixar como está também é igual ao original, e isso
// não pode impedir as correções dos outros.
func TestGodotCorrectionAcceptsASkippedFileKeptAsTheOriginal(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/menu.json", Data: []byte(`{"page":"祝福"}`)},
		godottest.File{Path: "data/name.json", Data: []byte(`{"name":"愛"}`)},
	))})
	mem := newMemory(t)
	correctionsLock(t, mem, map[string]string{"愛": "愛"})
	cfg := baseConfig(game)
	correctionsRun(t, cfg, mem)
	correctionsMarkPartial(t, game, "data/menu.json")
	cfg.Incremental = true
	j := correctionsRun(t, cfg, mem)
	correctionsApply(t, j, "祝福", "Bênção")
	correctionsWrite(t, j, 1)
	correctionsCheckPack(t, game, map[string]string{"data/menu.json": `{"page":"Bênção"}`, "data/name.json": `{"name":"愛"}`})
}

func correctionsMarkPartial(t *testing.T, game, rel string) {
	t.Helper()
	meta := metadata.Load(game)
	entry := meta.Files[rel]
	entry.Status = metadata.StatusPartial
	meta.Files[rel] = entry
	if _, err := metadata.Save(game, meta); err != nil {
		t.Fatal(err)
	}
}

// A revisão pode ficar aberta por muito tempo: uma edição à mão feita nesse meio-tempo
// num arquivo que a execução pulou não pode ser trocada pelo texto da memória.
func TestGodotCorrectionKeepsAnEditMadeAfterTheRun(t *testing.T) {
	edited := map[string]string{"data/pages.json": `{"PT[祝福]":"Editado à mão."}`}
	for name, steps := range map[string]func(t *testing.T, j *Job, game string){
		"antes da correção": func(t *testing.T, j *Job, game string) {
			correctionsWriteFiles(t, game, edited)
			correctionsApply(t, j, "祝福", "Bênção")
		},
		"depois da correção": func(t *testing.T, j *Job, game string) {
			correctionsApply(t, j, "祝福", "Bênção")
			correctionsWriteFiles(t, game, edited)
		},
		"depois de uma gravação": func(t *testing.T, j *Job, game string) {
			correctionsApply(t, j, "祝福", "Graça")
			correctionsWrite(t, j, 2)
			correctionsWriteFiles(t, game, edited)
			correctionsApply(t, j, "祝福", "Bênção")
		},
	} {
		t.Run(name, func(t *testing.T) {
			j, game, mem := correctionsSkippedGodot(t, nil)
			steps(t, j, game)
			menu := read(t, filepath.Join(game, "data", "menu.json"))
			for range 2 {
				if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrNeedsFullRun) {
					t.Errorf("err = %v, esperava ErrNeedsFullRun", err)
				}
			}
			cfg := baseConfig(game)
			cfg.Incremental = true
			correctionsRun(t, cfg, mem)
			if got := read(t, filepath.Join(game, "data", "pages.json")); got != edited["data/pages.json"] {
				t.Errorf("a edição foi trocada: %s", got)
			}
			if got := read(t, filepath.Join(game, "data", "menu.json")); got != menu {
				t.Errorf("só um dos arquivos mudou: %s", got)
			}
		})
	}
}

// Depois de uma gravação que parou no meio, a recusa não pode devolver ao metadado o
// hash antigo dos arquivos já trocados: a tradução completa os tomaria por editados à
// mão, leria a tradução como original e deixaria neles o texto anterior.
func TestFullRunRepairsAGodotGameAfterAnInterruptedWriteAndARefusal(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	var files []godottest.File
	for _, name := range []string{"a", "b", "c", "d"} {
		files = append(files, godottest.File{Path: "data/" + name + ".json", Data: []byte(`{"page":"祝福"}`)})
	}
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0, files...))})
	mem := newMemory(t)
	cfg := baseConfig(game)
	correctionsRun(t, cfg, mem)
	correctionsMarkPartial(t, game, "data/a.json")
	cfg.Incremental = true
	j := correctionsRun(t, cfg, mem)

	correctionsApply(t, j, "祝福", "Dom")
	blocked := filepath.Join(game, "data", "c.json")
	saved := read(t, blocked)
	j.bus = &correctionsBus{Bus: j.bus, hook: func(_ event.EventType, data any) {
		if f, ok := data.(event.FileStatusEvent); ok && f.File == "data/a.json" {
			if err := errors.Join(os.Remove(blocked), os.MkdirAll(filepath.Join(blocked, "x"), 0o755)); err != nil {
				t.Error(err)
			}
		}
	}}
	if _, err := j.WriteCorrections(context.Background()); err == nil {
		t.Fatal("a gravação deveria parar em data/c.json")
	}
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	correctionsWriteFiles(t, game, map[string]string{"data/c.json": saved, "data/d.json": `{"page":"Editado"}`})
	correctionsApply(t, j, "祝福", "Graça")
	if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrNeedsFullRun) {
		t.Fatalf("err = %v, esperava ErrNeedsFullRun", err)
	}

	correctionsRun(t, baseConfig(game), mem)
	want := `{"page":"Graça"}`
	correctionsCheckPack(t, game, map[string]string{"data/a.json": want, "data/b.json": want, "data/c.json": want})
}

// O Godot busca {"page": "祝福"} na chave "祝福": corrigir só um dos dois faria
// o jogo não achar mais o texto.
func TestCorrectionKeepsGodotKeysAndValuesEqual(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/menu.json", Data: []byte(`{"page":"祝福"}`)},
		godottest.File{Path: "data/pages.json", Data: []byte(`{"祝福":"遠い昔。"}`)},
	))})
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	correctionsApply(t, j, "祝福", "Bênção")
	correctionsWrite(t, j, 2)

	pck := filepath.Join(game, "Game.pck")
	if got := correctionsReadPack(t, pck, "data/menu.json"); got != `{"page":"Bênção"}` {
		t.Errorf("valor = %s", got)
	}
	if got := correctionsReadPack(t, pck, "data/pages.json"); got != `{"Bênção":"PT[遠い昔。]"}` {
		t.Errorf("chave = %s", got)
	}
}

// O banco de dados do WOLF consulta o .project, que fica no contêiner fechado no
// fim do Run: o resultado precisa ser o mesmo de uma tradução completa.
func TestWriteCorrectionsMatchesAFullRunOnAPackedWolfGame(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Lecia")
	archive := filepath.Join(game, "Data", "BasicData.wolf")
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		t.Fatal(err)
	}
	var list []dxa.File
	for _, name := range []string{"CommonEvent.dat", "DataBase.dat", "DataBase.project", "Game.dat"} {
		data := parity(t, name)
		list = append(list, dxa.File{Path: name, Read: func() ([]byte, error) { return data, nil }})
	}
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(dxa.Write(f, list), f.Close()); err != nil {
		t.Fatal(err)
	}

	cfg := baseConfig(game)
	mem := newMemory(t)
	j := correctionsRun(t, cfg, mem)
	before := correctionsHashes(t, game)
	const source = "薬草"
	correctionsApply(t, j, source, "Erva boa")
	correctionsWrite(t, j, 1)

	const rel = "Data/BasicData/DataBase.dat"
	got := []byte(read(t, filepath.Join(game, filepath.FromSlash(rel))))
	if !bytes.Contains(got, []byte("Erva boa")) || !bytes.Contains(got, []byte("PT[")) {
		t.Error("o banco de dados deveria ter a correção e as outras traduções")
	}
	after := correctionsHashes(t, game)
	delete(before, rel)
	delete(after, rel)
	if !maps.Equal(before, after) {
		t.Error("um arquivo sem correção mudou")
	}
	correctionsRun(t, cfg, mem)
	if full := read(t, filepath.Join(game, filepath.FromSlash(rel))); full != string(got) {
		t.Error("a gravação da correção difere de uma tradução completa")
	}
}

// Num jogo do editor Pro o motor só lê o contêiner.
func TestWriteCorrectionsReachesTheProWolfContainer(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Aika")
	for _, name := range []string{"Game.wolf", "BasicData.wolf"} {
		data, err := os.ReadFile(filepath.Join("..", "extractor", "wolfrpg", "testdata", "pro35", name))
		if err != nil {
			t.Fatal(err)
		}
		correctionsWriteFiles(t, game, map[string]string{"Data/" + name: string(data)})
	}
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	it := j.SegmentsForReviewFiltered("all")[0]
	if err := j.ApplyCorrection(it.ID, "Texto corrigido", false); err != nil {
		t.Fatal(err)
	}
	correctionsWrite(t, j, 1)

	inside := correctionsReadWolf(t, filepath.Join(game, "Data", "BasicData.wolf"), "CommonEvent.dat")
	if !bytes.Contains(inside, []byte("Texto corrigido")) || !bytes.Contains(inside, []byte("PT[")) {
		t.Error("o contêiner deveria ter a correção e as outras traduções")
	}
}

func correctionsReadWolf(t *testing.T, archive, path string) []byte {
	t.Helper()
	a, err := dxa.Open(archive, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, e := range a.Entries {
		if e.Path == path {
			data, err := a.Read(e)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
	t.Fatalf("%s sumiu do contêiner", path)
	return nil
}

// Os arquivos soltos entram no jogo, mas sem o contêiner a correção não está
// completa: o usuário é avisado e a próxima gravação tenta de novo.
func TestFailedContainerKeepsTheCorrectionPending(t *testing.T) {
	game, _ := writePackedGame(t)
	cfg := baseConfig(game)
	cfg.ExtractorOptions = map[string]string{formats.OptWolfRepackMode: "true"}
	j := correctionsRun(t, cfg, newMemory(t))
	it := j.SegmentsForReviewFiltered("all")[0]
	if err := j.ApplyCorrection(it.ID, "Texto corrigido", false); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(game, "Data", "sumiu.txt")
	if err := os.Symlink(filepath.Join(game, "nada"), broken); err != nil {
		t.Skipf("sem links simbólicos: %v", err)
	}
	if _, err := j.WriteCorrections(context.Background()); err == nil || !strings.Contains(err.Error(), "contêiner") {
		t.Fatalf("err = %v, esperava a falha do contêiner", err)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	correctionsWrite(t, j, 1)
	if inside := correctionsReadWolf(t, filepath.Join(game, "Data", "Data.wolf"), "BasicData/CommonEvent.dat"); !bytes.Contains(inside, []byte("Texto corrigido")) {
		t.Error("a segunda tentativa deveria refazer o contêiner")
	}
}

// Dois arquivos com o mesmo nome em pastas diferentes geram o mesmo id.
func TestCorrectionGoesToTheFileTheUserChose(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Textos")
	correctionsWriteFiles(t, game, map[string]string{
		"a/talk.json": `{"text":"遠い昔。"}`,
		"b/talk.json": `{"text":"勇者がいた。"}`,
	})
	cfg := baseConfig(game)
	cfg.Extractor = "json"
	j := correctionsRun(t, cfg, newMemory(t))
	correctionsApply(t, j, "遠い昔。", "Há muito tempo.")
	correctionsWrite(t, j, 1)
	if got := read(t, filepath.Join(game, "a", "talk.json")); got != `{"text":"Há muito tempo."}` {
		t.Errorf("a/talk.json = %s", got)
	}
	if got := read(t, filepath.Join(game, "b", "talk.json")); got != `{"text":"PT[勇者がいた。]"}` {
		t.Errorf("b/talk.json = %s", got)
	}
}

// Corrigir à mão o que o provedor não traduziu completa o arquivo; os outros
// continuam parciais, para a próxima execução tentar de novo.
func TestWriteCorrectionsUpdatesOnlyTheCorrectedStatus(t *testing.T) {
	game := writeGame(t)
	j, err := runJob(t, baseConfig(game), newMemory(t), &fakeProvider{fail: provider.ErrRateLimited})
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("Run: %v", err)
	}
	status := func(rel string) string { return metadata.Load(game).Files[rel].Status }

	correctionsApply(t, j, "こんにちは", "Olá")
	correctionsWrite(t, j, 1)
	if got := status("www/data/Map001.json"); got != metadata.StatusPartial {
		t.Errorf("com uma fala ainda sem tradução o mapa é parcial, está %q", got)
	}
	// Manter o texto igual ao original também é uma decisão do usuário.
	correctionsApply(t, j, "勝利！", "勝利！")
	correctionsWrite(t, j, 1)
	if got := status("www/data/Map001.json"); got != metadata.StatusSuccess {
		t.Errorf("com todas as falas revisadas o mapa está completo, está %q", got)
	}
	if got := status("www/data/System.json"); got != metadata.StatusPartial {
		t.Errorf("System.json não foi corrigido e deveria seguir parcial, está %q", got)
	}
}

func TestWriteCorrectionsRefusesToRunDuringTheJob(t *testing.T) {
	game := writeGame(t)
	cfg := baseConfig(game)
	var during error
	var j *Job
	cfg.Review = func(string) bool {
		_, during = j.WriteCorrections(context.Background())
		return true
	}
	j = NewJob(cfg, nil, newMemory(t), &fakeProvider{})
	if err := j.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(during, ErrJobAlreadyRunning) {
		t.Errorf("err = %v, esperava ErrJobAlreadyRunning", during)
	}
}

// Sem tradução gravada no jogo não há o que completar: escrever só o arquivo
// corrigido deixaria o jogo meio traduzido depois de o usuário recusar tudo.
func TestWriteCorrectionsNeedsATranslatedGame(t *testing.T) {
	game := writeGame(t)
	cfg := baseConfig(game)
	cfg.Review = func(string) bool { return false }
	j, err := runJob(t, cfg, newMemory(t), &fakeProvider{})
	if !errors.Is(err, ErrReviewRejected) {
		t.Fatalf("Run: %v", err)
	}
	correctionsApply(t, j, "こんにちは", "Olá")
	if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrGameNotWritten) {
		t.Errorf("err = %v, esperava ErrGameNotWritten", err)
	}
	if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); got != mapJSON {
		t.Errorf("o jogo mudou: %s", got)
	}
}

// A revisão mostra os segmentos do último Run; os originais de um Run anterior
// do mesmo job não servem para eles.
func TestWriteCorrectionsIgnoresTheOriginalsOfAnEarlierRun(t *testing.T) {
	game := writeGame(t)
	approve := true
	cfg := baseConfig(game)
	cfg.Review = func(string) bool { return approve }
	j := correctionsRun(t, cfg, newMemory(t))
	approve = false
	if err := j.Run(context.Background()); !errors.Is(err, ErrReviewRejected) {
		t.Fatalf("Run: %v", err)
	}
	correctionsApply(t, j, "こんにちは", "Olá")
	if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrGameNotWritten) {
		t.Errorf("err = %v, esperava ErrGameNotWritten", err)
	}
}

func TestFailedWriteKeepsTheCorrectionPending(t *testing.T) {
	game := writeGame(t)
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	correctionsApply(t, j, "こんにちは", "Olá")

	path := filepath.Join(game, "www", "data", "Map001.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "ocupado"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := j.WriteCorrections(context.Background()); err == nil {
		t.Fatal("o destino é uma pasta: a gravação deveria falhar")
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	correctionsWrite(t, j, 1)
	if got := read(t, path); !strings.Contains(got, "Olá") {
		t.Errorf("a nova tentativa não gravou a correção: %s", got)
	}
}

// settledOnly verifica que, junto de um problema que será tentado de novo, só o de
// err é dado como encerrado.
func settledOnly(t *testing.T, err error, want string) {
	t.Helper()
	pending := i18n.NewError("review_err_file", "data/Map002.json")
	if got := SettledProblems(errors.Join(pending, err)); len(got) != 1 || !strings.Contains(got[0].Error(), want) {
		t.Errorf("SettledProblems = %v, quer só o problema com %q", got, want)
	}
}

// A proteção que impede traduzir o nome de um arquivo do jogo vale também para
// a correção; o usuário precisa saber que ela não entrou.
func TestWriteCorrectionsReportsARefusedCorrection(t *testing.T) {
	game := writeGame(t)
	correctionsWriteFiles(t, game, map[string]string{
		"www/img/pictures/勇者.png": "png",
		"www/js/plugins.js":       "var $plugins =\n[\n{\"name\":\"P\",\"status\":true,\"description\":\"\",\"parameters\":{\"Title Text\":\"勇者\",\"Message Text\":\"こんばんは\"}}\n];\n",
	})
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	correctionsApply(t, j, "勇者", "Herói")
	_, err := j.WriteCorrections(context.Background())
	if err == nil || !strings.Contains(err.Error(), "recusada") {
		t.Fatalf("err = %v, esperava o aviso da correção recusada", err)
	}
	settledOnly(t, err, "recusada")
	for _, it := range j.SegmentsForReviewFiltered("all") {
		if it.Source == "勇者" && it.Target != "勇者" {
			t.Errorf("a revisão mostra %q, mas o jogo ficou com o original", it.Target)
		}
	}
	correctionsWrite(t, j, 0)
}

// Refazer o arquivo desfaz o que a verificação pós-tradução tinha revertido:
// com ela ligada, a gravação das correções verifica o jogo de novo.
func TestWriteCorrectionsRepeatsThePostTranslationCheck(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Hero")
	correctionsWriteFiles(t, game, map[string]string{
		"data/System.json": systemJSON,
		"data/Map001.json": mapJSON,
		"js/rpg_core.js":   "",
	})
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	j.cfg.ValidateRuntime = true
	correctionsWriteFiles(t, game, map[string]string{"data/System.json": "{quebrado"})

	correctionsApply(t, j, "こんにちは", "Olá")
	if _, err := j.WriteCorrections(context.Background()); err == nil || !strings.Contains(err.Error(), "data/System.json") {
		t.Errorf("err = %v, esperava o aviso do arquivo revertido", err)
	}
	if got := metadata.Load(game).Files["data/System.json"].Status; got != metadata.StatusPartial {
		t.Errorf("arquivo revertido deveria ficar parcial, está %q", got)
	}
	if got := read(t, filepath.Join(game, "data", "Map001.json")); !strings.Contains(got, "Olá") {
		t.Errorf("correção ausente: %s", got)
	}
}

// O validador localiza os arquivos dentro de www/: o conserto precisa marcar como
// parcial o arquivo do metadado, e não criar um nome que o job desconhece.
func TestTheCheckMarksARepairedFileInsideWWWAsPartial(t *testing.T) {
	game := writeGame(t)
	correctionsWriteFiles(t, game, map[string]string{"www/js/rpg_core.js": ""})
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	j.cfg.ValidateRuntime = true
	correctionsWriteFiles(t, game, map[string]string{"www/data/System.json": "{quebrado"})

	correctionsApply(t, j, "こんにちは", "Olá")
	if _, err := j.WriteCorrections(context.Background()); err == nil || !strings.Contains(err.Error(), "www/data/System.json") {
		t.Errorf("err = %v, esperava o aviso do arquivo revertido", err)
	}
	if got := metadata.Load(game).Files["www/data/System.json"].Status; got != metadata.StatusPartial {
		t.Errorf("arquivo revertido deveria ficar parcial, está %q", got)
	}
}

// O Godot descarta um texto sem o "%s" do original: gravado assim, o jogo
// voltaria ao texto original com a interface dizendo que a correção entrou.
func TestApplyCorrectionRefusesATextTheFormatDiscards(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	const source = "%s を手に入れた"
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/story.json", Data: []byte(`{"text":"` + source + `"}`)},
	))})
	mem := newMemory(t)
	j := correctionsRun(t, baseConfig(game), mem)
	it := j.SegmentsForReviewFiltered("all")[0]
	if err := j.ApplyCorrection(it.ID, "Item obtido!", false); !errors.Is(err, ErrCorrectionRefused) {
		t.Errorf("err = %v, esperava ErrCorrectionRefused", err)
	}
	if got, _, _ := mem.Lookup(context.Background(), "ja", "pt", "google", source); got == "Item obtido!" {
		t.Error("a correção recusada não pode ficar na memória")
	}
	correctionsApply(t, j, source, "Você obteve %s")
	correctionsWrite(t, j, 1)
	if got := correctionsReadPack(t, filepath.Join(game, "Game.pck"), "data/story.json"); got != `{"text":"Você obteve %s"}` {
		t.Errorf("pacote = %s", got)
	}
}

// O programa pode fechar entre a correção e a gravação: a execução incremental
// seguinte leva o texto da memória ao jogo.
func TestCorrectionNeverWrittenReachesTheGameInTheNextIncrementalRun(t *testing.T) {
	game := writeGame(t)
	cfg := baseConfig(game)
	mem := newMemory(t)
	j := correctionsRun(t, cfg, mem)
	correctionsApply(t, j, "こんにちは", "Olá")

	cfg.Incremental = true
	prov := &fakeProvider{}
	next, err := runJob(t, cfg, mem, prov)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); !strings.Contains(got, `"Olá"`) || prov.calls != 0 {
		t.Errorf("mapa = %s, provedor recebeu %q", got, prov.received())
	}
	if n := len(next.Snapshot().Files); n != 1 {
		t.Errorf("só o arquivo corrigido deveria ser refeito, foram %d", n)
	}
}

// Com o hash antigo no metadado, a execução seguinte tomaria o mapa já trocado
// por uma edição manual e traduziria a tradução.
func TestHalfFailedWriteIsNotTranslatedAgain(t *testing.T) {
	game := writeGame(t)
	j, bus := correctionsHooked(t, game)
	cfg, mem := j.cfg, j.mem
	correctionsApply(t, j, "こんにちは", "Olá")
	correctionsApply(t, j, "勇者の旅", "A jornada")

	system := filepath.Join(game, "www", "data", "System.json")
	translated := read(t, system)
	bus.hook = func(kind event.EventType, _ any) {
		if kind == event.EventFileStatus {
			bus.hook = nil
			if err := errors.Join(os.Remove(system), os.MkdirAll(filepath.Join(system, "ocupado"), 0o755)); err != nil {
				t.Error(err)
			}
		}
	}
	if _, err := j.WriteCorrections(context.Background()); err == nil {
		t.Fatal("a gravação deveria falhar")
	}
	if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); !strings.Contains(got, "Olá") {
		t.Fatal("o cenário precisa do mapa já trocado")
	}
	if err := os.RemoveAll(system); err != nil {
		t.Fatal(err)
	}
	correctionsWriteFiles(t, game, map[string]string{"www/data/System.json": translated})

	prov := &fakeProvider{}
	if _, err := runJob(t, cfg, mem, prov); err != nil {
		t.Fatal(err)
	}
	for _, text := range prov.received() {
		if strings.Contains(text, "Olá") || strings.Contains(text, "PT[勝利！]") {
			t.Errorf("uma tradução foi enviada ao provedor como original: %q", text)
		}
	}
	if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); strings.Contains(got, "PT[Olá]") {
		t.Errorf("mapa = %s", got)
	}
}

// A tecla v reverte trechos do jogo sem que o job saiba: refazer o arquivo os
// traz de volta, então a verificação roda de novo, em toda gravação seguinte.
func TestWriteCorrectionsChecksAGameChangedAfterTheRun(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Hero")
	correctionsWriteFiles(t, game, map[string]string{
		"data/System.json": systemJSON,
		"data/Map001.json": mapJSON,
		"js/rpg_core.js":   "",
	})
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	correctionsWriteFiles(t, game, map[string]string{"data/Map001.json": mapJSON})
	for _, text := range []string{"Olá", "Oi"} {
		correctionsWriteFiles(t, game, map[string]string{"data/System.json": "{quebrado"})
		correctionsApply(t, j, "こんにちは", text)
		if _, err := j.WriteCorrections(context.Background()); err == nil || !strings.Contains(err.Error(), "data/System.json") {
			t.Errorf("%s: err = %v, esperava a verificação", text, err)
		}
	}
}

// Sem backup a verificação não tem o que restaurar, mas o erro precisa aparecer.
func TestWriteCorrectionsReportsErrorsTheCheckCannotFix(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Hero")
	correctionsWriteFiles(t, game, map[string]string{
		"data/System.json": systemJSON,
		"data/Map001.json": mapJSON,
		"js/rpg_core.js":   "",
	})
	cfg := baseConfig(game)
	cfg.BackupEnabled = false
	j := correctionsRun(t, cfg, newMemory(t))
	j.cfg.ValidateRuntime = true
	correctionsWriteFiles(t, game, map[string]string{"data/System.json": "{quebrado"})
	correctionsApply(t, j, "こんにちは", "Olá")
	if n, err := j.WriteCorrections(context.Background()); n != 1 || err == nil || !strings.Contains(err.Error(), "encontrou 1 erro") {
		t.Errorf("WriteCorrections = %d, %v; esperava 1 arquivo e o erro da verificação", n, err)
	} else {
		settledOnly(t, err, "encontrou 1 erro")
	}
}

// correctionsBus chama hook a cada evento, na goroutine de quem publica.
type correctionsBus struct {
	event.Bus
	hook func(event.EventType, any)
}

func (b *correctionsBus) PublishEvent(kind event.EventType, data any) {
	b.Bus.PublishEvent(kind, data)
	if b.hook != nil {
		b.hook(kind, data)
	}
}

// correctionsHooked traduz o jogo e devolve o barramento para o teste agir no
// meio da gravação das correções.
func correctionsHooked(t *testing.T, game string) (*Job, *correctionsBus) {
	t.Helper()
	bus := &correctionsBus{Bus: event.NewBus()}
	t.Cleanup(bus.Close)
	j := NewJob(baseConfig(game), bus, newMemory(t), &fakeProvider{})
	if err := j.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	return j, bus
}

func TestRunRefusesToStartDuringAWrite(t *testing.T) {
	j, bus := correctionsHooked(t, writeGame(t))
	correctionsApply(t, j, "こんにちは", "Olá")
	var during error
	bus.hook = func(kind event.EventType, _ any) {
		if kind == event.EventFileStatus {
			bus.hook = nil
			during = j.Run(context.Background())
		}
	}
	correctionsWrite(t, j, 1)
	if !errors.Is(during, ErrJobAlreadyRunning) {
		t.Errorf("err = %v, esperava ErrJobAlreadyRunning", during)
	}
}

// Uma correção feita durante a gravação não entrou nela: o arquivo segue marcado
// para a próxima execução, mesmo que o programa feche em seguida.
func TestCorrectionDuringAWriteStaysMarkedInTheMetadata(t *testing.T) {
	game := writeGame(t)
	j, bus := correctionsHooked(t, game)
	status := func() string { return metadata.Load(game).Files["www/data/Map001.json"].Status }
	correctionsApply(t, j, "こんにちは", "Olá")
	// Um registro que só a gravação em curso pode trocar.
	meta := metadata.Load(game)
	entry := meta.Files["www/data/Map001.json"]
	entry.Status = metadata.StatusSuccess
	meta.Files["www/data/Map001.json"] = entry
	if _, err := metadata.Save(game, meta); err != nil {
		t.Fatal(err)
	}
	bus.hook = func(kind event.EventType, _ any) {
		if kind == event.EventFileStatus {
			bus.hook = nil
			correctionsApply(t, j, "こんにちは", "Oi")
			if got := status(); got != metadata.StatusSuccess {
				t.Errorf("o metadado foi regravado (%q) em disputa com a gravação em curso", got)
			}
		}
	}
	correctionsWrite(t, j, 1)
	if got := status(); got != metadata.StatusPartial {
		t.Errorf("status = %q, esperava partial", got)
	}
	correctionsWrite(t, j, 1)
	if got := status(); got != metadata.StatusSuccess {
		t.Errorf("status = %q, esperava success", got)
	}
	if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); !strings.Contains(got, `"Oi"`) {
		t.Errorf("mapa = %s", got)
	}
}

// A recusa de um texto não pode apagar da revisão o que o usuário escreveu depois.
func TestRefusalKeepsANewerCorrection(t *testing.T) {
	j := correctionsRun(t, baseConfig(writeGame(t)), newMemory(t))
	correctionsApply(t, j, "こんにちは", "recusado")
	files := j.correctedFiles()
	var injected []*model.Segment
	for _, f := range files {
		for _, s := range f.segments {
			if s.Target() == "recusado" {
				s = s.WithTarget(s.Source())
			}
			injected = append(injected, s)
		}
	}
	correctionsApply(t, j, "こんにちは", "mais novo")
	if refused := j.syncRefused(files, injected); len(refused) != 1 {
		t.Errorf("recusados = %q, esperava um", refused)
	}
	for _, it := range j.SegmentsForReviewFiltered("all") {
		if it.Source == "こんにちは" && it.Target != "mais novo" {
			t.Errorf("a revisão mostra %q", it.Target)
		}
	}
}

// Um nome próprio que a memória mantém igual ao original está traduzido: corrigir
// outra fala do arquivo não o torna parcial.
func TestCorrectionKeepsCachedIdenticalTextsComplete(t *testing.T) {
	game := writeGame(t)
	mem := newMemory(t)
	if err := mem.Store(context.Background(), memory.Entry{
		SrcLang: "ja", TgtLang: "pt", SourceText: "勝利！", TargetText: "勝利！", Engine: "manual", Status: memory.StatusReviewed,
	}); err != nil {
		t.Fatal(err)
	}
	j := correctionsRun(t, baseConfig(game), mem)
	correctionsApply(t, j, "こんにちは", "Olá")
	correctionsWrite(t, j, 1)
	if got := metadata.Load(game).Files["www/data/Map001.json"].Status; got != metadata.StatusSuccess {
		t.Errorf("status = %q, esperava success", got)
	}
}

// correctionsScriptGame cria um jogo em que a verificação toma "2,5" por um
// separador decimal trocado e devolve a linha do mapa ao original.
func correctionsScriptGame(t *testing.T) (game, mapPath, original string) {
	t.Helper()
	original = `{"events":[null,{"id":1,"pages":[{"list":[` +
		`{"code":355,"indent":0,"parameters":["var x = 1.5; $gameMessage.add(\"こんにちは\");"]},` +
		`{"code":0,"indent":0,"parameters":[]}]}]}]}`
	game = filepath.Join(t.TempDir(), "Hero")
	correctionsWriteFiles(t, game, map[string]string{
		"data/System.json": systemJSON,
		"data/Map001.json": original,
		"js/rpg_core.js":   "",
	})
	return game, filepath.Join(game, "data", "Map001.json"), original
}

// correctionsCancelOnRepair cancela ctx quando a verificação conserta um arquivo.
func correctionsCancelOnRepair(bus *correctionsBus) (ctx context.Context, repaired *bool) {
	ctx, cancel := context.WithCancel(context.Background())
	repaired = new(bool)
	bus.hook = func(_ event.EventType, data any) {
		if e, ok := data.(event.PhaseChangedEvent); ok && strings.Contains(e.Message, "Auto-correção em") {
			*repaired = true
			cancel()
		}
	}
	return ctx, repaired
}

// Desistir da gravação deixa os arquivos corrigidos como o usuário já os tinha; a
// correção entra na próxima tradução. O conserto que a verificação já tinha
// concluído em outro arquivo fica, registrado como parcial.
func TestCancelledWriteLeavesTheGameAsItWas(t *testing.T) {
	for _, during := range []bool{false, true} {
		game, mapPath, _ := correctionsScriptGame(t)
		j, bus := correctionsHooked(t, game)
		j.cfg.ValidateRuntime = true
		// Estragado depois do Run: a verificação também conserta este arquivo.
		correctionsWriteFiles(t, game, map[string]string{"data/System.json": "{quebrado"})
		correctionsApply(t, j, "こんにちは", "Custa 2,5")
		before, meta := correctionsHashes(t, game), metadata.Load(game)

		ctx, repaired := correctionsCancelOnRepair(bus)
		if !during {
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			ctx = cancelled
		}
		if n, err := j.WriteCorrections(ctx); n != 0 || !errors.Is(err, ErrWriteCancelled) {
			t.Errorf("durante=%v: WriteCorrections = %d, %v", during, n, err)
		}
		if *repaired != during {
			t.Errorf("durante=%v: a verificação consertou algo = %v", during, *repaired)
		}
		after, metaAfter := correctionsHashes(t, game), metadata.Load(game)
		if got := correctionsFileStatus(j, "data/Map001.json"); got != event.StatusSuccess {
			t.Errorf("durante=%v: o mapa desfeito aparece como %q", during, got)
		}
		if during {
			const rel = "data/System.json"
			if got := read(t, filepath.Join(game, rel)); got != systemJSON {
				t.Errorf("o JSON inválido voltou ao jogo: %s", got)
			}
			if f := metaAfter.Files[rel]; f.Status != metadata.StatusPartial || f.TranslatedSHA256 != metadata.SHA256File(filepath.Join(game, rel)) {
				t.Errorf("metadado do arquivo consertado = %+v", f)
			}
			delete(before, rel)
			delete(after, rel)
		}
		if !maps.Equal(before, after) {
			t.Errorf("durante=%v: o jogo mudou: %s", during, read(t, mapPath))
		}
		f, was := metaAfter.Files["data/Map001.json"], meta.Files["data/Map001.json"]
		if f.TranslatedSHA256 != was.TranslatedSHA256 || f.Status != metadata.StatusPartial {
			t.Errorf("durante=%v: metadado do mapa era %+v e ficou %+v", during, was, f)
		}

		bus.hook = nil
		cfg := j.cfg
		cfg.Incremental, cfg.ValidateRuntime = true, false
		if _, err := runJob(t, cfg, j.mem, &fakeProvider{}); err != nil {
			t.Fatal(err)
		}
		if got := read(t, mapPath); !strings.Contains(got, "Custa 2,5") {
			t.Errorf("durante=%v: a tradução seguinte não levou a correção: %s", during, got)
		}
	}
}

// contextFunc é um contexto cujo cancelamento depende do estado do jogo.
type contextFunc struct {
	context.Context
	err func() error
}

func (c contextFunc) Err() error { return c.err() }

// Sem backup o arquivo não é remarcado depois: o metadado precisa voltar sozinho ao
// que era, e não dizer completo um arquivo que segue parcial.
func TestCancelledWriteRestoresTheMetadataWithoutABackup(t *testing.T) {
	game, mapPath, _ := correctionsScriptGame(t)
	cfg := baseConfig(game)
	cfg.BackupEnabled = false
	j, err := runJob(t, cfg, newMemory(t), &fakeProvider{fail: provider.ErrRateLimited})
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("Run: %v", err)
	}
	j.cfg.ValidateRuntime = true
	correctionsApply(t, j, "こんにちは", "Olá")
	before, meta := read(t, mapPath), read(t, metadata.Path(game))
	written := false
	ctx := contextFunc{context.Background(), func() error {
		if written = written || read(t, mapPath) != before; written {
			return context.Canceled
		}
		return nil
	}}
	if _, err := j.WriteCorrections(ctx); !errors.Is(err, ErrWriteCancelled) || !written {
		t.Fatalf("err = %v, gravou = %v; esperava o cancelamento depois da gravação", err, written)
	}
	if got := read(t, mapPath); got != before {
		t.Errorf("mapa = %s", got)
	}
	if got := read(t, metadata.Path(game)); got != meta {
		t.Errorf("o metadado mudou:\nantes  %s\ndepois %s", meta, got)
	}
}

// O jogo ficou com a correção que o usuário quis cancelar: ele precisa saber disso.
func TestCancelledWriteThatCannotBeUndoneSaysSo(t *testing.T) {
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	game, mapPath, _ := correctionsScriptGame(t)
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	j.cfg.ValidateRuntime = true
	correctionsApply(t, j, "こんにちは", "Olá")
	before := read(t, mapPath)
	occupied := false
	ctx := contextFunc{context.Background(), func() error {
		if !occupied {
			if read(t, mapPath) == before {
				return nil
			}
			occupied = true
			if err := os.Remove(mapPath); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(mapPath, "ocupado"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return context.Canceled
	}}
	_, err := j.WriteCorrections(ctx)
	if err == nil || errors.Is(err, ErrWriteCancelled) || !occupied {
		t.Fatalf("err = %v, ocupado = %v; esperava a falha ao desfazer", err, occupied)
	}
	for l, want := range map[i18n.Lang]string{
		i18n.PT: "não foi possível desfazer a gravação cancelada: ",
		i18n.EN: "could not undo the cancelled write: ",
	} {
		i18n.Set(l)
		if !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: err = %v, quer %q", l, err, want)
		}
	}
	// O Windows recusa a troca por falta de permissão.
	if !errors.Is(err, os.ErrExist) && !errors.Is(err, os.ErrPermission) {
		t.Errorf("a causa se perdeu: %#v", err)
	}
}

// Cancelar depois de a verificação terminar não desfaz o que ela concluiu.
func TestCancellingAfterTheCheckKeepsItsResult(t *testing.T) {
	game, mapPath, original := correctionsScriptGame(t)
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	j.cfg.ValidateRuntime = true
	correctionsApply(t, j, "こんにちは", "Custa 2,5")
	reverted := metadata.SHA256File(filepath.Join(game+"-ja", "data", "Map001.json"))

	// O metadado só descreve o mapa revertido depois que a verificação termina.
	ctx := contextFunc{context.Background(), func() error {
		if metadata.Load(game).Files["data/Map001.json"].TranslatedSHA256 == reverted {
			return context.Canceled
		}
		return nil
	}}
	if n, err := j.WriteCorrections(ctx); n != 1 || err == nil || !strings.Contains(err.Error(), "devolveu ao original") {
		t.Errorf("WriteCorrections = %d, %v; esperava o aviso da reversão", n, err)
	}
	if ctx.Err() == nil {
		t.Fatal("o cenário precisa do cancelamento depois da verificação")
	}
	if got := read(t, mapPath); got != original {
		t.Errorf("a reversão foi desfeita: %s", got)
	}
}

// O resumo é o que o usuário lê: um arquivo com trechos devolvidos ao original pela
// verificação não pode contar como completo.
func TestTheSummaryCountsAFileRevertedByTheCheckAsPartial(t *testing.T) {
	game, _, _ := correctionsScriptGame(t)
	mem := newMemory(t)
	if err := mem.Store(context.Background(), memory.Entry{
		SrcLang: "ja", TgtLang: "pt", SourceText: "こんにちは", TargetText: "Custa 2,5", Engine: "manual", Status: memory.StatusReviewed,
	}); err != nil {
		t.Fatal(err)
	}
	cfg := baseConfig(game)
	cfg.ValidateRuntime = true
	bus := &correctionsBus{Bus: event.NewBus()}
	defer bus.Close()
	var summary event.JobFinishedEvent
	bus.hook = func(_ event.EventType, data any) {
		if e, ok := data.(event.JobFinishedEvent); ok {
			summary = e
		}
	}
	j := NewJob(cfg, bus, mem, &fakeProvider{})
	if err := j.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if summary.FilesComplete != 1 || summary.FilesPartial != 1 || summary.FilesError != 0 || summary.ExitCode != 0 {
		t.Errorf("resumo = %+v", summary)
	}
	if got := correctionsFileStatus(j, "data/Map001.json"); got != event.StatusPartial {
		t.Errorf("mapa revertido aparece como %q", got)
	}
}

// Um arquivo que falhou segue com erro mesmo que a verificação conserte a versão
// que está no jogo: o código de saída depende disso.
func TestTheCheckDoesNotHideAFileError(t *testing.T) {
	j := NewJob(Config{}, event.NewBus(), nil, nil)
	defer j.bus.Close()
	j.initFiles([]formats.File{{Rel: "data/Map001.json"}})
	j.updateFile("data/Map001.json", event.StatusError, "falhou", 0, 1)
	j.markReverted("data/Map001.json")
	if got := correctionsFileStatus(j, "data/Map001.json"); got != event.StatusError {
		t.Errorf("status = %q", got)
	}
}

func correctionsFileStatus(j *Job, rel string) event.StatusType {
	for _, f := range j.Snapshot().Files {
		if f.Path == rel {
			return f.Status
		}
	}
	return ""
}

// Cancelar a verificação do Run mantém o conserto que ela já tinha concluído, com o
// arquivo parcial no metadado para a próxima execução.
func TestCancellingTheCheckOfARunRecordsItsRepairs(t *testing.T) {
	game, mapPath, original := correctionsScriptGame(t)
	mem := newMemory(t)
	if err := mem.Store(context.Background(), memory.Entry{
		SrcLang: "ja", TgtLang: "pt", SourceText: "こんにちは", TargetText: "Custa 2,5", Engine: "manual", Status: memory.StatusReviewed,
	}); err != nil {
		t.Fatal(err)
	}
	cfg := baseConfig(game)
	cfg.ValidateRuntime = true
	bus := &correctionsBus{Bus: event.NewBus()}
	defer bus.Close()
	ctx, repaired := correctionsCancelOnRepair(bus)
	warned, cancelOnRepair := false, bus.hook
	bus.hook = func(kind event.EventType, data any) {
		cancelOnRepair(kind, data)
		if e, ok := data.(event.PhaseChangedEvent); ok && strings.Contains(e.Message, "verificação pós-tradução falhou") {
			warned = true
		}
	}
	if err := NewJob(cfg, bus, mem, &fakeProvider{}).Run(ctx); err != nil {
		t.Errorf("Run: %v", err)
	}
	if !*repaired || !warned {
		t.Errorf("consertou=%v avisou=%v, esperava os dois", *repaired, warned)
	}
	if got := read(t, mapPath); got != original {
		t.Errorf("o conserto do mapa se perdeu: %s", got)
	}
	meta := metadata.Load(game)
	if f := meta.Files["data/Map001.json"]; f.TranslatedSHA256 != metadata.SHA256File(mapPath) || f.Status != metadata.StatusPartial {
		t.Errorf("metadado do mapa = %+v", f)
	}
	if got := meta.Files["data/System.json"].Status; got != metadata.StatusSuccess {
		t.Errorf("System.json não foi consertado e deveria seguir success, está %q", got)
	}
}

// Num jogo com contêiner a verificação só lê: cancelada ali, a gravação já feita
// vale, e o contêiner não fica diferente dos arquivos soltos.
func TestCancellingTheCheckOfAContainerGameKeepsTheWrite(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Iria")
	correctionsWriteFiles(t, game, map[string]string{"Game.pck": string(godottest.Pack(0,
		godottest.File{Path: "data/story.json", Data: []byte(`{"text":"遠い昔。"}`)},
	))})
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	j.cfg.ValidateRuntime = true
	correctionsApply(t, j, "遠い昔。", "Há muito tempo.")
	pck := filepath.Join(game, "Game.pck")
	before := metadata.SHA256File(pck)
	ctx := contextFunc{context.Background(), func() error {
		if metadata.SHA256File(pck) != before {
			return context.Canceled
		}
		return nil
	}}
	if n, err := j.WriteCorrections(ctx); n != 1 || err != nil {
		t.Errorf("WriteCorrections = %d, %v", n, err)
	}
	const want = `{"text":"Há muito tempo."}`
	if got := correctionsReadPack(t, pck, "data/story.json"); got != want {
		t.Errorf("pacote = %s", got)
	}
	if got := read(t, filepath.Join(game, "data", "story.json")); got != want {
		t.Errorf("arquivo solto = %s", got)
	}
}

// Sem backup, a execução incremental leria a tradução como se fosse o original.
func TestCorrectionWithoutABackupIsNotMarkedForTheNextRun(t *testing.T) {
	for _, sameFolder := range []bool{false, true} {
		game := writeGame(t)
		cfg := baseConfig(game)
		cfg.BackupEnabled = false
		if sameFolder {
			cfg.OutputDir = game + string(filepath.Separator)
		}
		mem := newMemory(t)
		j := correctionsRun(t, cfg, mem)
		correctionsApply(t, j, "こんにちは", "Olá")
		if got := metadata.Load(game).Files["www/data/Map001.json"].Status; got != metadata.StatusSuccess {
			t.Errorf("saída na pasta do jogo=%v: status = %q, esperava success", sameFolder, got)
		}
		cfg.Incremental = true
		correctionsRun(t, cfg, mem)
		if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); strings.Contains(got, "PT[PT[") {
			t.Errorf("saída na pasta do jogo=%v: a tradução foi traduzida de novo: %s", sameFolder, got)
		}
	}
}

// Em outra pasta o jogo de entrada é a cópia do original: mesmo sem backup, a
// correção que o programa fechou sem gravar vai na próxima execução.
func TestCorrectionInASeparateOutputIsMarkedWithoutABackup(t *testing.T) {
	game := writeGame(t)
	cfg := baseConfig(game)
	cfg.BackupEnabled = false
	cfg.OutputDir = filepath.Join(filepath.Dir(game), "out")
	mem := newMemory(t)
	j := correctionsRun(t, cfg, mem)
	correctionsApply(t, j, "こんにちは", "Olá")
	if got := metadata.Load(cfg.OutputDir).Files["www/data/Map001.json"].Status; got != metadata.StatusPartial {
		t.Errorf("status = %q, esperava partial", got)
	}
	cfg.Incremental = true
	correctionsRun(t, cfg, mem)
	if got := read(t, filepath.Join(cfg.OutputDir, "www", "data", "Map001.json")); !strings.Contains(got, `"Olá"`) {
		t.Errorf("a incremental não levou a correção: %s", got)
	}
}

// Duas gravações pedidas ao mesmo tempo acontecem uma depois da outra.
func TestSecondWriteWaitsForTheFirst(t *testing.T) {
	game := writeGame(t)
	j, bus := correctionsHooked(t, game)
	correctionsApply(t, j, "こんにちは", "Olá")
	second := make(chan error, 1)
	bus.hook = func(kind event.EventType, _ any) {
		if kind == event.EventFileStatus {
			bus.hook = nil
			correctionsApply(t, j, "こんにちは", "Oi")
			go func() {
				_, err := j.WriteCorrections(context.Background())
				second <- err
			}()
			time.Sleep(50 * time.Millisecond)
		}
	}
	correctionsWrite(t, j, 1)
	if err := <-second; err != nil {
		t.Errorf("segunda gravação: %v", err)
	}
	if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); !strings.Contains(got, `"Oi"`) {
		t.Errorf("mapa = %s", got)
	}
}

// Uma nova tradução já leva as correções da memória: nada fica pendente dela.
func TestRunClearsTheCorrectionsOfTheEarlierRun(t *testing.T) {
	game := writeGame(t)
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	correctionsApply(t, j, "こんにちは", "Olá")
	if err := j.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(game, "www", "data", "Map001.json")); !strings.Contains(got, `"Olá"`) {
		t.Fatalf("mapa = %s", got)
	}
	correctionsWrite(t, j, 0)
}

// A tecla v conserta o jogo sem tocar no metadado. A correção que não chegou a ser
// gravada, por cancelamento ou porque o programa fechou, ainda precisa ir para o
// jogo na próxima execução, que pula arquivos editados à mão.
func TestCorrectionAfterAnOutsideRepairReachesTheNextRun(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		game, mapPath, original := correctionsScriptGame(t)
		j := correctionsRun(t, baseConfig(game), newMemory(t))
		correctionsWriteFiles(t, game, map[string]string{"data/Map001.json": original})
		correctionsApply(t, j, "こんにちは", "Olá")
		if cancelled {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := j.WriteCorrections(ctx); !errors.Is(err, ErrWriteCancelled) {
				t.Fatalf("err = %v, esperava ErrWriteCancelled", err)
			}
		}
		if got := read(t, mapPath); got != original {
			t.Fatalf("cancelada=%v: mapa = %s", cancelled, got)
		}

		cfg := j.cfg
		cfg.Incremental = true
		prov := &fakeProvider{}
		if _, err := runJob(t, cfg, j.mem, prov); err != nil {
			t.Fatal(err)
		}
		if got := read(t, mapPath); !strings.Contains(got, "Olá") || prov.calls != 0 {
			t.Errorf("cancelada=%v: a incremental não levou a correção: %s (provedor: %q)", cancelled, got, prov.received())
		}
	}
}

// O Run dá por completo um arquivo em que a proteção manteve o nome de uma imagem:
// corrigir outra fala dele não o torna parcial.
func TestCorrectionKeepsAFileWithGuardedTextsComplete(t *testing.T) {
	game := writeGame(t)
	const rel = "www/js/plugins.js"
	correctionsWriteFiles(t, game, map[string]string{
		"www/img/pictures/勇者.png": "png",
		rel:                       "var $plugins =\n[\n{\"name\":\"P\",\"status\":true,\"description\":\"\",\"parameters\":{\"Title Text\":\"勇者\",\"Message Text\":\"こんばんは\"}}\n];\n",
	})
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	status := func() string { return metadata.Load(game).Files[rel].Status }
	if got := status(); got != metadata.StatusSuccess {
		t.Fatalf("depois do Run o status é %q, esperava success", got)
	}
	for _, text := range []string{"Boa noite", "Boa noite!"} {
		correctionsApply(t, j, "こんばんは", text)
		correctionsWrite(t, j, 1)
		if got := status(); got != metadata.StatusSuccess {
			t.Errorf("%s: status = %q, esperava success", text, got)
		}
	}
	if got := read(t, filepath.Join(game, filepath.FromSlash(rel))); !strings.Contains(got, "Boa noite!") || !strings.Contains(got, `"勇者"`) {
		t.Errorf("plugins.js = %s", got)
	}
}

// O Data.wolf gerado pelo modo de reempacotamento também sai do jogo de entrada,
// mesmo que ele não tenha nenhum contêiner.
func TestWriteCorrectionsRefusesToRepackALooseWolfGameInASeparateOutput(t *testing.T) {
	game := filepath.Join(t.TempDir(), "Lecia")
	for _, name := range []string{"CommonEvent.dat", "DataBase.dat", "DataBase.project", "Game.dat"} {
		correctionsWriteFiles(t, game, map[string]string{"Data/BasicData/" + name: string(parity(t, name))})
	}
	cfg := baseConfig(game)
	cfg.OutputDir = filepath.Join(filepath.Dir(game), "out")
	cfg.ExtractorOptions = map[string]string{formats.OptWolfRepackMode: "true"}
	j := correctionsRun(t, cfg, newMemory(t))
	if _, err := os.Stat(filepath.Join(cfg.OutputDir, "Data", "Data.wolf")); err != nil {
		t.Fatalf("o cenário precisa do Data.wolf gerado: %v", err)
	}
	before := correctionsHashes(t, cfg.OutputDir)
	correctionsApply(t, j, "薬草", "Erva boa")
	if _, err := j.WriteCorrections(context.Background()); !errors.Is(err, ErrContainerOutput) {
		t.Errorf("err = %v, esperava ErrContainerOutput", err)
	}
	if !maps.Equal(before, correctionsHashes(t, cfg.OutputDir)) {
		t.Error("a recusa não pode mudar a saída")
	}
}

// Um arquivo que o usuário apagou não existia antes da gravação: desistir dela não
// pode deixá-lo no jogo, nem vazio nem traduzido.
func TestCancelledWriteDoesNotCreateAMissingFile(t *testing.T) {
	game, mapPath, _ := correctionsScriptGame(t)
	j := correctionsRun(t, baseConfig(game), newMemory(t))
	correctionsApply(t, j, "こんにちは", "Olá")
	if err := os.Remove(mapPath); err != nil {
		t.Fatal(err)
	}
	written := false
	ctx := contextFunc{context.Background(), func() error {
		if _, err := os.Stat(mapPath); written || err == nil {
			written = true
			return context.Canceled
		}
		return nil
	}}
	if _, err := j.WriteCorrections(ctx); !errors.Is(err, ErrWriteCancelled) || !written {
		t.Fatalf("err = %v, gravou = %v; esperava o cancelamento depois da gravação", err, written)
	}
	if _, err := os.Stat(mapPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("o mapa apagado voltou ao jogo: %v", err)
	}
}
