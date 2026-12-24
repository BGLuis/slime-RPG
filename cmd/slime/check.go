package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/validator"
)

// runCheck executa validação estática (JSON/JS/assets) e smoke test headless (MV/MZ)
// para detectar traduções que quebram o jogo antes de o jogador abrir o executável.
func runCheck(args []string) int {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	original := fs.String("original", "", i18n.T("flag_original"))
	runtimeCheck := fs.Bool("runtime", true, "Executa smoke test em navegador headless (RPG Maker MV/MZ)")
	tour := fs.Bool("tour", false, "Exercita mapas e cenas comuns após o boot")
	timeout := fs.Duration("timeout", 10*time.Second, "Tempo limite do teste headless")
	browser := fs.String("browser", "", "Caminho para Chromium/Chrome (ou SLIME_BROWSER)")
	fix := fs.Bool("fix", false, "Tenta auto-corrigir partes com erro revertendo apenas os trechos culpados do backup")
	jsonOut := fs.Bool("json", false, "Saída em JSON")
	dir, rest := splitPositional(args)
	_ = fs.Parse(rest)
	if dir == "" {
		dir = "."
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	opts := validator.Options{
		OriginalDir: *original,
		RunRuntime:  *runtimeCheck,
		SceneTour:   *tour,
		Timeout:     *timeout,
		BrowserPath: *browser,
	}

	var report *validator.Report
	var actions []validator.HealAction
	var err error
	if *fix {
		res, herr := validator.Heal(ctx, dir, opts, nil, func(msg string) {
			if !*jsonOut {
				fmt.Println("  →", msg)
			}
		})
		err = herr
		if res != nil {
			report = res.Report
			actions = res.Actions
		}
	} else {
		report, err = validator.Validate(ctx, dir, opts)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if *fix {
			_ = enc.Encode(map[string]any{"actions": actions, "report": report})
		} else {
			_ = enc.Encode(report)
		}
	} else {
		printCheckReport(report)
	}
	if report.HasErrors() {
		return 1
	}
	return 0
}

func printCheckReport(r *validator.Report) {
	fmt.Printf("Verificação: %s (%s)\n", r.GamePath, r.Engine)
	if r.OriginalDir != "" {
		fmt.Printf("Original:    %s\n", r.OriginalDir)
	}
	if r.RuntimeRan {
		fmt.Printf("Headless:    executado (cena alcançada: %s)\n", valueOrDash(r.SceneReached))
		if len(r.TourScenesTested) > 0 {
			fmt.Printf("Tour cenas:  %s\n", strings.Join(r.TourScenesTested, ", "))
		}
	} else if r.RuntimeSkippedReason != "" {
		fmt.Printf("Headless:    ignorado (%s)\n", r.RuntimeSkippedReason)
	}
	if len(r.Issues) == 0 {
		fmt.Printf("OK: nenhum problema encontrado em %s.\n", r.Duration.Round(time.Millisecond))
		return
	}
	fmt.Printf("\nProblemas encontrados: %d erro(s), %d aviso(s)\n", r.ErrorCount(), r.WarningCount())
	for _, it := range r.Issues {
		loc := it.File
		if it.Location != "" {
			loc += " [" + it.Location + "]"
		}
		fmt.Printf("  [%s/%s] %s: %s\n", strings.ToUpper(string(it.Severity)), it.Category, loc, it.Message)
	}
}

func valueOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
