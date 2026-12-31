// Package app は執行部・放送部の所属（licensegroup）の読み取りと、招待の登録での所属の追加。
// 所属の付け外しは、ユーザーの作成・更新（shift）が同じ tx で行う。
package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/licensegroup/domain"
)

// Membership は人の今の所属。Committee は高実（今の年度のスタッフの所属）、Roster は組ごとの役職。
type Membership struct {
	Committee bool
	Roster    map[string]string
}

// Store は永続化の口（adapter/out/pg が満たす）。
type Store interface {
	Membership(ctx context.Context, person uuid.UUID) (Membership, error)
	// EnsureUser は人に利用者（users）の行がなければ作る（招待で所属を足すとき。KOS にログインできるようにする）
	EnsureUser(ctx context.Context, person uuid.UUID) error
	// UpsertMember は名簿に人を足す（同じ人なら役職を変える）
	UpsertMember(ctx context.Context, group string, person uuid.UUID, title string, now time.Time) error
}

// Service は所属のユースケース。
type Service struct {
	Store Store
}

// Groups は人の今の所属（組の code。高実・執行部・放送部の順）。
func (s *Service) Groups(ctx context.Context, person uuid.UUID) ([]string, error) {
	mem, err := s.Store.Membership(ctx, person)
	if err != nil {
		return nil, err
	}
	var out []string
	if mem.Committee {
		out = append(out, domain.CodeCommittee)
	}
	for _, g := range domain.RosterCodes {
		if _, ok := mem.Roster[g]; ok {
			out = append(out, g)
		}
	}
	return out, nil
}

// AddFromInvite は招待のリンクの登録で、人を組の名簿に足す（登録の tx の中で呼ぶ。リンクの権限は招待が決める）。
// 人に利用者の行がなければ作る（所属のある人は KOS にログインできるように）。
func (s *Service) AddFromInvite(ctx context.Context, group string, person uuid.UUID, title string, now time.Time) error {
	if !domain.ValidRosterCode(group) {
		return domain.ErrInvalid
	}
	t, err := domain.NormalizeTitle(title)
	if err != nil {
		return err
	}
	if err := s.Store.EnsureUser(ctx, person); err != nil {
		return err
	}
	return s.Store.UpsertMember(ctx, group, person, t, now)
}
