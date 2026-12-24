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

type tmOptions struct {
	src, tgt, out, file string
	engine, status      string
	source, target      string
	list                bool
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
	var o tmOptions
	fs.StringVar(&o.src, "src", "", "Idioma de origem")
	fs.StringVar(&o.tgt, "tgt", "", "Idioma de destino")
	fs.StringVar(&o.out, "out", "", "Arquivo .tmx de saída")
	fs.StringVar(&o.file, "file", "", "Arquivo .tmx a importar")
	fs.StringVar(&o.engine, "engine", "human", "Rótulo da origem das traduções importadas")
	fs.StringVar(&o.status, "status", "", "Status (export: filtro separado por vírgula; import: reviewed, locked ou machine)")
	fs.StringVar(&o.source, "source", "", "Termo de origem a travar")
	fs.StringVar(&o.target, "target", "", "Tradução fixa do termo")
	fs.BoolVar(&o.list, "list", false, "Lista os termos travados")
	_ = fs.Parse(args)

	switch sub {
	case "":
		return runTMCount(ctx, mem)
	case "export":
		return runTMExport(ctx, mem, o)
	case "import":
		return runTMImport(ctx, mem, o)
	case "glossary":
		return runTMGlossary(ctx, mem, o)
	}
	fmt.Fprint(os.Stderr, i18n.T("tm_unknown_sub", sub))
	return 2
}

func runTMCount(ctx context.Context, mem *memory.TranslationMemory) int {
	count, err := mem.Count(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	path, _ := paths.MemoryDBPath()
	fmt.Print(i18n.T("tm_count", path, count))
	return 0
}

func runTMExport(ctx context.Context, mem *memory.TranslationMemory, o tmOptions) int {
	if o.src == "" || o.tgt == "" || o.out == "" {
		fmt.Fprintln(os.Stderr, i18n.T("tm_export_need"))
		return 2
	}
	var statuses []memory.Status
	for _, st := range strings.Split(o.status, ",") {
		if st = strings.TrimSpace(st); st != "" {
			statuses = append(statuses, memory.Status(st))
		}
	}
	pairs, err := mem.Pairs(ctx, o.src, o.tgt, statuses...)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	f, err := os.Create(o.out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	err = memory.WriteTMX(f, o.src, o.tgt, pairs)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(i18n.T("tm_export_done", len(pairs), o.out))
	return 0
}

func runTMImport(ctx context.Context, mem *memory.TranslationMemory, o tmOptions) int {
	st := memory.Status(o.status)
	if st == "" {
		st = memory.StatusReviewed
	}
	if o.file == "" || (st != memory.StatusReviewed && st != memory.StatusLocked && st != memory.StatusMachine) {
		fmt.Fprintln(os.Stderr, i18n.T("tm_import_need"))
		return 2
	}
	f, err := os.Open(o.file)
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
		entries[i] = memory.Entry{SrcLang: u.SrcLang, TgtLang: u.TgtLang, SourceText: u.Source, TargetText: u.Target, Engine: o.engine, Status: st}
	}
	if err := mem.StoreBatch(ctx, entries); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(i18n.T("tm_import_done", len(units), st, skipped))
	return 0
}

func runTMGlossary(ctx context.Context, mem *memory.TranslationMemory, o tmOptions) int {
	if o.src == "" || o.tgt == "" {
		fmt.Fprintln(os.Stderr, i18n.T("tm_gloss_need"))
		return 2
	}
	if o.list {
		pairs, err := mem.Pairs(ctx, o.src, o.tgt, memory.StatusLocked)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		for _, p := range pairs {
			fmt.Printf("%s -> %s\n", p.Source, p.Target)
		}
		return 0
	}
	if o.source == "" || o.target == "" {
		fmt.Fprintln(os.Stderr, i18n.T("tm_gloss_terms"))
		return 2
	}
	if err := mem.LockTerm(ctx, o.src, o.tgt, "glossary", o.source, o.target); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(i18n.T("tm_locked", o.source, o.target))
	return 0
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
