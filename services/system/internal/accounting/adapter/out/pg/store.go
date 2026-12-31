// Package pg は会計の予算の PostgreSQL 実装（00122_accounting_budget.sql）。
package pg

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/accounting/app"
	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
// 予算の表は、権限をサービスが年度の役割（会計の担当・委員長・部長）で決めたあとに、システムの仕事として読み書きする。
// 行レベルセキュリティの既定の方針（管理者以外は見えない）に合わせると、会計の担当でも残りが読めないため。
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(tx.WithSystem(ctx), fn)
}

// asSystem は、読みを一つの取引の中で、システムの仕事として行う（外に取引があれば、それに参加する）。
func (s *Store) asSystem(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(tx.WithSystem(ctx), fn)
}

// LockYear は年度の財源の行を、この取引の間ロックする。
func (s *Store) LockYear(ctx context.Context, fy uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT 1 FROM accounting_source WHERE fiscal_year_id = $1 FOR UPDATE`, fy)
	return err
}

// Ledger は年度の予算の状態を読む。
func (s *Store) Ledger(ctx context.Context, fy uuid.UUID) (domain.Ledger, error) {
	var l domain.Ledger
	err := s.asSystem(ctx, func(ctx context.Context) error {
		var e error
		l, e = s.ledger(ctx, fy)
		return e
	})
	return l, err
}

func (s *Store) ledger(ctx context.Context, fy uuid.UUID) (domain.Ledger, error) {
	l := domain.Ledger{Total: map[domain.Source]int64{}}
	rows, err := s.q(ctx).Query(ctx, `SELECT source, total_yen FROM accounting_source WHERE fiscal_year_id = $1`, fy)
	if err != nil {
		return l, err
	}
	for rows.Next() {
		var src string
		var total int64
		if err := rows.Scan(&src, &total); err != nil {
			rows.Close()
			return l, err
		}
		l.Total[domain.Source(src)] = total
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return l, err
	}

	mrows, err := s.q(ctx).Query(ctx, `SELECT source, kind, coalesce(from_dept::text, ''), coalesce(to_dept::text, ''), amount_yen, reason
FROM accounting_budget_movement WHERE fiscal_year_id = $1 ORDER BY created_at, id`, fy)
	if err != nil {
		return l, err
	}
	for mrows.Next() {
		var m domain.Movement
		var src, kind string
		if err := mrows.Scan(&src, &kind, &m.From, &m.To, &m.Amount, &m.Reason); err != nil {
			mrows.Close()
			return l, err
		}
		m.Source, m.Kind = domain.Source(src), domain.Kind(kind)
		l.Movements = append(l.Movements, m)
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return l, err
	}

	// 確定を待つ領収書（下書き・確認待ち）は、見込みとして支出に数える。残りからはまだ引かない
	drows, err := s.q(ctx).Query(ctx, `SELECT r.source, coalesce(l.dept_id, r.dept_id)::text, sum(l.amount_yen)::bigint
FROM accounting_receipt r JOIN accounting_receipt_line l ON l.receipt_id = r.id
WHERE r.fiscal_year_id = $1 AND r.status IN ('draft', 'submitted')
GROUP BY r.source, coalesce(l.dept_id, r.dept_id)`, fy)
	if err != nil {
		return l, err
	}
	for drows.Next() {
		var sp domain.Spend
		var src string
		if err := drows.Scan(&src, &sp.Dept, &sp.Amount); err != nil {
			drows.Close()
			return l, err
		}
		sp.Source, sp.Confirmed = domain.Source(src), false
		l.Spends = append(l.Spends, sp)
	}
	drows.Close()
	if err := drows.Err(); err != nil {
		return l, err
	}

	srows, err := s.q(ctx).Query(ctx, `SELECT source, dept::text, amount_yen, confirmed
FROM accounting_spend WHERE fiscal_year_id = $1`, fy)
	if err != nil {
		return l, err
	}
	for srows.Next() {
		var sp domain.Spend
		var src string
		if err := srows.Scan(&src, &sp.Dept, &sp.Amount, &sp.Confirmed); err != nil {
			srows.Close()
			return l, err
		}
		sp.Source = domain.Source(src)
		l.Spends = append(l.Spends, sp)
	}
	srows.Close()
	return l, srows.Err()
}

// Movement は予算の動き1件を読む。
func (s *Store) Movement(ctx context.Context, fy, id uuid.UUID) (app.MovementRow, error) {
	var row app.MovementRow
	err := s.asSystem(ctx, func(ctx context.Context) error {
		var e error
		row, e = s.movement(ctx, fy, id)
		return e
	})
	return row, err
}

func (s *Store) movement(ctx context.Context, fy, id uuid.UUID) (app.MovementRow, error) {
	var row app.MovementRow
	var src, kind string
	err := s.q(ctx).QueryRow(ctx, `SELECT id, source, kind, coalesce(from_dept::text, ''), coalesce(to_dept::text, ''), amount_yen, reason,
  requested_by, confirmed_by, created_at
FROM accounting_budget_movement WHERE fiscal_year_id = $1 AND id = $2`, fy, id).Scan(
		&row.ID, &src, &kind, &row.Movement.From, &row.Movement.To, &row.Movement.Amount, &row.Movement.Reason,
		&row.RequestedBy, &row.ConfirmedBy, &row.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, app.ErrNotFound
	}
	row.Movement.Source, row.Movement.Kind = domain.Source(src), domain.Kind(kind)
	return row, err
}

// UpsertSource は財源の総額と名前を決める（なければ作る）。名前は既定の財源なら空（NULL にする）。
func (s *Store) UpsertSource(ctx context.Context, fy uuid.UUID, src domain.Source, name string, total int64, at time.Time) error {
	var n *string
	if name != "" {
		n = &name
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_source (fiscal_year_id, source, name, total_yen, created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (fiscal_year_id, source) DO UPDATE SET total_yen = EXCLUDED.total_yen, name = EXCLUDED.name`, fy, string(src), n, total, at)
	return err
}

