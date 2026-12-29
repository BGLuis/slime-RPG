package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/paths"
	"github.com/BGLuis/slime-rpg/pkg/settings"
)

func printLists() {
	fmt.Println(i18n.T("list_extractors"))
	for _, e := range []string{"rpgmaker", "wolfrpg", "antoolkit", "unityloc", "playmaker", "unityassets", "godot", "csv", "json"} {
		fmt.Println("  -", i18n.T("extractor_"+e))
	}
	fmt.Println(i18n.T("list_translators"))
	for _, t := range []string{"google", "deepl", "ollama"} {
		fmt.Println("  -", t)
	}
	fmt.Println(i18n.T("list_languages"))
	for _, l := range i18n.TranslationLanguages {
		fmt.Printf("  - %s: %s\n", l, i18n.T("lang_"+l))
	}
}

// extractLangFlag remove --lang/-lang de args (global a todos os comandos) e
// devolve o valor informado.
func extractLangFlag(args []string) ([]string, string) {
	rest := make([]string, 0, len(args))
	lang := ""
	for i := 0; i < len(args); i++ {
		a := strings.TrimLeft(args[i], "-")
		switch {
		case strings.HasPrefix(args[i], "-") && a == "lang" && i+1 < len(args):
			lang = args[i+1]
			i++
		case strings.HasPrefix(args[i], "-") && strings.HasPrefix(a, "lang="):
			lang = strings.TrimPrefix(a, "lang=")
		default:
			rest = append(rest, args[i])
		}
	}
	return rest, lang
}

// runLang mostra o idioma da interface ou, com um código, grava a preferência
// em settings.db (compartilhado com a versão Python).
func runLang(args []string) int {
	path, err := paths.SettingsDBPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(args) == 0 {
		cur := i18n.Current()
		fmt.Print(i18n.T("lang_current", cur, i18n.Names[cur]))
		return 0
	}
	l, ok := i18n.Normalize(args[0])
	if !ok {
		fmt.Fprint(os.Stderr, i18n.T("lang_invalid", args[0]))
		return 2
	}
	if err := settings.SaveLanguage(path, l); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("lang_save_fail", err))
		return 1
	}
	i18n.Set(l)
	fmt.Print(i18n.T("lang_saved", l))
	return 0
}
