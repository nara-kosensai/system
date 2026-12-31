package domain

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// FiscalYearStatus は年度の状態（SPEC-10 10-FR-01）。準備・会期・終了・保管。
type FiscalYearStatus string

const (
	FiscalYearPrep     FiscalYearStatus = "prep"     // 準備
	FiscalYearSession  FiscalYearStatus = "session"  // 会期
	FiscalYearClosed   FiscalYearStatus = "closed"   // 終了
	FiscalYearArchived FiscalYearStatus = "archived" // 保管
)

// ValidFiscalYearStatus は年度の状態として正しいか
func ValidFiscalYearStatus(s string) bool {
	switch FiscalYearStatus(s) {
	case FiscalYearPrep, FiscalYearSession, FiscalYearClosed, FiscalYearArchived:
		return true
	}
	return false
}

// ErrFiscalYearInvalid は年度の値が正しくないとき（10-FR-01）
var ErrFiscalYearInvalid = errors.New("directory: invalid fiscal year")

// ErrFiscalYearExists は、同じ西暦（number）の年度がすでにあるとき（10-FR-01）
var ErrFiscalYearExists = errors.New("directory: fiscal year number already exists")

// 年度の西暦の範囲（打ち間違いを防ぐ）
const minFiscalYear, maxFiscalYear = 2000, 2100

// FiscalYear は年度。Number は西暦（2026 など）で、Name はそこから決まる（「2026年度」）。日付は時刻を持たず、UTC の 0 時で持つ。
type FiscalYear struct {
	// ID は uuid の 16 バイト（domain は uuid を import しない。台帳の RuleViolation と同じ）
	ID                  [16]byte
	Number              int
	Name                string
	Days                []time.Time
	PrepFrom            *time.Time
	Status              FiscalYearStatus
	IsCurrent           bool
	ApplicationDeadline *time.Time
	CreatedAt           time.Time
}

// DateOnly は日付の部分だけを残す（UTC の 0 時）
func DateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Normalize は値を整える（名前を西暦から決める・会期の日を並べて重複を消す・日付の時刻を落とす）し、正しさを検査する。
func (f *FiscalYear) Normalize() error {
	if f.Number < minFiscalYear || f.Number > maxFiscalYear {
		return ErrFiscalYearInvalid
	}
	f.Name = fmt.Sprintf("%d年度", f.Number)
	days := make([]time.Time, 0, len(f.Days))
	for _, d := range f.Days {
		days = append(days, DateOnly(d))
	}
	slices.SortFunc(days, func(a, b time.Time) int { return a.Compare(b) })
	f.Days = slices.CompactFunc(days, func(a, b time.Time) bool { return a.Equal(b) })
	if f.PrepFrom != nil {
		p := DateOnly(*f.PrepFrom)
		f.PrepFrom = &p
		// 準備期間は会期の初日より前に始まる
		if len(f.Days) > 0 && !p.Before(f.Days[0]) {
			return ErrFiscalYearInvalid
		}
	}
	return nil
}

// TransitionTo は年度の状態を変える。準備→会期→終了→保管の順と、会期から準備に戻すこと（取り消し）だけ許す。
func (f *FiscalYear) TransitionTo(to FiscalYearStatus) error {
	if !slices.Contains(nextFiscalYearStatus[f.Status], to) {
		return ErrInvalidTransition
	}
	f.Status = to
	return nil
}

// nextFiscalYearStatus は、その状態から変えられる状態
var nextFiscalYearStatus = map[FiscalYearStatus][]FiscalYearStatus{
	FiscalYearPrep:    {FiscalYearSession},
	FiscalYearSession: {FiscalYearClosed, FiscalYearPrep},
	FiscalYearClosed:  {FiscalYearArchived},
}
