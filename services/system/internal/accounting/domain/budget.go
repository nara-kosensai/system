// Package domain は会計の予算の決まりを持つ（高専祭の会計。計画書「予算の管理」）。
// 金額は円の整数。DB や HTTP には依存しない。
package domain

import (
	"errors"
	"fmt"
	"regexp"
)

// Source は財源。学生会予算と後援会予算は、互いに融通しない。
type Source string

// 財源（計画書「予算の管理」）。委員会費と予備費は学生会、後援会援助金は後援会。融通は同じ財源の中だけ。
const (
	SourceCommitteeFee Source = "committee_fee" // 委員会費（学生会）
	SourceReserve      Source = "reserve"       // 予備費（学生会。評議会の承認が要る）
	SourceSponsorAid   Source = "sponsor_aid"   // 後援会援助金（後援会）
)

// customSource は任意の名前の財源の id（other_ と、UUID の16進数32桁）。
var customSource = regexp.MustCompile(`^other_[0-9a-f]{32}$`)

// Valid は財源の種類として正しいかを返す。既定の3つと、任意の財源の形（other_）を認める。
// 任意の財源が、その年度にあるかは Ledger.CheckSource で確かめる。
func (s Source) Valid() bool {
	return s == SourceCommitteeFee || s == SourceReserve || s == SourceSponsorAid || s.Custom()
}

// Custom は任意の名前の財源（協賛など）かを返す。
func (s Source) Custom() bool {
	return customSource.MatchString(string(s))
}

// UnallocatedDept は、どの部署にも配っていない分（未配当）を表す。
// 学生会の「予備費」とは別の概念。
const UnallocatedDept = ""

// Kind は予算の動きの種類。
type Kind string

const (
	// KindAllocation は未配当から部署へ配ること（配当）。
	KindAllocation Kind = "allocation"
	// KindTransfer は部署から部署へ融通すること。同じ財源の中だけで行う。
	KindTransfer Kind = "transfer"
	// KindReduction は部署の配当を減らして未配当へ戻すこと（配当の編集）。元の動きは消さない。
	KindReduction Kind = "reduction"
)

var (
	ErrInvalidSource   = errors.New("unknown budget source")
	ErrInvalidAmount   = errors.New("amount must be a positive integer")
	ErrInvalidMovement = errors.New("invalid budget movement")
	ErrSameDept        = errors.New("transfer must be between different departments")
	ErrInsufficient    = errors.New("amount exceeds the remaining budget")
)

// Movement は予算の動き1件。追記だけで持ち、取り消しは逆向きの融通として記録する。
type Movement struct {
	Source Source
	Kind   Kind
	// From は出す側。配当のときは UnallocatedDept。
	From string
	// To は受け取る側。
	To     string
	Amount int64
	Reason string
}

// Spend は部署の支出。Confirmed になったものだけ残りから引く。
// 確定前の支出は「見込み」として別に見せる。
type Spend struct {
	Source    Source
	Dept      string
	Amount    int64
	Confirmed bool
}

// Ledger は1年度分の予算の状態。Total は財源ごとの総額（円）。
type Ledger struct {
	Total     map[Source]int64
	Movements []Movement
	Spends    []Spend
}

// CheckSource は、財源 src を年度の予算で使ってよいかを返す。任意の財源は、年度に作られていなければならない。
func (l Ledger) CheckSource(src Source) error {
	if !src.Valid() {
		return ErrInvalidSource
	}
	if _, ok := l.Total[src]; src.Custom() && !ok {
		return ErrInvalidSource
	}
	return nil
}

// Balance は、財源 src の部署 dept の残り（確定した支出を引いたもの）を返す。
// dept が UnallocatedDept のときは未配当の残り。
func (l Ledger) Balance(src Source, dept string) int64 {
	var bal int64
	if dept == UnallocatedDept {
		bal = l.Total[src]
	}
	for _, m := range l.Movements {
		if m.Source != src {
			continue
		}
		if m.To == dept {
			bal += m.Amount
		}
		if m.From == dept {
			bal -= m.Amount
		}
	}
	for _, s := range l.Spends {
		if s.Source == src && s.Dept == dept && s.Confirmed {
			bal -= s.Amount
		}
	}
	return bal
}

