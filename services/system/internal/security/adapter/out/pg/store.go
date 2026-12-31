// Package pg は違反報告の集計の PostgreSQL の実装。
package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/services/system/internal/security/domain"
)

// Store は csp_reports（集計）と rate_limit（IP ごとの上限）を使う。
type Store struct{ Pool *pgxpool.Pool }

// NewStore は Store を作る。
func NewStore(p *pgxpool.Pool) *Store { return &Store{Pool: p} }

// Hit は rate_limit の固定ウィンドウの回数を増やす（レプリカ間で共有する。19-FR-30）。
func (s *Store) Hit(ctx context.Context, key string, window time.Duration, now time.Time) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `INSERT INTO rate_limit (key, window_start, count) VALUES ($1, $2, 1)
ON CONFLICT (key, window_start) DO UPDATE SET count = rate_limit.count + 1 RETURNING count`, key, now.Truncate(window)).Scan(&n)
	return n, err
}

// Record は同じ違反の件数を増やす。
func (s *Store) Record(ctx context.Context, vs []domain.Violation, now time.Time) error {
	b := &pgx.Batch{}
	for _, v := range vs {
		b.Queue(`INSERT INTO csp_reports (disposition, directive, blocked_url, document_url, source_file, line, count, first_seen_at, last_seen_at)
VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $7)
ON CONFLICT (disposition, directive, blocked_url, document_url, source_file, line)
DO UPDATE SET count = csp_reports.count + 1, last_seen_at = GREATEST(csp_reports.last_seen_at, EXCLUDED.last_seen_at)`,
			v.Disposition, v.Directive, v.BlockedURL, v.DocumentURL, v.SourceFile, v.Line, now)
	}
	if err := s.Pool.SendBatch(ctx, b).Close(); err != nil {
		return fmt.Errorf("csp_reports: %w", err)
	}
	return nil
}

// Purge は before より前に最後に報告された集計を消す。
func (s *Store) Purge(ctx context.Context, before time.Time) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM csp_reports WHERE last_seen_at < $1`, before)
	return err
}

// Summary は集計の1行（管理画面・監視用）。
type Summary struct {
	domain.Violation
	Count      int64
	LastSeenAt time.Time
}

// Top は since 以降に報告された集計を、件数の多い順に limit 件返す。
func (s *Store) Top(ctx context.Context, since time.Time, limit int) ([]Summary, error) {
	rows, err := s.Pool.Query(ctx, `SELECT disposition, directive, blocked_url, document_url, source_file, line, count, last_seen_at
FROM csp_reports WHERE last_seen_at >= $1 ORDER BY count DESC, last_seen_at DESC LIMIT $2`, since, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Summary, error) {
		var x Summary
		err := r.Scan(&x.Disposition, &x.Directive, &x.BlockedURL, &x.DocumentURL, &x.SourceFile, &x.Line, &x.Count, &x.LastSeenAt)
		return x, err
	})
}