// SourceRows は年度の財源の行を、作った順に読む。
func (s *Store) SourceRows(ctx context.Context, fy uuid.UUID) ([]app.SourceRow, error) {
	var out []app.SourceRow
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT source, coalesce(name, '') FROM accounting_source
WHERE fiscal_year_id = $1 ORDER BY created_at, source`, fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r app.SourceRow
			var src string
			if err := rows.Scan(&src, &r.Name); err != nil {
				return err
			}
			r.Source = domain.Source(src)
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// SourceUsed は財源が、予算の動き・支出・領収書・融通の依頼に1件でもあるかを返す。
func (s *Store) SourceUsed(ctx context.Context, fy uuid.UUID, src domain.Source) (bool, error) {
	var used bool
	err := s.asSystem(ctx, func(ctx context.Context) error {
		return s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounting_budget_movement WHERE fiscal_year_id = $1 AND source = $2)
OR EXISTS (SELECT 1 FROM accounting_spend WHERE fiscal_year_id = $1 AND source = $2)
OR EXISTS (SELECT 1 FROM accounting_receipt WHERE fiscal_year_id = $1 AND source = $2)
OR EXISTS (SELECT 1 FROM accounting_transfer_request WHERE fiscal_year_id = $1 AND source = $2)`, fy, string(src)).Scan(&used)
	})
	return used, err
}

