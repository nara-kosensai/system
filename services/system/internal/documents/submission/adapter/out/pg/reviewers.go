package pg

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// Reviewers は app.Reviewers の PostgreSQL 実装。担当（役割ごとの審査者）と役割表を読み書きする。
type Reviewers struct{ R *tx.PgxRunner }

var (
	_ app.Reviewers   = (*Reviewers)(nil)
	_ app.Assignments = (*Reviewers)(nil)
	_ app.Members     = (*Reviewers)(nil)
)

// NewReviewers は Reviewers を作る。
func NewReviewers(r *tx.PgxRunner) *Reviewers { return &Reviewers{R: r} }

// MemberRoles は人が参加の所属のときの役割を返す（所属でなければ空）。
func (r *Reviewers) MemberRoles(ctx context.Context, personID, participationID uuid.UUID) ([]string, error) {
	rows, err := r.R.Querier(ctx).Query(ctx, `SELECT role FROM membership WHERE participation_id = $1 AND person_id = $2 ORDER BY role`, participationID, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	return out, rows.Err()
}

// Assignees は段の役割の担当の人を返す（11-FR-33）。
// 担当教員は参加ごとの割り当て（participation_advisor）、ほかの役割は年度の役割表（role_assignment）。
func (r *Reviewers) Assignees(ctx context.Context, participationID uuid.UUID, role string) ([]uuid.UUID, error) {
	var rows pgx.Rows
	var err error
	if role == "supervising_teacher" {
		rows, err = r.R.Querier(ctx).Query(ctx, `SELECT person_id FROM participation_advisor WHERE participation_id = $1 ORDER BY person_id`, participationID)
	} else {
		rows, err = r.R.Querier(ctx).Query(ctx, `SELECT ra.person_id FROM role_assignment ra JOIN participation p ON p.fiscal_year_id = ra.fiscal_year_id
WHERE p.id = $1 AND ra.role = $2 ORDER BY ra.person_id`, participationID, role)
	}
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

// ReplaceRoleAssignments は年度の役割表の担当を置き換える（一つのトランザクション）。
func (r *Reviewers) ReplaceRoleAssignments(ctx context.Context, fiscalYearID uuid.UUID, role string, personIDs []uuid.UUID) error {
	return r.R.Run(ctx, func(ctx context.Context) error {
		q := r.R.Querier(ctx)
		if _, err := q.Exec(ctx, `DELETE FROM role_assignment WHERE fiscal_year_id = $1 AND role = $2`, fiscalYearID, role); err != nil {
			return err
		}
		for _, id := range personIDs {
			if _, err := q.Exec(ctx, `INSERT INTO role_assignment (fiscal_year_id, role, person_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, fiscalYearID, role, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListRoleAssignments は年度の役割表の担当を、人の名前つきで返す（人の id の順）。
func (r *Reviewers) ListRoleAssignments(ctx context.Context, fiscalYearID uuid.UUID, role string) ([]app.Assignee, error) {
	rows, err := r.R.Querier(ctx).Query(ctx, `SELECT p.id, p.display_name, p.email, p.affiliation FROM role_assignment ra
JOIN person p ON p.id = ra.person_id WHERE ra.fiscal_year_id = $1 AND ra.role = $2 ORDER BY p.id`, fiscalYearID, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Assignee
	for rows.Next() {
		var a app.Assignee
		if err := rows.Scan(&a.ID, &a.DisplayName, &a.Email, &a.Affiliation); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ParticipationsFor は年度の参加を返す（kinds が空なら全部。conds があれば、その答えに合う参加だけ）。却下された参加は含めない。
func (r *Reviewers) ParticipationsFor(ctx context.Context, fiscalYearID uuid.UUID, kinds []string, conds []docdomain.TargetCondition) ([]uuid.UUID, error) {
	if kinds == nil {
		kinds = []string{}
	}
	cj, err := targetConditionsJSON(conds)
	if err != nil {
		return nil, err
	}
	rows, err := r.R.Querier(ctx).Query(ctx, `SELECT id FROM participation
WHERE fiscal_year_id = $1 AND (cardinality($2::text[]) = 0 OR kind = ANY ($2)) AND status <> 'rejected'
  AND extra_matches(extra, $3::jsonb) ORDER BY id`, fiscalYearID, kinds, cj)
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

// MemberPersons は参加の構成員（所属の人。重複は除く）を返す。roles が空なら全員、あれば所属の役割がそのどれかの人（11-FR-72）。
func (r *Reviewers) MemberPersons(ctx context.Context, participationID uuid.UUID, roles []string) ([]uuid.UUID, error) {
	rows, err := r.R.Querier(ctx).Query(ctx, `SELECT DISTINCT person_id FROM membership WHERE participation_id = $1
  AND ($2::text[] IS NULL OR role = ANY($2::text[])) ORDER BY person_id`, participationID, roles)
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

// targetConditionsJSON は対象の条件の JSON（空は '[]'。extra_matches は空の条件に合う）。
func targetConditionsJSON(cs []docdomain.TargetCondition) (string, error) {
	if cs == nil {
		cs = []docdomain.TargetCondition{}
	}
	b, err := json.Marshal(cs)
	return string(b), err
}
