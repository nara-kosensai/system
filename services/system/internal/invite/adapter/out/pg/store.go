// Package pg は招待コードの永続化（invite_link・invite_link_use）と、登録の人の作成。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/invite/app"
	"github.com/fumikun/hr/services/system/internal/invite/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

const linkSelect = `SELECT l.id, l.label, l.affiliation, l.participation_id, COALESCE(l.role, ''), l.created_by, l.created_at,
  l.expires_at, l.max_uses, l.uses, l.revoked_at, l.revoked_by, COALESCE(p.name, ''), COALESCE(o.name, ''),
  COALESCE(l.license_group, ''), COALESCE(l.license_title, ''), l.code_sealed
FROM invite_link l
LEFT JOIN participation p ON p.id = l.participation_id
LEFT JOIN organization o ON o.id = p.organization_id`

func scanView(row interface{ Scan(...any) error }) (app.View, error) {
	var v app.View
	err := row.Scan(&v.ID, &v.Label, &v.Affiliation, &v.ParticipationID, &v.Role, &v.CreatedBy, &v.CreatedAt,
		&v.ExpiresAt, &v.MaxUses, &v.Uses, &v.RevokedAt, &v.RevokedBy, &v.ParticipationName, &v.OrganizationName,
		&v.LicenseGroup, &v.LicenseTitle, &v.CodeSealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, domain.ErrNotFound
	}
	return v, err
}

// Insert はリンクを書く。参加が無い・範囲の外なら ErrInvalid（外部キーと検査の違反）。
func (s *Store) Insert(ctx context.Context, l app.Link, hash []byte) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO invite_link (id, token_hash, label, affiliation, participation_id, role, created_by, created_at, expires_at, max_uses,
  license_group, license_title, code_sealed)
VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $9, $10, NULLIF($11, ''), NULLIF($12, ''), $13)`,
		l.ID, hash, l.Label, l.Affiliation, l.ParticipationID, l.Role, l.CreatedBy, l.CreatedAt, l.ExpiresAt, l.MaxUses,
		l.LicenseGroup, l.LicenseTitle, l.CodeSealed)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23514" || pg.Code == "22P02") {
		return domain.ErrInvalid
	}
	return err
}

// ByID は id のリンク（登録した人は含まない）。無ければ ErrNotFound。
func (s *Store) ByID(ctx context.Context, id uuid.UUID) (app.View, error) {
	return scanView(s.q(ctx).QueryRow(ctx, linkSelect+` WHERE l.id = $1`, id))
}

// ByTokenHash はコードのハッシュから引く。無ければ ErrNotFound。
func (s *Store) ByTokenHash(ctx context.Context, h []byte) (app.View, error) {
	return scanView(s.q(ctx).QueryRow(ctx, linkSelect+` WHERE l.token_hash = $1`, h))
}

// List はリンクの一覧（新しい順に200件まで）。登録した人（名前と時刻）を付ける。
func (s *Store) List(ctx context.Context, participations []uuid.UUID, all bool) ([]app.View, error) {
	q := linkSelect
	var args []any
	if !all {
		ids := make([]string, 0, len(participations))
		for _, p := range participations {
			ids = append(ids, p.String())
		}
		q += ` WHERE l.participation_id = ANY($1::uuid[])`
		args = append(args, ids)
	}
	q += ` ORDER BY l.created_at DESC, l.id LIMIT 200`
	rows, err := s.q(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.View
	ids := []string{}
	for rows.Next() {
		v, err := scanView(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		ids = append(ids, v.ID.String())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	uses, err := s.q(ctx).Query(ctx, `SELECT u.link_id, u.person_id, p.display_name, u.used_at
