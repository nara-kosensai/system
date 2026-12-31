// Package domain は人・団体・参加の台帳（SPEC-10）の規則を持つ。
package domain

import (
	"errors"
	"fmt"
	"slices"
)

// Status は参加の状態（SPEC-10 §3-4）。
type Status string

const (
	Applied   Status = "applied"   // 応募中
	Reviewing Status = "reviewing" // 審査中
	Rejected  Status = "rejected"  // 不採択
	Confirmed Status = "confirmed" // 確定
	Preparing Status = "preparing" // 準備中
	Ready     Status = "ready"     // 出展可
	Suspended Status = "suspended" // 停止
	Ended     Status = "ended"     // 終了
	Settled   Status = "settled"   // 精算済
)

// Kind は参加の種類。
type Kind string

const (
	KindExhibit Kind = "exhibit" // 展示
	KindShop    Kind = "shop"    // 模擬店
	KindStage   Kind = "stage"   // 企画（ステージの出演など）
)

// Role は所属の役割（SPEC-10 §3-5）。
type Role string

const (
	RoleRepresentative    Role = "representative"     // 代表者
	RoleCook              Role = "cook"               // 調理従事者
	RoleSeller            Role = "seller"             // 販売従事者
	RoleIngredientManager Role = "ingredient_manager" // 食材管理者
	RolePerformer         Role = "performer"          // 出演者
	RoleMember            Role = "member"             // 構成員（その他）
)

var (
	// ErrNotFound は見つからないとき。
	ErrNotFound = errors.New("directory: not found")
	// ErrInvalidTransition は、その状態から許されない遷移のとき（10-FR-30）。
	ErrInvalidTransition = errors.New("directory: cannot change from this status")
	// ErrForbidden は、その操作を見る権限がないとき（10-FR-76）。
	ErrForbidden = errors.New("directory: not allowed")
	// ErrDeadlinePassed は、応募の締切を過ぎているとき（10-FR-33）。
	ErrDeadlinePassed = errors.New("directory: the application deadline has passed")
	// ErrReasonRequired は、不採択・停止に理由がないとき（10-FR-32）。
	ErrReasonRequired = errors.New("directory: a reason is required")
	// ErrDocumentsPending は、承認されていない必要書類があるのに出展可にしようとしたとき（10-FR-31）。
	ErrDocumentsPending = errors.New("participation: required documents are not approved yet")
	// ErrConflict は、読んだあとに別の人が参加を変えていたとき（版が合わない。10-FR-21）。
	ErrConflict = errors.New("directory: the participation was changed by someone else")
	// ErrInvalidInput は、項目の値が規則に合わないとき（空の名称・種類に合わない顧客コードなど）。
	ErrInvalidInput = errors.New("directory: invalid input")
	// ErrInvalidSchema は、追加項目の定義が JSON Schema として正しくないとき（10-FR-21）。
	ErrInvalidSchema = errors.New("directory: the extra schema is not a valid JSON Schema")
)

// transitions は許される遷移（SPEC-10 §3-4 の図）。
var transitions = map[Status][]Status{
	Applied:   {Reviewing},
	Reviewing: {Confirmed, Rejected},
	Confirmed: {Preparing, Suspended},
	Preparing: {Ready, Suspended},
	Ready:     {Ended, Preparing, Suspended}, // 出展可 → 準備中（差し戻し・人員の欠け）
	Suspended: {},
	Ended:     {Settled},
	Rejected:  {},
	Settled:   {},
}

// needsReason は、理由を必須にする遷移の行き先（10-FR-32）。
var needsReason = map[Status]bool{Rejected: true, Suspended: true}

// Participation は参加の状態を持つ。状態は Transition でだけ変える（10-FR-30）。
type Participation struct {
	Status       Status
	StatusReason string
}

// Transition は状態を to に変える。許されない遷移はエラーで、状態は変えない。
// 不採択・停止は理由（reason）が要る。
func (p *Participation) Transition(to Status, reason string) error {
	allowed := false
	for _, s := range transitions[p.Status] {
		if s == to {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("%w: %s → %s", ErrInvalidTransition, p.Status, to)
	}
	if needsReason[to] && reason == "" {
		return ErrReasonRequired
	}
	p.Status = to
	if needsReason[to] {
		p.StatusReason = reason
	} else {
		p.StatusReason = ""
	}
	return nil
}

// ValidKind は参加の種類として正しいか。
func ValidKind(k string) bool {
	switch Kind(k) {
	case KindExhibit, KindShop, KindStage:
		return true
	}
	return false
}

// ValidOrganizationKind は団体の種類（10-FR-20）として正しいか。
func ValidOrganizationKind(k string) bool {
	switch k {
	case "class", "club", "circle", "committee", "department", "external":
		return true
	}
	return false
}

// ValidRole は役割として正しいか。
func ValidRole(r string) bool {
	switch Role(r) {
	case RoleRepresentative, RoleCook, RoleSeller, RoleIngredientManager, RolePerformer, RoleMember:
		return true
	}
	return false
}

// RuleViolation は所属の登録のルール違反（10-FR-48。どのルールと、対象の人かを持つ）。
type RuleViolation struct {
	Rule     string
	PersonID [16]byte // 対象の人（domain は uuid を import しない）
}

func (e *RuleViolation) Error() string { return "directory: ルール違反: " + e.Rule }

// ExclusiveRoles は、同じ参加で兼任できない役割の組（10-FR-41）。
var exclusiveRoles = map[Role][]Role{
	RoleCook:              {RoleSeller, RoleIngredientManager},
	RoleSeller:            {RoleCook},
	RoleIngredientManager: {RoleCook},
}

// kindRoles は、参加の種類ごとに使える役割（10-FR-81。2026-12-29 の決定）。
var kindRoles = map[Kind][]Role{
	KindExhibit: {RoleRepresentative, RoleMember},
	KindShop:    {RoleRepresentative, RoleCook, RoleSeller, RoleIngredientManager, RoleMember},
	KindStage:   {RoleRepresentative, RolePerformer, RoleMember},
}

// CheckRoleKind は、役割が参加の種類で使えるかを検査する（10-FR-81）。
func CheckRoleKind(role Role, kind Kind) error {
	if !slices.Contains(kindRoles[kind], role) {
		return &RuleViolation{Rule: "role-kind"}
	}
	return nil
}

// CheckRoles は、同じ参加に既にある役割と、追加する役割が兼任できるかを検査する（10-FR-41）。
func CheckRoles(existing []Role, add Role) error {
	for _, r := range existing {
		if r == add {
			return &RuleViolation{Rule: "duplicate-role"}
		}
		for _, x := range exclusiveRoles[r] {
			if x == add {
				return &RuleViolation{Rule: "exclusive-role"}
			}
		}
	}
	return nil
}
