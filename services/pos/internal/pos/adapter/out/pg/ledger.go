package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// Ledger は KOS（services/system）の台帳のうち、POS が読むもの（模擬店の参加と、承認済みの販売届）。
// DB は KOS と共用で、ここからは読むだけ（書くのは KOS だけ）。表の移行も KOS が持つ。
//
// 認可は呼ぶ側（店長・委員会）で済んでいる。販売届の閲覧は年度の所管や所属で決まり、店舗の担当には見えないことがあるので、
// 読みは RLS を迂回する。返すのは、呼ぶ側が使う項目だけに絞る。
type Ledger struct{ R *tx.PgxRunner }

var (
	_ app.SalesNotice        = Ledger{}
	_ app.ShopParticipations = Ledger{}
)

// ApprovedData は参加の、要件の承認済みの提出の最新の改訂の本文を返す。なければ domain.ErrNotFound（21-FR-76）。
func (l Ledger) ApprovedData(ctx context.Context, participation, requirement uuid.UUID) (json.RawMessage, error) {
	var data *string
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		return l.R.Querier(ctx).QueryRow(ctx, `SELECT (SELECT r.data::text FROM revision r WHERE r.submission_id = s.id ORDER BY r.number DESC LIMIT 1)
FROM submission s
WHERE s.participation_id = $1 AND s.requirement_id = $2 AND s.status = 'approved'
ORDER BY s.id LIMIT 1`, participation, requirement).Scan(&data)
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && data == nil) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(*data), nil
}

// ApprovedForms は参加の承認済みの販売届の要件の名前と様式を返す（21-FR-76。一覧で選ぶため）。
// 様式の項目は、取り込みで使う品目の配列を一覧にするためだけに読む。同じ要件は1つにまとめる。
func (l Ledger) ApprovedForms(ctx context.Context, participation uuid.UUID) ([]app.NoticeForm, error) {
	out := []app.NoticeForm{}
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		rows, err := l.R.Querier(ctx).Query(ctx, `SELECT q.id, q.name, v.schema::text
FROM requirement q JOIN form_version v ON v.id = q.form_version_id
WHERE EXISTS (SELECT 1 FROM submission s WHERE s.requirement_id = q.id AND s.participation_id = $1 AND s.status = 'approved')
ORDER BY q.id`, participation)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f app.NoticeForm
			var schema string
			if err := rows.Scan(&f.RequirementID, &f.Name, &schema); err != nil {
				return err
			}
			f.Schema = json.RawMessage(schema)
			out = append(out, f)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ShopParticipations は模擬店の参加の候補を、新しい年度から順に返す（21-FR-75）。不採択の参加は出さない。
func (l Ledger) ShopParticipations(ctx context.Context) ([]app.ShopParticipation, error) {
	out := []app.ShopParticipation{}
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		rows, err := l.R.Querier(ctx).Query(ctx, `SELECT p.id::text, p.name, o.name, y.name, p.status
FROM participation p
JOIN organization o ON o.id = p.organization_id
JOIN fiscal_year y ON y.id = p.fiscal_year_id
WHERE p.kind = 'shop' AND p.status <> 'rejected'
ORDER BY y.number DESC, p.name, p.id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p app.ShopParticipation
			if err := rows.Scan(&p.ID, &p.Name, &p.OrganizationName, &p.FiscalYearName, &p.Status); err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
