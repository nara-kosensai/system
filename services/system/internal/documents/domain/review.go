package domain

import (
	"errors"
	"unicode/utf8"
)

var (
	// ErrStageInvalid は、審査プロセスの役割・通過条件・期限が正しくないとき（11-FR-11）。
	ErrStageInvalid = errors.New("documents: invalid review stage")
	// ErrRequirementLocked は、公開した要件の審査プロセスを変えようとしたとき。
	ErrRequirementLocked = errors.New("documents: review of a published requirement cannot be changed")
)

// DefaultStageDays は審査プロセスの既定の期限（営業日。11-FR-11）。
const DefaultStageDays = 3

// CheckStage は審査プロセスを確かめて、期限の既定を入れた値を返す。
// 役割は審査の担当の key（空でなく64字以内。存在は adapter が外部キーで確かめる）。通過条件は1人か全員。
// 期限は1営業日以上（どの担当でも同じ）。
func CheckStage(role, passRule string, days int) (int, error) {
	if role == "" || utf8.RuneCountInString(role) > 64 {
		return 0, ErrStageInvalid
	}
	if passRule != "one" && passRule != "all" {
		return 0, ErrStageInvalid
	}
	if days == 0 {
		days = DefaultStageDays
	}
	if days < 1 {
		return 0, ErrStageInvalid
	}
	return days, nil
}
