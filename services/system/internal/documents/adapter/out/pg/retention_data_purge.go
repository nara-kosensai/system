package pg

import (
	"context"
	"time"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/retention"
)

// DataPurger は、保存期限を過ぎた年度の提出内容（下書き・改訂の回答・審査者のメモ）を空にする（SPEC-19 19-FR-61）。
// 残すもの: 提出・改訂の行（いつ・誰が出したか）、審査の決定（誰がいつ承認・差し戻したか）、統計。
// 消すもの: 回答の中身（data・draft）、添付の一覧、審査者のメモ（reviewer_data）、審査の下書き（review_draft）。
// FilePurger より後に動かす（先に消すと、添付の中身を消す対象が分からなくなるため）。
type DataPurger struct{ R *tx.PgxRunner }

var _ retention.Purger = (*DataPurger)(nil)

// NewDataPurger は DataPurger を作る。
func NewDataPurger(r *tx.PgxRunner) *DataPurger { return &DataPurger{R: r} }

// Name は操作履歴に出す名前。
func (p *DataPurger) Name() string { return "documents.data" }

// expiredCTE は保存期限を過ぎた年度の提出の id を集める（$1 は日本時間の今日）。
const expiredCTE = `
WITH expired AS (
  SELECT s.id FROM submission s
  JOIN requirement r ON r.id = s.requirement_id
  JOIN fiscal_year fy ON fy.id = r.fiscal_year_id
  WHERE fy.retain_until < $1::date
)`

// 中身が残っているものだけを対象にする（空のものは数えない・書き換えない）
const (
	subCond  = `id IN (SELECT id FROM expired) AND (draft <> '{}'::jsonb OR draft_file_ids <> '[]'::jsonb OR reviewer_draft <> '{}'::jsonb)`
	revCond  = `submission_id IN (SELECT id FROM expired) AND (data <> '{}'::jsonb OR file_ids <> '[]'::jsonb)`
	revwCond = `revision_id IN (SELECT r.id FROM revision r WHERE r.submission_id IN (SELECT id FROM expired)) AND reviewer_data <> '{}'::jsonb`
)

// purgeStep は一つの表の、数えるための文と、空にするための文。
type purgeStep struct {
	name  string
	count string
	clear string
}

var purgeSteps = []purgeStep{
	{
		name:  "submissions",
		count: expiredCTE + ` SELECT count(*) FROM submission WHERE ` + subCond,
		clear: expiredCTE + ` UPDATE submission SET draft = '{}'::jsonb, draft_file_ids = '[]'::jsonb, reviewer_draft = '{}'::jsonb WHERE ` + subCond,
	},
	{
		name:  "revisions",
		count: expiredCTE + ` SELECT count(*) FROM revision WHERE ` + revCond,
		clear: expiredCTE + ` UPDATE revision SET data = '{}'::jsonb, file_ids = '[]'::jsonb WHERE ` + revCond,
	},
	{
		name:  "reviewer_notes",
		count: expiredCTE + ` SELECT count(*) FROM review WHERE ` + revwCond,
		clear: expiredCTE + ` UPDATE review SET reviewer_data = '{}'::jsonb WHERE ` + revwCond,
	},
	{
		// 段の審査の下書き（共有の書きかけ）は、保存期限を過ぎたら消す（中身を残さない）
		name:  "review_drafts",
		count: expiredCTE + ` SELECT count(*) FROM review_draft WHERE submission_id IN (SELECT id FROM expired)`,
		clear: expiredCTE + ` DELETE FROM review_draft WHERE submission_id IN (SELECT id FROM expired)`,
	},
}

// Purge は中身を空にして、空にした件数を返す。dryRun なら数えるだけ。
func (p *DataPurger) Purge(ctx context.Context, now time.Time, dryRun bool) (map[string]int64, error) {
	today := now.In(jst()).Format("2006-01-02")
	q := p.R.Querier(ctx)
	counts := map[string]int64{}
	for _, st := range purgeSteps {
		if dryRun {
			var n int64
			if err := q.QueryRow(ctx, st.count, today).Scan(&n); err != nil {
				return nil, err
			}
			counts[st.name] = n
			continue
		}
		tag, err := q.Exec(ctx, st.clear, today)
		if err != nil {
			return nil, err
		}
		counts[st.name] = tag.RowsAffected()
	}
	return counts, nil
}
