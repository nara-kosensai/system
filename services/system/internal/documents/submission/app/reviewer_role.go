package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// ReviewerRole は審査の担当（年度をまたいで共通。11-FR-11）。Key は固定（決まったものと、作った順の uuid）、Name は自由。
type ReviewerRole struct {
	Key       string
	Name      string
	Builtin   bool // 決まった担当（担当教員・主事・主事補）。名前を変える・消すことはできない
	InUse     bool // どれかの審査プロセスで使っている（消せない）
	CreatedAt time.Time
}

// Assignable は年度の役割表で人を割り当てられるかを返す（担当教員は参加ごとに決めるので false）。
func (r ReviewerRole) Assignable() bool {
	return r.Key != domain.RoleSupervisingTeacher
}

// ReviewerRoleStore は審査の担当の保存先。
type ReviewerRoleStore interface {
	// ReviewerRoles は担当を、決まったものが先、あとは作った順・名前の順に返す
	ReviewerRoles(ctx context.Context) ([]ReviewerRole, error)
	// ReviewerRole は担当を一つ返す。なければ domain.ErrNotFound
	ReviewerRole(ctx context.Context, key string) (ReviewerRole, error)
	// AddReviewerRole は担当を一つ足す。名前が重複すれば domain.ErrReviewerRoleNameTaken
	AddReviewerRole(ctx context.Context, r ReviewerRole) error
	// RenameReviewerRole は名前を変える。重複すれば domain.ErrReviewerRoleNameTaken、なければ domain.ErrNotFound
	RenameReviewerRole(ctx context.Context, key, name string) error
	// DeleteReviewerRole は担当を消す（割り当ても消える）。段で使っていれば domain.ErrReviewerRoleInUse、なければ domain.ErrNotFound
	DeleteReviewerRole(ctx context.Context, key string) error
}

// ReviewerRoles は審査の担当の一覧を返す（管理者）。
func (s *Service) ReviewerRoles(ctx context.Context) ([]ReviewerRole, error) {
	return s.RoleStore.ReviewerRoles(ctx)
}

// CreateReviewerRole は審査の担当を作る（管理者）。名前は前後の空白を除いて 1〜50 字。
func (s *Service) CreateReviewerRole(ctx context.Context, name string) (ReviewerRole, error) {
	name, err := domain.CheckReviewerRoleName(name)
	if err != nil {
		return ReviewerRole{}, err
	}
	r := ReviewerRole{Key: uuid.NewString(), Name: name, CreatedAt: s.Now()}
	if err := s.RoleStore.AddReviewerRole(ctx, r); err != nil {
		return ReviewerRole{}, err
	}
	return s.RoleStore.ReviewerRole(ctx, r.Key)
}

// RenameReviewerRole は審査の担当の名前を変える（決まったものは変えられない）。
func (s *Service) RenameReviewerRole(ctx context.Context, key, name string) (ReviewerRole, error) {
	name, err := domain.CheckReviewerRoleName(name)
	if err != nil {
		return ReviewerRole{}, err
	}
	cur, err := s.RoleStore.ReviewerRole(ctx, key)
	if err != nil {
		return ReviewerRole{}, err
	}
	if cur.Builtin {
		return ReviewerRole{}, domain.ErrReviewerRoleBuiltin
	}
	if err := s.RoleStore.RenameReviewerRole(ctx, key, name); err != nil {
		return ReviewerRole{}, err
	}
	return s.RoleStore.ReviewerRole(ctx, key)
}

// DeleteReviewerRole は審査の担当を消す（決まったものと、段で使っているものは消せない）。
func (s *Service) DeleteReviewerRole(ctx context.Context, key string) error {
	cur, err := s.RoleStore.ReviewerRole(ctx, key)
	if err != nil {
		return err
	}
	if cur.Builtin {
		return domain.ErrReviewerRoleBuiltin
	}
	return s.RoleStore.DeleteReviewerRole(ctx, key)
}
