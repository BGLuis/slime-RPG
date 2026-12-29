package main

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/provider/proxy"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
)

type translateOptions struct {
	input, output, translator, source, target string
	synopsis, model                           string
	noBackup, memoryOnly, switchEngine        bool
	incremental, noProxy, dryRun, jsonOutput  bool
	tui, gui, review, check, tour             bool
	extractor                                 string
	extOpts                                   optionList
}

// optionList acumula flags --opt chave=valor repetidas.
type optionList map[string]string

func (l *optionList) String() string { return fmt.Sprint(map[string]string(*l)) }

func (l *optionList) Set(v string) error {
	key, value, ok := strings.Cut(v, "=")
	if !ok || strings.TrimSpace(key) == "" {
		return errors.New(i18n.T("err_option_format", v))
	}
	if *l == nil {
		*l = optionList{}
	}
	(*l)[strings.TrimSpace(key)] = value
	return nil
}

func (o *translateOptions) register(fs *flag.FlagSet) {
	str := func(p *string, def, usage string, names ...string) {
		for _, n := range names {
			fs.StringVar(p, n, def, usage)
		}
	}
	boolean := func(p *bool, def bool, usage string, names ...string) {
		for _, n := range names {
			fs.BoolVar(p, n, def, usage)
		}
	}
	str(&o.input, ".", "Pasta do jogo ou arquivo", "i", "input")
	str(&o.output, "", "Pasta de destino", "o", "output")
	str(&o.extractor, "", "Força o extrator: rpgmaker, wolfrpg, antoolkit, unityloc, playmaker, unityassets, godot, csv, json", "e", "extractor")
	fs.Var(&o.extOpts, "opt", "Opção do extrator chave=valor (repetível)")
	str(&o.translator, "google", "Provedor de tradução", "t", "translator", "service")
	str(&o.source, "", "Idioma de origem", "s", "source", "from")
	str(&o.target, "pt", "Idioma de destino", "d", "target", "to")
	str(&o.synopsis, "", "Sinopse do jogo", "synopsis", "sinopse")
	str(&o.model, "", "Modelo do Ollama", "model")
	boolean(&o.noBackup, false, "Não criar backup", "no-backup")
	boolean(&o.memoryOnly, false, "Só a Memória de Tradução", "memory-only", "offline")
	boolean(&o.switchEngine, false, "Trocar de provedor", "switch-engine")
	boolean(&o.incremental, true, "Só arquivos alterados", "incremental")
	boolean(&o.noProxy, !proxy.EnabledByEnv(), "Sem pool de proxies", "no-proxy")
	boolean(&o.dryRun, false, "Estimativa sem alterar arquivos", "dry-run")
	boolean(&o.jsonOutput, false, "Saída em JSON Lines", "json")
	boolean(&o.review, false, "Pausa para revisar a pasta de processamento antes de gravar", "review")
	boolean(&o.check, false, "Executa verificação estática + smoke test headless após traduzir", "check")
	boolean(&o.tour, false, "Durante --check, exercita carregamento de mapas e cenas comuns", "tour")
	boolean(&o.tui, false, "Forçar Terminal UI", "tui")
	boolean(&o.gui, false, "Forçar Desktop UI", "gui", "native")
}

const defaultSource = "ja"

func newProvider(o translateOptions) (provider.Provider, error) {
	return session.NewProvider(providerParams(o))
}

func providerParams(o translateOptions) session.ProviderParams {
	return session.ProviderParams{ID: o.translator, Model: o.model, Synopsis: o.synopsis, Proxies: !o.noProxy}
}

// splitPositional separa o primeiro argumento posicional das flags, já que o
// pacote flag para de ler flags no primeiro argumento posicional.
func splitPositional(args []string) (string, []string) {
	for i, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if i > 0 && strings.HasPrefix(args[i-1], "-") && !strings.Contains(args[i-1], "=") {
			continue
		}
		return a, append(append([]string{}, args[:i]...), args[i+1:]...)
	}
	return "", args
}
