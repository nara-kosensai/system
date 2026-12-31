package app

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Event はリアルタイムの通知（SSE で画面に送る。21-FR-12・42・61）。
// 画面は通知を受けて該当の一覧を取り直す。中身は小さく保つ（PostgreSQL の NOTIFY は 8000 バイトまで）。
type Event struct {
	ID     int64
	ShopID uuid.UUID
	Kind   string // order・product・catalog・shop・resync
	Data   map[string]any
	At     time.Time
}

// EventSink は通知を記録し、コミットのときに全レプリカへ配る（LISTEN/NOTIFY。21-NFR-02）。
// トランザクションの中で呼ぶと、ロールバックした変更の通知は配られない。
type EventSink interface {
	Publish(ctx context.Context, e Event) error
	// Since は shop の after より後の通知を古い順に返す（再接続の取りこぼしを埋める）。
	Since(ctx context.Context, shop uuid.UUID, after int64, limit int) ([]Event, error)
	// Cleanup は before より古い通知を消す。
	Cleanup(ctx context.Context, before time.Time) error
}

func (s *Service) publish(ctx context.Context, shop uuid.UUID, kind string, data map[string]any) error {
	if s.Events == nil {
		return nil
	}
	if data == nil {
		data = map[string]any{} // 中身のない通知も JSON のオブジェクト（OpenAPI の PosEvent*）
	}
	return s.Events.Publish(ctx, Event{ShopID: shop, Kind: kind, Data: data, At: s.Clock.Now()})
}

func (s *Service) publishOrder(ctx context.Context, o *Order) error {
	return s.publish(ctx, o.ShopID, "order", map[string]any{"id": o.ID.String(), "number": o.Number,
		"kitchen": string(o.Kitchen), "source": string(o.Source)})
}

func (s *Service) publishProduct(ctx context.Context, p *Product) error {
	d := map[string]any{"id": p.ID.String(), "soldOut": p.SoldOut, "version": p.Version}
	if p.Stock != nil {
		d["stock"] = *p.Stock
	}
	return s.publish(ctx, p.ShopID, "product", d)
}

func (s *Service) publishShop(ctx context.Context, sh *Shop) error {
	return s.publish(ctx, sh.ID, "shop", map[string]any{"version": sh.Version, "status": string(sh.Status),
		"mobileEnabled": sh.MobileEnabled})
}

// OpenStream は店舗の通知を購読してよいかを確かめる（担当・委員会）。
func (s *Service) OpenStream(ctx context.Context, a Actor, shop uuid.UUID) error {
	_, err := s.access(ctx, a, shop)
	return err
}

// Replay は Last-Event-ID より後の通知を返す。多すぎれば truncated を返し、画面はすべて取り直す。
func (s *Service) Replay(ctx context.Context, shop uuid.UUID, after int64) (events []Event, truncated bool, err error) {
	if s.Events == nil {
		return nil, false, nil
	}
	const max = 500
	evs, err := s.Events.Since(ctx, shop, after, max+1)
	if err != nil {
		return nil, false, err
	}
	if len(evs) > max {
		return evs[:max], true, nil
	}
	return evs, false, nil
}

// CleanupEvents は1日より古い通知を消す（SSE の再送に使うのは1日分。SPEC-21 §5）。
// あわせて、受け渡し・取り消しから1日たった注文の Push の購読も消す（21-FR-53）。
func (s *Service) CleanupEvents(ctx context.Context) error {
	before := s.Clock.Now().Add(-24 * time.Hour)
	if s.Mobile != nil {
		if err := s.Mobile.CleanupPush(ctx, before); err != nil {
			return err
		}
	}
	if s.Events == nil {
		return nil
	}
	return s.Events.Cleanup(ctx, before)
}
