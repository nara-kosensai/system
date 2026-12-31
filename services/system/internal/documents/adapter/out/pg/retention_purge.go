package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/retention"
)

// ObjectDeleter は R2 の中身を消す口（files の R2 の adapter が満たす）。
type ObjectDeleter interface {
	DeleteBlob(ctx context.Context, key string) error
}

// FilePurger は、保存期限を過ぎた年度の提出ファイルの中身を消す（SPEC-19 19-FR-61）。
// 消すのは中身だけ。DB の中身（file_blob）は消し、R2 の中身は、その場で消す（削除の印を待たない。個人情報の自動消去は即時）。
// file_object の行（名前・大きさ・確認値）と、提出・改訂・承認の記録は残す。中身を消すと、そのファイルはもう開けない。
type FilePurger struct {
	R *tx.PgxRunner
	// Objects は R2 の中身を消す口（R2 を設定していないときは nil。R2 の行が残っていれば、消せないのでエラーにする）
	Objects ObjectDeleter
}

var _ retention.Purger = (*FilePurger)(nil)

// NewFilePurger は FilePurger を作る。objects は R2 の口（nil 可）。
func NewFilePurger(r *tx.PgxRunner, objects ObjectDeleter) *FilePurger {
	return &FilePurger{R: r, Objects: objects}
}

// Name は操作履歴に出す名前。
func (p *FilePurger) Name() string { return "documents.files" }

// expiredFilesCTE は、保存期限（fiscal_year.retain_until）が今日より前の年度の提出（下書きと改訂）に付いたファイルの id を集める。
// $1 は日本時間の今日（yyyy-mm-dd）。期限の日は残す。
const expiredFilesCTE = `
WITH expired AS (
  SELECT x.fid::uuid AS file_id
  FROM submission s
  JOIN requirement r ON r.id = s.requirement_id
  JOIN fiscal_year fy ON fy.id = r.fiscal_year_id
  CROSS JOIN LATERAL jsonb_array_elements_text(s.draft_file_ids) AS x(fid)
  WHERE fy.retain_until < $1::date
  UNION
  SELECT x.fid::uuid
  FROM revision rv
  JOIN submission s ON s.id = rv.submission_id
  JOIN requirement r ON r.id = s.requirement_id
  JOIN fiscal_year fy ON fy.id = r.fiscal_year_id
  CROSS JOIN LATERAL jsonb_array_elements_text(rv.file_ids) AS x(fid)
  WHERE fy.retain_until < $1::date
)`

// Purge は、期限を過ぎたファイルの中身を消し、消した件数（files）を返す。dryRun なら消さずに数えるだけ。
// R2 の中身（原本とサムネイル）は、消したあと行の鍵を空にする（行は残る）。
func (p *FilePurger) Purge(ctx context.Context, now time.Time, dryRun bool) (map[string]int64, error) {
	today := now.In(jst()).Format("2006-01-02")
	q := p.R.Querier(ctx)
	var n int64
	if dryRun {
		err := q.QueryRow(ctx, expiredFilesCTE+` SELECT (SELECT count(*) FROM file_blob WHERE file_id IN (SELECT file_id FROM expired))
  + (SELECT count(*) FROM file_object WHERE id IN (SELECT file_id FROM expired) AND storage_backend = 'r2' AND storage_key <> '')`, today).Scan(&n)
		if err != nil {
			return nil, err
		}
		return map[string]int64{"files": n}, nil
	}
	// R2 の中身: 先に消す。消せなければ行を残して、エラーを返す（個人情報が残ったまま成功にしない）
	rows, err := q.Query(ctx, expiredFilesCTE+` SELECT f.id, f.storage_key, f.thumb_key FROM file_object f
WHERE f.id IN (SELECT file_id FROM expired) AND f.storage_backend = 'r2' AND f.storage_key <> ''`, today)
	if err != nil {
		return nil, err
	}
	type obj struct {
		id          uuid.UUID
		key, thumbK string
	}
	var objs []obj
	for rows.Next() {
		var o obj
		if err := rows.Scan(&o.id, &o.key, &o.thumbK); err != nil {
			rows.Close()
			return nil, err
		}
		objs = append(objs, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(objs) > 0 && p.Objects == nil {
		return nil, errors.New("documents: R2 has files to erase, but R2 is not configured")
	}
	for _, o := range objs {
		if err := p.Objects.DeleteBlob(ctx, o.key); err != nil {
			return nil, err
		}
		if o.thumbK != "" {
			if err := p.Objects.DeleteBlob(ctx, o.thumbK); err != nil {
				return nil, err
			}
		}
		if _, err := q.Exec(ctx, `UPDATE file_object SET storage_key = '', thumb_key = '' WHERE id = $1`, o.id); err != nil {
			return nil, err
		}
		n++
	}
	tag, err := q.Exec(ctx, expiredFilesCTE+` DELETE FROM file_blob WHERE file_id IN (SELECT file_id FROM expired)`, today)
	if err != nil {
		return nil, err
	}
	n += tag.RowsAffected()
	return map[string]int64{"files": n}, nil
}

// jst は日本時間。期限の日付は日本時間で数える。
func jst() *time.Location { return time.FixedZone("JST", 9*60*60) }
