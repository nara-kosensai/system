// Package pg は台帳（SPEC-10）の永続化。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// Store は app.Store の PostgreSQL 実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) CreateOrganization(ctx context.Context, o app.Organization) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, $2, $3)`, o.ID, o.Name, o.Kind)
	return err
}

func (s *Store) CreateParticipation(ctx context.Context, p app.Participation) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, status_reason,
  location, owner_department_id, customer_code, extra, version, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now())`,
		p.ID, p.OrganizationID, p.FiscalYearID, string(p.Kind), p.Name, string(p.Status), nullable(p.StatusReason),
		nullable(p.Location), p.OwnerDepartmentID, nullable(p.CustomerCode), jsonOrEmpty(p.Extra), max(p.Version, 1))
	return err
}

// jsonOrEmpty は追加項目の JSON。空なら {}（列は NOT NULL）
func jsonOrEmpty(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	return raw
}

func (s *Store) Participation(ctx context.Context, id uuid.UUID) (*app.Participation, error) {
	var p app.Participation
	var kind, status string
	var reason, location, customer *string
	var extra []byte
	err := s.q(ctx).QueryRow(ctx, `SELECT id, organization_id, fiscal_year_id, kind, name, status, status_reason, updated_at,
  location, owner_department_id, customer_code, extra, version
FROM participation WHERE id = $1`, id).Scan(&p.ID, &p.OrganizationID, &p.FiscalYearID, &kind, &p.Name, &status, &reason, &p.UpdatedAt,
		&location, &p.OwnerDepartmentID, &customer, &extra, &p.Version)
	if err != nil {
		return nil, notFound(err)
	}
	p.Kind = domain.Kind(kind)
	p.Status = domain.Status(status)
	if reason != nil {
		p.StatusReason = *reason
	}
	if location != nil {
		p.Location = *location
	}
	if customer != nil {
		p.CustomerCode = *customer
	}
	p.Extra = extra
	return &p, nil
}

func (s *Store) SaveStatus(ctx context.Context, p *app.Participation, now time.Time) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE participation SET status = $2, status_reason = $3, updated_at = $4 WHERE id = $1`,
		p.ID, string(p.Status), nullable(p.StatusReason), now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) AddMembership(ctx context.Context, m app.Membership) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, $4)`,
		m.ID, m.ParticipationID, m.PersonID, string(m.Role))
	return err
}

func (s *Store) Memberships(ctx context.Context, participationID uuid.UUID) ([]app.Membership, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT m.id, m.participation_id, m.person_id, m.role, p.status = 'dormant'
FROM membership m JOIN person p ON p.id = m.person_id WHERE m.participation_id = $1`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Membership
	for rows.Next() {
		var m app.Membership
		var role string
		if err := rows.Scan(&m.ID, &m.ParticipationID, &m.PersonID, &role, &m.Withdrawn); err != nil {
			return nil, err
		}
		m.Role = domain.Role(role)
		out = append(out, m)
	}
	return out, rows.Err()
}

// LockRepresentatives は、参加の代表者の増減を直列にする（取引の終わりまで。退会も同じ鍵を取る）。
func (s *Store) LockRepresentatives(ctx context.Context, participationID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('representatives:' || $1::text, 0))`, participationID)
	return err
}

func (s *Store) PersonMemberships(ctx context.Context, personID, fiscalYearID uuid.UUID) ([]app.PersonMembership, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT m.id, m.participation_id, m.person_id, m.role, p.organization_id, p.kind
FROM membership m JOIN participation p ON p.id = m.participation_id
WHERE m.person_id = $1 AND p.fiscal_year_id = $2`, personID, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PersonMembership
	for rows.Next() {
		var pm app.PersonMembership
		var role, kind string
		if err := rows.Scan(&pm.ID, &pm.ParticipationID, &pm.PersonID, &role, &pm.OrganizationID, &kind); err != nil {
			return nil, err
		}
		pm.Role = domain.Role(role)
		pm.Kind = domain.Kind(kind)
		out = append(out, pm)
	}
	return out, rows.Err()
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Store) OrganizationExists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organization WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

func (s *Store) FiscalYearExists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fiscal_year WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