// DeleteSource は財源の行を消す。
func (s *Store) DeleteSource(ctx context.Context, fy uuid.UUID, src domain.Source) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM accounting_source WHERE fiscal_year_id = $1 AND source = $2`, fy, string(src))
	return err
}

// InsertMovement は予算の動きを追記する。
func (s *Store) InsertMovement(ctx context.Context, fy uuid.UUID, row app.MovementRow) error {
	m := row.Movement
	var to *string
	if m.To != domain.UnallocatedDept {
		to = &m.To
	}
	var from *string
	if m.From != domain.UnallocatedDept {
		from = &m.From
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_budget_movement
  (id, fiscal_year_id, source, kind, from_dept, to_dept, amount_yen, reason, requested_by, confirmed_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		row.ID, fy, string(m.Source), string(m.Kind), from, to, m.Amount, m.Reason, row.RequestedBy, row.ConfirmedBy, row.CreatedAt)
	return err
}

// InsertSpend は確定した支出を追記する。
func (s *Store) InsertSpend(ctx context.Context, fy, id uuid.UUID, sp domain.Spend, _ uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_spend (id, fiscal_year_id, source, dept, amount_yen, confirmed, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, fy, string(sp.Source), sp.Dept, sp.Amount, sp.Confirmed, at)
	return err
}

// MovementRows は年度の予算の動きを、保存された順に読む。
func (s *Store) MovementRows(ctx context.Context, fy uuid.UUID) ([]app.MovementRow, error) {
	var out []app.MovementRow
	err := s.asSystem(ctx, func(ctx context.Context) error {
		var e error
		out, e = s.movementRows(ctx, fy)
		return e
	})
	return out, err
}

func (s *Store) movementRows(ctx context.Context, fy uuid.UUID) ([]app.MovementRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, source, kind, coalesce(from_dept::text, ''), coalesce(to_dept::text, ''), amount_yen, reason,
  requested_by, confirmed_by, created_at
FROM accounting_budget_movement WHERE fiscal_year_id = $1 ORDER BY created_at, id`, fy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.MovementRow
	for rows.Next() {
		var row app.MovementRow
		var src, kind string
		if err := rows.Scan(&row.ID, &src, &kind, &row.Movement.From, &row.Movement.To, &row.Movement.Amount, &row.Movement.Reason,
			&row.RequestedBy, &row.ConfirmedBy, &row.CreatedAt); err != nil {
			return nil, err
		}
		row.Movement.Source, row.Movement.Kind = domain.Source(src), domain.Kind(kind)
		out = append(out, row)
	}
	return out, rows.Err()
}

// Access は、人が年度の中で持つ役割を読む（会計の担当・委員長・部長）。
// 権限を決めるための読みなので、行レベルセキュリティの外（システムの仕事として）で読む。
func (s *Store) Access(ctx context.Context, person, fy uuid.UUID) (app.Access, error) {
	var acc app.Access
	err := s.asSystem(ctx, func(ctx context.Context) error {
		return s.q(ctx).QueryRow(ctx, `SELECT
  EXISTS (SELECT 1 FROM accounting_staff WHERE fiscal_year_id = $1 AND person_id = $2),
  -- 委員長・副委員長（年度の役職）、または管理の「幹部」の設定（旧 user_roles の kind=manager。人は legacy_id で結ぶ）
  EXISTS (SELECT 1 FROM staff_assignment WHERE fiscal_year_id = $1 AND person_id = $2 AND position IN ('chair', 'vice_chair'))
  OR EXISTS (SELECT 1 FROM person p JOIN user_roles r ON r.user_id = p.legacy_id
             WHERE p.id = $2 AND r.kind = 'manager'),
  coalesce(ARRAY(SELECT department_id::text FROM staff_assignment
                 WHERE fiscal_year_id = $1 AND person_id = $2 AND position = 'head'), '{}')`,
			fy, person).Scan(&acc.Accounting, &acc.Executive, &acc.HeadedDepts)
	})
	return acc, err
}

// ListStaff は年度の会計の担当を、名前の順に返す。
func (s *Store) ListStaff(ctx context.Context, fy uuid.UUID) ([]app.StaffMember, error) {
	var out []app.StaffMember
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT a.person_id, p.display_name FROM accounting_staff a
JOIN person p ON p.id = a.person_id WHERE a.fiscal_year_id = $1 ORDER BY p.display_name, a.person_id`, fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m app.StaffMember
			if err := rows.Scan(&m.PersonID, &m.DisplayName); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}

// AddStaff は会計の担当を一人足す。
func (s *Store) AddStaff(ctx context.Context, fy, person uuid.UUID, at time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_staff (fiscal_year_id, person_id, created_at) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING`, fy, person, at)
		return err
	})
}

// RemoveStaff は会計の担当を外す。
func (s *Store) RemoveStaff(ctx context.Context, fy, person uuid.UUID) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `DELETE FROM accounting_staff WHERE fiscal_year_id = $1 AND person_id = $2`, fy, person)
		return err
	})
}

