package domain

import "errors"

// 招待のリンクは internal/invite が持つ（人ごとの招待は廃止した）。ここに残るのは共通のエラーだけ。
var (
	// ErrInvitationInvalid は、人の属性の入力が正しくないとき（プロフィールの取り込み）。名前は呼び出し側の互換のため残す。
	ErrInvitationInvalid = errors.New("identity: invitation is invalid")
	// ErrNotAllowed は操作する権限がないとき。
	ErrNotAllowed = errors.New("identity: not allowed")
)
