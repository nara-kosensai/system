// Package port は identity モジュールが他のモジュールに公開するもの（01-FR-02）。
// 型は POS（services/pos）と共通の libs/go/rp/principal が持つ。
package port

import "github.com/fumikun/hr/libs/go/rp/principal"

// 他のモジュール（KOS の RP など）が見分ける失敗
var (
	ErrNotFound    = principal.ErrNotFound
	ErrLoginFailed = principal.ErrLoginFailed
)

type (
	// Principal は要求を出した、ログイン済みの人。
	Principal = principal.Principal
	// StepUpChecker は、主体のセッションがステップアップの条件を満たすかを答える（authz が使う）。
	StepUpChecker = principal.StepUpChecker
	// Meta は要求の付帯情報（監査・セッションの表示用）。
	Meta = principal.Meta
	// RPLogin は Kosensai ID（OIDC）で認証された結果。
	RPLogin = principal.RPLogin
	// Impersonator は代理操作をしている管理者。
	Impersonator = principal.Impersonator
)

var (
	// WithPrincipal は ctx に主体を入れる。
	WithPrincipal = principal.WithPrincipal
	// PrincipalFrom は ctx の主体を返す。未ログインなら nil。
	PrincipalFrom = principal.PrincipalFrom
)