// DepartmentNames は部署の id と名前。
func (s *Store) DepartmentNames(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT id::text, name FROM department`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			out[id] = name
		}
		return rows.Err()
	})
	return out, err
}

// InsertRequest は融通の依頼を保存する（状態は open）。
func (s *Store) InsertRequest(ctx context.Context, fy uuid.UUID, r app.TransferRequest) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_transfer_request
  (id, fiscal_year_id, source, from_dept, to_dept, amount_yen, reason, status, requested_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'open', $8, $9)`,
			r.ID, fy, string(r.Source), r.From, r.To, r.Amount, r.Reason, r.RequestedBy, r.CreatedAt)
		return err
	})
}

// Request は依頼1件を返す。なければ app.ErrNotFound。
func (s *Store) Request(ctx context.Context, fy, id uuid.UUID) (app.TransferRequest, error) {
	var r app.TransferRequest
	err := s.asSystem(ctx, func(ctx context.Context) error {
		var e error
		r, e = s.request(ctx, fy, id)
		return e
	})
	return r, err
}

func (s *Store) request(ctx context.Context, fy, id uuid.UUID) (app.TransferRequest, error) {
	var r app.TransferRequest
	var src string
	var decided *uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT id, source, from_dept::text, to_dept::text, amount_yen, reason, status,
  requested_by, decided_by, created_at
FROM accounting_transfer_request WHERE fiscal_year_id = $1 AND id = $2`, fy, id).Scan(
		&r.ID, &src, &r.From, &r.To, &r.Amount, &r.Reason, &r.Status, &r.RequestedBy, &decided, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, app.ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if decided != nil {
		r.DecidedBy = *decided
	}
	r.Source = domain.Source(src)
	return r, nil
}

// ListRequests は年度の融通の依頼を、作った順に返す。
func (s *Store) ListRequests(ctx context.Context, fy uuid.UUID) ([]app.TransferRequest, error) {
	var out []app.TransferRequest
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT id FROM accounting_transfer_request WHERE fiscal_year_id = $1 ORDER BY created_at, id`, fy)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			r, err := s.request(ctx, fy, id)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}

// SetRequestDecided は依頼の結果を残す（open のものだけ変わる）。
func (s *Store) SetRequestDecided(ctx context.Context, fy, id uuid.UUID, status string, by uuid.UUID, at time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `UPDATE accounting_transfer_request SET status = $3, decided_by = $4, decided_at = $5
WHERE fiscal_year_id = $1 AND id = $2 AND status = 'open'`, fy, id, status, by, at)
		return err
	})
}

