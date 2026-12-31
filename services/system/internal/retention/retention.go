// Package retention は個人情報の自動消去（SPEC-19 19-FR-61・62）。毎朝、各モジュールの消去口（Purger）を動かし、
// 消した件数を操作履歴に残す。既定では止めてあり、消さずに数える（dry-run）のが既定。
package retention

import (
	"context"
	"log/slog"
	"time"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
)

// jst は消去の日付を数える時刻帯（毎朝の定期ジョブは日本時間）。
var jst = time.FixedZone("JST", 9*60*60)

// RunHour は毎日動かす時刻（日本時間の3時。利用の少ない時間）。
const RunHour = 3

// Purger は一つのモジュールの消去口。モジュールごとに実装し、保存期限を過ぎたものだけを消す。
type Purger interface {
	// Name は操作履歴と記録に出す名前（例: documents）
	Name() string
	// Purge は now の時点で期限を過ぎたものを消す。dryRun なら消さずに件数だけ返す。
	Purge(ctx context.Context, now time.Time, dryRun bool) (map[string]int64, error)
}

// Notifier は消去の前に知らせる口（19-FR-62）。dryRun なら書かずに件数だけ返す。
type Notifier interface {
	Name() string
	Notify(ctx context.Context, now time.Time, dryRun bool) (int64, error)
}

// Job は消去の一回分を動かす。
type Job struct {
	Notifiers []Notifier
	Purgers   []Purger
	Audit     auditport.Recorder
	Log       *slog.Logger
	Now       func() time.Time
	DryRun    bool
}

// RunOnce は、予告を書いてから、すべての消去口を一度ずつ動かす。一つが失敗しても、ほかは動かす。最初の失敗を返す。
func (j *Job) RunOnce(ctx context.Context) error {
	var first error
	now := j.Now()
	for _, nt := range j.Notifiers {
		n, err := nt.Notify(ctx, now, j.DryRun)
		if err != nil {
			j.Log.ErrorContext(ctx, "retention: notice", "notifier", nt.Name(), "err", err)
			if first == nil {
				first = err
			}
			continue
		}
		j.Log.InfoContext(ctx, "retention: notified", "notifier", nt.Name(), "dryRun", j.DryRun, "count", n)
		j.recordNotice(ctx, nt.Name(), n)
	}
	for _, p := range j.Purgers {
		counts, err := p.Purge(ctx, now, j.DryRun)
		if err != nil {
			j.Log.ErrorContext(ctx, "retention: purge", "purger", p.Name(), "err", err)
			if first == nil {
				first = err
			}
			continue
		}
		j.Log.InfoContext(ctx, "retention: purged", "purger", p.Name(), "dryRun", j.DryRun, "counts", counts)
		j.record(ctx, p.Name(), counts)
	}
	return first
}

// recordNotice は予告を操作履歴に残す（件数だけ）。
func (j *Job) recordNotice(ctx context.Context, name string, n int64) {
	if j.Audit == nil {
		return
	}
	action := "retention.notice"
	if j.DryRun {
		action = "retention.notice_dry_run"
	}
	e := auditport.Event{Action: action, ResourceKind: "retention", ResourceID: name, Result: "success", Changes: map[string]any{"count": n}}
	if err := j.Audit.Record(ctx, e); err != nil && ctx.Err() == nil {
		j.Log.ErrorContext(ctx, "retention: 操作履歴に記録できませんでした", "err", err)
	}
}

// record は消去を操作履歴に残す（件数だけ。個人情報は入れない）。失敗はログに残すだけ。
func (j *Job) record(ctx context.Context, name string, counts map[string]int64) {
	if j.Audit == nil {
		return
	}
	action := "retention.purge"
	if j.DryRun {
		action = "retention.dry_run"
	}
	e := auditport.Event{Action: action, ResourceKind: "retention", ResourceID: name, Result: "success", Changes: map[string]any{"counts": counts}}
	if err := j.Audit.Record(ctx, e); err != nil && ctx.Err() == nil {
		j.Log.ErrorContext(ctx, "retention: 操作履歴に記録できませんでした", "err", err)
	}
}

// Daily は毎日、日本時間の RunHour 時に RunOnce を動かす。ctx が終わるまで動く。
func (j *Job) Daily(ctx context.Context) {
	for {
		now := j.Now().In(jst)
		next := time.Date(now.Year(), now.Month(), now.Day(), RunHour, 0, 0, 0, jst)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(now)):
		}
		if err := j.RunOnce(ctx); err != nil && ctx.Err() == nil {
			j.Log.ErrorContext(ctx, "retention: 一部の消去に失敗しました", "err", err)
		}
	}
}

// Expired は、保存期限（日付）を過ぎたか。期限の日は残し、その翌日から消す。期限が空（nil）なら消さない。
func Expired(retainUntil *time.Time, now time.Time) bool {
	if retainUntil == nil {
		return false
	}
	y, m, d := now.In(jst).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, jst)
	return today.After(retainUntil.In(jst))
}
