package pg

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/accounts/internal/identity/app"
)

// dualPayload は申請の中身（jsonb）。操作ごとに使う項目が違うので、空の項目は書かない。
type dualPayload struct {
	Keep         string          `json:"keep,omitempty"`
	Drop         string          `json:"drop,omitempty"`
	PersonID     string          `json:"personId,omitempty"`
	Verification string          `json:"verification,omitempty"`
	Note         string          `json:"note,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
}

// InsertDual は二者承認の申請を作る。操作の中身は payload（JSON）に入れる。
func (s *Store) InsertDual(ctx context.Context, d *app.DualRequest) error {
	p := dualPayload{Verification: d.Verification, Note: d.Note, Data: d.Data}
	if d.Person != uuid.Nil {
		p.PersonID = d.Person.String()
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
	if p.PersonID != "" {
		if d.Person, err = uuid.Parse(p.PersonID); err != nil {
			return nil, err
		}
	}
	d.Verification, d.Note, d.Data = p.Verification, p.Note, p.Data
	return &d, nil
}
