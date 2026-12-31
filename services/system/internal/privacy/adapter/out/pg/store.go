// Package pg は本人のデータを集める PostgreSQL 実装（SPEC-19 19-FR-64）。読むだけで、書かない。
package pg

import (
	"context"
	"encoding/json"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/privacy/app"
)

// Store は app.Store の PostgreSQL 実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// Person は本人の基本情報を返す。
func (s *Store) Person(ctx context.Context, personID string) (app.Person, error) {
	var p app.Person
	err := s.q(ctx).QueryRow(ctx, `SELECT email, display_name, affiliation, status FROM person WHERE id = $1`, personID).
		Scan(&p.Email, &p.DisplayName, &p.Affiliation, &p.Status)
	return p, err
}

// Terms は本人の年度ごとの情報を、年度の順に返す。
func (s *Store) Terms(ctx context.Context, personID string) ([]app.Term, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT fy.name, pt.grade, pt.class_name, pt.department
FROM person_term pt JOIN fiscal_year fy ON fy.id = pt.fiscal_year_id
WHERE pt.person_id = $1 ORDER BY fy.number`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Term{}
	for rows.Next() {
		var t app.Term
		var grade *int16
		if err := rows.Scan(&t.FiscalYear, &grade, &t.ClassName, &t.Department); err != nil {
			return nil, err
		}
		if grade != nil {
			g := int(*grade)
			t.Grade = &g
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Memberships は本人の参加・団体・役割を返す。
func (s *Store) Memberships(ctx context.Context, personID string) ([]app.Membership, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.name, o.name, m.role
FROM membership m JOIN participation p ON p.id = m.participation_id JOIN organization o ON o.id = p.organization_id
WHERE m.person_id = $1 ORDER BY p.name`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Membership{}
	for rows.Next() {
		var m app.Membership
		if err := rows.Scan(&m.Participation, &m.Organization, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Submissions は本人が回答者の提出、または本人が改訂を出した提出を返す。改訂は本人が出したものだけを入れる。
// 本人が所属を抜けた参加の改訂も、本人のものとして出すので、読みは RLS を迂回する。
// 条件はすべて本人（person_id・submitted_by）に絞っていて、ほかの人の行は返らない。
func (s *Store) Submissions(ctx context.Context, personID string) ([]app.Submission, error) {
	var out []app.Submission
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.submissions(ctx, personID)
		return err
	})
	return out, err
}

func (s *Store) submissions(ctx context.Context, personID string) ([]app.Submission, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT s.id::text, r.name, s.status, s.submitted_at
FROM submission s JOIN requirement r ON r.id = s.requirement_id
WHERE s.respondent_person_id = $1
   OR EXISTS (SELECT 1 FROM revision rv WHERE rv.submission_id = s.id AND rv.submitted_by = $1)
ORDER BY r.name`, personID)
	if err != nil {
		return nil, err
	}
	type head struct {
		id  string
		sub app.Submission
	}
	var heads []head
	for rows.Next() {
		var h head
		if err := rows.Scan(&h.id, &h.sub.Requirement, &h.sub.Status, &h.sub.SubmittedAt); err != nil {
			rows.Close()
			return nil, err
		}
		h.sub.Revisions = []app.Revision{}
		heads = append(heads, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []app.Submission{}
	for _, h := range heads {
		revs, err := s.revisions(ctx, h.id, personID)
		if err != nil {
			return nil, err
		}
		h.sub.Revisions = revs
		out = append(out, h.sub)
	}
	return out, nil
}

// revisions は、提出のうち本人が出した改訂と、その添付の名前と大きさを返す。
func (s *Store) revisions(ctx context.Context, submissionID, personID string) ([]app.Revision, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT number, submitted_at, data, file_ids
FROM revision WHERE submission_id = $1::uuid AND submitted_by = $2 ORDER BY number`, submissionID, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Revision{}
	for rows.Next() {
		var rv app.Revision
		var data []byte
		var fileIDs []byte
		if err := rows.Scan(&rv.Number, &rv.SubmittedAt, &data, &fileIDs); err != nil {
			return nil, err
		}
		rv.Data = json.RawMessage(data)
		var ids []string
		if err := json.Unmarshal(fileIDs, &ids); err != nil {
			return nil, err
		}
		rv.Files, err = s.files(ctx, ids)
		if err != nil {
			return nil, err
		}
		out = append(out, rv)
	}
	return out, rows.Err()
}

// files は添付の名前と大きさを返す。中身は読まない。
func (s *Store) files(ctx context.Context, ids []string) ([]app.FileInfo, error) {
	out := []app.FileInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT name, size FROM file_object WHERE id::text = ANY($1) ORDER BY name`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f app.FileInfo
		if err := rows.Scan(&f.Name, &f.Size); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
