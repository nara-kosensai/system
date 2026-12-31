package app

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// AggregateAnswers はアンケートの回答を項目ごとに集計する（11-FR-76）。絞り込みつき。回答者は出さない（11-FR-77）。
// 自由記述は件数ではなく一覧に入る（様式の定義で決める。11-FR-74）。
func (s *Service) AggregateAnswers(ctx context.Context, requirementID uuid.UUID, f ResponseFilter) ([]domain.Tally, error) {
	rules, err := s.Store.Rules(ctx, requirementID)
	if err != nil {
		return nil, err
	}
	kinds, err := domain.FieldKindsOf(rules.Schema, rules.UISchema)
	if err != nil {
		return nil, err
	}
	rows, err := s.Store.Responses(ctx, requirementID, f)
	if err != nil {
		return nil, err
	}
	var data []json.RawMessage
	for _, r := range rows {
		if r.Data != nil {
			data = append(data, r.Data)
		}
	}
	return domain.Aggregate(data, kinds)
}

// CanReadResponses は人が要件の回答を集計・出力できるかを返す。管理者か、要件の提出の所管部門のスタッフ（11-FR-76）。
func (s *Service) CanReadResponses(ctx context.Context, v Viewer, requirementID uuid.UUID) (bool, error) {
	if v.IsAdmin {
		return true, nil
	}
	return s.Store.IsOwnerDeptOfRequirement(ctx, requirementID, v.PersonID)
}
