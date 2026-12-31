package pg

import (
	"context"
	"time"

	"github.com/fumikun/hr/services/system/internal/identity/app"
)

// DevUsers は開発用ログインの人の一覧を、SQL を一回で読む。今ログインできる人だけ（Activated と同じ規則）。
// 並びは管理者が先、そのあと名前の順。labels は今の年度の役割（団体・部門の名前と役割）。
func (s *Store) DevUsers(ctx context.Context, now time.Time) ([]app.DevUser, error) {
	rows, err := s.q(ctx).Query(ctx, `
WITH cur AS (SELECT id FROM fiscal_year WHERE is_current),
lab AS (
  SELECT m.person_id AS pid, 1 AS ord, o.name || ' ' || CASE m.role
      WHEN 'representative' THEN '代表者'
      WHEN 'cook' THEN '調理従事者'
      WHEN 'seller' THEN '販売従事者'
      WHEN 'ingredient_manager' THEN '食材管理'
      WHEN 'performer' THEN '出演者'
      ELSE '構成員' END AS label
    FROM membership m
    JOIN participation pt ON pt.id = m.participation_id
    JOIN organization o ON o.id = pt.organization_id
   WHERE pt.fiscal_year_id IN (SELECT id FROM cur)
  UNION ALL
  SELECT a.person_id, 2, o.name || ' 担当教員'
    FROM participation_advisor a
    JOIN participation pt ON pt.id = a.participation_id
    JOIN organization o ON o.id = pt.organization_id
   WHERE a.fiscal_year_id IN (SELECT id FROM cur)
  UNION ALL
  SELECT sa.person_id, 3, d.name
    FROM staff_assignment sa
    JOIN department d ON d.id = sa.department_id
   WHERE sa.fiscal_year_id IN (SELECT id FROM cur)
  UNION ALL
  SELECT ra.person_id, 4, COALESCE(rr.name, ra.role)
    FROM role_assignment ra
    LEFT JOIN reviewer_role rr ON rr.key = ra.role
   WHERE ra.fiscal_year_id IN (SELECT id FROM cur)
)
SELECT p.email, p.display_name, p.is_admin,
       COALESCE((SELECT array_agg(l.label ORDER BY l.ord, l.label) FROM lab l WHERE l.pid = p.id), ARRAY[]::text[])
  FROM person p
  LEFT JOIN users u ON u.id = p.legacy_id
 WHERE p.status = 'active'
   AND (p.is_admin
        OR (p.legacy_id IS NULL AND p.activated_at IS NOT NULL AND p.activated_at <= $1)
        OR (p.legacy_id IS NOT NULL AND (
              EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = p.legacy_id AND r.kind = 'manager')
              OR (u.activated_at IS NOT NULL AND u.activated_at <= $1)
              OR EXISTS (SELECT 1 FROM user_roles r JOIN departments d ON d.id = r.department_id
                          WHERE r.user_id = p.legacy_id AND d.activated_at IS NOT NULL AND d.activated_at <= $1))))
 ORDER BY p.is_admin DESC, p.display_name, p.email`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.DevUser{}
	for rows.Next() {
		var u app.DevUser
		if err := rows.Scan(&u.Email, &u.Name, &u.IsAdmin, &u.Labels); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
