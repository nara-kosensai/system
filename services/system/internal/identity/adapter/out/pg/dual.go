package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
)

// dualPayload は申請の中身（jsonb）。操作ごとに使う項目が違うので、空の項目は書かない。
type dualPayload struct {
	Keep      string          `json:"keep,omitempty"`
	Drop      string          `json:"drop,omitempty"`
	KeepName  string          `json:"keepName,omitempty"`
	KeepEmail string          `json:"keepEmail,omitempty"`
	DropName  string          `json:"dropName,omitempty"`
	DropEmail string          `json:"dropEmail,omitempty"`
	Note      string          `json:"note,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// InsertDual は二者承認の申請を作る。操作の中身は payload（JSON）に入れる。
func (s *Store) InsertDual(ctx context.Context, d *app.DualRequest) error {
	p := dualPayload{Note: d.Note, Data: d.Data}
	if d.Action == domain.ActionPersonMerge {
		p.Keep, p.Drop = d.Keep.String(), d.Drop.String()
		p.KeepName, p.KeepEmail = d.KeepName, d.KeepEmail
		p.DropName, p.DropEmail = d.DropName, d.DropEmail
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO dual_control_request (id, action, payload, requested_by, requested_at, status)
VALUES ($1, $2, $3, $4, $5, 'pending')`, d.ID, d.Action, payload, d.RequestedBy, d.RequestedAt)
	return err
}

// DualByID は二者承認の申請を一件返す。
func (s *Store) DualByID(ctx context.Context, id uuid.UUID) (*app.DualRequest, error) {
	row := s.q(ctx).QueryRow(ctx, dualSelect+` WHERE id = $1`, id)
	d, err := scanDual(row)
	if err != nil {
		return nil, notFound(err)
	}
	return d, nil
}

// ListPendingDual は決まっていない申請を、古い順に返す。
func (s *Store) ListPendingDual(ctx context.Context) ([]app.DualRequest, error) {
	rows, err := s.q(ctx).Query(ctx, dualSelect+` WHERE status = 'pending' ORDER BY requested_at LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.DualRequest
	for rows.Next() {
		d, err := scanDual(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// DecideDual は、まだ pending の申請だけを決める。approver は承認のときだけ入る。
func (s *Store) DecideDual(ctx context.Context, id uuid.UUID, status string, approver *uuid.UUID, now time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE dual_control_request SET status = $2, approved_by = $3, decided_at = $4
WHERE id = $1 AND status = 'pending'`, id, status, approver, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

const dualSelect = `SELECT id, action, payload, requested_by, requested_at, approved_by, decided_at, status FROM dual_control_request`

func scanDual(row pgx.Row) (*app.DualRequest, error) {
	var (
		d       app.DualRequest
		payload []byte
	)
	if err := row.Scan(&d.ID, &d.Action, &payload, &d.RequestedBy, &d.RequestedAt, &d.ApprovedBy, &d.DecidedAt, &d.Status); err != nil {
		return nil, err
	}
	var p dualPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, err
	}
	var err error
	if p.Keep != "" {
		if d.Keep, err = uuid.Parse(p.Keep); err != nil {
			return nil, err
		}
	}
	if p.Drop != "" {
		if d.Drop, err = uuid.Parse(p.Drop); err != nil {
			return nil, err
		}
	}
	d.KeepName, d.KeepEmail = p.KeepName, p.KeepEmail
	d.DropName, d.DropEmail = p.DropName, p.DropEmail
	d.Note, d.Data = p.Note, p.Data
	return &d, nil
}

// MergePersons は drop の人の行を keep に付け替えて、drop を消す。
// person を指す外部キーを、カタログから全部探して付け替える（資格情報・所属・提出・操作履歴など）。
// 付け替えで一意の値がぶつかる（両方に同じ種類の行がある）ときは、何も変えずに ErrMergeConflict を返す。
// 旧 users に結び付いた人は、統合しない（ErrMergeLegacy）。
func (s *Store) MergePersons(ctx context.Context, keep, drop uuid.UUID) error {
	q := s.q(ctx)
	if keep == drop {
		return domain.ErrMergeSame
	}
	var legacy *int32
	if err := q.QueryRow(ctx, `SELECT legacy_id FROM person WHERE id = $1`, drop).Scan(&legacy); err != nil {
		return notFound(err)
	}
	if legacy != nil {
		return domain.ErrMergeLegacy
	}
	if err := q.QueryRow(ctx, `SELECT 1 FROM person WHERE id = $1`, keep).Scan(new(int)); err != nil {
		return notFound(err)
	}
	// 統合の前に、drop の人のセッションを失効させる（別の人の権限を引き継がない）
	if _, err := q.Exec(ctx, `UPDATE session SET revoked_at = now() WHERE person_id = $1 AND revoked_at IS NULL`, drop); err != nil {
		return err
	}
	// AI アプリ（MCP）の接続も、同じく止める（付け替えの後は keep の人のものになるため。SPEC-24）
	if _, err := q.Exec(ctx, `UPDATE mcp_connection SET revoked_at = now() WHERE person_id = $1 AND revoked_at IS NULL`, drop); err != nil {
		return err
	}
	// ステージング環境に入れる人（SPEC-26）で、両方が同じグループにいるときは、drop の行を消す（付け替えがぶつかるため）
	if _, err := q.Exec(ctx, `DELETE FROM staging_access_member d WHERE d.person_id = $1
  AND EXISTS (SELECT 1 FROM staging_access_member k WHERE k.person_id = $2 AND k.group_id = d.group_id)`, drop, keep); err != nil {
		return err
	}
	type fk struct{ table, column string }
	rows, err := q.Query(ctx, `SELECT c.conrelid::regclass::text, a.attname, cardinality(c.conkey)
FROM pg_constraint c
JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
WHERE c.contype = 'f' AND c.confrelid = 'person'::regclass`)
	if err != nil {
		return err
	}
	var fks []fk
	for rows.Next() {
		var f fk
		var n int
		if err := rows.Scan(&f.table, &f.column, &n); err != nil {
			rows.Close()
			return err
		}
		if n != 1 {
			rows.Close()
			return fmt.Errorf("identity: composite foreign key to person is not handled: %s.%s", f.table, f.column)
		}
		fks = append(fks, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range fks {
		// テーブル名は pg_constraint の regclass（引用済み）、列名は pg_attribute から来るので、そのまま使う
		_, err := q.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $1 WHERE %s = $2`, f.table, quoteIdent(f.column), quoteIdent(f.column)), keep, drop)
		if err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return domain.ErrMergeConflict
			}
			return err
		}
	}
	tag, err := q.Exec(ctx, `DELETE FROM person WHERE id = $1`, drop)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

// quoteIdent は識別子を二重引用符で囲む（pg_attribute の列名のため）
func quoteIdent(s string) string {
	out := []byte{'"'}
	for i := 0; i < len(s); i++ {
		if s[i] == '"' {
			out = append(out, '"')
		}
		out = append(out, s[i])
	}
	return string(append(out, '"'))
}
