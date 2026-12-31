package pg

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/app"
)

// SearchActiveUsers は、有効で、初めてのログインの確認を終えた人を探す（10-FR-72）。
// 旧 users の行がない人は、自分でログインして登録した人（招待コードか学校のアカウント）なので、使っている人に含める。q は空白を除いた検索語。
// Surname には表示名をそのまま入れて返す（名字にするのは app）。並びも、名から推測できないように名字だけで決める。
func (s *Store) SearchActiveUsers(ctx context.Context, participationID uuid.UUID, q string, limit int) ([]app.MemberHit, error) {
	prefix := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	rows, err := s.q(ctx).Query(ctx, `WITH n AS (
  SELECT p.id, p.display_name, p.email, regexp_split_to_array(btrim(p.display_name, ' 　'), '[ 　]+') AS parts
  FROM person p LEFT JOIN users u ON u.id = p.legacy_id
  WHERE p.status = 'active' AND (p.legacy_id IS NULL OR u.first_login_confirmed_at IS NOT NULL))
SELECT n.id, n.display_name, EXISTS (SELECT 1 FROM membership m WHERE m.person_id = n.id AND m.participation_id = $1)
FROM n
WHERE (cardinality(n.parts) > 1 AND n.parts[1] ILIKE $2 ESCAPE '\')
  OR lower(array_to_string(n.parts, '')) = lower($3) OR lower(n.email) = lower($3)
ORDER BY n.parts[1], n.id LIMIT $4`, participationID, prefix, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.MemberHit{}
	for rows.Next() {
		var h app.MemberHit
		if err := rows.Scan(&h.PersonID, &h.Surname, &h.AlreadyMember); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
