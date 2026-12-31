package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// AdvisorPerson は参加の担当教員の一人（名前とメール。10-FR-21）。
type AdvisorPerson struct {
	PersonID    uuid.UUID
	DisplayName string
	Email       string
}

// AdvisorPeople は参加の担当教員を名前の順に返す。読みは RLS を迂回する。認可は呼ぶ側で済ませる（membership:read）。
func (s *Service) AdvisorPeople(ctx context.Context, participationID uuid.UUID) ([]AdvisorPerson, error) {
	var out []AdvisorPerson
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.Store.AdvisorPeople(ctx, participationID)
		return err
	})
	return out, err
}
