package pg

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

var _ app.ReviewerRoleStore = (*Store)(nil)

// roleColumns は担当を読む列（InUse は段で使っているか）。
const roleColumns = `r.key, r.name, r.builtin, r.created_at, EXISTS (SELECT 1 FROM review_stage st WHERE st.role = r.key)`

// ReviewerRoles は担当を、決まったものが先、あとは作った順・名前の順に返す。
func (s *Store) ReviewerRoles(ctx context.Context) ([]app.ReviewerRole, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+roleColumns+` FROM reviewer_role r ORDER BY r.builtin DESC, r.created_at, r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ReviewerRole{}
	for rows.Next() {
		var r app.ReviewerRole
		if err := rows.Scan(&r.Key, &r.Name, &r.Builtin, &r.CreatedAt, &r.InUse); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReviewerRole は担当を一つ返す。
func (s *Store) ReviewerRole(ctx context.Context, key string) (app.ReviewerRole, error) {
	var r app.ReviewerRole
	err := s.q(ctx).QueryRow(ctx, `SELECT `+roleColumns+` FROM reviewer_role r WHERE r.key = $1`, key).
		Scan(&r.Key, &r.Name, &r.Builtin, &r.CreatedAt, &r.InUse)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ReviewerRole{}, domain.ErrNotFound
	}
	return r, err
}

// AddReviewerRole は担当を一つ足す。名前の重複は domain.ErrReviewerRoleNameTaken。
func (s *Store) AddReviewerRole(ctx context.Context, r app.ReviewerRole) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO reviewer_role (key, name, builtin, created_at) VALUES ($1, $2, false, $3)`, r.Key, r.Name, r.CreatedAt)
	return nameTaken(err)
}

// RenameReviewerRole は名前を変える。なければ domain.ErrNotFound、重複は domain.ErrReviewerRoleNameTaken。
func (s *Store) RenameReviewerRole(ctx context.Context, key, name string) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE reviewer_role SET name = $2 WHERE key = $1`, key, name)
	if err := nameTaken(err); err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteReviewerRole は担当を消す。段で使っていれば（外部キーの違反）domain.ErrReviewerRoleInUse。
// 先に数えるだけに頼らず、消すときの外部キーの違反で判る。割り当ては外部キーの連鎖で消える。
func (s *Store) DeleteReviewerRole(ctx context.Context, key string) error {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM reviewer_role WHERE key = $1`, key)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return domain.ErrReviewerRoleInUse
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

// nameTaken は一意の制約の違反（名前の重複）を、担当の名前の重複のエラーにする。
func nameTaken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return domain.ErrReviewerRoleNameTaken
	}
	return err
}
