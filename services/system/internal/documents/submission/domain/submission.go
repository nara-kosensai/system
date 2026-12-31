// Package domain は提出のライフサイクルの規則（SPEC-11 11-FR-20〜26）。ID などの持ち物は app が持つ。
package domain

import (
	"errors"
	"strings"
	"time"
)

var (
	// ErrNotFound は、提出・要件がないとき。
	ErrNotFound = errors.New("submission: not found")
	// ErrConflict は、下書きを保存したあとに別の人が保存していたとき（11-FR-20）。差分を見せて選ばせる。
	ErrConflict = errors.New("submission: the draft was changed by someone else")
	// ErrNotEditable は、今の状態では下書きを変えられないとき（審査中・承認済みなど。11-FR-25）。
	ErrNotEditable = errors.New("submission: the submission cannot be edited in its current status")
	// ErrNotSubmittable は、今の状態から提出できないとき。
	ErrNotSubmittable = errors.New("submission: the submission cannot be submitted in its current status")
	// ErrLate は、締切を過ぎ、要件が締切後の提出を受け付けないとき（11-FR-22）。
	ErrLate = errors.New("submission: the deadline has passed and late submissions are not accepted")
	// ErrWithdrawNotAllowed は、審査が始まったあとに取り下げようとしたとき（11-FR-23）。
	ErrWithdrawNotAllowed = errors.New("submission: the submission can only be withdrawn before review starts")
	// ErrInvalidTransition は、許されていない状態の移り変わりのとき。
	ErrInvalidTransition = errors.New("submission: invalid status transition")
	// ErrRevokeReasonRequired は、承認の取り消しに理由がないとき（11-FR-25）。
	ErrRevokeReasonRequired = errors.New("submission: a reason is required to revoke an approval")
	// ErrRevokeApprovers は、承認の取り消しを二人の別々の人が承認していないとき（11-FR-25）。
	ErrRevokeApprovers = errors.New("submission: revoking an approval needs two different approvers")
	// ErrAttachmentNotClean は、検査を通っていない添付があるとき（11-FR-21・53）。
	ErrAttachmentNotClean = errors.New("submission: every attachment must be clean before submitting")
	// ErrNoConfirmation は確認の役割のない提出を確認しようとしたとき
	ErrNoConfirmation = errors.New("submission: the form has no confirmation")
	// ErrOpenRemarks は、未解決の指摘が残ったまま再提出しようとしたとき（審査の指摘は全部直すまで再提出できない）
	ErrOpenRemarks = errors.New("submission: every open remark must be resolved before resubmitting")
)

// CheckRemarksResolved は再提出の規則を一か所にまとめたもの。未解決の指摘（根のコメント）が残っていれば拒否する。
// 「直せない理由を返信すれば再提出できる」に変えるときは、ここだけを直す。
func CheckRemarksResolved(openRemarks int) error {
	if openRemarks > 0 {
		return ErrOpenRemarks
	}
	return nil
}

// 提出の状態（11-FR-20〜26）。
const (
	StatusNotStarted = "not_started" // 未着手
	StatusDraft      = "draft"       // 下書き
	StatusSubmitted  = "submitted"   // 提出済
	StatusReviewing  = "reviewing"   // 審査中
	StatusApproved   = "approved"    // 承認済
	StatusReturned   = "returned"    // 差し戻し
	StatusRejected   = "rejected"    // 却下
)

// Statuses は、既知の状態の一覧。
var Statuses = []string{StatusNotStarted, StatusDraft, StatusSubmitted, StatusReviewing, StatusApproved, StatusReturned, StatusRejected}

// 締切後の扱い（11-FR-22）。
const (
	LatePolicyReject     = "reject"      // 締切後は受け付けない
	LatePolicyAcceptLate = "accept_late" // 受け付けて「遅延」の印を付ける
)

