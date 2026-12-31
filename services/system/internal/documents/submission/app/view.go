package app

import (
	"context"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Summary は参加の書類の一覧の一行（11-FR-20）。読める提出で、公開済みの要件のものだけ。
type Summary struct {
	Submission
	RequirementName string
	Required        bool
	DueAt           *time.Time
	LatePolicy      string
	// CanEdit は役割で決まる（状態は含めない）。Access の canEdit
	CanEdit bool
}

// FormView は提出の画面に出す様式（11-FR-02）。
type FormView struct {
	Submission Submission
	Rules      Rules
	CanEdit    bool
	// StageCount は審査プロセスの数（0 なら提出で回答済みになり、締切まで直せる）
	StageCount int
}

// Summaries は参加の書類を返す。読めない提出と、公開されていない要件は出さない。
// 並びは締切の早い順（締切がなければ最後）、名前順、ID 順。
func (s *Service) Summaries(ctx context.Context, v Viewer, participationID uuid.UUID) ([]Summary, error) {
	all, err := s.Store.ListByParticipation(ctx, participationID)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, sub := range all {
		canRead, canEdit, err := s.Access(ctx, v, sub)
		if err != nil {
			return nil, err
		}
		if !canRead {
			continue
		}
		r, err := s.rulesFor(ctx, sub)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !r.Published {
			continue
		}
		out = append(out, Summary{
			Submission: sub, RequirementName: r.Name, Required: r.Required,
			DueAt: r.DueAt, LatePolicy: r.LatePolicy, CanEdit: canEdit,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.DueAt == nil) != (b.DueAt == nil) {
			return b.DueAt == nil // 締切のあるものを先に
		}
		if a.DueAt != nil && !a.DueAt.Equal(*b.DueAt) {
			return a.DueAt.Before(*b.DueAt)
		}
		if a.RequirementName != b.RequirementName {
			return a.RequirementName < b.RequirementName
		}
		return a.ID.String() < b.ID.String()
	})
	return out, nil
}

// Form は提出の様式と編集の可否を返す。読めない提出・公開されていない要件は domain.ErrNotFound。
// 編集できない提出（審査中など）は、提出したときの版の様式を返す。revision を指定すると、その改訂の版の様式を返す（11-FR-82）。
func (s *Service) Form(ctx context.Context, v Viewer, id uuid.UUID, revision *int) (FormView, error) {
	sub, err := s.Store.Get(ctx, id)
	if err != nil {
		return FormView{}, err
	}
	canRead, canEdit, err := s.Access(ctx, v, sub)
	if err != nil {
		return FormView{}, err
	}
	if !canRead {
		return FormView{}, domain.ErrNotFound
	}
	r, err := s.rulesFor(ctx, sub)
	if err != nil {
		return FormView{}, err
	}
	if !r.Published {
		return FormView{}, domain.ErrNotFound
	}
	stages, err := s.Store.Stages(ctx, sub.RequirementID)
	if err != nil {
		return FormView{}, err
	}
	version := r.FormVersionID
	switch {
	case revision != nil:
		revs, err := s.Store.Revisions(ctx, id)
		if err != nil {
			return FormView{}, err
		}
		i := slices.IndexFunc(revs, func(rv Revision) bool { return rv.Number == *revision })
		if i < 0 {
			return FormView{}, domain.ErrNotFound
		}
		version = revs[i].FormVersionID
	case !domain.CanEdit(sub.Status):
		version = sub.FormVersionID
	}
	if version != r.FormVersionID {
		if r.Schema, r.UISchema, err = s.Store.FormDefinition(ctx, version); err != nil {
			return FormView{}, err
		}
		r.FormVersionID = version
	}
	return FormView{StageCount: len(stages), Submission: sub, Rules: r, CanEdit: canEdit}, nil
}
