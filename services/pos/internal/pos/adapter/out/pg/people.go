package pg

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// PersonName は人の表示名。
func (s *Store) PersonName(ctx context.Context, person uuid.UUID) (string, error) {
	var name string
	err := s.q(ctx).QueryRow(ctx, `SELECT display_name FROM person WHERE id = $1`, person).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return name, err
}

// MemberCandidates は店舗の参加の所属の人を、名前・ふりがな（部分一致）と学籍番号（完全一致）で探す。
// 担当（member）は、名簿に入っているか、所属から担当の役割が決まっているとき。停止・休止の人は入れない。参加のない店舗は何も返さない。
func (s *Store) MemberCandidates(ctx context.Context, shop uuid.UUID, q string, limit int) ([]app.Candidate, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.display_name, p.email,
  (bool_or(m.role IN ('representative', 'seller', 'cook', 'ingredient_manager'))
    OR EXISTS (SELECT 1 FROM pos_shop_member pm WHERE pm.shop_id = $1 AND pm.person_id = p.id)) AS member
FROM pos_shop s
JOIN membership m ON m.participation_id = s.participation_id
JOIN person p ON p.id = m.person_id
WHERE s.id = $1 AND p.status IN ('invited', 'active')
  AND (p.display_name ILIKE $2 ESCAPE '\' OR p.kana ILIKE $2 ESCAPE '\' OR p.student_no = $3)
GROUP BY p.id, p.display_name, p.email
ORDER BY p.display_name, p.id LIMIT $4`, shop, "%"+likeEscape(q)+"%", q, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Candidate, error) {
		var c app.Candidate
		err := r.Scan(&c.PersonID, &c.Name, &c.Email, &c.Member)
		return c, err
	})
}

// likeEscape は LIKE の特別な文字（% _ \）を普通の文字にする。
func likeEscape(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(q)
}
