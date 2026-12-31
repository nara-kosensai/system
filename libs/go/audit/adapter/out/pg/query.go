package pg

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/audit/app"
	"github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// QueryStore は app.Store の PostgreSQL 実装（09-FR-45）。
type QueryStore struct{ R *tx.PgxRunner }

var _ app.Store = (*QueryStore)(nil)

// NewQueryStore は QueryStore を作る。
func NewQueryStore(r *tx.PgxRunner) *QueryStore { return &QueryStore{R: r} }

// 操作者の表示名は表示のときだけ引く（連鎖のハッシュには入れていない）
const eventCols = `seq, id, at, coalesce(actor_person_id::text, ''), action, coalesce(resource_kind, ''), coalesce(resource_id, ''),
  result, coalesce(reason, ''), coalesce(request_id, ''), changes,
  coalesce((SELECT p.display_name FROM person p WHERE p.id = audit_event.actor_person_id), '')`

// Search は管理者の検索。at >= Since の記録だけを、新しい順に返す。
func (s *QueryStore) Search(ctx context.Context, q app.Search) ([]app.Event, error) {
	args := []any{q.Since}
	where := []string{"at >= $1"}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if strings.HasSuffix(q.Action, ".") {
		// 末尾が . の操作名は前方一致（例: assign.）
		add("starts_with(action, $%d)", q.Action)
	} else if q.Action != "" {
		add("action = $%d", q.Action)
	}
	if q.ResourceKind != "" {
		add("resource_kind = $%d", q.ResourceKind)
	}
	if q.ResourceID != "" {
		add("resource_id = $%d", q.ResourceID)
	}
	if q.Actor != nil {
		add("actor_person_id = $%d", *q.Actor)
	}
	if q.From != nil {
		add("at >= $%d", *q.From)
	}
	if q.To != nil {
		add("at < $%d", *q.To)
	}
	if q.Before > 0 {
		add("seq < $%d", q.Before)
	}
	args = append(args, q.Limit)
	sql := `SELECT ` + eventCols + ` FROM audit_event WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(` ORDER BY seq DESC LIMIT $%d`, len(args))
	return s.events(ctx, sql, args...)
}

// Mine は本人が主体の記録と、本人が資源（resource_kind = person）の記録を、新しい順に返す。
func (s *QueryStore) Mine(ctx context.Context, personID uuid.UUID, before int64, limit int) ([]app.Event, error) {
	return s.events(ctx, `SELECT `+eventCols+` FROM audit_event
	  WHERE (actor_person_id = $1 OR (resource_kind = 'person' AND resource_id = $1::text)) AND ($2 = 0 OR seq < $2)
	  ORDER BY seq DESC LIMIT $3`, personID, before, limit)
}

func (s *QueryStore) events(ctx context.Context, sql string, args ...any) ([]app.Event, error) {
	rows, err := s.R.Querier(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Event
	for rows.Next() {
		var e app.Event
		var changes []byte
		if err := rows.Scan(&e.Seq, &e.ID, &e.At, &e.ActorPersonID, &e.Action, &e.ResourceKind, &e.ResourceID, &e.Result, &e.Reason, &e.RequestID, &changes, &e.ActorName); err != nil {
			return nil, err
		}
		if changes != nil {
			dec := json.NewDecoder(bytes.NewReader(changes))
			dec.UseNumber()
			if err := dec.Decode(&e.Changes); err != nil {
				return nil, err
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Anchors は新しい日から limit 件の検証の記録を返す。
func (s *QueryStore) Anchors(ctx context.Context, limit int) ([]port.Anchor, error) {
	rows, err := s.R.Querier(ctx).Query(ctx, `SELECT day, last_seq, last_hash, verified_at, ok, exported_at FROM audit_anchor ORDER BY day DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []port.Anchor
	for rows.Next() {
		var a port.Anchor
		if err := rows.Scan(&a.Day, &a.LastSeq, &a.LastHash, &a.VerifiedAt, &a.OK, &a.ExportedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AnchorStore は検証の記録を書く（09-FR-44）。
type AnchorStore struct{ R *tx.PgxRunner }

// NewAnchorStore は AnchorStore を作る。
func NewAnchorStore(r *tx.PgxRunner) *AnchorStore { return &AnchorStore{R: r} }

// Save はその日の記録を書く。同じ日はあとの検証で上書きする（書き出し済みの印は残す）。
func (s *AnchorStore) Save(ctx context.Context, a port.Anchor) error {
	_, err := s.R.Querier(ctx).Exec(ctx, `INSERT INTO audit_anchor (day, last_seq, last_hash, verified_at, ok)
	  VALUES ($1::date, $2, $3, $4, $5)
	  ON CONFLICT (day) DO UPDATE SET last_seq = EXCLUDED.last_seq, last_hash = EXCLUDED.last_hash,
	    verified_at = EXCLUDED.verified_at, ok = EXCLUDED.ok`,
		a.Day.Format("2006-01-02"), a.LastSeq, a.LastHash, a.VerifiedAt, a.OK)
	return err
}

// Purger は保存期間を過ぎた操作履歴を消す（09-FR-46）。UPDATE は引き続き禁止で、DELETE は消去のときだけ許す。
type Purger struct{ R *tx.PgxRunner }

// NewPurger は Purger を作る。
func NewPurger(r *tx.PgxRunner) *Purger { return &Purger{R: r} }

// Name は操作履歴と記録に出す名前。
func (p *Purger) Name() string { return "audit" }

// Keep は操作履歴を残す年数（09-FR-46）。
const Keep = 5

// Purge は now から5年より前の記録を消す。dryRun なら数えるだけ。個人情報は入っていない（要約だけ）。
func (p *Purger) Purge(ctx context.Context, now time.Time, dryRun bool) (map[string]int64, error) {
	cutoff := now.AddDate(-Keep, 0, 0)
	if dryRun {
		var n int64
		if err := p.R.Querier(ctx).QueryRow(ctx, `SELECT count(*) FROM audit_event WHERE at < $1`, cutoff).Scan(&n); err != nil {
			return nil, err
		}
		return map[string]int64{"audit_event": n}, nil
	}
	var n int64
	err := p.R.Run(ctx, func(ctx context.Context) error {
		// SET LOCAL は、このトランザクションの中だけで効く。ほかの経路では DELETE を拒む（トリガー）
		t, ok := tx.From(ctx)
		if !ok {
			return tx.ErrNoTx
		}
		if _, err := t.Exec(ctx, `SET LOCAL app.audit_purge = 'on'`); err != nil {
			return err
		}
		tag, err := t.Exec(ctx, `DELETE FROM audit_event WHERE at < $1`, cutoff)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]int64{"audit_event": n}, nil
}
