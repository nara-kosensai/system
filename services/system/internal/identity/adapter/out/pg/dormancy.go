package pg

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/identity/app"
)

// dormancyWhere は年度末の休眠の対象（03-FR-72）。p は person の別名、$1 は次の年度。
// 次の年度のスタッフの所属も参加の所属もない、有効な学生・外部の人で、管理者でなく、招待を待っていない人。
// 教員は対象にしない。
// 下の2つの句は、識別の表（staff_assignment・membership・participation）を読むだけ。休眠の一括の処理のためだけ（SPEC-03 と SPEC-10 の境界）。
const dormancyWhere = `p.status = 'active' AND NOT p.is_admin AND p.affiliation IN ('student', 'external')
AND NOT EXISTS (SELECT 1 FROM staff_assignment sa WHERE sa.person_id = p.id AND sa.fiscal_year_id = $1)
AND NOT EXISTS (SELECT 1 FROM membership m JOIN participation pa ON pa.id = m.participation_id
                WHERE m.person_id = p.id AND pa.fiscal_year_id = $1)
`

// DormancyTargets は、次の年度の休眠の対象を返す（何も変えない）。年度がなければ ErrNotFound。
func (s *Store) DormancyTargets(ctx context.Context, fy uuid.UUID, now time.Time) ([]app.DormancyTarget, error) {
	q := s.q(ctx)
	if err := q.QueryRow(ctx, `SELECT 1 FROM fiscal_year WHERE id = $1`, fy).Scan(new(int)); err != nil {
		return nil, notFound(err)
	}
	rows, err := q.Query(ctx, `SELECT p.id, p.display_name FROM person p WHERE `+dormancyWhere+` ORDER BY p.created_at, p.id`, fy)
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

// NextPreparingFiscalYear は、作成中（prep）の年度のうち番号の小さいものを返す（その年度を「次の年度」とする）。なければ ErrNotFound。
func (s *Store) NextPreparingFiscalYear(ctx context.Context) (uuid.UUID, int, error) {
	var id uuid.UUID
	var num int
	err := s.q(ctx).QueryRow(ctx, `SELECT id, number FROM fiscal_year WHERE status = 'prep' ORDER BY number LIMIT 1`).Scan(&id, &num)
	if err != nil {
		return uuid.Nil, 0, notFound(err)
	}
	return id, num, nil
}

// RetainedPersons は、年度 fy の休眠の対象でない人の id を返す（DormancyTargets の補集合。何も変えない）。
// 教員・管理者・停止・休眠・招待を待っている人・次の年度に所属のある人を含む。Kosensai ID は所属を見ないので、この一覧で渡す。
func (s *Store) RetainedPersons(ctx context.Context, fy uuid.UUID, now time.Time) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id FROM person p WHERE NOT (`+dormancyWhere+`) ORDER BY p.created_at, p.id`, fy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
