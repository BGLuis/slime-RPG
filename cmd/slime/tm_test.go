package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
)

type tmRow struct{ src, tgt, source, target, engine, status string }

func setupTM(t *testing.T, entries ...memory.Entry) string {
	t.Helper()
	lang := i18n.Current()
	t.Cleanup(func() { i18n.Set(lang) })
	i18n.Set(i18n.EN)

	db := filepath.Join(t.TempDir(), "memory.db")
	t.Setenv("SLIME_MEMORY_DB", db)
	mem, err := memory.New(db)
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	if err := mem.StoreBatch(context.Background(), entries); err != nil {
		t.Fatal(err)
	}
	return db
}

func execTM(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	stdout = captureStdout(t, func() {
		stderr = captureFilenamesStderr(t, func() { code = runTM(args) })
	})
	return code, stdout, stderr
}

func storedRows(t *testing.T, db string) []tmRow {
	t.Helper()
	conn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rows, err := conn.Query("SELECT src_lang, tgt_lang, source, target, engine, status FROM segment ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []tmRow
	for rows.Next() {
		var r tmRow
		if err := rows.Scan(&r.src, &r.tgt, &r.source, &r.target, &r.engine, &r.status); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTMExport(t *testing.T) {
	setupTM(t,
		memory.Entry{SrcLang: "ja", TgtLang: "pt", SourceText: "剣 & 盾", TargetText: "Espada & Escudo", Engine: "google", Status: memory.StatusMachine},
		memory.Entry{SrcLang: "ja", TgtLang: "pt", SourceText: "勇者", TargetText: "Herói", Engine: "human", Status: memory.StatusReviewed},
		memory.Entry{SrcLang: "ja", TgtLang: "pt", SourceText: "魔王", TargetText: "Rei Demônio", Engine: "glossary", Status: memory.StatusLocked},
		memory.Entry{SrcLang: "ja", TgtLang: "en", SourceText: "勇者", TargetText: "Hero", Engine: "human", Status: memory.StatusReviewed},
	)
	sword := memory.TMXUnit{SrcLang: "ja", TgtLang: "pt", Source: "剣 & 盾", Target: "Espada & Escudo"}
	hero := memory.TMXUnit{SrcLang: "ja", TgtLang: "pt", Source: "勇者", Target: "Herói"}
	demon := memory.TMXUnit{SrcLang: "ja", TgtLang: "pt", Source: "魔王", Target: "Rei Demônio"}

	for _, tc := range []struct {
		name   string
		status string
		want   []memory.TMXUnit
		done   string
	}{
		{"every status", "", []memory.TMXUnit{sword, hero, demon}, "3 segments exported to "},
		{"one status", "reviewed", []memory.TMXUnit{hero}, "1 segments exported to "},
		{"status list with spaces", " reviewed, locked,", []memory.TMXUnit{hero, demon}, "2 segments exported to "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out.tmx")
			code, stdout, stderr := execTM(t, "export", "--src", "ja", "--tgt", "pt", "--out", out, "--status", tc.status)
			if code != 0 || stdout != tc.done+out+"\n" || stderr != "" {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			f, err := os.Open(out)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			units, skipped, err := memory.ReadTMX(f)
			if err != nil || skipped != 0 || !slices.Equal(units, tc.want) {
				t.Errorf("units=%v skipped=%d err=%v, want %v", units, skipped, err, tc.want)
			}
		})
	}
}

func TestTMExportRequiresLanguagesAndOutput(t *testing.T) {
	setupTM(t)
	out := filepath.Join(t.TempDir(), "out.tmx")
	for name, args := range map[string][]string{
		"no --src": {"export", "--tgt", "pt", "--out", out},
		"no --tgt": {"export", "--src", "ja", "--out", out},
		"no --out": {"export", "--src", "ja", "--tgt", "pt"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := execTM(t, args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, "tm export requires") {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("output file was created, stat error = %v", err)
			}
		})
	}
}

const importTMX = `<?xml version="1.0" encoding="UTF-8"?>
<tmx version="1.4"><header srclang="ja"/><body>
<tu><tuv xml:lang="ja"><seg>勇者</seg></tuv><tuv xml:lang="pt"><seg>Herói</seg></tuv></tu>
<tu><tuv xml:lang="ja"><seg>魔王</seg></tuv></tu>
</body></tmx>`

func writeTMX(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in.tmx")
	if err := os.WriteFile(path, []byte(importTMX), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTMImport(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantEngine string
		wantStatus string
	}{
		{"defaults to a human review", nil, "human", "reviewed"},
		{"--engine", []string{"--engine", "omegat"}, "omegat", "reviewed"},
		{"--status locked", []string{"--status", "locked"}, "human", "locked"},
		{"--status machine", []string{"--status", "machine"}, "human", "machine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupTM(t)
			code, stdout, stderr := execTM(t, append([]string{"import", "--file", writeTMX(t)}, tc.args...)...)
			if want := "1 segments imported (status=" + tc.wantStatus + "), 1 skipped (incomplete)\n"; code != 0 || stdout != want || stderr != "" {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			want := []tmRow{{"ja", "pt", "勇者", "Herói", tc.wantEngine, tc.wantStatus}}
			if got := storedRows(t, db); !slices.Equal(got, want) {
				t.Errorf("rows=%v, want %v", got, want)
			}
		})
	}
}

func TestTMImportRejectsBadArguments(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.tmx")
	for _, tc := range []struct {
		name       string
		args       []string
		wantCode   int
		wantStderr string
	}{
		{"no --file", []string{"import"}, 2, "tm import requires"},
		{"invalid --status", []string{"import", "--file", writeTMX(t), "--status", "draft"}, 2, "tm import requires"},
		{"missing file", []string{"import", "--file", missing}, 1, missing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupTM(t)
			code, stdout, stderr := execTM(t, tc.args...)
			if code != tc.wantCode || stdout != "" || !strings.Contains(stderr, tc.wantStderr) {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if got := storedRows(t, db); len(got) != 0 {
				t.Errorf("rows=%v, want none", got)
			}
		})
	}
}

func TestTMGlossaryLocksTerm(t *testing.T) {
	db := setupTM(t)
	code, stdout, stderr := execTM(t, "glossary", "--src", "ja", "--tgt", "pt", "--source", "勇者", "--target", "Herói")
	if code != 0 || stdout != "Locked: \"勇者\" -> \"Herói\"\n" || stderr != "" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	want := []tmRow{{"ja", "pt", "勇者", "Herói", "glossary", "locked"}}
	if got := storedRows(t, db); !slices.Equal(got, want) {
		t.Errorf("rows=%v, want %v", got, want)
	}
}

func TestTMGlossaryListsOnlyLockedTerms(t *testing.T) {
	setupTM(t,
		memory.Entry{SrcLang: "ja", TgtLang: "pt", SourceText: "魔王", TargetText: "Rei Demônio", Engine: "glossary", Status: memory.StatusLocked},
		memory.Entry{SrcLang: "ja", TgtLang: "pt", SourceText: "勇者", TargetText: "Herói", Engine: "human", Status: memory.StatusReviewed},
		memory.Entry{SrcLang: "ja", TgtLang: "en", SourceText: "魔王", TargetText: "Demon King", Engine: "glossary", Status: memory.StatusLocked},
	)
	code, stdout, stderr := execTM(t, "glossary", "--src", "ja", "--tgt", "pt", "--list")
	if code != 0 || stdout != "魔王 -> Rei Demônio\n" || stderr != "" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestTMGlossaryRejectsMissingFlags(t *testing.T) {
	const needLangs, needTerms = "tm glossary requires --src and --tgt", "Use --source and --target"
	for _, tc := range []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"no --src", []string{"glossary", "--tgt", "pt", "--source", "勇者", "--target", "Herói"}, needLangs},
		{"no --tgt", []string{"glossary", "--src", "ja", "--list"}, needLangs},
		{"no --source", []string{"glossary", "--src", "ja", "--tgt", "pt", "--target", "Herói"}, needTerms},
		{"no --target", []string{"glossary", "--src", "ja", "--tgt", "pt", "--source", "勇者"}, needTerms},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupTM(t)
			code, stdout, stderr := execTM(t, tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.wantStderr) {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if got := storedRows(t, db); len(got) != 0 {
				t.Errorf("rows=%v, want none", got)
			}
		})
	}
}

func TestTMWithoutSubcommandCountsEntries(t *testing.T) {
	db := setupTM(t,
		memory.Entry{SrcLang: "ja", TgtLang: "pt", SourceText: "勇者", TargetText: "Herói", Engine: "human", Status: memory.StatusReviewed},
		memory.Entry{SrcLang: "ja", TgtLang: "en", SourceText: "勇者", TargetText: "Hero", Engine: "google", Status: memory.StatusMachine},
	)
	code, stdout, stderr := execTM(t)
	if want := "Translation Memory (" + db + "): 2 entries registered.\n"; code != 0 || stdout != want || stderr != "" {
		t.Errorf("code=%d stdout=%q stderr=%q, want stdout %q", code, stdout, stderr, want)
	}
}

func TestTMUnknownSubcommand(t *testing.T) {
	setupTM(t)
	code, stdout, stderr := execTM(t, "zzz")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "Unknown subcommand: tm zzz") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestTMReportsUnopenableMemoryBeforeUnknownSubcommand(t *testing.T) {
	setupTM(t)
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SLIME_MEMORY_DB", filepath.Join(notDir, "memory.db"))
	code, stdout, stderr := execTM(t, "zzz")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "error opening memory database") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
