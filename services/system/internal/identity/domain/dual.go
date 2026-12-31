package domain

import "errors"

// 二者承認の状態（03-FR-65）
const (
	DualPending  = "pending"
	DualApproved = "approved"
	DualRejected = "rejected"
)

// ActionPersonMerge は人の統合（10-FR-13）の操作名。記録は二者承認の表に残すが、管理者一人で行える
const ActionPersonMerge = "people.merge"

var (
	// ErrDualDecided は、もう承認・却下された申請を、もう一度決めようとしたとき
	ErrDualDecided = errors.New("identity: dual-control request already decided")
	// ErrMergeSame は、同じ人どうしを統合しようとしたとき
	ErrMergeSame = errors.New("identity: cannot merge a person into itself")
	// ErrMergeLegacy は、旧 users（Hono の管理画面）に結び付いた人を統合しようとしたとき。
	// 旧 users の行と person の同期があるため、今は統合しない（閉じた側に倒す）
	ErrMergeLegacy = errors.New("identity: merge with a legacy-linked person is not supported")
	// ErrMergeConflict は、両方の人が、一つにできない行（同じ一意の値など）を持つとき。何も変えない
	ErrMergeConflict = errors.New("identity: merge conflicts with existing rows")
)
