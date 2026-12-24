package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/settings"
	"github.com/BGLuis/slime-rpg/pkg/ui/native"
	"github.com/BGLuis/slime-rpg/pkg/ui/tui"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-isatty"
)

var (
	version = "0.1.0-dev"
	commit  = "none"
	date    = "unknown"
)

func printUsage() {
	fmt.Print(i18n.T("usage", version))
}

func main() {
	args, langFlag := extractLangFlag(os.Args[1:])
	i18n.Set(settings.ResolveLanguage(langFlag, os.Getenv))
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if isGUIExecutable(os.Args[0]) && !isKnownSubcommand(args[0]) {
			// Quando invocado via atalho slime-gui <pasta>, o primeiro argumento posicional é a pasta do jogo.
		} else {
			cmd, args = args[0], args[1:]
		}
	}

	switch cmd {
	case "version":
		printVersion()
		return
	case "help":
		printUsage()
		return
	case "verify":
		os.Exit(runVerify(args))
	case "check":
		os.Exit(runCheck(args))
	case "adopt":
		os.Exit(runAdopt(args))
	case "filenames":
		os.Exit(runFilenames(args))
	case "tm":
		os.Exit(runTM(args))
	case "list":
		printLists()
		return
	case "lang":
		os.Exit(runLang(args))
	case "", "translate", "tui", "gui":
	default:
		fmt.Fprint(os.Stderr, i18n.T("unknown_command", cmd))
		printUsage()
		os.Exit(2)
	}
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-v") {
		printVersion()
		return
	}

	isTerminal := isatty.IsTerminal(os.Stdin.Fd()) || isatty.IsCygwinTerminal(os.Stdin.Fd())
	mode, o, err := resolveDispatch(os.Args[0], cmd, args, isTerminal, flag.ExitOnError)
	if err != nil {
		os.Exit(2)
	}

	switch mode {
	case modeGUI:
		if err := native.Run(o.input); err != nil {
			fmt.Fprint(os.Stderr, i18n.T("err_gui_start", err))
			os.Exit(1)
		}
		return
	case modeTUI:
		p := tea.NewProgram(tui.NewModel(o.input), tea.WithAltScreen(), tea.WithFilter(tui.SignalFilter))
		if _, err := p.Run(); err != nil {
			fmt.Fprint(os.Stderr, i18n.T("err_tui_start", err))
			os.Exit(1)
		}
		return
	default:
		os.Exit(runHeadless(o))
	}
}

type uiMode int

const (
	modeCLI uiMode = iota
	modeTUI
	modeGUI
)

func isGUIExecutable(argv0 string) bool {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(argv0)), ".exe")
	return base == "slime-gui"
}

func isKnownSubcommand(s string) bool {
	switch s {
	case "version", "help", "verify", "check", "adopt", "filenames", "tm", "list", "lang", "translate", "tui", "gui":
		return true
	default:
		return false
	}
}

// sanitizeTrailingInputFlag remove -i/--input solto no fim dos argumentos (caso um
// arquivo .desktop legado use "Exec=slime --gui -i %f" e seja aberto sem arquivo).
func sanitizeTrailingInputFlag(args []string) []string {
	if len(args) == 0 {
		return args
	}
	last := args[len(args)-1]
	if last == "-i" || last == "--input" || last == "-input" {
		return args[:len(args)-1]
	}
	return args
}

func resolveDispatch(argv0, cmd string, args []string, isTerminal bool, errorHandling flag.ErrorHandling) (uiMode, translateOptions, error) {
	cleaned := sanitizeTrailingInputFlag(args)
	var o translateOptions
	fs := flag.NewFlagSet("slime", errorHandling)
	fs.Usage = printUsage
	o.register(fs)
	if err := fs.Parse(cleaned); err != nil {
		return modeCLI, o, err
	}

	if cmd == "gui" || isGUIExecutable(argv0) {
		o.gui = true
	}
	if cmd == "tui" {
		o.tui = true
	}
	if o.input == "." && fs.NArg() > 0 {
		o.input = fs.Arg(0)
	}

	if o.gui {
		return modeGUI, o, nil
	}
	if (o.tui || (isTerminal && len(cleaned) == 0 && cmd == "")) && !o.dryRun {
		return modeTUI, o, nil
	}
	if !isTerminal && len(cleaned) == 0 && cmd == "" && !o.dryRun {
		return modeGUI, o, nil
	}
	return modeCLI, o, nil
}

func printVersion() {
	fmt.Printf("Slime RPG (Go) v%s (commit: %s, date: %s)\n", version, commit, date)
}
