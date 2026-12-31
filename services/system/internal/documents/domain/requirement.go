package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	// ErrRequirementInvalid は、要件の設定・日付が正しくないとき（11-FR-10）。
	ErrRequirementInvalid = errors.New("documents: invalid requirement")
	// ErrAlreadyPublished は、公開済みの要件をもう一度公開しようとしたとき。
	ErrAlreadyPublished = errors.New("documents: already published")
)

// CheckRequirement は要件の日付を確かめる。締切は受付の開始より後。
func CheckRequirement(opensAt, dueAt *time.Time) error {
	if opensAt != nil && dueAt != nil && dueAt.Before(*opensAt) {
		return ErrRequirementInvalid
	}
	return nil
}

// submitterRoleSet は提出できる役割（所属の役割と同じ。SPEC-10 §3-5）。
var submitterRoleSet = map[string]bool{
	"representative": true, "cook": true, "seller": true,
	"ingredient_manager": true, "performer": true, "member": true,
}

// DefaultSubmitterRoles は提出できる役割の既定（代表者。11-FR-10）。
var DefaultSubmitterRoles = []string{"representative"}

// CheckSubmitterRoles は提出できる役割を確かめ、重複を除く。空なら既定を返す。
func CheckSubmitterRoles(roles []string) ([]string, error) {
	if len(roles) == 0 {
		return append([]string(nil), DefaultSubmitterRoles...), nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		if !submitterRoleSet[r] {
			return nil, ErrRequirementInvalid
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, nil
}

// confirmRoleSet は提出前の確認の役割（11-FR-81。submission/domain の ConfirmRoles と同じ）。
var confirmRoleSet = []string{"representative", "cook", "seller", "ingredient_manager", "performer", "member", "supervising_teacher"}

// CheckConfirmRoles は提出前の確認の役割を確かめ、決まった順に並べて重複を除く（11-FR-81）。空は確認なし。
// 回答の単位が参加のときだけ指定できる（回答者ごとのアンケートは確認しない）。
func CheckConfirmRoles(roles []string, scope string) ([]string, error) {
	out := []string{}
	if len(roles) == 0 {
		return out, nil
	}
	if scope != "participation" {
		return nil, ErrRequirementInvalid
	}
	for _, r := range roles {
		if !slices.Contains(confirmRoleSet, r) {
			return nil, ErrRequirementInvalid
		}
	}
	for _, r := range confirmRoleSet {
		if slices.Contains(roles, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// ConfirmPledge は一つの役割の宣誓（11-FR-85）。確認する人は、その役割の文すべてに同意する。
type ConfirmPledge struct {
	Role       string   `json:"role"`
	Statements []string `json:"statements"`
}

const (
	pledgeStatementsMax = 10   // 役割ごとの文の数
	pledgeRunesMax      = 1000 // 文の字数
)

// CheckConfirmPledges は確認の宣誓を確かめ、文の前後の空白を除き、役割を決まった順に並べる（11-FR-85）。
// 宣誓は確認の役割にあるものだけ。役割は一つずつ、文は 1〜1000 字で役割ごとに 10 個まで、同じ役割の中で重複させない。
// 宣誓のない役割は入れない（空の文の並びは不正）。
func CheckConfirmPledges(pledges []ConfirmPledge, confirmRoles []string) ([]ConfirmPledge, error) {
	byRole := map[string]ConfirmPledge{}
	for _, p := range pledges {
		if !slices.Contains(confirmRoles, p.Role) {
			return nil, ErrRequirementInvalid
		}
		if _, dup := byRole[p.Role]; dup {
			return nil, ErrRequirementInvalid
		}
		if len(p.Statements) == 0 || len(p.Statements) > pledgeStatementsMax {
			return nil, ErrRequirementInvalid
		}
		stmts := make([]string, 0, len(p.Statements))
		for _, s := range p.Statements {
			s = strings.TrimSpace(s)
			if n := utf8.RuneCountInString(s); n == 0 || n > pledgeRunesMax || slices.Contains(stmts, s) {
				return nil, ErrRequirementInvalid
			}
			stmts = append(stmts, s)
		}
		byRole[p.Role] = ConfirmPledge{Role: p.Role, Statements: stmts}
	}
	out := []ConfirmPledge{}
	for _, r := range confirmRoleSet {
		if p, ok := byRole[r]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// targetKindOrder は対象の参加の種類（保存する順）
var targetKindOrder = []string{"shop", "exhibit", "stage"}

// CheckTargetKinds は回答を求める参加の種類を確かめ、重複を除いて決まった順に並べる。空なら対象を問わない（11-FR-10）。
func CheckTargetKinds(kinds []string) ([]string, error) {
	for _, k := range kinds {
		if !slices.Contains(targetKindOrder, k) {
			return nil, ErrRequirementInvalid
		}
	}
	out := []string{}
	for _, k := range targetKindOrder {
		if slices.Contains(kinds, k) {
			out = append(out, k)
		}
	}
	return out, nil
}

// 対象の条件（11-FR-10）の上限。通知（notify/domain）の配信先の条件と同じ。
const (
	maxTargetConditions     = 10
	maxTargetConditionKey   = 100
	maxTargetConditionVals  = 50
	maxTargetConditionValue = 500
)

// TargetCondition は対象の条件の一つ。追加項目の答えで参加を絞る（条件どうしは「かつ」、値どうしは「または」）。
type TargetCondition struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

// CheckTargetConditions は対象の条件を確かめる（11-FR-10）。条件があるときは対象の種類がちょうど1つでなければならない。
// 上限は、数 10・項目の名前 100 字・値 50 個（各 500 字）。空は「条件なし」（nil を返す）。
func CheckTargetConditions(conds []TargetCondition, kinds []string) ([]TargetCondition, error) {
	if len(conds) == 0 {
		return nil, nil
	}
	if len(kinds) != 1 || len(conds) > maxTargetConditions {
		return nil, ErrRequirementInvalid
	}
	for _, c := range conds {
		if n := utf8.RuneCountInString(c.Key); n < 1 || n > maxTargetConditionKey {
			return nil, ErrRequirementInvalid
		}
		if len(c.Values) < 1 || len(c.Values) > maxTargetConditionVals {
			return nil, ErrRequirementInvalid
		}
		for _, v := range c.Values {
			if utf8.RuneCountInString(v) > maxTargetConditionValue {
				return nil, ErrRequirementInvalid
			}
		}
	}
	return append([]TargetCondition(nil), conds...), nil
}

// CheckLatePolicy は締切後の扱いを確かめる。空なら既定（reject）。
func CheckLatePolicy(p string) (string, error) {
	switch p {
	case "":
		return "reject", nil
	case "reject", "accept_late":
		return p, nil
	}
	return "", ErrRequirementInvalid
}

// CheckRespondentScope は回答の単位を確かめる。空なら既定（participation）。
func CheckRespondentScope(s string) (string, error) {
	switch s {
	case "":
		return "participation", nil
	case "participation", "member":
		return s, nil
	}
	return "", ErrRequirementInvalid
}

// CheckRespondentRoles は構成員ごとのアンケートの対象の役割を確かめ、重複を除く（11-FR-72）。
// 空なら対象は構成員全員（nil）。役割は構成員の役割と同じ。対象の単位が member のときだけ使える。
func CheckRespondentRoles(roles []string, scope string) ([]string, error) {
	if len(roles) == 0 {
		return nil, nil
	}
	if scope != "member" {
		return nil, ErrRequirementInvalid
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		if !submitterRoleSet[r] {
			return nil, ErrRequirementInvalid
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, nil
}
