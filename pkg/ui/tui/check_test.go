package tui

import (
	"cmp"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/validator"
	tea "github.com/charmbracelet/bubbletea"
)

var ctrlC = tea.KeyMsg{Type: tea.KeyCtrlC}

// checkRun é uma verificação em andamento, parada até o teste mandar o resultado.
type checkRun struct {
	ctx  context.Context
	game string
	opts validator.Options
	done chan *validator.HealResult
	fail error // falha da própria verificação; definida antes de responder em done
}

// checkResult traduz o jogo e para na tela de resultado. Cada verificação
// iniciada aparece no canal e só termina quando o teste responde em done, mesmo
// depois de cancelada: é o tempo que a real leva para devolver os arquivos.
func checkResult(t *testing.T) (*pump, string, chan *checkRun) {
	t.Helper()
	game, mapPath := writeGame(t)
	runs := make(chan *checkRun, 8)
	m := NewModel(game,
		WithProviderFactory(func(ProviderParams) (provider.Provider, error) { return &fakeProvider{}, nil }),
		WithMemoryOpener(testMemory(t)),
		WithHealer(func(ctx context.Context, game string, opts validator.Options, _ []string, _ func(string)) (*validator.HealResult, error) {
			r := &checkRun{ctx: ctx, game: game, opts: opts, done: make(chan *validator.HealResult, 1)}
			runs <- r
			res := <-r.done
			return res, cmp.Or(r.fail, ctx.Err())
		}))
	m.view = ViewConfigure
	p := newPump(t, m)
	p.key(enter)
	p.until(func() bool { return m.view == ViewResult })
	if m.runErr != nil {
		t.Fatal(m.runErr)
	}
	t.Cleanup(m.stopJob)
	return p, mapPath, runs
}

// checkStart aperta v e devolve a verificação que começou.
func checkStart(p *pump, runs chan *checkRun) *checkRun {
	p.t.Helper()
	pressed := make(chan struct{})
	go func() {
		p.key(runeKey('v'))
		close(pressed)
	}()
	select {
	case <-pressed:
	case <-time.After(10 * time.Second):
		p.t.Fatal("o Update ficou preso na verificação")
	}
	select {
	case r := <-runs:
		p.t.Cleanup(func() {
			select {
			case r.done <- nil:
			default:
			}
		})
		return r
	case <-time.After(10 * time.Second):
		p.t.Fatal("v não iniciou a verificação")
		return nil
	}
}

func checkReport(issues ...validator.Issue) *validator.HealResult {
	return &validator.HealResult{Report: &validator.Report{Issues: issues}}
}

func TestCheckRunsOutsideUpdate(t *testing.T) {
	p, _, runs := checkResult(t)
	run := checkStart(p, runs)
	if run.game != p.m.gamePath || !run.opts.RunRuntime || run.opts.OriginalDir != p.m.snapshot.BackupPath {
		t.Errorf("verificação de %q com %+v", run.game, run.opts)
	}
	if !strings.Contains(p.m.View(), "Verificando o jogo") {
		t.Errorf("a tela não mostra que a verificação está em andamento:\n%s", p.m.View())
	}

	if _, cmd := p.m.Update(runeKey('v')); cmd != nil {
		t.Fatal("o segundo v iniciou outra verificação")
	}
	if run.ctx.Err() != nil {
		t.Fatal("o segundo v cancelou a verificação em andamento")
	}

	run.done <- checkReport()
	p.until(func() bool { return !p.m.busy() })
	if p.m.statusMsg != i18n.T("tui_check_ok", 0) {
		t.Errorf("aviso = %q", p.m.statusMsg)
	}
	checkStart(p, runs)
}

func TestCheckResultReachesTheScreen(t *testing.T) {
	failure := validator.Issue{Severity: validator.SeverityError, Message: "tela preta"}
	healed := checkReport()
	healed.Actions = []validator.HealAction{{File: "data/Map001.json"}}
	broken := errors.New("disco cheio")
	for want, c := range map[string]struct {
		res *validator.HealResult
		err error
	}{
		i18n.T("tui_check_err", 1, "tela preta"):      {res: checkReport(failure)},
		i18n.T("tui_check_healed", 1):                 {res: healed},
		"disco cheio":                                 {err: broken},
		i18n.T("tui_check_kept", 1) + ": disco cheio": {res: healed, err: broken},
	} {
		p, _, runs := checkResult(t)
		run := checkStart(p, runs)
		run.fail = c.err
		run.done <- c.res
		p.until(func() bool { return !p.m.busy() })
		if p.m.statusMsg != want {
			t.Errorf("aviso = %q, esperava %q", p.m.statusMsg, want)
		}
	}
}

// Os consertos concluídos antes do cancelamento ficam no jogo: o usuário precisa
// saber que parte da tradução voltou ao original.
func TestCancelledCheckReportsWhatItKept(t *testing.T) {
	for name, c := range map[string]struct {
		key  tea.KeyMsg
		view ViewState
	}{"n": {runeKey('n'), ViewOpenGame}, "r": {runeKey('r'), ViewReviewing}} {
		t.Run(name, func(t *testing.T) {
			p, _, runs := checkResult(t)
			run := checkStart(p, runs)
			p.key(c.key)
			run.done <- &validator.HealResult{Actions: []validator.HealAction{{File: "data/Map001.json"}, {File: "data/System.json"}}}
			p.until(func() bool { return !p.m.busy() })
			if want := i18n.T("tui_check_kept", 2); p.m.view != c.view || !strings.Contains(p.m.View(), want) {
				t.Errorf("view=%v, sem o aviso %q na tela:\n%s", p.m.view, want, p.m.View())
			}
		})
	}
}