// transitions は許される状態の移り変わり。審査の移り変わりは審査プロセスで使う。
var transitions = map[string]map[string]bool{
	StatusNotStarted: {StatusDraft: true, StatusSubmitted: true, StatusApproved: true},
	StatusDraft:      {StatusSubmitted: true, StatusApproved: true},
	StatusSubmitted:  {StatusDraft: true, StatusReviewing: true},
	StatusReviewing:  {StatusApproved: true, StatusReturned: true, StatusRejected: true},
	StatusApproved:   {StatusReturned: true}, // 承認の取り消し（11-FR-25）
	StatusReturned:   {StatusSubmitted: true},
}

// CanTransit は、状態 from から to へ移れるかを返す。
func CanTransit(from, to string) bool {
	return transitions[from][to]
}

// CheckTransit は移り変わりを確かめる。許されていなければ ErrInvalidTransition。
func CheckTransit(from, to string) error {
	if !CanTransit(from, to) {
		return ErrInvalidTransition
	}
	return nil
}

// CanEdit は、今の状態で下書きを変えられるかを返す（11-FR-25: 承認済みは変えられない）。
func CanEdit(status string) bool {
	switch status {
	case StatusNotStarted, StatusDraft, StatusReturned:
		return true
	}
	return false
}

// CheckEditable は下書きを変えられるかを確かめる。
func CheckEditable(status string) error {
	if !CanEdit(status) {
		return ErrNotEditable
	}
	return nil
}

// CheckSubmittable は提出できるかを確かめる。提出は下書き・差し戻しからだけ。
func CheckSubmittable(status string) error {
	if !CanEdit(status) {
		return ErrNotSubmittable
	}
	return nil
}

// CheckWithdrawable は取り下げられるかを確かめる。審査が始まる前（提出済）だけ（11-FR-23）。
func CheckWithdrawable(status string) error {
	if status != StatusSubmitted {
		return ErrWithdrawNotAllowed
	}
	return nil
}

// CheckLate は締切と提出の時刻から、遅延かどうかを返す（11-FR-22）。
// 締切がない・締切の前なら遅延ではない。締切後で受け付けない設定なら ErrLate。
func CheckLate(due *time.Time, at time.Time, policy string) (bool, error) {
	if due == nil || !at.After(*due) {
		return false, nil
	}
	if policy == LatePolicyAcceptLate {
		return true, nil
	}
	return false, ErrLate
}

// StartStage は再提出のとき、審査を始める段の順番を返す（11-FR-24）。
// 既定は最初の段から。設定で「差し戻した段から」を選び、差し戻した段が分かれば、その段から。
func StartStage(fromReturnedStage bool, returnedStage int) int {
	if fromReturnedStage && returnedStage >= 1 {
		return returnedStage
	}
	return 1
}

// CheckRevokeReason は承認の取り消しの理由が空でないかを確かめる（11-FR-25）。
func CheckRevokeReason(reason string) error {
	if strings.TrimSpace(reason) == "" {
		return ErrRevokeReasonRequired
	}
	return nil
}

// CheckRevoke は承認の取り消しの理由と承認した二人を確かめる（11-FR-25）。
// 理由は必須。承認者は二人の別々の人（IDが空でないこと）。
func CheckRevoke(reason, approverA, approverB string) error {
	if err := CheckRevokeReason(reason); err != nil {
		return err
	}
	if approverA == "" || approverB == "" || approverA == approverB {
		return ErrRevokeApprovers
	}
	return nil
}

// AnsweredOnSubmit は、審査プロセスが0段なら、提出した時点で「回答済」（承認済と同じ扱い）になるかを返す（11-FR-71）。
func AnsweredOnSubmit(stageCount int) bool {
	return stageCount == 0
}

// CanReanswer は、審査のない回答を締切までに直せるかを返す（11-FR-73）。直すと新しい改訂になる。
// 審査プロセスがあるものは、審査で確かめた内容が変わらないように、承認のあとは直せない（直すときは差し戻す）。
func CanReanswer(stageCount int, status string, due *time.Time, now time.Time) bool {
	if stageCount != 0 || status != StatusApproved {
		return false
	}
	return due == nil || !now.After(*due)
}
