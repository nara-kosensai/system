package app

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/printlayout"
)

// ReviseInput は公開した要件の更新の入力（11-FR-82）。
type ReviseInput struct {
	Requirement NewRequirementInput
	// BaseFormVersionID は画面が見ていた様式の版。今の版と違えば domain.ErrRequirementChanged
	BaseFormVersionID uuid.UUID
	Schema            json.RawMessage
	UISchema          json.RawMessage
	// DryRun なら確かめるだけで、何も書かない
	DryRun bool
}

// Revised は更新の結果。提出の側が、下書きと対象の参加を合わせるのに使う。
type Revised struct {
	Before, After  Requirement
	Old, New       FormVersion // 項目も画面も同じなら、同じ版
	SchemaChanged  bool
	Added, Removed []domain.ItemRef
}

// ReviseRequirement は公開した要件を変える（11-FR-82）。公開した版は変えず、同じ様式に新しい公開済みの版を足して、要件を差し替える。
// 要件の行をロックするので、必ずトランザクションの中で呼ぶ（提出の側の変更と、一緒に確定させる）。
func (s *Service) ReviseRequirement(ctx context.Context, by Actor, id uuid.UUID, in ReviseInput) (Revised, error) {
	cur, err := s.Store.LockRequirement(ctx, id)
	if err != nil {
		return Revised{}, err
	}
	if cur.Status != "published" {
		return Revised{}, domain.ErrNotPublished
	}
	if cur.FormVersionID != in.BaseFormVersionID {
		return Revised{}, domain.ErrRequirementChanged
	}
	in.Requirement.FormVersionID = cur.FormVersionID
	next, err := s.requirementFrom(ctx, id, cur.FiscalYearID, in.Requirement)
	if err != nil {
		return Revised{}, err
	}
	next.Status, next.CreatedAt = cur.Status, cur.CreatedAt
	if err := checkLocked(cur, next); err != nil {
		return Revised{}, err
	}
	old, err := s.checkRevisedForm(ctx, by, cur.FormVersionID, in)
	if err != nil {
		return Revised{}, err
	}
	out := Revised{Before: cur, After: next, Old: old, New: old, SchemaChanged: !domain.SameJSON(old.Schema, in.Schema)}
	if out.Added, out.Removed, err = domain.ItemDiff(old.Schema, old.UISchema, in.Schema, in.UISchema); err != nil {
		return Revised{}, err
	}
	if out.SchemaChanged || !domain.SameJSON(old.UISchema, in.UISchema) {
		versions, err := s.Store.VersionsOf(ctx, old.TemplateID)
		if err != nil {
			return Revised{}, err
		}
		number := old.Number
		var retired []json.RawMessage
		for _, v := range versions {
			number = max(number, v.Number)
			if v.ID != old.ID {
				retired = append(retired, v.Schema)
			}
		}
		if err := domain.CheckItemChanges(old.Schema, in.Schema, retired); err != nil {
			return Revised{}, err
		}
		now := s.Now()
		out.New = FormVersion{ID: uuid.New(), TemplateID: old.TemplateID, Number: number + 1,
			Schema: in.Schema, UISchema: in.UISchema, PublishedAt: &now}
	}
	if in.DryRun {
		return out, nil
	}
	if out.New.ID != old.ID {
		if err := s.Store.InsertVersion(ctx, out.New); err != nil {
			return Revised{}, err
		}
		out.After.FormVersionID = out.New.ID
	}
	return out, s.Store.SaveRevised(ctx, out.After)
}

// checkRevisedForm は新しい項目の定義を、下書きの保存と同じ決まりで確かめ、今の版を返す。
func (s *Service) checkRevisedForm(ctx context.Context, by Actor, versionID uuid.UUID, in ReviseInput) (FormVersion, error) {
	if err := domain.CheckSchema(in.Schema); err != nil {
		return FormVersion{}, err
	}
	if err := domain.CheckUISchema(in.UISchema); err != nil {
		return FormVersion{}, err
	}
	if _, err := printlayout.FromUISchema(in.UISchema); err != nil {
		return FormVersion{}, err
	}
	if err := domain.CheckPrefill(in.Schema); err != nil {
		return FormVersion{}, err
	}
	if err := s.checkTemplates(ctx, by, in.Schema); err != nil {
		return FormVersion{}, err
	}
	return s.Store.Version(ctx, versionID)
}

// checkLocked は、公開したあとに変えられない設定が変わっていないかを確かめる。
// 回答の単位と対象の役割は提出の持ち主を、審査の始め方は審査中の提出を変えてしまうため。
func checkLocked(cur, next Requirement) error {
	if cur.RespondentScope != next.RespondentScope || cur.ResubmitFromReturnedStage != next.ResubmitFromReturnedStage ||
		!sameSet(cur.RespondentRoles, next.RespondentRoles) {
		return domain.ErrLockedField
	}
	// 対象の条件は、公開したあとは外す（空にする）ことだけできる。同じ条件のままならよい
	if len(next.TargetConditions) > 0 && !slices.EqualFunc(cur.TargetConditions, next.TargetConditions, sameCondition) {
		return domain.ErrLockedField
	}
	return domain.CheckRevisable(cur.TargetKinds, next.TargetKinds)
}

func sameCondition(a, b domain.TargetCondition) bool {
	return a.Key == b.Key && slices.Equal(a.Values, b.Values)
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}