// InsertReceipt は領収書（下書き）と明細を、一緒に保存する。
func (s *Store) InsertReceipt(ctx context.Context, fy uuid.UUID, r app.Receipt) error {
	return s.InTx(ctx, func(ctx context.Context) error {
		return s.asSystem(ctx, func(ctx context.Context) error {
			var on *string
			if r.PurchasedOn != "" {
				on = &r.PurchasedOn
			}
			var file *uuid.UUID
			if r.FileID != uuid.Nil {
				file = &r.FileID
			}
			if _, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_receipt
  (id, fiscal_year_id, source, dept_id, payer_person_id, payee, addressee, document_kind, purchased_on, payment_kind, amount_yen, original_kind, paper_received, file_id, status, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 'draft', $15, $16)`,
				r.ID, fy, string(r.Source), r.DeptID, r.PayerID, r.Payee, r.Addressee, r.DocumentKind, on, r.PaymentKind, r.Amount, r.OriginalKind, r.PaperReceived, file, r.CreatedBy, r.CreatedAt); err != nil {
				return err
			}
			for _, l := range r.Lines {
				var qty *string
				if l.Quantity != "" {
					qty = &l.Quantity
				}
				var dept *string
				if l.DeptID != "" {
					dept = &l.DeptID
				}
				if _, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_receipt_line
  (receipt_id, seq, kind, name, quantity, unit_price_yen, amount_yen, dept_id) VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8)`,
					r.ID, l.Seq, l.Kind, l.Name, qty, l.UnitPrice, l.Amount, dept); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// Receipt は領収書1件を明細つきで返す。なければ app.ErrNotFound。
func (s *Store) Receipt(ctx context.Context, fy, id uuid.UUID) (app.Receipt, error) {
	var r app.Receipt
	err := s.asSystem(ctx, func(ctx context.Context) error {
		var e error
		r, e = s.receipt(ctx, fy, id)
		if e != nil {
			return e
		}
		rows, e := s.q(ctx).Query(ctx, `SELECT seq, kind, name, coalesce(quantity::text, ''), unit_price_yen, amount_yen, coalesce(dept_id::text, '')
FROM accounting_receipt_line WHERE receipt_id = $1 ORDER BY seq`, id)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var l app.ReceiptLine
			if e := rows.Scan(&l.Seq, &l.Kind, &l.Name, &l.Quantity, &l.UnitPrice, &l.Amount, &l.DeptID); e != nil {
				return e
			}
			r.Lines = append(r.Lines, l)
		}
		return rows.Err()
	})
	return r, err
}

const receiptSelect = `SELECT r.id, r.source, r.dept_id::text, coalesce(d.name, ''), r.payer_person_id, coalesce(p.display_name, ''),
  r.payee, r.addressee, r.document_kind, coalesce(to_char(r.purchased_on, 'YYYY-MM-DD'), ''), r.payment_kind, r.amount_yen, r.original_kind, r.paper_received,
  r.status, coalesce(r.receipt_no, 0), r.created_by, r.created_at, coalesce(r.file_id::text, ''), coalesce(r.return_reason, ''),
  coalesce(sp.display_name, ''), coalesce(to_char(r.submitted_at, 'YYYY-MM-DD'), '')
FROM accounting_receipt r
JOIN department d ON d.id = r.dept_id
JOIN person p ON p.id = r.payer_person_id
LEFT JOIN person sp ON sp.id = r.submitted_by`

func scanReceipt(row interface{ Scan(...any) error }) (app.Receipt, error) {
	var r app.Receipt
	var src, file string
	err := row.Scan(&r.ID, &src, &r.DeptID, &r.DeptName, &r.PayerID, &r.PayerName, &r.Payee, &r.Addressee, &r.DocumentKind, &r.PurchasedOn,
		&r.PaymentKind, &r.Amount, &r.OriginalKind, &r.PaperReceived, &r.Status, &r.ReceiptNo, &r.CreatedBy, &r.CreatedAt, &file, &r.ReturnReason, &r.SubmittedByName, &r.SubmittedOn)
	r.Source = domain.Source(src)
	if file != "" {
		r.FileID = uuid.MustParse(file)
	}
	return r, err
}

func (s *Store) receipt(ctx context.Context, fy, id uuid.UUID) (app.Receipt, error) {
	r, err := scanReceipt(s.q(ctx).QueryRow(ctx, receiptSelect+" WHERE r.fiscal_year_id = $1 AND r.id = $2", fy, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return r, app.ErrNotFound
	}
	return r, err
}

// ListReceipts は年度の領収書を、作った順に返す。
func (s *Store) ListReceipts(ctx context.Context, fy uuid.UUID) ([]app.Receipt, error) {
	var out []app.Receipt
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, receiptSelect+" WHERE r.fiscal_year_id = $1 ORDER BY r.created_at, r.id", fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanReceipt(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// NextReceiptNo は年度の次の番号（確定した番号の最大 + 1）。
func (s *Store) NextReceiptNo(ctx context.Context, fy uuid.UUID) (int, error) {
	var n int
	err := s.asSystem(ctx, func(ctx context.Context) error {
		return s.q(ctx).QueryRow(ctx, `SELECT coalesce(max(receipt_no), 0) + 1 FROM accounting_receipt WHERE fiscal_year_id = $1`, fy).Scan(&n)
	})
	return n, err
}

// MarkReceiptConfirmed は領収書を確定する（下書きのものだけ変わる）。
func (s *Store) MarkReceiptConfirmed(ctx context.Context, fy, id uuid.UUID, no int, by uuid.UUID, at time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `UPDATE accounting_receipt SET status = 'confirmed', receipt_no = $3, confirmed_by = $4, confirmed_at = $5
WHERE fiscal_year_id = $1 AND id = $2 AND status = 'submitted'`, fy, id, no, by, at)
		return err
	})
}

// LinkSpend は確定した支出に、その領収書の番号（id）を残す。
func (s *Store) LinkSpend(ctx context.Context, spendID, receiptID uuid.UUID) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `UPDATE accounting_spend SET receipt_id = $2 WHERE id = $1`, spendID, receiptID)
		return err
	})
}

