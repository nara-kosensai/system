// Package port は認可の方針（SPEC-09 の最小の形）。OpenAPI の x-authz の action をここで解釈する。
//
// Kosensai ID はKOS の関係（部門・参加・担当）を持たない。いまは「ログイン中・管理者」の段だけを持つ。
// KOS の細かい認可は KOS の側で決める（ID トークンには役割を入れない。KOSENSAI_ID_PLAN.md §4）。
package port

import (
	"context"
	"slices"
)

// Require は操作に必要な主体。
type Require int

const (
	Authenticated Require = iota + 1
	Admin
	// Service はサービスどうしの呼び出し（内部 API。検査を通った token の主体）。Rule.Scope の権限が要る（09-FR-08）
	Service
)

// Rule は1つの操作の規則。
type Rule struct {
	Require Require
	// Scope は Service の操作に要るスコープ（token の scope に入っていること）
	Scope string
}

// ServicePrincipal は、検査を通った内部 API の呼び出し元（token の sub と scope）。
type ServicePrincipal struct {
	ClientID string
	Scopes   []string
}

type serviceKey struct{}

// WithService は ctx にサービスの主体を入れる（内部 API の bearer の検査の後に入れる）。
func WithService(ctx context.Context, sp *ServicePrincipal) context.Context {
	return context.WithValue(ctx, serviceKey{}, sp)
}

// ServiceFrom は ctx のサービスの主体。なければ nil。
func ServiceFrom(ctx context.Context) *ServicePrincipal {
	sp, _ := ctx.Value(serviceKey{}).(*ServicePrincipal)
	return sp
}

// Actions は操作の一覧。OpenAPI の x-authz.action はここにあるものだけを書ける（openapi-check が検査する）。
var Actions = map[string]Rule{
	"me:read":              {Require: Authenticated},
	"me:credentials:write": {Require: Authenticated},
	"me:sessions:write":    {Require: Authenticated},
	"session:logout":       {Require: Authenticated},
	"session:step-up":      {Require: Authenticated},
	// 人の管理（停止・再開・セッションの失効・回復・認証アプリの解除・休眠）。申請と承認は別の管理者（二者承認）
	"accounts:admin": {Require: Admin},
	// 招待（登録・回復）の作成・一覧・取り消し
	"invitations:admin": {Require: Admin},
	// 連携しているアプリ（自分の同意の一覧と取り消し）
	"me:consents:read":  {Require: Authenticated},
	"me:consents:write": {Require: Authenticated},
	// OIDC の同意の画面（自分の認可要求への答え）
	"oidc:consent": {Require: Authenticated},
	// OIDC のクライアントと署名鍵の管理（作成・変更・削除・緊急の更新は二者承認）
	"oidc:admin": {Require: Admin},
	// SAML の SP と署名鍵の管理（登録・変更・鍵の更新は二者承認）
	"saml:admin": {Require: Admin},
	// SAML の選択画面（自分の保留の要求への答え）
	"saml:self": {Require: Authenticated},
	// Buddycom の利用の許可の同期（KOS のサービスの token。accounts:buddycom.sync）
	"buddycom:sync": {Require: Service, Scope: "accounts:buddycom.sync"},
	// Buddycom のログインの記録の読み出し（KOS のサービスの token。accounts:buddycom.read）
	"buddycom:read": {Require: Service, Scope: "accounts:buddycom.read"},
	// KOS（サービス）からの人の作成・更新・登録の招待・停止・再開（accounts:account.provision）
	"account:provision": {Require: Service, Scope: "accounts:account.provision"},
}

// Subject は判定に要る、ログイン中の人（またはサービス）の情報。
type Subject struct {
	IsAdmin bool
	// IsService は、検査を通ったサービスの token か。Scopes はその token のスコープ
	IsService bool
	Scopes    []string
}

// Decision は判定の結果。
type Decision int

const (
	Allow Decision = iota
	Unauthenticated
	Forbidden
	UnknownAction
)

// Decide は操作を許すかを決める。s が nil ならログインしていない。
func Decide(action string, s *Subject) Decision {
	r, ok := Actions[action]
	if !ok {
		return UnknownAction // 宣言の誤りは拒否する（fail closed）
	}
	if r.Require == Service {
		// サービスの操作は人の方針とは別に、token の種類とスコープで決める（人の token では届かない）
		switch {
		case s == nil:
			return Unauthenticated
		case !s.IsService || !slices.Contains(s.Scopes, r.Scope):
			return Forbidden
		}
		return Allow
	}
	if s == nil {
		return Unauthenticated
	}
	if r.Require == Admin && !s.IsAdmin {
		return Forbidden
	}
	return Allow
}
