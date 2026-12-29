package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/BGLuis/slime-rpg/pkg/engine"
	"github.com/BGLuis/slime-rpg/pkg/filenames"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/provider"
)

type filenamesTranslator struct{ engine *engine.Engine }

func newFilenamesTranslator(prov provider.Provider) filenamesTranslator {
	var opts engine.Options
	if b, ok := prov.(interface{ CanBypassRateLimit() bool }); ok {
		opts.CanBypassRateLimit = b.CanBypassRateLimit
	}
	return filenamesTranslator{engine: engine.New(prov, opts)}
}

func (t filenamesTranslator) TranslateBatch(ctx context.Context, texts []string, src, dst string) ([]string, error) {
	translated, err := t.engine.TranslateBatch(ctx, texts, src, dst)
	if err != nil {
		return nil, err
	}
	// O motor preserva o original em falhas recuperáveis. Não deixe essas
	// cópias entrarem no resumo como traduções nem confunda nomes iguais com erro.
	// Uma falha descarta também os nomes traduzidos: sem -o as cópias ficam ao lado
	// dos originais, e repetir o comando traduziria de novo as de uma saída parcial.
	stats := t.engine.Stats()
	if stats.Failed == 0 {
		return translated, nil
	}
	msg := i18n.T("filenames_failed", stats.Failed)
	switch {
	case stats.RateLimited || stats.Throttled:
		msg += "\n" + i18n.T("job_throttled")
	// Um nome recusado também abre o circuito, mesmo com outros já traduzidos.
	case stats.CircuitOpen && stats.Successes == 0:
		msg += "\n" + i18n.T("filenames_no_answer")
	}
	return nil, errors.New(msg)
}

// runFilenames equivale ao --mode filenames da versão Python. Sem -o, as cópias
// com nome traduzido ficam na própria pasta, ao lado dos originais.
func runFilenames(args []string) int {
	var o translateOptions
	var keepOriginal bool
	fs := flag.NewFlagSet("filenames", flag.ExitOnError)
	o.register(fs)
	fs.BoolVar(&keepOriginal, "keep-original", false, "Também copia o arquivo com o nome original")
	_ = fs.Parse(args)

	prov, err := newProvider(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	output := o.output
	if output == "" {
		output = o.input
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, err := filenames.Process(ctx, newFilenamesTranslator(prov), o.input, output, filenames.Options{
		SrcLang: cmp.Or(o.source, defaultSource), TgtLang: o.target, KeepOriginal: keepOriginal,
		Log: func(msg string) { fmt.Println(msg) },
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if keepOriginal {
		fmt.Print(i18n.T("filenames_kept", res.CopiedOriginals))
	}
	return 0
}