// UpdateReceipt は領収書の中身を直す（下書き・差し戻し。明細は入れ替える）。直すと下書きになり、差し戻しの理由を消す。
func (s *Store) UpdateReceipt(ctx context.Context, fy uuid.UUID, r app.Receipt) error {
	return s.InTx(ctx, func(ctx context.Context) error {
		return s.asSystem(ctx, func(ctx context.Context) error {
			var on *string
			if r.PurchasedOn != "" {
				on = &r.PurchasedOn
			}
			var file *uuid.UUID
			if r.FileID != uuid.Nil {
				file = &r.FileID
			}
			tag, err := s.q(ctx).Exec(ctx, `UPDATE accounting_receipt SET source = $3, dept_id = $4, payer_person_id = $5, payee = $6,
  addressee = $13, document_kind = $14, purchased_on = $7, payment_kind = $8, amount_yen = $9, original_kind = $10, paper_received = $11, file_id = $12,
  status = 'draft', return_reason = NULL, submitted_by = NULL, submitted_at = NULL
WHERE fiscal_year_id = $1 AND id = $2 AND status IN ('draft', 'returned')`,
				fy, r.ID, string(r.Source), r.DeptID, r.PayerID, r.Payee, on, r.PaymentKind, r.Amount, r.OriginalKind, r.PaperReceived, file, r.Addressee, r.DocumentKind)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return app.ErrNotDraftable
			}
			if _, err := s.q(ctx).Exec(ctx, `DELETE FROM accounting_receipt_line WHERE receipt_id = $1`, r.ID); err != nil {
				return err
			}
			for _, l := range r.Lines {
				var qty *string
				if l.Quantity != "" {
					qty = &l.Quantity
				}
				var dept *string
				if l.DeptID != "" {
					dept = &l.DeptID
				}
				if _, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_receipt_line
  (receipt_id, seq, kind, name, quantity, unit_price_yen, amount_yen, dept_id) VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8)`,
					r.ID, l.Seq, l.Kind, l.Name, qty, l.UnitPrice, l.Amount, dept); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// DeleteReceipt は下書き・差し戻しの領収書を消す（明細は一緒に消える）。
// 状態は消す文の中で確かめるので、同時に提出されたものは消えない。
func (s *Store) DeleteReceipt(ctx context.Context, fy, id uuid.UUID) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		tag, err := s.q(ctx).Exec(ctx, `DELETE FROM accounting_receipt
WHERE fiscal_year_id = $1 AND id = $2 AND status IN ('draft', 'returned')`, fy, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return app.ErrReceiptNotDeletable
		}
		return nil
	})
}

// MarkReceiptReturned は確認待ちの領収書を差し戻す（理由と、差し戻した人を残す）。
func (s *Store) MarkReceiptReturned(ctx context.Context, fy, id uuid.UUID, reason string, _ uuid.UUID, _ time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		tag, err := s.q(ctx).Exec(ctx, `UPDATE accounting_receipt SET status = 'returned', return_reason = $3
WHERE fiscal_year_id = $1 AND id = $2 AND status = 'submitted'`, fy, id, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return app.ErrNotFound
		}
		return nil
	})
}

// SubmitReceipt は下書きの領収書を確認待ちにする（提出した人と日を残す）。下書きのものだけ変わる。
func (s *Store) SubmitReceipt(ctx context.Context, fy, id uuid.UUID, by uuid.UUID, at time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		tag, err := s.q(ctx).Exec(ctx, `UPDATE accounting_receipt SET status = 'submitted', submitted_by = $3, submitted_at = $4
WHERE fiscal_year_id = $1 AND id = $2 AND status = 'draft'`, fy, id, by, at)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return app.ErrNotFound
		}
		return nil
	})
}

// SetPaperReceived は紙の原本を受け取ったかを残す。
func (s *Store) SetPaperReceived(ctx context.Context, fy, id uuid.UUID, received bool) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		tag, err := s.q(ctx).Exec(ctx, `UPDATE accounting_receipt SET paper_received = $3 WHERE fiscal_year_id = $1 AND id = $2`, fy, id, received)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return app.ErrNotFound
		}
		return nil
	})
}

// CashFundRows は年度の、後援会から受け取った現金の記録（部署ごと）。
func (s *Store) CashFundRows(ctx context.Context, fy uuid.UUID) ([]app.CashFundRow, error) {
	var out []app.CashFundRow
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT c.dept_id::text, coalesce(d.name, ''), c.amount_yen
FROM accounting_cash_fund_receipt c JOIN department d ON d.id = c.dept_id
WHERE c.fiscal_year_id = $1 ORDER BY c.received_on, c.created_at`, fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r app.CashFundRow
			if err := rows.Scan(&r.DeptID, &r.DeptName, &r.Amount); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// InsertCashFund は後援会から受け取った現金を1件記録する。
func (s *Store) InsertCashFund(ctx context.Context, fy, id uuid.UUID, dept string, amount int64, receivedOn string, by uuid.UUID, at time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_cash_fund_receipt (id, fiscal_year_id, dept_id, amount_yen, received_on, recorded_by, created_at)
VALUES ($1, $2, $3, $4, $5::date, $6, $7)`, id, fy, dept, amount, receivedOn, by, at)
		return err
	})
}

// SubmittedReceiptIDs は、どの提出にも入っている領収書の id（年度）。
func (s *Store) SubmittedReceiptIDs(ctx context.Context, fy uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT sr.receipt_id FROM accounting_submission_receipt sr
JOIN accounting_submission s ON s.id = sr.submission_id WHERE s.fiscal_year_id = $1`, fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out[id] = true
		}
		return rows.Err()
	})
	return out, err
}

// SubmissionRows は年度の提出の一覧（件数と合計つき）。
func (s *Store) SubmissionRows(ctx context.Context, fy uuid.UUID) ([]app.SubmissionRow, error) {
	var out []app.SubmissionRow
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT s.id, s.title, to_char(s.created_at, 'YYYY-MM-DD'), coalesce(to_char(s.pay_on, 'YYYY-MM-DD'), ''), s.recorded_at IS NOT NULL, count(sr.receipt_id), coalesce(sum(r.amount_yen), 0)::bigint
FROM accounting_submission s
LEFT JOIN accounting_submission_receipt sr ON sr.submission_id = s.id
LEFT JOIN accounting_receipt r ON r.id = sr.receipt_id
WHERE s.fiscal_year_id = $1
GROUP BY s.id ORDER BY s.created_at DESC, s.id`, fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r app.SubmissionRow
			if err := rows.Scan(&r.ID, &r.Title, &r.CreatedOn, &r.PayOn, &r.Recorded, &r.ReceiptCount, &r.AmountYen); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// SubmissionReceiptIDs は提出1件に入っている領収書の id（年度を確かめる）。
func (s *Store) SubmissionReceiptIDs(ctx context.Context, fy, submission uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT sr.receipt_id FROM accounting_submission_receipt sr
JOIN accounting_submission s ON s.id = sr.submission_id
WHERE s.fiscal_year_id = $1 AND s.id = $2
ORDER BY sr.receipt_id`, fy, submission)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	return out, err
}

