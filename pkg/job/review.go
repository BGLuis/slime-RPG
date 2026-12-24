package job

import (
	"fmt"
	"strings"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

// ReviewItem representa um segmento formatado para exibição e edição nas interfaces TUI/GUI.
type ReviewItem struct {
	ID         string   `json:"id"`
	File       string   `json:"file"`
	Path       string   `json:"path"`
	Source     string   `json:"source"`
	Target     string   `json:"target"`
	Status     string   `json:"status"` // "ok", "error", "partial", "locked", "reviewed"
	Tokens     []string `json:"tokens,omitempty"`
	Suggestion string   `json:"suggestion,omitempty"`
}

// SegmentsForReview retorna todos os segmentos para o painel de revisão.
func (j *Job) SegmentsForReview() []*model.Segment {
	j.mu.RLock()
	defer j.mu.RUnlock()

	copyList := make([]*model.Segment, len(j.segments))
	copy(copyList, j.segments)
	return copyList
}

// SegmentsForReviewFiltered retorna segmentos filtrados para a tela de revisão.
func (j *Job) SegmentsForReviewFiltered(filter string) []ReviewItem {
	j.mu.RLock()
	defer j.mu.RUnlock()

	var items []ReviewItem
	for _, s := range j.segments {
		status := "ok"
		if s.Target() == "" || j.untranslated(s) {
			status = "partial"
		}
		if filter != "" && filter != "all" {
			if filter == "partial" && status != "partial" {
				continue
			}
		}
		filePath := s.ID()
		if f, ok := s.ContextValue("file"); ok {
			filePath = fmt.Sprintf("%v", f)
		} else if before, _, hasHash := strings.Cut(filePath, "#"); hasHash && before != "" {
			filePath = before
		}
		items = append(items, ReviewItem{
			ID:     s.ID(),
			File:   filePath,
			Path:   filePath,
			Source: s.Source(),
			Target: s.Target(),
			Status: status,
		})
	}
	return items
}