func (s *Store) SavePersonTerm(ctx context.Context, personID, yearID uuid.UUID, t domain.Term, now time.Time) error {
	var grade *int
	if t.Grade != 0 {
		g := t.Grade
		grade = &g
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person_term (person_id, fiscal_year_id, grade, class_name, department, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (person_id, fiscal_year_id) DO UPDATE SET grade = EXCLUDED.grade, class_name = EXCLUDED.class_name,
  department = EXCLUDED.department, updated_at = EXCLUDED.updated_at`,
		personID, yearID, grade, nullable(t.ClassName), nullable(t.Department), now)
	return err
}

func (s *Store) PersonTerm(ctx context.Context, personID, yearID uuid.UUID) (domain.Term, error) {
	var t domain.Term
	var grade *int
	var class, dept *string
	err := s.q(ctx).QueryRow(ctx, `SELECT grade, class_name, department FROM person_term WHERE person_id = $1 AND fiscal_year_id = $2`,
		personID, yearID).Scan(&grade, &class, &dept)
	if err != nil {
		return domain.Term{}, notFound(err)
	}
	if grade != nil {
		t.Grade = *grade
	}
	if class != nil {
		t.ClassName = *class
	}
	if dept != nil {
		t.Department = *dept
	}
	return t, nil
}

func (s *Store) HeadcountRules(ctx context.Context, yearID uuid.UUID, kind domain.Kind) ([]domain.HeadcountRule, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT role, min_count, COALESCE(max_count, 0) FROM headcount_rule
WHERE fiscal_year_id = $1 AND kind = $2 ORDER BY role`, yearID, string(kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.HeadcountRule
	for rows.Next() {
		var r domain.HeadcountRule
		var role string
		if err := rows.Scan(&role, &r.Min, &r.Max); err != nil {
			return nil, err
		}
		r.Role = domain.Role(role)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) SaveHeadcountRules(ctx context.Context, yearID uuid.UUID, kind domain.Kind, rules []domain.HeadcountRule) error {
	q := s.q(ctx)
	if _, err := q.Exec(ctx, `DELETE FROM headcount_rule WHERE fiscal_year_id = $1 AND kind = $2`, yearID, string(kind)); err != nil {
		return err
	}
	for _, r := range rules {
		var max *int
		if r.Max > 0 {
			m := r.Max
			max = &m
		}
		if _, err := q.Exec(ctx, `INSERT INTO headcount_rule (fiscal_year_id, kind, role, min_count, max_count) VALUES ($1, $2, $3, $4, $5)`,
			yearID, string(kind), string(r.Role), r.Min, max); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ParticipationExists(ctx context.Context, orgID, yearID uuid.UUID, kind domain.Kind) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM participation WHERE organization_id = $1 AND fiscal_year_id = $2 AND kind = $3)`,
		orgID, yearID, string(kind)).Scan(&ok)
	return ok, err
}

// SearchPeople は人を名前かメールで探す（identity の person を読む。書き込みはしない）。
// 検索語の % と _ と \ は文字として扱う。
func (s *Store) SearchPeople(ctx context.Context, q string, limit int) ([]app.PersonHit, error) {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	pat := "%" + r.Replace(q) + "%"
	rows, err := s.q(ctx).Query(ctx, `SELECT id, display_name, email, affiliation, COALESCE(student_no, '') FROM person
WHERE display_name ILIKE $1 ESCAPE '\' OR COALESCE(kana, '') ILIKE $1 ESCAPE '\' OR email ILIKE $1 ESCAPE '\'
  OR COALESCE(student_no, '') ILIKE $1 ESCAPE '\'
ORDER BY display_name LIMIT $2`, pat, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PersonHit
	for rows.Next() {
		var h app.PersonHit
		if err := rows.Scan(&h.ID, &h.DisplayName, &h.Email, &h.Affiliation, &h.StudentNo); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) GrantRuleException(ctx context.Context, participationID uuid.UUID, rule, reason string, by uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO rule_exception (participation_id, rule, reason, granted_by, granted_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (participation_id, rule) DO UPDATE SET reason = EXCLUDED.reason, granted_by = EXCLUDED.granted_by, granted_at = EXCLUDED.granted_at`,
		participationID, rule, reason, by, now)
	return err
}

func (s *Store) RuleExceptions(ctx context.Context, participationID uuid.UUID) ([]string, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT rule FROM rule_exception WHERE participation_id = $1 ORDER BY rule`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeleteMembership(ctx context.Context, participationID, membershipID uuid.UUID) error {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM membership WHERE id = $1 AND participation_id = $2`, membershipID, participationID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateMembershipRole(ctx context.Context, participationID, membershipID uuid.UUID, role domain.Role) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE membership SET role = $3 WHERE id = $1 AND participation_id = $2`, membershipID, participationID, string(role))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Roster は団体の年度の構成員。学籍番号は含めない。
func (s *Store) Roster(ctx context.Context, orgID, yearID uuid.UUID) ([]app.RosterRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.name, p.kind, pe.id, pe.display_name, pe.email, m.role
FROM membership m
JOIN participation p ON p.id = m.participation_id
JOIN person pe ON pe.id = m.person_id
WHERE p.organization_id = $1 AND p.fiscal_year_id = $2
ORDER BY p.name, m.role, pe.display_name`, orgID, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.RosterRow
	for rows.Next() {
		var r app.RosterRow
		var kind, role string
		if err := rows.Scan(&r.ParticipationID, &r.ParticipationName, &kind, &r.PersonID, &r.DisplayName, &r.Email, &role); err != nil {
			return nil, err
		}
		r.Kind, r.Role = domain.Kind(kind), domain.Role(role)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CanViewRoster は、人がその団体の年度で代表者かを返す。
func (s *Store) CanViewRoster(ctx context.Context, personID, orgID, yearID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM membership m JOIN participation p ON p.id = m.participation_id
WHERE m.person_id = $1 AND p.organization_id = $2 AND p.fiscal_year_id = $3 AND m.role = 'representative')`,
		personID, orgID, yearID).Scan(&ok)
	return ok, err
}

// PriorRecords は同じ団体の前年の参加のうち、停止・不採択のもの。
func (s *Store) PriorRecords(ctx context.Context, orgID, yearID uuid.UUID) ([]app.PriorRecord, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT py.number, pp.kind, pp.name, pp.status, COALESCE(pp.status_reason, '')
FROM participation pp
JOIN fiscal_year py ON py.id = pp.fiscal_year_id
WHERE pp.organization_id = $1
  AND py.number = (SELECT number - 1 FROM fiscal_year WHERE id = $2)
  AND pp.status IN ('suspended', 'rejected')
ORDER BY py.number, pp.name`, orgID, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PriorRecord
	for rows.Next() {
		var r app.PriorRecord
		var kind, status string
		if err := rows.Scan(&r.FiscalYearNumber, &kind, &r.Name, &status, &r.Reason); err != nil {
			return nil, err
		}
		r.Kind, r.Status = domain.Kind(kind), domain.Status(status)
		out = append(out, r)
	}
	return out, rows.Err()
}

// IsStudent は、人の所属が学生かを返す（10-FR-80）。
func (s *Store) IsStudent(ctx context.Context, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM person WHERE id = $1 AND affiliation = 'student')`, personID).Scan(&ok)
	return ok, err
}

// IsMicrosoftStudent は、人が学生で、学校の Microsoft アカウントを連携しているかを返す（10-FR-73）。
// 連携の有無は Kosensai ID（accounts）が持ち、ログインと account.updated で person.microsoft_linked に写している。
func (s *Store) IsMicrosoftStudent(ctx context.Context, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM person p
WHERE p.id = $1 AND p.affiliation = 'student' AND p.microsoft_linked)`, personID).Scan(&ok)
	return ok, err
}

// MembershipRequests は参加の申請を、申請の古い順に返す（人の表示名とメールを添える）。
func (s *Store) MembershipRequests(ctx context.Context, participationID uuid.UUID) ([]app.MembershipRequest, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT r.id, r.participation_id, r.person_id, p.display_name, p.email, r.requested_at
FROM membership_request r JOIN person p ON p.id = r.person_id
WHERE r.participation_id = $1 ORDER BY r.requested_at, r.id`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.MembershipRequest
	for rows.Next() {
		var r app.MembershipRequest
		if err := rows.Scan(&r.ID, &r.ParticipationID, &r.PersonID, &r.DisplayName, &r.Email, &r.RequestedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TakeMembershipRequest は、この参加の申請を一つ取り出して消す。1つの文なので、二重には取れない。
func (s *Store) TakeMembershipRequest(ctx context.Context, participationID, requestID uuid.UUID) (app.MembershipRequest, error) {
	var r app.MembershipRequest
	err := s.q(ctx).QueryRow(ctx, `DELETE FROM membership_request WHERE id = $1 AND participation_id = $2
RETURNING id, participation_id, person_id, requested_at`, requestID, participationID).
		Scan(&r.ID, &r.ParticipationID, &r.PersonID, &r.RequestedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.MembershipRequest{}, domain.ErrNotFound
	}
	return r, err
}

// InTx は fn を一つのトランザクションで行う（tx.PgxRunner を使う）。
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// PersonIDByEmail は、メールアドレス（小文字で保存）で人を探す。なければ domain.ErrNotFound。
func (s *Store) PersonIDByEmail(ctx context.Context, email string) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT id FROM person WHERE email = lower($1)`, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.ErrNotFound
	}
	return id, err
}

// ParticipationRefsOf は団体の年度の参加の要約を返す（取込の照合）。
func (s *Store) ParticipationRefsOf(ctx context.Context, orgID, yearID uuid.UUID) ([]app.ParticipationRef, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, kind, name FROM participation WHERE organization_id = $1 AND fiscal_year_id = $2 ORDER BY name`, orgID, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.ParticipationRef
	for rows.Next() {
		var r app.ParticipationRef
		var kind string
		if err := rows.Scan(&r.ID, &kind, &r.Name); err != nil {
			return nil, err
		}
		r.Kind = domain.Kind(kind)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CreateImportJob は取込ジョブを待ち行列に入れる。
func (s *Store) CreateImportJob(ctx context.Context, j app.ImportJob) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO roster_import_job (id, organization_id, fiscal_year_id, requested_by, is_admin, csv, status, created_at)
VALUES ($1, $2, $3, $4, $5, $6, 'queued', $7)`,
		j.ID, j.OrganizationID, j.FiscalYearID, j.RequestedBy, j.IsAdmin, j.CSV, j.CreatedAt)
	return err
}

