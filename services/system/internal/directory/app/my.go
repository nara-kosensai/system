package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// MyParticipation は人が所属か担当教員の参加の一行（10-FR-01・21）。
type MyParticipation struct {
	ID               uuid.UUID
	Name             string
	Kind             domain.Kind
	Status           domain.Status
	OrganizationID   uuid.UUID
	OrganizationName string
	FiscalYearID     uuid.UUID
	FiscalYearName   string
	IsCurrent        bool
	FiscalYearNumber int
	// Memberships は人の所属（参加ごとに一つか二つ。役割は人が決める）
	Memberships []MyMembership
	// Advisor は人がこの参加の担当教員か
	Advisor bool
}

// MyMembership は人の所属の一つ（ID と役割）。
type MyMembership struct {
	ID   uuid.UUID
	Role domain.Role
}

// ParticipationMember は参加の構成員の一行（名簿。10-FR-76）。
type ParticipationMember struct {
	MembershipID uuid.UUID
	PersonID     uuid.UUID
	DisplayName  string
	Email        string
	Role         domain.Role
}

// MyParticipations は人が所属か担当教員の参加を返す。今の年度が先、年度の番号の新しい順、名前順。
func (s *Service) MyParticipations(ctx context.Context, personID uuid.UUID) ([]MyParticipation, error) {
	return s.Store.MyParticipations(ctx, personID)
}

// ParticipationMembers は参加の構成員を返す（名簿）。読みは RLS を迂回する。認可は呼ぶ側で済ませる（membership:read）。
// 参加がなければ空。
func (s *Service) ParticipationMembers(ctx context.Context, participationID uuid.UUID) ([]ParticipationMember, error) {
	var out []ParticipationMember
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.Store.ParticipationMembers(ctx, participationID)
		return err
	})
	return out, err
}
