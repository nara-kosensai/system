// Package port は identity モジュールが他のモジュールに公開するもの（01-FR-02）。
package port

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Principal は要求を出した、ログイン済みの人。
type Principal struct {
	PersonID   uuid.UUID
	SessionID  uuid.UUID
	Email      string
	Name       string
	IsAdmin    bool
	AdminSince *time.Time
	// SignupInvite は、このログインが登録チケット（KOS の招待の id）で行われたときの値
	SignupInvite string
	AAL          string
	AMR          []string
}

type principalKey struct{}

// WithPrincipal は ctx に主体を入れる。
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom は ctx の主体を返す。未ログインなら nil。
func PrincipalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}

// StepUpChecker は、主体のセッションがステップアップの条件を満たすかを答える（authz が使う）。
type StepUpChecker interface {
	StepUpSatisfied(ctx context.Context, p *Principal, maxAge time.Duration, factors []string, passkeyAbsentOnly bool) (bool, error)
}