// ClaimImportJob は待っている取込を一件、実行中にして取り出す（同時に取り合っても一件ずつ）。
// 実行中のまま10分以上たったジョブ（サーバーの停止で止まったもの）も取り直す。書き込みは一つのトランザクションなので、途中で止まっても取り直しで二重にはならない。
func (s *Store) ClaimImportJob(ctx context.Context) (app.ImportJob, error) {
	var j app.ImportJob
	err := s.q(ctx).QueryRow(ctx, `UPDATE roster_import_job SET status = 'running', started_at = now()
WHERE id = (SELECT id FROM roster_import_job
  WHERE status = 'queued' OR (status = 'running' AND started_at < now() - interval '10 minutes')
  ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING id, organization_id, fiscal_year_id, requested_by, is_admin, csv, created_at`).
		Scan(&j.ID, &j.OrganizationID, &j.FiscalYearID, &j.RequestedBy, &j.IsAdmin, &j.CSV, &j.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ImportJob{}, domain.ErrNotFound
	}
	return j, err
}

// FinishImportJob は取込ジョブを終える。結果を書き、CSV の本文は消す（個人情報を残さない）。
func (s *Store) FinishImportJob(ctx context.Context, id uuid.UUID, status string, result []app.ImportPreviewRow, errMsg string) error {
	var raw *string
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil {
			return err
		}
		str := string(b)
		raw = &str
	}
	_, err := s.q(ctx).Exec(ctx, `UPDATE roster_import_job SET status = $2, result = $3::jsonb, error = $4, csv = '', finished_at = now() WHERE id = $1`,
		id, status, raw, errMsg)
	return err
}

