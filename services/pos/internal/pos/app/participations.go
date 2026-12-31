package app

import (
	"context"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// ShopParticipation は模擬店の参加の候補（店舗を参加に結びつけるときに一覧で選ぶ）。
// ID は uuid の文字列で、Status は参加の状態（申請中から終了まで。不採択は含まない）。
type ShopParticipation struct {
	ID               string
	Name             string
	OrganizationName string
	FiscalYearName   string
	Status           string
}

// ShopParticipations は模擬店の参加の候補を返す port（SPEC-10 の台帳を読む）。
type ShopParticipations interface {
	ShopParticipations(ctx context.Context) ([]ShopParticipation, error)
}

// ListShopParticipations は模擬店の参加の候補の一覧を返す（委員会だけ。21-FR-75）。
func (s *Service) ListShopParticipations(ctx context.Context, a Actor) ([]ShopParticipation, error) {
	if !a.Committee {
		return nil, domain.ErrForbidden
	}
	if s.Participations == nil {
		return []ShopParticipation{}, nil
	}
	return s.Participations.ShopParticipations(ctx)
}
