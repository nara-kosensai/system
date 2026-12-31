// Package app は CSP・Trusted Types の違反報告を受けて集計する（SPEC-19 の 19-FR-12・19-FR-14）。
package app

import (
	"context"
	"errors"
	"time"

	"github.com/fumikun/hr/services/system/internal/security/domain"
)

// RatePerMinute は IP ごとに1分あたり受け付ける報告の要求の数。
const RatePerMinute = 60

// Retention は集計を残す期間（最後に報告された日から）。
const Retention = 90 * 24 * time.Hour

// ErrRateLimited は IP ごとの上限を超えた。
var ErrRateLimited = errors.New("security: too many reports")

// Store は集計の保存先。
type Store interface {
	// Hit は key の、window ごとの回数を1つ増やして返す。
	Hit(ctx context.Context, key string, window time.Duration, now time.Time) (int, error)
	// Record は同じ違反の件数を増やす（なければ作る）。
	Record(ctx context.Context, vs []domain.Violation, now time.Time) error
	// Purge は before より前に最後に報告された集計を消す。
	Purge(ctx context.Context, before time.Time) error
}

// Service は報告の受け口。
type Service struct {
	Store     Store
	OwnOrigin string // 自分のオリジン（ほかのサイトの画面の報告は数えない）
	Now       func() time.Time
}

// Receive は報告の本文を読み、CSP の違反だけを集計する。読めないもの・対象外のものは黙って捨てる。
// reports は application/reports+json（配列）、legacy は application/csp-report の本文（どちらか一方）。
func (s *Service) Receive(ctx context.Context, ip string, reports []map[string]any, legacy []byte) error {
	now := s.Now()
	n, err := s.Store.Hit(ctx, "csp-report:"+ip, time.Minute, now)
	if err != nil {
		return err
	}
	if n > RatePerMinute {
		return ErrRateLimited
	}
	var vs []domain.Violation
	if reports != nil {
		vs = domain.FromReportingAPI(reports, s.OwnOrigin)
	} else if len(legacy) > 0 {
		vs = domain.FromCSPReport(legacy, s.OwnOrigin)
	}
	if len(vs) == 0 {
		return nil
	}
	return s.Store.Record(ctx, vs, now)
}

// Cleanup は保存期間を過ぎた集計を消す（定期実行）。
func (s *Service) Cleanup(ctx context.Context) error {
	return s.Store.Purge(ctx, s.Now().Add(-Retention))
}