// ImportJobByID は取込ジョブを一件返す。
func (s *Store) ImportJobByID(ctx context.Context, id uuid.UUID) (app.ImportJob, error) {
	var j app.ImportJob
	var raw *string
	err := s.q(ctx).QueryRow(ctx, `SELECT id, organization_id, fiscal_year_id, requested_by, is_admin, status, result::text, error, created_at
FROM roster_import_job WHERE id = $1`, id).
		Scan(&j.ID, &j.OrganizationID, &j.FiscalYearID, &j.RequestedBy, &j.IsAdmin, &j.Status, &raw, &j.Error, &j.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ImportJob{}, domain.ErrNotFound
	}
	if err != nil {
		return app.ImportJob{}, err
	}
	if raw != nil {
		if err := json.Unmarshal([]byte(*raw), &j.Result); err != nil {
			return app.ImportJob{}, err
		}
	}
	return j, nil
}

// FiscalYearDeadline は年度の応募の締切を返す（nil は締切なし）。年度がなければ domain.ErrNotFound。
func (s *Store) FiscalYearDeadline(ctx context.Context, id uuid.UUID) (*time.Time, error) {
	var dl *time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT application_deadline FROM fiscal_year WHERE id = $1`, id).Scan(&dl)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return dl, err
}

// SetFiscalYearDeadline は年度の応募の締切を書く。
func (s *Store) SetFiscalYearDeadline(ctx context.Context, id uuid.UUID, deadline *time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE fiscal_year SET application_deadline = $2 WHERE id = $1`, id, deadline)
	return err
}
