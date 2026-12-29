package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/job"
	"github.com/BGLuis/slime-rpg/pkg/memory"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/mattn/go-isatty"
)

func runHeadless(o translateOptions) int {
	if err := formats.ValidateOptions(o.extOpts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	det, err := detector.Detect(o.input)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("err_detect", o.input, err))
		return 1
	}
	if o.extractor != "" {
		if det, err = formats.ForceExtractor(det, o.extractor); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	o.source = cmp.Or(o.source, det.ProbableLang, defaultSource)
	if !o.jsonOutput {
		fmt.Print(i18n.T("detected_game", det.GameName, det.Engine))
		fmt.Print(i18n.T("detected_data", det.DataDir, det.FileCount))
		fmt.Print(i18n.T("detected_service", o.translator, o.source, o.target))
	}

	var prov provider.Provider
	if !o.memoryOnly {
		if prov, err = newProvider(o); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}

	mem, err := openMemory()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer mem.Close()

	bus := event.NewBus()
	j := job.NewJob(job.Config{
		GamePath:        o.input,
		ProviderName:    memory.NormalizeEngine(o.translator),
		SourceLang:      o.source,
		TargetLang:      o.target,
		Incremental:     o.incremental,
		EnableProxies:   !o.noProxy,
		BackupEnabled:   !o.noBackup,
		OutputDir:       o.output,
		MemoryOnly:      o.memoryOnly,
		SwitchEngine:    o.switchEngine,
		Review:          reviewHook(o),
		ValidateRuntime: o.check,
		SceneTour:       o.tour,

		Extractor:        o.extractor,
		ExtractorOptions: o.extOpts,
	}, bus, mem, prov)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if o.dryRun {
		est, err := j.Estimate(ctx)
		if err != nil {
			fmt.Fprint(os.Stderr, i18n.T("err_estimate", err))
			return 1
		}
		if o.jsonOutput {
			_ = json.NewEncoder(os.Stdout).Encode(est)
		} else {
			fmt.Println(i18n.T("estimate_title"))
			fmt.Print(i18n.T("estimate_files", est.FilesTotal, est.FilesToProcess, est.SegmentsTotal, est.SegmentsCached))
			fmt.Print(i18n.T("estimate_time", est.EstimatedDuration, est.BackupPath))
		}
		return 0
	}

	done := make(chan struct{})
	ch := bus.SubscribeEvents(4096)
	go func() {
		defer close(done)
		for env := range ch {
			if o.jsonOutput {
				data, _ := json.Marshal(env)
				fmt.Println(string(data))
			} else {
				printEvent(env)
			}
			if env.Type == event.EventJobFinished {
				return
			}
		}
	}()

	runErr := j.Run(ctx)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	bus.UnsubscribeEvents(ch)

	if runErr != nil {
		fmt.Fprint(os.Stderr, i18n.T("err_run", runErr))
	}
	snap := j.Snapshot()
	if !o.jsonOutput {
		printSummary(snap)
	}
	return snap.ExitCode
}

// reviewHook devolve a pausa de revisão manual, ativa só com --review e stdin em
// terminal para não travar automações nem a saída --json.
func reviewHook(o translateOptions) func(string) bool {
	if !o.review || !(isatty.IsTerminal(os.Stdin.Fd()) || isatty.IsCygwinTerminal(os.Stdin.Fd())) {
		return nil
	}
	return func(dir string) bool {
		return confirmReview(os.Stdin, os.Stderr, dir)
	}
}

func confirmReview(in io.Reader, out io.Writer, dir string) bool {
	fmt.Fprint(out, i18n.T("review_prompt", dir))
	line, _ := bufio.NewReader(in).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer != "n" && answer != "no" && answer != "nao" && answer != "não"
}

func printEvent(env event.Envelope) {
	switch e := env.Data.(type) {
	case event.PhaseChangedEvent:
		fmt.Print(i18n.T("event_phase", e.Phase, e.Message))
	case event.FileStatusEvent:
		if e.Status == event.StatusWaiting || e.Status == event.StatusProcessing {
			return
		}
		fmt.Printf("[%s] %s - %s\n", strings.ToUpper(string(e.Status)), e.File, e.Message)
	case event.ProviderThrottledEvent:
		fmt.Print(i18n.T("event_warn", e.Provider, e.Message))
	case event.JobFinishedEvent:
		fmt.Print(i18n.T("event_end", e.FilesComplete, e.FilesPartial, e.FilesError, e.Duration.Round(time.Millisecond)))
	}
}

// printSummary repete no fim os arquivos com falha ou tradução parcial, como o Python.
func printSummary(snap job.Snapshot) {
	var failed, partial []job.FileProgress
	for _, f := range snap.Files {
		switch f.Status {
		case event.StatusError:
			failed = append(failed, f)
		case event.StatusPartial:
			partial = append(partial, f)
		}
	}
	if len(failed) > 0 {
		fmt.Println(i18n.T("summary_failed"))
		for _, f := range failed {
			fmt.Printf("  ✗ %s: %s\n", f.Path, f.Message)
		}
	}
	if len(partial) > 0 {
		fmt.Println(i18n.T("summary_partial"))
		for _, f := range partial {
			fmt.Printf("  • %s: %s\n", f.Path, f.Message)
		}
	}
	fmt.Print(i18n.T("summary_line", snap.SegmentsTotal, snap.SegmentsCached, snap.SegmentsNew, snap.BackupPath, snap.MetaPath))
}
