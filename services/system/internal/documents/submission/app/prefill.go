package app

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Ledger は台帳から x-prefill の値を読む口（SPEC-11 11-FR-03。SPEC-10 の台帳の pg が実装する）。
type Ledger interface {
	// PrefillValues は参加の台帳の値を、台帳のパス（domain.PrefillPaths）ごとに返す。値がないパスは入らない
	PrefillValues(ctx context.Context, participationID uuid.UUID) (map[string]string, error)
}

// prefilledDraft は、台帳の値を x-prefill の項目に入れた下書きを返す（11-FR-03）。
// 下書きに同じ項目が既にあれば、それを残す（団体が消した項目を、また入れないため、呼ぶのは下書きを始めるときだけ）。
// 書ける人の役割がない項目（x-editableBy: reviewer）は入れない（提出者の下書きに審査者の項目を入れると、保存が拒まれるため）。
func (s *Service) prefilledDraft(ctx context.Context, participationID uuid.UUID, schema, draft json.RawMessage) (json.RawMessage, error) {
	spec, err := docdomain.PrefillSpec(schema)
	if err != nil {
		return nil, err
	}
	if len(spec) == 0 || s.Ledger == nil {
		return draft, nil
	}
	reviewerOnly, err := ReviewerOnlyKeys(schema)
	if err != nil {
		return nil, err
	}
	vals, err := s.Ledger.PrefillValues(ctx, participationID)
	if err != nil {
		return nil, err
	}
	m := map[string]json.RawMessage{}
	if len(draft) > 0 {
		if err := json.Unmarshal(draft, &m); err != nil || m == nil {
			return nil, ErrDraftInvalid
		}
	}
	for key, path := range spec {
		if _, ok := m[key]; ok || contains(reviewerOnly, key) {
			continue
		}
		v, ok := vals[path]
		if !ok || v == "" {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		m[key] = b
	}
	return json.Marshal(m)
}

// OpenDraft は未着手の提出を下書きにし、台帳の値を x-prefill の項目に入れる（11-FR-03）。
// 読めない提出は domain.ErrNotFound。書ける人だけが開ける（書けなければ ErrNotEditable）。
// 下書き以上の提出は変えず、今の提出を返す。
func (s *Service) OpenDraft(ctx context.Context, v Viewer, id uuid.UUID) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	canRead, canEdit, err := s.Access(ctx, v, cur)
	if err != nil {
		return cur, err
	}
	if !canRead {
		return cur, domain.ErrNotFound
	}
	rules, err := s.Store.Rules(ctx, cur.RequirementID)
	if err != nil {
		return cur, err
	}
	if !rules.Published {
		return cur, domain.ErrNotFound
	}
	if cur.Status != domain.StatusNotStarted {
		return cur, nil
	}
	if !canEdit {
		return cur, domain.ErrNotEditable
	}
	if cur.ConfirmStartedAt != nil {
		return cur, domain.ErrConfirming
	}
	draft, err := s.prefilledDraft(ctx, cur.ParticipationID, rules.Schema, cur.Draft)
	if err != nil {
		return cur, err
	}
	next := cur
	next.Draft, next.Status, next.UpdatedAt = draft, domain.StatusDraft, s.Now()
	next.DraftUpdatedBy, next.FormVersionID = &v.PersonID, rules.FormVersionID
	if err := s.commit(ctx, &next, cur.Status, cur.Version, ""); err != nil {
		return cur, err
	}
	return next, nil
}

// contains は文字列が列にあるかを返す。
func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
