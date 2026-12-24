package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
)

// runVerify equivale ao --verify-game da versão Python.
func runVerify(args []string) int {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	original := fs.String("original", "", i18n.T("flag_original"))
	dir, rest := splitPositional(args)
	_ = fs.Parse(rest)
	if dir == "" {
		dir = "."
	}

	report, err := metadata.Verify(dir, *original, nil)
	if errors.Is(err, metadata.ErrNoMeta) {
		fmt.Print(i18n.T("verify_no_meta", dir))
		return 1
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, r := range report {
		if r.State != metadata.StateIntact && r.State != metadata.StateUnchanged {
			fmt.Printf("  [%s] %s\n", r.State, r.File)
		}
	}
	fmt.Print(i18n.T("verify_summary", formatSummary(metadata.Summarize(report))))
	return 0
}

// runAdopt equivale ao --adopt da versão Python: registra uma tradução feita
// fora do Slime comparando-a com a pasta original.
func runAdopt(args []string) int {
	fs := flag.NewFlagSet("adopt", flag.ExitOnError)
	original := fs.String("original", "", i18n.T("flag_original"))
	var extractor, source, target string
	for _, n := range []string{"e", "extractor"} {
		fs.StringVar(&extractor, n, "", i18n.T("flag_extractor"))
	}
	for _, n := range []string{"s", "source"} {
		fs.StringVar(&source, n, "", i18n.T("flag_source"))
	}
	for _, n := range []string{"d", "target"} {
		fs.StringVar(&target, n, "", i18n.T("flag_target"))
	}
	dir, rest := splitPositional(args)
	_ = fs.Parse(rest)

	name, exts := formats.ExtensionsFor(extractor)
	if dir == "" || *original == "" || exts == nil {
		fmt.Fprintln(os.Stderr, i18n.T("adopt_usage"))
		return 1
	}
	for _, folder := range []string{dir, *original} {
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			fmt.Fprint(os.Stderr, i18n.T("adopt_no_dir", folder))
			return 1
		}
	}

	meta := metadata.Build(dir, *original, metadata.BuildOptions{
		Origin: metadata.OriginLegacy, Extractor: name, LangSource: source, LangTarget: target,
		Extensions: exts, Previous: metadata.Load(dir),
	})
	path, err := metadata.Save(dir, meta)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	states := make(map[string]int)
	for _, f := range meta.Files {
		states[f.Status]++
	}
	fmt.Print(i18n.T("adopt_saved", path, len(meta.Files), formatSummary(states)))
	return 0
}

func formatSummary(summary map[string]int) string {
	keys := make([]string, 0, len(summary))
	for k := range summary {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, summary[k])
	}
	return strings.Join(parts, ", ")
}
