// Package principal は要求を出したログイン済みの人（主体）と、RP のログインの受け渡しの型。KOS と POS が使う。
package principal

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/rp/session"
)

// 使う側（RP など）が見分ける失敗
var (
	ErrNotFound    = session.ErrNotFound
	ErrLoginFailed = session.ErrLoginFailed
)

// Principal は要求を出した、ログイン済みの人。
type Principal struct {
	PersonID   uuid.UUID
	SessionID  uuid.UUID
	LegacyID   *int32 // 旧 users.id（シフトなどの旧来の表が使う）
	Email      string
	Name       string
	IsAdmin    bool
	AdminSince *time.Time
	AAL        string
	AMR        []string
	// Impersonator は代理操作の元の管理者（nil なら本人の操作）。PersonID などは代理される人のもの
	Impersonator *Impersonator
}

// Impersonator は代理操作をしている管理者。
type Impersonator struct {
	PersonID uuid.UUID
	Name     string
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
	StepUpSatisfied(ctx context.Context, p *Principal, maxAge time.Duration, factors []string) (bool, error)
}

// Meta は要求の付帯情報（監査・セッションの表示用）。identity の app と、KOS の RP（auth）が使う。
type Meta struct {
	IP        string
	UserAgent string
	RequestID string
}

// RPLogin は Kosensai ID（OIDC）で認証された結果（ID トークンの値）。KOS の RP のセッションに入れる。
type RPLogin struct {
	SID     string   // Kosensai ID のセッションの sid（クライアントごと）
	ACR     string   // aal1 / aal2
	AMR     []string // RFC 8176
	IDToken string   // RP 起点のログアウトの id_token_hint
	// Federations は連携している外部のアカウントの提供元（kosensai:federations。例 ["microsoft"]）。ID は持たない
	Federations []string
}