// InsertSubmission は提出を作り、入れる領収書を結ぶ。1つでも別の提出に入っていれば、何も作らず ErrSubmitted。
func (s *Store) InsertSubmission(ctx context.Context, fy, id uuid.UUID, title, payOn string, receiptIDs []uuid.UUID, by uuid.UUID, at time.Time) error {
	return s.InTx(ctx, func(ctx context.Context) error {
		return s.asSystem(ctx, func(ctx context.Context) error {
			if _, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_submission (id, fiscal_year_id, title, pay_on, created_by, created_at)
VALUES ($1, $2, $3, NULLIF($4, '')::date, $5, $6)`, id, fy, title, payOn, by, at); err != nil {
				return err
			}
			return linkSubmissionReceipts(ctx, s, id, receiptIDs)
		})
	})
}

// UpdateSubmission は作成中の提出の題・振込日・領収書を入れ替える。記録ずみなら app.ErrSubmissionRecorded。
func (s *Store) UpdateSubmission(ctx context.Context, fy, id uuid.UUID, title, payOn string, receiptIDs []uuid.UUID) error {
	return s.InTx(ctx, func(ctx context.Context) error {
		return s.asSystem(ctx, func(ctx context.Context) error {
			tag, err := s.q(ctx).Exec(ctx, `UPDATE accounting_submission SET title = $3, pay_on = NULLIF($4, '')::date
WHERE id = $1 AND fiscal_year_id = $2 AND recorded_at IS NULL`, id, fy, title, payOn)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return app.ErrSubmissionRecorded
			}
			if _, err := s.q(ctx).Exec(ctx, `DELETE FROM accounting_submission_receipt WHERE submission_id = $1`, id); err != nil {
				return err
			}
			return linkSubmissionReceipts(ctx, s, id, receiptIDs)
		})
	})
}

// linkSubmissionReceipts は領収書を提出に結ぶ。1枚でも別の提出に入っていれば app.ErrSubmitted。
func linkSubmissionReceipts(ctx context.Context, s *Store, id uuid.UUID, receiptIDs []uuid.UUID) error {
	for _, rid := range receiptIDs {
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_submission_receipt (submission_id, receipt_id) VALUES ($1, $2)`, id, rid); err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return app.ErrSubmitted
			}
			return err
		}
	}
	return nil
}

