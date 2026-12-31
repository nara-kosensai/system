package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// ParticipationListItem は年度の参加の一覧の一行（管理の画面。10-FR-21・30）。
type ParticipationListItem struct {
	Participation
	OrganizationName string
	// OwnerDepartmentName は所管部門の名前。未設定なら空
	OwnerDepartmentName string
	// MemberCount は構成員の人数（役割を兼ねる人は1人と数える）
	MemberCount int
	// AdvisorCount は担当教員の人数
	AdvisorCount int
}

// Organizations は団体の一覧を名前順に返す。認可は呼ぶ側で済ませる（directory:admin）。
func (s *Service) Organizations(ctx context.Context) ([]Organization, error) {
	return s.Store.Organizations(ctx)
}

// YearParticipations は年度の参加の一覧を返す。年度がなければ domain.ErrNotFound。
// 人数を数えるために所属の RLS を迂回する。認可は呼ぶ側で済ませる（directory:admin）。
func (s *Service) YearParticipations(ctx context.Context, yearID uuid.UUID) ([]ParticipationListItem, error) {
	if ok, err := s.Store.FiscalYearExists(ctx, yearID); err != nil {
		return nil, err
	} else if !ok {
		return nil, domain.ErrNotFound
	}
	var out []ParticipationListItem
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.Store.YearParticipations(ctx, yearID)
		return err
	})
	return out, err
}
