package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// DiffRevisions は提出の二つの改訂（番号）の差分を返す（11-FR-42）。
func (s *Service) DiffRevisions(ctx context.Context, submissionID uuid.UUID, from, to int) ([]domain.Change, error) {
	revs, err := s.Store.Revisions(ctx, submissionID)
	if err != nil {
		return nil, err
	}
	var a, b *Revision
	for i := range revs {
		switch revs[i].Number {
		case from:
			a = &revs[i]
		case to:
			b = &revs[i]
		}
	}
	if a == nil || b == nil {
		return nil, domain.ErrNotFound
	}
	return domain.Diff(a.Data, b.Data)
}
