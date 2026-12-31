// Package pg は関係（authz.Relations）を PostgreSQL から導く。資源ごとに一つの問い合わせで答える（SPEC-09 §3）。
// 「当年度」は fiscal_year.is_current の年度。
package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/authz"
)

// Resolver は authz.Resolver の PostgreSQL 実装。
type Resolver struct{ R *tx.PgxRunner }

var _ authz.Resolver = (*Resolver)(nil)

// NewResolver は Resolver を作る。
func NewResolver(r *tx.PgxRunner) *Resolver { return &Resolver{R: r} }

// 参加の関係。staff と owner_dept は当年度の staff_assignment から引く（owner_dept は所管部門の dept_member）。
// 参加がなければ行が返らない（空の関係）。
const participationQuery = `
SELECT
  EXISTS (SELECT 1 FROM staff_assignment sa JOIN fiscal_year fy ON fy.id = sa.fiscal_year_id
          WHERE sa.person_id = $2 AND fy.is_current) AS staff,
  EXISTS (SELECT 1 FROM staff_assignment sa JOIN fiscal_year fy ON fy.id = sa.fiscal_year_id
          WHERE sa.person_id = $2 AND fy.is_current
            AND sa.department_id = p.owner_department_id) AS owner_dept,
  EXISTS (SELECT 1 FROM membership m
          WHERE m.participation_id = p.id AND m.person_id = $2) AS org_member,
  EXISTS (SELECT 1 FROM membership m
          WHERE m.participation_id = p.id AND m.person_id = $2
            AND m.role = 'representative') AS org_rep,
  EXISTS (SELECT 1 FROM participation_advisor a
          WHERE a.participation_id = p.id AND a.person_id = $2) AS advisor,
  EXISTS (SELECT 1 FROM role_assignment ra
          WHERE ra.fiscal_year_id = p.fiscal_year_id AND ra.person_id = $2
            AND ra.role = 'officer') AS school_officer
FROM participation p
WHERE p.id = $1`

// Resolve は、人と資源の関係を返す。管理者の関係は isAdmin から入れる。
func (r *Resolver) Resolve(ctx context.Context, personID uuid.UUID, res authz.Resource, isAdmin bool) (authz.Relations, error) {
	switch res.Kind {
	case authz.KindParticipation:
		return r.participation(ctx, personID, res.ID, isAdmin)
	}
	return nil, fmt.Errorf("authz: unknown resource kind %q", res.Kind)
}

func (r *Resolver) participation(ctx context.Context, personID, participationID uuid.UUID, isAdmin bool) (authz.Relations, error) {
	var staff, ownerDept, orgMember, orgRep, advisor, officer bool
	err := r.R.Querier(ctx).QueryRow(ctx, participationQuery, participationID, personID).
		Scan(&staff, &ownerDept, &orgMember, &orgRep, &advisor, &officer)
	if errors.Is(err, pgx.ErrNoRows) {
		return authz.Relations{}, nil
	}
	if err != nil {
		return nil, err
	}
	return collect(map[authz.Rel]bool{
		authz.RelAdmin:         isAdmin,
		authz.RelStaff:         staff,
		authz.RelOwnerDept:     ownerDept,
		authz.RelOrgMember:     orgMember,
		authz.RelOrgRep:        orgRep,
		authz.RelAdvisor:       advisor,
		authz.RelSchoolOfficer: officer,
	}), nil
}

func collect(set map[authz.Rel]bool) authz.Relations {
	rels := authz.Relations{}
	for k, v := range set {
		if v {
			rels[k] = true
		}
	}
	return rels
}
