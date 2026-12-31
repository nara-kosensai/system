// Package authz は関係に基づく認可（SPEC-09 ReBAC）の方針を持つ。データベースを使わない純粋な Go。
//
// 関係（Relations）は、人と資源の組から導かれる（導く処理は adapter/out/pg が行う）。
// 方針（Policies）は操作ごとに、どの関係があれば許すかを表す。
package authz

import (
	"errors"
	"slices"

	"github.com/google/uuid"
)

// Rel は人と資源の関係（SPEC-09 §3）。
type Rel string

const (
	RelAdmin         Rel = "admin"          // 管理者
	RelStaff         Rel = "staff"          // 当年度のスタッフ
	RelOwnerDept     Rel = "owner_dept"     // 参加の所管部門のスタッフ
	RelOrgRep        Rel = "org_rep"        // 参加の代表者
	RelOrgMember     Rel = "org_member"     // 参加の所属の人
	RelAdvisor       Rel = "advisor"        // 参加の担当教員
	RelSchoolOfficer Rel = "school_officer" // 学生主事・主事補
)

// Relations は一人の主体と一つの資源の関係の集まり。
type Relations map[Rel]bool

// Kind は資源の種類（SPEC-09 §3）。方針がどの種類の資源に使えるかを Policy.Kinds に書く。
type Kind string

const (
	KindParticipation Kind = "participation" // 参加
)

// Resource は関係を引く対象（種類と ID）。
type Resource struct {
	Kind Kind
	ID   uuid.UUID
}

// Rule は一つの許し方。AnyOf のどれかを満たし、NoneOf のどれも満たさないとき許す。
type Rule struct {
	AnyOf  []Rel
	NoneOf []Rel
}

// Policy は操作の方針。どれか一つの Rule を満たせば許す。
// Hide が真なら、拒否は資源の存在を隠す 404（ErrNotFound）、偽なら 403（ErrForbidden）になる（09-FR-06）。
type Policy struct {
	// Kinds は方針を使える資源の種類。x-authz の kind が省ければ先頭を使う
	Kinds []Kind
	Rules []Rule
	Hide  bool
}

// ErrForbidden は、関係が足りずに拒んだこと（403）。
var ErrForbidden = errors.New("authz: forbidden")

// ErrScope は、アクセストークンのスコープが足りずに拒んだこと（403）。
var ErrScope = errors.New("authz: insufficient scope")

// ErrNotFound は、資源の存在を隠して拒んだこと（404）。
var ErrNotFound = errors.New("authz: not found")

// Policies は関係に基づく操作の方針（SPEC-09 §4-2）。OpenAPI の x-authz.action はここにあるものを書ける。
var Policies = map[string]Policy{
	// 参加を見られるのは、管理者・スタッフ・所属の人・担当教員・学生主事。ほかの人には存在を隠す
	"participation:read": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelAdmin, RelStaff, RelOrgMember, RelAdvisor, RelSchoolOfficer}}},
		Hide:  true,
	},
	// 参加の構成員の名簿（氏名・メール・役割）を見るのは、管理者・所管部門・代表者・担当教員・学生主事（10-FR-76）。
	// 一般の構成員は見られない（403。参加を見られない人には 403 も同じ）
	"membership:read": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelAdmin, RelOwnerDept, RelOrgRep, RelAdvisor, RelSchoolOfficer}}},
	},
	// 参加の項目を変えるのは、管理者と所管部門のスタッフ
	"participation:update": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelAdmin, RelOwnerDept}}},
	},
	// 追加項目に答えるのは、管理者・所管部門・代表者（10-FR-21）。委員会だけが書ける項目はサービスで守る
	"participation:answer": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelAdmin, RelOwnerDept, RelOrgRep}}},
	},
	// 資料を団体として確認したと記録するのは、代表者だけ（25-FR-05）。管理者も代わりにはできない
	"material:confirm": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelOrgRep}}},
	},
	// 参加の状態を変えるのは、管理者と所管部門のスタッフ
	"participation:transition": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelAdmin, RelOwnerDept}}},
	},
	// 所属を管理するのは、管理者・所管部門・代表者
	"membership:manage": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelAdmin, RelOwnerDept, RelOrgRep}}},
	},
	// 担当教員を管理するのは、管理者と所管部門
	"advisor:manage": {
		Kinds: []Kind{KindParticipation},
		Rules: []Rule{{AnyOf: []Rel{RelAdmin, RelOwnerDept}}},
	},
}

// AllowsKind は、方針が資源の種類に使えるかを返す。
func AllowsKind(action string, k Kind) bool {
	p, ok := Policies[action]
	return ok && slices.Contains(p.Kinds, k)
}

// Check は、関係に照らして操作を許すかを決める。許すなら nil。
// 未知の操作は拒む（閉じた側に倒す）。
func Check(action string, rels Relations) error {
	p, ok := Policies[action]
	if !ok {
		return ErrForbidden
	}
	for _, r := range p.Rules {
		if allowed(r, rels) {
			return nil
		}
	}
	if p.Hide {
		return ErrNotFound
	}
	return ErrForbidden
}

// allowed は一つの Rule を満たすかを返す。
func allowed(r Rule, rels Relations) bool {
	hit := false
	for _, a := range r.AnyOf {
		if rels[a] {
			hit = true
			break
		}
	}
	if !hit {
		return false
	}
	for _, n := range r.NoneOf {
		if rels[n] {
			return false
		}
	}
	return true
}

// CheckToken は、OIDC のアクセストークンで来た要求を判定する（SPEC-09 09-FR-08）。
// トークンのスコープ（need）と、操作の方針（Check）の両方を満たすときだけ許す。どちらかが欠ければ拒む（閉じた側に倒す）。
// need が空、または未知の操作なら拒む。
// TODO(09-FR-08): この API はまだ bearer トークンを受けない（セッションの Cookie だけ）。受けるようにしたら、AuthzMiddleware から呼ぶ。
func CheckToken(action, need string, tokenScopes []string, rels Relations) error {
	if need == "" || !slices.Contains(tokenScopes, need) {
		return ErrScope
	}
	return Check(action, rels)
}
