package domain

import "errors"

// 二者承認の状態（03-FR-65）
const (
	DualPending  = "pending"
	DualApproved = "approved"
	DualRejected = "rejected"
)

// ActionPersonTOTPReset は管理者による認証アプリの解除（05-FR-16）の二者承認の操作名
const ActionPersonTOTPReset = "people.totp_reset"

// 本人確認の方法（03-FR-71）。回復の招待を出すときに、管理者が記録する
const (
	VerificationInPerson       = "in_person"
	VerificationIDCard         = "id_card"
	VerificationTeacherConfirm = "teacher_confirmed"
	VerificationOther          = "other"
)

// ValidVerification は本人確認の方法の値か
func ValidVerification(v string) bool {
	switch v {
	case VerificationInPerson, VerificationIDCard, VerificationTeacherConfirm, VerificationOther:
		return true
	}
	return false
}

// AnonymisedEmailPrefix と AnonymisedEmailSuffix は、退会の匿名化（19-FR-64）で書く宛先の形
const (
	AnonymisedEmailPrefix = "withdrawn-"
	AnonymisedEmailSuffix = "@invalid"
)

var (
	// ErrDualDecided は、もう承認・却下された申請を、もう一度決めようとしたとき
	ErrDualDecided = errors.New("identity: dual-control request already decided")
	// ErrVerificationInvalid は、本人確認の方法が決まりに合わないとき（種類の値、「その他」の理由の欠け・長すぎ）
	ErrVerificationInvalid = errors.New("identity: invalid verification method or note")
	// ErrAnonymised は、退会で匿名化された人に、回復の招待を出そうとしたとき
	ErrAnonymised = errors.New("identity: person has been anonymised")
	// ErrTOTPResetNotAllowed は、認証アプリを管理者が解除できない状態のとき（登録がない、リカバリーコードかパスキーが残っている）
	ErrTOTPResetNotAllowed = errors.New("identity: authenticator app cannot be reset by an admin")
)
