// Package ratelimit はレート制限（SPEC-19 19-FR-30・3-4）。PostgreSQL 上のスライディングウィンドウで、レプリカ間で数を共有する。
package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// ErrRateLimited は、上限を超えたとき（応答は 429・problem+json の rate-limited・Retry-After）。
var ErrRateLimited = errors.New("ratelimit: rate limited")

// Rule は一つの上限。例: ログインは 10回/分（IP と人のキーで数える）。
type Rule struct {
	Name   string        // 対象の名前（キーの先頭に付ける）。例: login
	Limit  int           // ウィンドウの中で許す回数
	Window time.Duration // ウィンドウの長さ
}

// Decision は判定の結果。Allowed が偽なら RetryAfter だけ待てば、また試せる。
type Decision struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

// Limiter はレート制限の判定をする。
type Limiter struct {
	R   *tx.PgxRunner
	Now func() time.Time
}

// Allow は、キーについて今の要求を数え、上限内なら許す。上限を超えた要求も記録する（連打を数えるため）。
// キーは対象の名前と値（例: "login:ip:203.0.113.0"）で、Rule の名前と一緒に使う。
func (l *Limiter) Allow(ctx context.Context, rule Rule, key string) (Decision, error) {
	if rule.Limit <= 0 || rule.Window <= 0 {
		return Decision{}, fmt.Errorf("ratelimit: invalid rule %q", rule.Name)
	}
	now := l.Now()
	full := rule.Name + ":" + key
	q := l.R.Querier(ctx)
	if _, err := q.Exec(ctx, `INSERT INTO rate_limit_hit (key, at) VALUES ($1, $2)`, full, now); err != nil {
		return Decision{}, err
	}
	var count int
	var oldest *time.Time
	err := q.QueryRow(ctx, `SELECT count(*), min(at) FROM rate_limit_hit WHERE key = $1 AND at > $2`, full, now.Add(-rule.Window)).Scan(&count, &oldest)
	if err != nil {
		return Decision{}, err
	}
	if count <= rule.Limit {
		return Decision{Allowed: true, Remaining: rule.Limit - count}, nil
	}
	// 最初の記録が窓から出るまで待つ（その分だけ枠が空く）
	wait := rule.Window
	if oldest != nil {
		wait = oldest.Add(rule.Window).Sub(now)
	}
	if wait < time.Second {
		wait = time.Second
	}
	return Decision{Allowed: false, RetryAfter: wait}, nil
}

// Cleanup は、古い記録を消す。older より前の記録が対象。
func (l *Limiter) Cleanup(ctx context.Context, older time.Duration) (int64, error) {
	tag, err := l.R.Querier(ctx).Exec(ctx, `DELETE FROM rate_limit_hit WHERE at < $1`, l.Now().Add(-older))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
