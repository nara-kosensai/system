package pg

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

var _ app.Ledger = (*Store)(nil)

// PrefillValues は参加の台帳の値を、x-prefill のパス（domain.PrefillPaths）ごとに返す（11-FR-03）。
// 代表者は参加の代表者の所属の人（名前順の先頭）。構成員は所属の全員の名前を読点で区切る。
func (s *Store) PrefillValues(ctx context.Context, participationID uuid.UUID) (map[string]string, error) {
	out := map[string]string{}
	var orgName, name, location, customerCode string
	err := s.q(ctx).QueryRow(ctx, `SELECT o.name, p.name, COALESCE(p.location, ''), COALESCE(p.customer_code, '')
FROM participation p JOIN organization o ON o.id = p.organization_id WHERE p.id = $1`, participationID).
		Scan(&orgName, &name, &location, &customerCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out["organization.name"] = orgName
	out["participation.name"] = name
	out["participation.location"] = location
	out["participation.customerCode"] = customerCode

	var rep string
	err = s.q(ctx).QueryRow(ctx, `SELECT pe.display_name FROM membership m JOIN person pe ON pe.id = m.person_id
WHERE m.participation_id = $1 AND m.role = 'representative' ORDER BY pe.display_name, pe.id LIMIT 1`, participationID).Scan(&rep)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	out["representative.name"] = rep

	// 同じ人が複数の役割を持っていても、名前は一度だけ（所属の人の重複を除く）
	rows, err := s.q(ctx).Query(ctx, `SELECT DISTINCT pe.display_name FROM membership m JOIN person pe ON pe.id = m.person_id
WHERE m.participation_id = $1 ORDER BY pe.display_name`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out["members.names"] = strings.Join(names, "、")
	return out, nil
}
