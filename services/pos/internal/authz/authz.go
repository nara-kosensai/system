// Package authz は POS の操作の認可の方針（SPEC-09 の最小の形）。OpenAPI の x-authz の action をここで解釈する。
//
// ここで見るのは「ログイン中・管理者」の段だけ。店舗の担当・店長かどうかは pos モジュールが確かめる（SPEC-21 §6）。
package authz

// Require は操作に必要な主体。
type Require int

const (
	Authenticated Require = iota + 1
	Admin
)

// Rule は1つの操作の規則。
type Rule struct {
	Require Require
}

// Actions は操作の一覧。OpenAPI の x-authz.action はここにあるものだけを書ける（openapi-check が検査する）。
var Actions = map[string]Rule{
	"pos:read":      {Require: Authenticated},
	"pos:operate":   {Require: Authenticated},
	"pos:write":     {Require: Authenticated},
	"pos:committee": {Require: Admin},
}

// Subject は判定の対象の人。
type Subject struct{ IsAdmin bool }

// Decision は判定の結果。
type Decision int

const (
	// UnknownAction は宣言の誤り（許さない）
	UnknownAction Decision = iota
	Unauthenticated
	Forbidden
	Allow
)

// Decide は人（nil なら未ログイン）が操作をしてよいかを決める。知らない操作は拒否する（fail closed）。
func Decide(action string, s *Subject) Decision {
	r, ok := Actions[action]
	if !ok {
		return UnknownAction
	}
	if s == nil {
		return Unauthenticated
	}
	if r.Require == Admin && !s.IsAdmin {
		return Forbidden
	}
	return Allow
}
