package domain

import (
	"errors"
	"slices"

	"github.com/google/uuid"
)

// 提出前の確認（SPEC-11 11-FR-81）の決まり。対象者は役割を持つ人の全員（人ごとに一回）。

// ConfirmRoles は確認の対象にできる役割の値。
var ConfirmRoles = []string{"representative", "cook", "seller", "ingredient_manager", "performer", "member", "supervising_teacher"}

var (
	// ErrConfirmRoleInvalid は知らない役割を指定したとき
	ErrConfirmRoleInvalid = errors.New("submission: unknown confirm role")
	// ErrConfirmRolesNotAllowed は、回答の単位が参加でないのに確認の役割を指定したとき（回答者ごとは確認しない）
	ErrConfirmRolesNotAllowed = errors.New("submission: confirm roles need a participation respondent scope")
	// ErrConfirmerMissing は確認の役割に一人もいないとき（開始できない）
	ErrConfirmerMissing = errors.New("submission: a confirm role has nobody in it")
	// ErrConfirming は確認中に下書きを書こうとしたとき、または確認を二重に始めたとき
	ErrConfirming = errors.New("submission: the submission is being confirmed")
	// ErrNotConfirming は確認中でないのに確認・中止しようとしたとき
	ErrNotConfirming = errors.New("submission: the submission is not being confirmed")
	// ErrConfirmNotAllowed は確認の対象者でない人が確認しようとしたとき
	ErrConfirmNotAllowed = errors.New("submission: only a confirmer may confirm")
	// ErrConfirmationRequired は、全員の確認が済まないのに提出しようとしたとき
	ErrConfirmationRequired = errors.New("submission: every confirmer must confirm before submitting")
	// ErrPledgesRequired は、確認するときに自分の宣誓すべてに同意していないとき（11-FR-85）
	ErrPledgesRequired = errors.New("submission: every pledge of the confirmer must be agreed")
)

// Pledge は一つの役割の宣誓（11-FR-85）。確認する人は、その役割の文すべてに同意する。
type Pledge struct {
	Role       string   `json:"role"`
	Statements []string `json:"statements"`
}

// ValidConfirmRoles は確認の役割の値と、回答の単位の決まりを確かめる（空なら確認なし）。
func ValidConfirmRoles(roles []string, respondentScope string) error {
	if len(roles) == 0 {
		return nil
	}
	if respondentScope != "participation" {
		return ErrConfirmRolesNotAllowed
	}
	for _, r := range roles {
		if !slices.Contains(ConfirmRoles, r) {
			return ErrConfirmRoleInvalid
		}
	}
	return nil
}

// Confirmer は対象者の一人。Roles は、その人が持つ確認の役割（ConfirmRoles の順）。
// Pledges は、その人の役割の宣誓の文（役割の順に合わせ、同じ文は一度だけ。11-FR-85）。
type Confirmer struct {
	PersonID uuid.UUID
	Roles    []string
	Pledges  []string
}

// Confirmers は確認の役割と、役割ごとの人（今の名簿）と宣誓から、対象者を人ごとに一つ作る。
// 対象者の並びは役割の順、同じ人は一度だけ。人のいない役割は missing に入れる（順は役割の順）。
// 宣誓は役割の順に、その人の役割の宣誓を合わせる（同じ文は一度だけ）。
func Confirmers(confirmRoles []string, holders map[string][]uuid.UUID, pledges []Pledge) (list []Confirmer, missing []string) {
	index := map[uuid.UUID]int{}
	for _, role := range confirmRoles {
		people := holders[role]
		if len(people) == 0 {
			missing = append(missing, role)
			continue
		}
		statements := pledgeOf(pledges, role)
		for _, p := range people {
			i, ok := index[p]
			if !ok {
				i = len(list)
				index[p] = i
				list = append(list, Confirmer{PersonID: p})
			}
			if !slices.Contains(list[i].Roles, role) {
				list[i].Roles = append(list[i].Roles, role)
			}
			for _, st := range statements {
				if !slices.Contains(list[i].Pledges, st) {
					list[i].Pledges = append(list[i].Pledges, st)
				}
			}
		}
	}
	return list, missing
}

// pledgeOf は役割の宣誓の文を返す（宣誓のない役割は nil）。
func pledgeOf(pledges []Pledge, role string) []string {
	for _, p := range pledges {
		if p.Role == role {
			return p.Statements
		}
	}
	return nil
}

// Confirmed は対象者の確認が済んでいるかを返す（11-FR-85）。
// 確認の記録（同意した文）が、今の宣誓をすべて含むときだけ済み。記録がなければ偽。
// 確認のあとに役割が増えて宣誓が増えた人は、記録に足りない文があるので未確認に戻る。
// 確認の状態・開始の todo・提出の検査は、すべてこの判断を使う。
func Confirmed(c Confirmer, agreed []string, recorded bool) bool {
	if !recorded {
		return false
	}
	for _, st := range c.Pledges {
		if !slices.Contains(agreed, st) {
			return false
		}
	}
	return true
}

// RequireAgreed は、確認するときに送られた同意の文が、今の宣誓をすべて含むかを確かめる（11-FR-85）。
func RequireAgreed(c Confirmer, agreed []string) error {
	for _, st := range c.Pledges {
		if !slices.Contains(agreed, st) {
			return ErrPledgesRequired
		}
	}
	return nil
}

// AllConfirmed は対象者の全員が確認したかを返す（対象者がいなければ偽。開始の前に確かめる）。
func AllConfirmed(confirmers []Confirmer, confirmed map[uuid.UUID]bool) bool {
	if len(confirmers) == 0 {
		return false
	}
	for _, c := range confirmers {
		if !confirmed[c.PersonID] {
			return false
		}
	}
	return true
}

// RequireConfirmed は提出の前の確かめ。確認の役割があるなら、確認中で全員が確認済みでなければならない（11-FR-81）。
func RequireConfirmed(confirmRoles []string, confirming bool, confirmers []Confirmer, confirmed map[uuid.UUID]bool) error {
	if len(confirmRoles) == 0 {
		return nil
	}
	if !confirming || !AllConfirmed(confirmers, confirmed) {
		return ErrConfirmationRequired
	}
	return nil
}