func TestKeyThatCancelledTheCheckActsOnce(t *testing.T) {
	p, _, runs := checkResult(t)
	run := checkStart(p, runs)
	p.key(runeKey('r'))
	run.done <- nil
	p.until(func() bool { return p.m.view == ViewReviewing })
	p.key(tea.KeyMsg{Type: tea.KeyEsc})
	p.until(func() bool { return !p.m.busy() })

	checkStart(p, runs).done <- checkReport()
	p.until(func() bool { return !p.m.busy() })
	if p.m.view != ViewResult {
		t.Errorf("a tecla da verificação anterior agiu de novo: view=%v", p.m.view)
	}
}

// A verificação cancelada ainda devolve arquivos ao lugar: fechar o programa ou
// abrir outro jogo antes disso deixaria o jogo com parte deles trocada.
func TestLeavingTheResultWaitsForTheCancelledCheck(t *testing.T) {
	for name, c := range map[string]struct {
		key  tea.KeyMsg
		left func(*Model) bool
	}{
		"n":      {runeKey('n'), func(m *Model) bool { return m.view == ViewOpenGame && m.job == nil }},
		"r":      {runeKey('r'), func(m *Model) bool { return m.view == ViewReviewing && m.statusMsg == "" }},
		"q":      {runeKey('q'), func(m *Model) bool { return m.quitting && m.mem == nil }},
		"ctrl+c": {ctrlC, func(m *Model) bool { return m.quitting && m.mem == nil }},
	} {
		t.Run(name, func(t *testing.T) {
			p, _, runs := checkResult(t)
			run := checkStart(p, runs)

			// Insistir não adianta a saída: a restauração não pode ficar pela metade.
			for range 2 {
				if _, cmd := p.m.Update(c.key); cmd != nil {
					t.Fatal("a tecla não pode agir antes do fim da verificação")
				}
			}
			if run.ctx.Err() == nil {
				t.Error("sair da tela não cancelou a verificação")
			}
			if c.left(p.m) || p.m.mem == nil || p.m.view != ViewResult {
				t.Fatalf("saiu antes do fim da verificação: view=%v quitting=%v", p.m.view, p.m.quitting)
			}
			if p.m.statusMsg != i18n.T("tui_check_stopping") {
				t.Errorf("aviso = %q", p.m.statusMsg)
			}

			run.done <- nil
			p.until(func() bool { return !p.m.busy() })
			if !c.left(p.m) {
				t.Errorf("a tecla não foi atendida depois da verificação: view=%v quitting=%v aviso=%q", p.m.view, p.m.quitting, p.m.statusMsg)
			}
		})
	}
}

func TestCorrectionsWaitForTheCancelledCheck(t *testing.T) {
	p, mapPath, runs := checkResult(t)
	run := checkStart(p, runs)
	p.key(runeKey('r'))
	for _, k := range []tea.KeyMsg{runeKey('e'), runeKey('!'), enter, {Type: tea.KeyEsc}} {
		p.key(k)
	}
	if p.m.writing > 0 || p.m.unwritten {
		t.Fatal("corrigiu o jogo com a verificação em andamento")
	}

	run.done <- nil
	p.until(func() bool { return p.m.view == ViewReviewing })
	correctionsEdit(p, "!")
	p.key(tea.KeyMsg{Type: tea.KeyEsc})
	p.until(func() bool { return !p.m.busy() })
	if !mapHas(t, mapPath, "PT[こんにちは]!") {
		t.Error("a correção não chegou ao mapa")
	}
}

func TestCheckOfAPreviousJobIsIgnored(t *testing.T) {
	p, _, runs := checkResult(t)
	old := p.m.job
	run := checkStart(p, runs)
	p.key(runeKey('n'))
	run.done <- checkReport()
	p.until(func() bool { return p.m.view == ViewOpenGame })
	if p.m.statusMsg != "" {
		t.Errorf("a verificação do jogo anterior deixou o aviso %q", p.m.statusMsg)
	}
	p.key(enter)
	p.until(func() bool { return p.m.view == ViewConfigure && !p.m.estimating })
	p.key(enter)
	p.until(func() bool { return p.m.view == ViewResult })

	current := checkStart(p, runs)
	before := p.m.View()
	p.m.Update(checkDoneMsg{job: old, res: checkReport(validator.Issue{Severity: validator.SeverityError, Message: "antigo"})})
	if after := p.m.View(); after != before {
		t.Errorf("a tela do novo job mudou:\n%s", after)
	}
	if !p.m.busy() || current.ctx.Err() != nil {
		t.Error("o resultado antigo encerrou a verificação do novo job")
	}
}

// O Bubble Tea transforma SIGTERM em QuitMsg e SIGINT em InterruptMsg.
func TestSignalWaitsForTheCheck(t *testing.T) {
	for name, signal := range map[string]tea.Msg{"SIGTERM": tea.QuitMsg{}, "SIGINT": tea.InterruptMsg{}} {
		t.Run(name, func(t *testing.T) {
			p, _, runs := checkResult(t)
			prog := tea.NewProgram(p.m, tea.WithInput(nil), tea.WithOutput(io.Discard),
				tea.WithoutSignalHandler(), tea.WithFilter(SignalFilter))
			ended := make(chan error, 1)
			go func() {
				_, err := prog.Run()
				ended <- err
			}()
			prog.Send(runeKey('v'))
			run := <-runs
			prog.Send(signal)
			select {
			case <-run.ctx.Done():
			case <-ended:
				t.Fatal("o sinal encerrou o programa com a verificação em andamento")
			}
			run.done <- nil
			if err := <-ended; err != nil {
				t.Error(err)
			}
			if p.m.busy() || !p.m.quitting || p.m.mem != nil {
				t.Errorf("saída incompleta: busy=%v quitting=%v", p.m.busy(), p.m.quitting)
			}
		})
	}
}
