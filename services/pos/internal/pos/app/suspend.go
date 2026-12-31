package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// PauseForParticipation は、参加が停止になった店舗を休止にする（21-FR-75）。休止にするとレジ・モバイルオーダーを受けない。
// 店舗がなければ何もしない。すでに休止・終了の店舗は変えない（同じお知らせが二度届いても結果は同じ）。
// 人の操作ではないので、操作履歴の主体は空（system）にする。呼ぶ側はトランザクションの中（outbox の購読者）。
func (s *Service) PauseForParticipation(ctx context.Context, participation uuid.UUID) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		sh, err := s.Store.ShopByParticipationForUpdate(ctx, participation)
		if errors.Is(err, domain.ErrNotFound) {
			return nil // 参加に店舗がない
		}
		if err != nil {
			return err
		}
		if sh.Status == domain.ShopPaused || sh.Status == domain.ShopClosed {
			return nil
		}
		sh.Status = domain.ShopPaused
		sh.Version++
		sh.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateShop(ctx, *sh); err != nil {
			return err
		}
		if err := s.record(ctx, Actor{}, "pos.shop.pause", "pos_shop", sh.ID.String(),
			map[string]any{"status": string(domain.ShopPaused), "by": "system", "participation": participation.String()}); err != nil {
			return err
		}
		return s.publishShop(ctx, sh)
	})
}