FROM invite_link_use u JOIN person p ON p.id = u.person_id
WHERE u.link_id = ANY($1::uuid[]) ORDER BY u.used_at`, ids)
	if err != nil {
		return nil, err
	}
	defer uses.Close()
	byLink := map[uuid.UUID][]app.Use{}
	for uses.Next() {
		var link uuid.UUID
		var u app.Use
		if err := uses.Scan(&link, &u.PersonID, &u.DisplayName, &u.UsedAt); err != nil {
			return nil, err
		}
		byLink[link] = append(byLink[link], u)
	}
	if err := uses.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Users = byLink[out[i].ID]
	}
	return out, nil
}

// Revoke は取り消しの印を付ける（まだ取り消していないものだけ）。
func (s *Store) Revoke(ctx context.Context, id, by uuid.UUID, now time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE invite_link SET revoked_at = $2, revoked_by = $3, code_sealed = NULL WHERE id = $1 AND revoked_at IS NULL`, id, now, by)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// Consume は使用を一回数える。期限・取り消し・上限を、同じ文で確かめる（同時の登録でも上限を超えない）。
func (s *Store) Consume(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE invite_link SET uses = uses + 1
WHERE id = $1 AND revoked_at IS NULL AND expires_at > $2 AND (max_uses IS NULL OR uses < max_uses)`, id, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RecordUse は、誰が・いつ登録したかを残す。
func (s *Store) RecordUse(ctx context.Context, link, person uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO invite_link_use (link_id, person_id, used_at) VALUES ($1, $2, $3)`, link, person, now)
	return err
}

// PersonExists は KOS に、その id の人があるか。
func (s *Store) PersonExists(ctx context.Context, person uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM person WHERE id = $1)`, person).Scan(&ok)
	return ok, err
}

// CreatePerson は登録の人を作る（有効。Kosensai ID の id を使う）。メールが別の id の人にあれば ErrEmailTaken。
// 人の表は identity が持つが、登録の人の作成は招待のリンクの登録と同じ取引の中で行う（ここだけで書く）。
func (s *Store) CreatePerson(ctx context.Context, id uuid.UUID, email, displayName, affiliation string, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation, status, activated_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, 'active', $5, $5, $5)`, id, email, displayName, affiliation, now)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return domain.ErrEmailTaken
	}
	return err
}

// RegisterPerson は、招待なしで登録した人を作る。学生・教員は affiliation_of（メールのドメイン）で決める。
func (s *Store) RegisterPerson(ctx context.Context, id uuid.UUID, email, displayName string, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation, status, activated_at, created_at, updated_at)
VALUES ($1, $2, $3, affiliation_of($2), 'active', $4, $4, $4)`, id, email, displayName, now)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return domain.ErrEmailTaken
	}
	return err
}

// UsedBy は、その人がそのリンクをもう使ったか。
func (s *Store) UsedBy(ctx context.Context, link, person uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM invite_link_use WHERE link_id = $1 AND person_id = $2)`, link, person).Scan(&ok)
	return ok, err
}

// SetAffiliation は、所属の種類をリンクの値にする。教員と、学籍番号のある学生は変えない。
func (s *Store) SetAffiliation(ctx context.Context, person uuid.UUID, affiliation string, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE person SET affiliation = $2, updated_at = $3
WHERE id = $1 AND affiliation <> $2 AND affiliation <> 'teacher' AND student_no IS NULL`, person, affiliation, now)
	return err
}

// RepresentedParticipations は、その人が代表者の参加の id。
func (s *Store) RepresentedParticipations(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT DISTINCT participation_id FROM membership WHERE person_id = $1 AND role = 'representative'`, person)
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

// Targets はリンクを作れる参加（組織の名前つき。上限は500件）。all でなければ participations だけ。
func (s *Store) Targets(ctx context.Context, participations []uuid.UUID, all bool) ([]app.Target, error) {
	q := `SELECT p.id, p.name, o.name, p.kind FROM participation p JOIN organization o ON o.id = p.organization_id`
	var args []any
	if !all {
		ids := make([]string, 0, len(participations))
		for _, p := range participations {
			ids = append(ids, p.String())
		}
		if len(ids) == 0 {
			return nil, nil
		}
		q += ` WHERE p.id = ANY($1::uuid[])`
		args = append(args, ids)
	}
	q += ` ORDER BY o.name, p.name, p.id LIMIT 500`
	rows, err := s.q(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Target
	for rows.Next() {
		var t app.Target
		if err := rows.Scan(&t.ParticipationID, &t.ParticipationName, &t.OrganizationName, &t.Kind); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
