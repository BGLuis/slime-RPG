package job

import (
	"context"
	"errors"

	"github.com/BGLuis/slime-rpg/pkg/detector"
	"github.com/BGLuis/slime-rpg/pkg/event"
	"github.com/BGLuis/slime-rpg/pkg/formats"
	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/metadata"
	"github.com/BGLuis/slime-rpg/pkg/validator"
	"github.com/BGLuis/slime-rpg/pkg/workspace"
)

// validateRuntime roda a verificação pós-tradução quando ela está ligada. Só
// devolve erro se o jogo continua quebrado: uma falha da própria verificação é
// apenas avisada, porque a tradução já foi gravada.
func (j *Job) validateRuntime(ctx context.Context, ws *workspace.Workspace, plan *formats.Plan, det *detector.DetectionResult, backupDir string, files []formats.File, statuses map[string]string) error {
	if !j.cfg.ValidateRuntime {
		return nil
	}
	j.setPhase(event.PhaseCommitting, i18n.T("job_check"))
	var candidates []string
	for _, f := range files {
		candidates = append(candidates, f.Rel)
	}
	_, broken, checkErr := j.postCheck(ctx, ws, plan, det, backupDir, candidates, statuses)
	if checkErr != nil {
		j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
			Phase:   event.PhaseCommitting,
			Message: i18n.T("job_check_fail", checkErr),
		})
		return nil
	}
	return broken
}

// postCheck executa a verificação pós-tradução, que reverte os trechos que
// quebram o jogo. Devolve os arquivos em que reverteu algo, o erro que ela não
// conseguiu corrigir e a falha da própria verificação.
func (j *Job) postCheck(ctx context.Context, ws *workspace.Workspace, plan *formats.Plan, det *detector.DetectionResult, backupDir string, candidates []string, statuses map[string]string) (reverted []string, broken, checkErr error) {
	res, err := validator.Heal(ctx, ws.OutputDir(), validator.Options{
		OriginalDir: backupDir,
		RunRuntime:  true,
		SceneTour:   j.cfg.SceneTour,
	}, candidates, func(msg string) {
		j.bus.PublishEvent(event.EventPhaseChanged, event.PhaseChangedEvent{
			Phase:   event.PhaseCommitting,
			Message: msg,
		})
	})
	if res != nil {
		for _, act := range res.Actions {
			statuses[act.File] = metadata.StatusPartial
			reverted = append(reverted, act.File)
			j.markReverted(act.File)
		}
	}
	if len(reverted) > 0 {
		j.recordMetadata(ws, plan, det, backupDir, statuses)
	}
	if err != nil {
		return nil, nil, err
	}
	if res.Report.HasErrors() && !onlyPreexistingRuntimeErrors(ctx, backupDir, res.Report) {
		broken = errors.New(i18n.T("job_check_errors", res.Report.ErrorCount(), res.Report.Issues[0].Message))
	}
	return reverted, broken, nil
}

// onlyPreexistingRuntimeErrors verifica se os únicos erros restantes no relatório são
// erros de runtime (ex.: plugin DRM fora do NW.js ou 404 de assets ausentes) que já
// aconteciam no backup original.
func onlyPreexistingRuntimeErrors(ctx context.Context, backupDir string, rep *validator.Report) bool {
	if !isDir(backupDir) || rep == nil || !rep.RuntimeRan {
		return false
	}
	origRep, err := validator.Validate(ctx, backupDir, validator.Options{RunRuntime: true})
	if err != nil || !origRep.RuntimeRan || !origRep.HasErrors() {
		return false
	}
	return matchesPreexistingRuntimeErrors(rep, origRep)
}

func matchesPreexistingRuntimeErrors(rep, origRep *validator.Report) bool {
	if rep == nil || origRep == nil || !rep.RuntimeRan || !origRep.RuntimeRan || !origRep.HasErrors() {
		return false
	}
	for _, it := range rep.Issues {
		if it.Severity == validator.SeverityError &&
			it.Category != validator.CategoryRuntime &&
			it.Category != validator.CategoryAsset {
			return false
		}
	}
	type issueKey struct {
		cat  validator.Category
		file string
		msg  string
	}
	origErrors := make(map[issueKey]bool)
	for _, it := range origRep.Issues {
		if it.Severity == validator.SeverityError {
			origErrors[issueKey{it.Category, it.File, it.Message}] = true
		}
	}
	for _, it := range rep.Issues {
		if it.Severity == validator.SeverityError && !origErrors[issueKey{it.Category, it.File, it.Message}] {
			return false
		}
	}
	return true
}