// Allocated は、財源 src から部署 dept へ配った額の合計（配当。減らした分は引く）。
func (l Ledger) Allocated(src Source, dept string) int64 {
	var sum int64
	for _, m := range l.Movements {
		if m.Source != src {
			continue
		}
		if m.Kind == KindAllocation && m.To == dept {
			sum += m.Amount
		}
		if m.Kind == KindReduction && m.From == dept {
			sum -= m.Amount
		}
	}
	return sum
}

// TransferredOut は、部署 dept が融通に出した額の合計（取り消しの逆向きを含む）。
func (l Ledger) TransferredOut(src Source, dept string) int64 {
	var sum int64
	for _, m := range l.Movements {
		if m.Source == src && m.Kind == KindTransfer && m.From == dept {
			sum += m.Amount
		}
	}
	return sum
}

// Transferred は、融通の純額（受け取った額 − 出した額）。
func (l Ledger) Transferred(src Source, dept string) int64 {
	var sum int64
	for _, m := range l.Movements {
		if m.Source != src || m.Kind != KindTransfer {
			continue
		}
		if m.To == dept {
			sum += m.Amount
		}
		if m.From == dept {
			sum -= m.Amount
		}
	}
	return sum
}

// Spent は、確定した支出の合計。
func (l Ledger) Spent(src Source, dept string) int64 {
	var sum int64
	for _, s := range l.Spends {
		if s.Source == src && s.Dept == dept && s.Confirmed {
			sum += s.Amount
		}
	}
	return sum
}

// Pending は、確定を待つ支出の合計（見込み）。残りからはまだ引いていない。
func (l Ledger) Pending(src Source, dept string) int64 {
	var sum int64
	for _, s := range l.Spends {
		if s.Source == src && s.Dept == dept && !s.Confirmed {
			sum += s.Amount
		}
	}
	return sum
}

// CheckMovement は、予算の動き m を記録してよいかを返す。
// 融通する側の残りを超える額は動かせない（取り消しも同じ）。
func (l Ledger) CheckMovement(m Movement) error {
	if err := l.CheckSource(m.Source); err != nil {
		return err
	}
	if m.Amount <= 0 {
		return ErrInvalidAmount
	}
	switch m.Kind {
	case KindAllocation:
		if m.From != UnallocatedDept || m.To == UnallocatedDept {
			return fmt.Errorf("%w: allocation goes from unallocated to a department", ErrInvalidMovement)
		}
	case KindTransfer:
		if m.From == UnallocatedDept || m.To == UnallocatedDept {
			return fmt.Errorf("%w: transfer must name two departments", ErrInvalidMovement)
		}
		if m.From == m.To {
			return ErrSameDept
		}
	case KindReduction:
		if m.From == UnallocatedDept || m.To != UnallocatedDept {
			return fmt.Errorf("%w: a reduction goes from a department back to unallocated", ErrInvalidMovement)
		}
		return l.CheckReduction(m.Source, m.From, m.Amount)
	default:
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidMovement, m.Kind)
	}
	if l.Balance(m.Source, m.From) < m.Amount {
		return ErrInsufficient
	}
	return nil
}

// CheckReduction は、部署 dept の配当を amount 減らしてよいかを返す。
// 使った額（確定した支出）と、融通に出した額より下には減らせない。
func (l Ledger) CheckReduction(src Source, dept string, amount int64) error {
	if amount <= 0 {
		return ErrInvalidAmount
	}
	floor := l.Spent(src, dept) + l.TransferredOut(src, dept)
	if l.Allocated(src, dept)-amount < floor {
		return ErrInsufficient
	}
	return nil
}

// CheckSpend は、確定する支出 s が残りに収まるかを返す。
// 残りを超える支出は確定できない。先に融通するか、未配当から配る。
func (l Ledger) CheckSpend(s Spend) error {
	if err := l.CheckSource(s.Source); err != nil {
		return err
	}
	if s.Dept == UnallocatedDept {
		return fmt.Errorf("%w: a spend needs a department", ErrInvalidMovement)
	}
	if s.Amount <= 0 {
		return ErrInvalidAmount
	}
	if l.Balance(s.Source, s.Dept) < s.Amount {
		return ErrInsufficient
	}
	return nil
}

// Reversal は、動き m を取り消す逆向きの融通を返す。
// 元の動きは消さず、この逆向きの動きを追記する。
func Reversal(m Movement) Movement {
	return Movement{
		Source: m.Source,
		Kind:   KindTransfer,
		From:   m.To,
		To:     m.From,
		Amount: m.Amount,
		Reason: "取り消し: " + m.Reason,
	}
}
