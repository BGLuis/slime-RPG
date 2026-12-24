package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/paths"
)

func openMemory() (*memory.TranslationMemory, error) {
	memPath, err := paths.MemoryDBPath()
	if err != nil {
		return nil, errors.New(i18n.T("err_memory_resolve", err))
	}
	mem, err := memory.New(memPath)
	if err != nil {
		return nil, errors.New(i18n.T("err_memory_open", memPath, err))
	}
	return mem, nil
}

// runTM reúne as ferramentas de memória da versão Python (scripts/tm_*.py).
func runTM(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "repair":
			return runTMRepair(args[1:])
		case "migrate-legacy":
			return runTMMigrateLegacy(args[1:])
		}
	}
	mem, err := openMemory()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer mem.Close()
	ctx := context.Background()

	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("tm "+sub, flag.ExitOnError)
	src := fs.String("src", "", "Idioma de origem")
	tgt := fs.String("tgt", "", "Idioma de destino")
	out := fs.String("out", "", "Arquivo .tmx de saída")
	file := fs.String("file", "", "Arquivo .tmx a importar")
	engineName := fs.String("engine", "human", "Rótulo da origem das traduções importadas")
	status := fs.String("status", "", "Status (export: filtro separado por vírgula; import: reviewed, locked ou machine)")
	source := fs.String("source", "", "Termo de origem a travar")
	target := fs.String("target", "", "Tradução fixa do termo")
	list := fs.Bool("list", false, "Lista os termos travados")
	_ = fs.Parse(args)

	switch sub {
	case "":
		count, err := mem.Count(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		path, _ := paths.MemoryDBPath()
		fmt.Print(i18n.T("tm_count", path, count))
		return 0

	case "export":
		if *src == "" || *tgt == "" || *out == "" {
			fmt.Fprintln(os.Stderr, i18n.T("tm_export_need"))
			return 2
		}
		var statuses []memory.Status
		for _, st := range strings.Split(*status, ",") {
			if st = strings.TrimSpace(st); st != "" {
				statuses = append(statuses, memory.Status(st))
			}
		}
		pairs, err := mem.Pairs(ctx, *src, *tgt, statuses...)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		f, err := os.Create(*out)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer f.Close()
		if err := memory.WriteTMX(f, *src, *tgt, pairs); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Print(i18n.T("tm_export_done", len(pairs), *out))
		return 0

	case "import":
		st := memory.Status(*status)
		if st == "" {
			st = memory.StatusReviewed
		}
		if *file == "" || (st != memory.StatusReviewed && st != memory.StatusLocked && st != memory.StatusMachine) {
			fmt.Fprintln(os.Stderr, i18n.T("tm_import_need"))
			return 2
		}
		f, err := os.Open(*file)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer f.Close()
		units, skipped, err := memory.ReadTMX(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		entries := make([]memory.Entry, len(units))
		for i, u := range units {
			entries[i] = memory.Entry{SrcLang: u.SrcLang, TgtLang: u.TgtLang, SourceText: u.Source, TargetText: u.Target, Engine: *engineName, Status: st}
		}
		if err := mem.StoreBatch(ctx, entries); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Print(i18n.T("tm_import_done", len(units), st, skipped))
		return 0

	case "glossary":
		if *src == "" || *tgt == "" {
			fmt.Fprintln(os.Stderr, i18n.T("tm_gloss_need"))
			return 2
		}
		if *list {
			pairs, err := mem.Pairs(ctx, *src, *tgt, memory.StatusLocked)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			for _, p := range pairs {
				fmt.Printf("%s -> %s\n", p.Source, p.Target)
			}
			return 0
		}
		if *source == "" || *target == "" {
			fmt.Fprintln(os.Stderr, i18n.T("tm_gloss_terms"))
			return 2
		}
		if err := mem.LockTerm(ctx, *src, *tgt, "glossary", *source, *target); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Print(i18n.T("tm_locked", *source, *target))
		return 0
	}
	fmt.Fprint(os.Stderr, i18n.T("tm_unknown_sub", sub))
	return 2
}

func memoryDBFlag(fs *flag.FlagSet) *string {
	return fs.String("db", "", "Caminho do memory.db (padrão: SLIME_MEMORY_DB ou o banco do usuário)")
}

func resolveDB(flagValue string) (string, error) {
	if flagValue != "" {
		return filepath.Abs(flagValue)
	}
	return paths.MemoryDBPath()
}

// runTMRepair corrige a caixa de códigos de controle e limpa lixo do memory.db;
// sem --apply apenas simula.
func runTMRepair(args []string) int {
	fs := flag.NewFlagSet("tm repair", flag.ExitOnError)
	db := memoryDBFlag(fs)
	apply := fs.Bool("apply", false, "Aplica as correções (cria backup antes); sem a flag é dry-run")
	_ = fs.Parse(args)
	path, err := resolveDB(*db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	rep, err := memory.Repair(context.Background(), path, *apply)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tm repair:", err)
		return 1
	}
	verb := map[bool]string{false: i18n.T("tm_verb_would"), true: i18n.T("tm_verb_applied")}[*apply]
	fmt.Print(i18n.T("tm_repair_db", path))
	labels := map[string]string{
		memory.RepairCase:   i18n.T("tm_repair_case"),
		memory.RepairName:   i18n.T("tm_repair_name"),
		memory.RepairXTOK:   i18n.T("tm_repair_xtok"),
		memory.RepairEngine: i18n.T("tm_repair_engine"),
	}
	for _, c := range memory.RepairCategories {
		cat := rep.Categories[c]
		fmt.Print(i18n.T("tm_repair_rows", labels[c], cat.Rows, verb))
		for _, ex := range cat.Examples {
			fmt.Printf("  #%d  %q\n", ex.ID, ex.Before)
			if ex.After != "" {
				fmt.Printf("   -> %q\n", ex.After)
			}
		}
	}
	fmt.Print(i18n.T("tm_repair_prot", verb, rep.ProtectedRows))
	if rep.Applied {
		fmt.Print(i18n.T("tm_repair_backup", rep.BackupPath))
	} else {
		fmt.Println(i18n.T("tm_repair_dry"))
	}
	return 0
}

// runTMMigrateLegacy equivale ao scripts/migrate_cache_to_db.py da versão Python.
func runTMMigrateLegacy(args []string) int {
	fs := flag.NewFlagSet("tm migrate-legacy", flag.ExitOnError)
	db := memoryDBFlag(fs)
	dir := fs.String("dir", "", "Pasta de caches legados (<engine>/cache_<src>_<tgt>.json)")
	_ = fs.Parse(args)
	if *dir == "" {
		fmt.Fprintln(os.Stderr, i18n.T("tm_migrate_need"))
		return 2
	}
	path, err := resolveDB(*db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	mem, err := memory.New(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer mem.Close()
	rep, err := memory.MigrateLegacy(context.Background(), mem, *dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tm migrate-legacy:", err)
		return 1
	}
	fmt.Print(i18n.T("tm_migrate_done", rep.Files, rep.Imported, path))
	fmt.Print(i18n.T("tm_migrate_skip", rep.SkippedNull, rep.Identity))
	return 0
}
