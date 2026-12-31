package domain

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	// ErrReviewNotAllowed は、審査者が今の段を審査できないとき（今の段の担当でない。11-FR-33）。
	ErrReviewNotAllowed = errors.New("submission: the reviewer may not review this submission")
	// ErrNotReviewing は、審査中でない提出に判断しようとしたとき。
	ErrNotReviewing = errors.New("submission: the submission is not under review")
	// ErrStartReviewNotAllowed は、審査を始められない状態のとき（提出済のときだけ始められる。11-FR-30）。
	ErrStartReviewNotAllowed = errors.New("submission: review can only start from submitted")
	// ErrCommentRequired は、差し戻し・却下にコメント（理由）がないとき（11-FR-31）。
	ErrCommentRequired = errors.New("submission: a comment is required to return or reject")
	// ErrDecisionInvalid は、判断の種類が正しくないとき。
	ErrDecisionInvalid = errors.New("submission: invalid decision")
	// ErrRoleInvalid は、年度の役割表に載せられない役割のとき（担当教員は参加ごと）、または存在しない担当のとき。
	ErrRoleInvalid = errors.New("submission: the role cannot be set in the role table")
	// ErrReviewerRoleNameTaken は、同じ名前の審査の担当があるとき（409 reviewer-role-name-taken）。
	ErrReviewerRoleNameTaken = errors.New("submission: a reviewer role with this name exists")
	// ErrReviewerRoleBuiltin は、決まった担当を変えようとしたとき（409 reviewer-role-builtin）。
	ErrReviewerRoleBuiltin = errors.New("submission: a builtin reviewer role cannot be changed")
	// ErrReviewerRoleInUse は、審査プロセスで使っている担当を消そうとしたとき（409 reviewer-role-in-use）。
	ErrReviewerRoleInUse = errors.New("submission: the reviewer role is used by a review stage")
	// ErrInvalidRoleName は、担当の名前が空・長すぎるとき（400 invalid-role-name）。
	ErrInvalidRoleName = errors.New("submission: invalid reviewer role name")
	// ErrReviewDraftsExist は、一括承認で今の段に comment の下書きがあるとき（409 review-drafts-exist）。
	ErrReviewDraftsExist = errors.New("submission: review drafts exist on this stage")
)

// RoleSupervisingTeacher は担当教員の役割の key（参加ごとに決め、役割表には載せない）。
const RoleSupervisingTeacher = "supervising_teacher"

// RoleOfficer は主事・主事補の役割の key（学校の権限にも使う）。
const RoleOfficer = "officer"

// MaxReviewerRoleName は審査の担当の名前の上限（文字数）。
const MaxReviewerRoleName = 50

// CheckReviewerRoleName は担当の名前（前後の空白を除いた後）が 1〜50 字かを確かめ、除いた名前を返す。
func CheckReviewerRoleName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxReviewerRoleName {
		return "", ErrInvalidRoleName
	}
	return name, nil
}

// 判断の種類（11-FR-31）。承認の取り消しは別の操作（RevokeApproval）。
const (
	DecisionApprove = "approve"
	DecisionReturn  = "return"
	DecisionReject  = "reject"
	// DecisionRevoke は承認の取り消しの依頼（一人目。二人目が承認すると取り消す。11-FR-25）。
	DecisionRevoke = "revoke"
)

// CheckStartReview は審査を始められるかを確かめる（11-FR-30）。
func CheckStartReview(status string) error {
	if status != StatusSubmitted {
		return ErrStartReviewNotAllowed
	}
	return nil
}

// CheckDecision は判断の種類とコメントを確かめる（11-FR-31）。
// 承認はコメント不要。差し戻しはコメント必須、却下は理由必須。
func CheckDecision(decision, reason string) error {
	switch decision {
	case DecisionApprove:
		return nil
	case DecisionReturn, DecisionReject:
		if strings.TrimSpace(reason) == "" {
			return ErrCommentRequired
		}
		return nil
	}
	return ErrDecisionInvalid
}

// StagePassed は段が通ったかを返す（11-FR-31）。
// 通過条件 one は承認が一人でもあれば通る。all は担当の全員が承認したら通る。
func StagePassed(passRule string, eligible, approvals int) bool {
	switch passRule {
	case "one":
		return approvals >= 1
	case "all":
		return eligible > 0 && approvals >= eligible
	}
	return false
}

// NextStatusAfterApproval は段の承認の後の状態と段の順番を返す（最後の段なら承認済み）。
func NextStatusAfterApproval(stage, totalStages int) (status string, nextStage int) {
	if stage >= totalStages {
		return StatusApproved, stage
	}
	return StatusReviewing, stage + 1
}

// IsRoleTableRole は、年度の役割表で担当を決める役割かを返す（担当教員は参加ごとに決めるので含まない）。
// 審査の担当は自由に作れるので、空でなく担当教員でなければ役割表に載せられる。
func IsRoleTableRole(role string) bool {
	return role != "" && role != RoleSupervisingTeacher
}
