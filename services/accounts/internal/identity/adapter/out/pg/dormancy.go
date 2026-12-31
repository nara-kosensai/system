package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/accounts/internal/identity/app"
)

// dormancyWhere は年度末の休眠の対象（03-FR-72）。p は account の別名、$1 は今。
// 有効で、管理者でなく、KOS が送った今の一覧（retained_person）にない人。招待を待っている人は対象にしない。
const dormancyWhere = `p.status = 'active' AND NOT p.is_admin
AND NOT EXISTS (SELECT 1 FROM retained_person r WHERE r.person_id = p.id)
AND NOT EXISTS (SELECT 1 FROM invitation i WHERE i.email = p.email AND i.used_at IS NULL
                AND i.revoked_at IS NULL AND i.expires_at > $1)`

// RetainedGeneratedAt は今の一覧の作られた時刻を返す。行を錠で押さえるので、同じトランザクションで呼ぶ。
func (s *Store) RetainedGeneratedAt(ctx context.Context) (time.Time, bool, error) {
	var at time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT generated_at FROM retained_list WHERE id FOR UPDATE`).Scan(&at)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, err
	}
	return at, true, nil
}

// ReplaceRetained は今の一覧を ids で全部置き換える（同じトランザクションで呼ぶ）。
func (s *Store) ReplaceRetained(ctx context.Context, ids []uuid.UUID, generatedAt, now time.Time) error {
	q := s.q(ctx)
	if _, err := q.Exec(ctx, `DELETE FROM retained_person`); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `INSERT INTO retained_person (person_id) SELECT unnest($1::uuid[])`, ids); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO retained_list (id, generated_at, received_at, count) VALUES (true, $1, $2, $3)
ON CONFLICT (id) DO UPDATE SET generated_at = EXCLUDED.generated_at, received_at = EXCLUDED.received_at, count = EXCLUDED.count`,
		generatedAt, now, len(ids))
	return err
}

// DormancyTargets は、休眠の対象を返す（何も変えない）。
func (s *Store) DormancyTargets(ctx context.Context, now time.Time) ([]app.DormancyTarget, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.display_name FROM account p WHERE `+dormancyWhere+` ORDER BY p.created_at, p.id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.DormancyTarget
	for rows.Next() {
		var t app.DormancyTarget
		if err := rows.Scan(&t.PersonID, &t.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// MarkDormant は対象の人を休眠にする。決めた時点で条件をもう一度見るので、確かめてから変わった人は含まない。
// 戻り値は休眠にした人の id（同じトランザクションで呼ぶ）。
func (s *Store) MarkDormant(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `UPDATE account AS p SET status = 'dormant', version = p.version + 1, updated_at = $1
WHERE `+dormancyWhere+` RETURNING p.id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