// RecordSubmission は作成中の提出を記録ずみにする。
func (s *Store) RecordSubmission(ctx context.Context, fy, id, by uuid.UUID, at time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		tag, err := s.q(ctx).Exec(ctx, `UPDATE accounting_submission SET recorded_at = $3, recorded_by = $4
WHERE id = $1 AND fiscal_year_id = $2 AND recorded_at IS NULL`, id, fy, at, by)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return app.ErrSubmissionRecorded
		}
		return nil
	})
}

// CashFundSettlements は年度の後援会の現金の精算（部署ごと）。
func (s *Store) CashFundSettlements(ctx context.Context, fy uuid.UUID) (map[string]app.CashFundSettlement, error) {
	out := map[string]app.CashFundSettlement{}
	err := s.asSystem(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).Query(ctx, `SELECT dept_id, returned_yen, to_char(returned_on, 'YYYY-MM-DD')
FROM accounting_cash_fund_settlement WHERE fiscal_year_id = $1`, fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var st app.CashFundSettlement
			var dept uuid.UUID
			if err := rows.Scan(&dept, &st.ReturnedYen, &st.ReturnedOn); err != nil {
				return err
			}
			st.DeptID = dept.String()
			out[st.DeptID] = st
		}
		return rows.Err()
	})
	return out, err
}

// InsertCashFundSettlement は精算を記録する。すでに精算ずみなら app.ErrCashFundSettled。
func (s *Store) InsertCashFundSettlement(ctx context.Context, fy uuid.UUID, st app.CashFundSettlement, by uuid.UUID, at time.Time) error {
	return s.asSystem(ctx, func(ctx context.Context) error {
		_, err := s.q(ctx).Exec(ctx, `INSERT INTO accounting_cash_fund_settlement (fiscal_year_id, dept_id, returned_yen, returned_on, settled_by, settled_at)
VALUES ($1, $2, $3, $4, $5, $6)`, fy, st.DeptID, st.ReturnedYen, st.ReturnedOn, by, at)
		if err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return app.ErrCashFundSettled
			}
			return err
		}
		return nil
	})
}

// ExecutiveNow は、人が今の年度で幹部か（予算を見られる人と同じ判定。委員長・副委員長、管理の「幹部」の設定）。
// 幹部でなければ false。MCP の接続の可否に使う（SPEC-24）。
func (s *Store) ExecutiveNow(ctx context.Context, person uuid.UUID) (bool, error) {
	var fy uuid.UUID
	err := s.asSystem(ctx, func(ctx context.Context) error {
		return s.q(ctx).QueryRow(ctx, `SELECT id FROM fiscal_year WHERE is_current`).Scan(&fy)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	acc, err := s.Access(ctx, person, fy)
	if err != nil {
		return false, err
	}
	return acc.Executive, nil
}
