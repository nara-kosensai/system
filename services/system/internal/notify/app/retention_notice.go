package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// RetentionNoticeDays は、消去の何日前に管理者へ知らせるか（19-FR-62）。
const RetentionNoticeDays = 30

// RetentionYear は、保存期限が来る年度。
type RetentionYear struct {
	ID          uuid.UUID
	Name        string
	RetainUntil time.Time
}

// RetentionNoticeStore は予告に要る読み書き。PostgreSQL 実装は adapter/out/pg にある。
type RetentionNoticeStore interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// YearsRetainingOn は保存期限が day（日付）の年度を返す。
	YearsRetainingOn(ctx context.Context, day time.Time) ([]RetentionYear, error)
	// Admins は有効な管理者の人 id を返す。
	Admins(ctx context.Context) ([]uuid.UUID, error)
	// ClaimRetentionNotice は予告を一人一年度に一度だけ記録する。すでにあれば false。
	ClaimRetentionNotice(ctx context.Context, yearID, personID uuid.UUID, at time.Time) (bool, error)
}

// RetentionNotices は、消去の RetentionNoticeDays 日前に、期限の年度の管理者へ受信箱で知らせる（19-FR-62）。
type RetentionNotices struct {
	Store RetentionNoticeStore
	Inbox *Service
	Now   func() time.Time
}

// Name は操作履歴に出す名前。
func (r *RetentionNotices) Name() string { return "notify.retention_notice" }

// Notify は予告を書く。dryRun なら書かずに件数だけ返す（消去が起きないのに知らせないため）。
// 消去は保存期限の翌日から起きるので、期限の日が今日から RetentionNoticeDays-1 日後の年度が対象。
func (r *RetentionNotices) Notify(ctx context.Context, now time.Time, dryRun bool) (int64, error) {
	jst := domain.JST
	y, m, d := now.In(jst).Date()
	target := time.Date(y, m, d, 0, 0, 0, 0, jst).AddDate(0, 0, RetentionNoticeDays-1)
	years, err := r.Store.YearsRetainingOn(ctx, target)
	if err != nil {
		return 0, err
	}
	if len(years) == 0 {
		return 0, nil
	}
	admins, err := r.Store.Admins(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, yr := range years {
		purgeDay := yr.RetainUntil.AddDate(0, 0, 1).In(jst)
		for _, admin := range admins {
			if dryRun {
				n++
				continue
			}
			claimed := false
			err := r.Store.InTx(ctx, func(ctx context.Context) error {
				ok, err := r.Store.ClaimRetentionNotice(ctx, yr.ID, admin, now)
				if err != nil || !ok {
					return err
				}
				claimed = true
				_, err = r.Inbox.Add(ctx, NewItem{
					PersonID: admin,
					Kind:     domain.KindNotice,
					Title:    "個人情報の消去の予告：" + yr.Name,
					Body: fmt.Sprintf("%s の個人情報と提出ファイルの中身は %s に消去されます（承認の記録と統計は残ります）。延長が必要なら期限前に手続きしてください。",
						yr.Name, purgeDay.Format("2006年1月2日")),
					Source: "retention",
				})
				return err
			})
			if err != nil {
				return n, err
			}
			if claimed {
				n++
			}
		}
	}
	return n, nil
}
