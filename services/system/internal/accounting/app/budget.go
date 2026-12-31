// Package app は会計の予算のユースケース。
// 配当・融通・取り消し・確定した支出は、同じ年度の予算を一つの取引の中で読んでから書く（残りが負にならないように）。
package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"

	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// ErrForbidden は、予算を動かす権限がないとき。
var ErrForbidden = errors.New("not allowed to manage the budget")

// ErrNotFound は、予算の動きが見つからないとき。
var ErrNotFound = errors.New("budget movement not found")

// ErrNotTransfer は、取り消せるのは融通だけのとき（配当の取り消しは、融通で未配当に戻せないため扱わない）。
var ErrNotTransfer = errors.New("only a transfer can be reversed")

// Actor は操作する人。IsAdmin は管理者（会計の担当と同じ操作ができる）。
type Actor struct {
	PersonID uuid.UUID
	IsAdmin  bool
}

// Access は、年度の中で人が持つ役割。
type Access struct {
	Accounting  bool     // 会計の担当
	Executive   bool     // 委員長・副委員長、または管理の「幹部」の設定。全部署の予算を見られる。動かすのは会計の担当と管理者だけ
	HeadedDepts []string // 部長として担当する部署（自分の部署だけ見られる。融通を頼める）
}

// Scope は、この操作で見せてよい範囲と、動かせるかどうか。
type Scope struct {
	CanManage bool            // 配当・融通・取り消し・支出の確定ができる（会計の担当・管理者）
	All       bool            // 財源の総額・未配当・全部署を見せてよい
	Depts     map[string]bool // 見せてよい部署（All のときは使わない）
}

// MovementRow は、保存された予算の動き1件。
type MovementRow struct {
	ID          uuid.UUID
	Movement    domain.Movement
	RequestedBy uuid.UUID
	ConfirmedBy uuid.UUID
	CreatedAt   time.Time
}

// Store は予算の保存先。InTx の中で呼ぶ。
type Store interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// LockYear は、その年度の予算を直列にする（同じ年度の取引が、残りを読んでから書く）
	LockYear(ctx context.Context, fiscalYearID uuid.UUID) error
	// Ledger は年度の予算の状態（財源の総額・予算の動き・支出）を返す
	Ledger(ctx context.Context, fiscalYearID uuid.UUID) (domain.Ledger, error)
	// ListStaff は年度の会計の担当（人の id と名前）
	ListStaff(ctx context.Context, fiscalYearID uuid.UUID) ([]StaffMember, error)
	// AddStaff は会計の担当を一人足す（既にいれば何もしない）
	AddStaff(ctx context.Context, fiscalYearID, personID uuid.UUID, at time.Time) error
	// RemoveStaff は会計の担当を外す
	RemoveStaff(ctx context.Context, fiscalYearID, personID uuid.UUID) error
	// DepartmentNames は部署の id と名前
	DepartmentNames(ctx context.Context) (map[string]string, error)
	// Access は、人が年度の中で持つ役割を返す
	Access(ctx context.Context, personID, fiscalYearID uuid.UUID) (Access, error)
	// InsertRequest は融通の依頼を保存する
	InsertRequest(ctx context.Context, fiscalYearID uuid.UUID, r TransferRequest) error
	// Request は依頼1件（見つからなければ ErrNotFound）
	Request(ctx context.Context, fiscalYearID, id uuid.UUID) (TransferRequest, error)
	// ListRequests は年度の融通の依頼（作った順）
	ListRequests(ctx context.Context, fiscalYearID uuid.UUID) ([]TransferRequest, error)
	// SetRequestDecided は依頼の結果（受けた・断った）を残す
	SetRequestDecided(ctx context.Context, fiscalYearID, id uuid.UUID, status string, by uuid.UUID, at time.Time) error
	// InsertReceipt は領収書（下書き）を保存する
	InsertReceipt(ctx context.Context, fiscalYearID uuid.UUID, r Receipt) error
	// Receipt は領収書1件（見つからなければ ErrNotFound）
	Receipt(ctx context.Context, fiscalYearID, id uuid.UUID) (Receipt, error)
	// ListReceipts は年度の領収書（作った順）
	ListReceipts(ctx context.Context, fiscalYearID uuid.UUID) ([]Receipt, error)
	// NextReceiptNo は年度の次の領収書の番号（1 から）
	NextReceiptNo(ctx context.Context, fiscalYearID uuid.UUID) (int, error)
	// LinkSpend は確定した支出がどの領収書から来たかを残す
	LinkSpend(ctx context.Context, spendID, receiptID uuid.UUID) error
	// UpdateReceipt は領収書（下書き・差し戻し）の中身を直す。明細は入れ替える（提出したものなら ErrNotDraftable）
	UpdateReceipt(ctx context.Context, fiscalYearID uuid.UUID, r Receipt) error
	// DeleteReceipt は下書き・差し戻しの領収書を明細ごと消す（提出したものなら ErrReceiptNotDeletable）
	DeleteReceipt(ctx context.Context, fiscalYearID, id uuid.UUID) error
	// SubmittedReceiptIDs は、どの提出にも入っている領収書の id（年度）
	SubmittedReceiptIDs(ctx context.Context, fiscalYearID uuid.UUID) (map[uuid.UUID]bool, error)
	// SubmissionRows は年度の提出の一覧（件数と合計つき）
	SubmissionRows(ctx context.Context, fiscalYearID uuid.UUID) ([]SubmissionRow, error)
	// SubmissionReceiptIDs は提出1件に入っている領収書の id
	SubmissionReceiptIDs(ctx context.Context, fiscalYearID, submissionID uuid.UUID) ([]uuid.UUID, error)
	// InsertSubmission は提出を作り、入れる領収書を結ぶ（1つでも二重なら作らない）
	InsertSubmission(ctx context.Context, fiscalYearID, id uuid.UUID, title, payOn string, receiptIDs []uuid.UUID, by uuid.UUID, at time.Time) error
	// UpdateSubmission は作成中の提出の題・振込日・領収書を入れ替える（記録ずみなら ErrSubmissionRecorded）
	UpdateSubmission(ctx context.Context, fiscalYearID, id uuid.UUID, title, payOn string, receiptIDs []uuid.UUID) error
	// RecordSubmission は提出を記録ずみにする（作成中のものだけ）
	RecordSubmission(ctx context.Context, fiscalYearID, id uuid.UUID, by uuid.UUID, at time.Time) error
	// CashFundRows は年度の、後援会から受け取った現金の記録
	CashFundRows(ctx context.Context, fiscalYearID uuid.UUID) ([]CashFundRow, error)
	// CashFundSettlements は年度の精算（部署ごと）
	CashFundSettlements(ctx context.Context, fiscalYearID uuid.UUID) (map[string]CashFundSettlement, error)
	// InsertCashFundSettlement は精算を記録する（記録ずみなら ErrCashFundSettled）
	InsertCashFundSettlement(ctx context.Context, fiscalYearID uuid.UUID, st CashFundSettlement, by uuid.UUID, at time.Time) error
	// InsertCashFund は、後援会から受け取った現金を1件記録する
	InsertCashFund(ctx context.Context, fiscalYearID uuid.UUID, id uuid.UUID, dept string, amount int64, receivedOn string, by uuid.UUID, at time.Time) error
	// SubmitReceipt は下書きの領収書を提出して確認待ちにする（提出した人と日を残す）
	SubmitReceipt(ctx context.Context, fiscalYearID, id uuid.UUID, by uuid.UUID, at time.Time) error
	// SetPaperReceived は紙の原本を受け取ったかを残す
	SetPaperReceived(ctx context.Context, fiscalYearID, id uuid.UUID, received bool) error
	// MarkReceiptReturned は確認待ちの領収書を差し戻す（理由を残す）
	MarkReceiptReturned(ctx context.Context, fiscalYearID, id uuid.UUID, reason string, by uuid.UUID, at time.Time) error
	// MarkReceiptConfirmed は領収書を確定する（番号と確定した人を残す）
	MarkReceiptConfirmed(ctx context.Context, fiscalYearID, id uuid.UUID, no int, by uuid.UUID, at time.Time) error
	// MovementRows は年度の予算の動きを、保存された順に返す（id つき。取り消しに使う）
	MovementRows(ctx context.Context, fiscalYearID uuid.UUID) ([]MovementRow, error)
	// Movement は、id の予算の動き1件を返す
	Movement(ctx context.Context, fiscalYearID, id uuid.UUID) (MovementRow, error)
	// UpsertSource は財源の総額と名前を決める（なければ作る）。名前は既定の財源なら空
	UpsertSource(ctx context.Context, fiscalYearID uuid.UUID, src domain.Source, name string, total int64, at time.Time) error
	// SourceRows は年度の財源の行（作った順）。既定の財源は、行がなければ出ない
	SourceRows(ctx context.Context, fiscalYearID uuid.UUID) ([]SourceRow, error)
	// SourceUsed は財源が、動き・支出・領収書・融通の依頼に1件でもあるか
	SourceUsed(ctx context.Context, fiscalYearID uuid.UUID, src domain.Source) (bool, error)
	// DeleteSource は任意の財源の行を消す（使っていないことは呼ぶ人が確かめる）
	DeleteSource(ctx context.Context, fiscalYearID uuid.UUID, src domain.Source) error
	InsertMovement(ctx context.Context, fiscalYearID uuid.UUID, row MovementRow) error
	InsertSpend(ctx context.Context, fiscalYearID, id uuid.UUID, s domain.Spend, by uuid.UUID, at time.Time) error
}

// Service は予算のユースケース。
type Service struct {
	Store Store
	Now   func() time.Time
	NewID func() uuid.UUID
	// PDF は明細書などの PDF を作る（nil なら PDF は使えない）
	PDF HTMLRenderer
	// Audit は操作履歴（要配慮の値は書かない）。nil なら書かない
	Audit auditport.Recorder
}

// scopeOf は、人の役割から見える範囲と動かせる範囲を決める。どちらもなければ ErrForbidden。
func (s *Service) scopeOf(ctx context.Context, a Actor, fy uuid.UUID) (Scope, error) {
	if a.IsAdmin {
		return Scope{CanManage: true, All: true}, nil
	}
	acc, err := s.Store.Access(ctx, a.PersonID, fy)
	if err != nil {
		return Scope{}, err
	}
	sc := Scope{CanManage: acc.Accounting, All: acc.Accounting || acc.Executive, Depts: map[string]bool{}}
	for _, d := range acc.HeadedDepts {
		sc.Depts[d] = true
	}
	if !sc.All && len(sc.Depts) == 0 {
		return Scope{}, ErrForbidden
	}
	return sc, nil
}

// MyRole は、自分がこの年度の会計で何をできるか。見る権限がなければ空の Scope（エラーにしない）。
func (s *Service) MyRole(ctx context.Context, a Actor, fy uuid.UUID) (Scope, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if errors.Is(err, ErrForbidden) {
		return Scope{}, nil
	}
	return sc, err
}

// manage は、動かす権限があるかを確かめる。
func (s *Service) manage(ctx context.Context, a Actor, fy uuid.UUID) error {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return err
	}
	if !sc.CanManage {
		return ErrForbidden
	}
	return nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}

func (s *Service) newID() uuid.UUID {
	if s.NewID != nil {
		return s.NewID()
	}
	return uuid.New()
}

// SetSourceTotal は財源の総額を決める。配当済みの額を下回る総額は決められない。名前は変えない。
func (s *Service) SetSourceTotal(ctx context.Context, a Actor, fy uuid.UUID, src domain.Source, total int64) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	if !src.Valid() {
		return domain.ErrInvalidSource
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		l, err := s.Store.Ledger(ctx, fy)
		if err != nil {
			return err
		}
		if total < 0 {
			return domain.ErrInvalidAmount
		}
		if err := l.CheckSource(src); err != nil {
			return err
		}
		rows, err := s.Store.SourceRows(ctx, fy)
		if err != nil {
			return err
		}
		name := ""
		for _, r := range rows {
			if r.Source == src {
				name = r.Name
			}
		}
		l.Total[src] = total
		if l.Balance(src, domain.UnallocatedDept) < 0 {
			return domain.ErrInsufficient
		}
		return s.Store.UpsertSource(ctx, fy, src, name, total, s.now())
	})
}

// Allocate は未配当から部署へ配る（配当）。
func (s *Service) Allocate(ctx context.Context, a Actor, fy uuid.UUID, src domain.Source, dept string, amount int64, reason string) (MovementRow, error) {
	m := domain.Movement{Source: src, Kind: domain.KindAllocation, From: domain.UnallocatedDept, To: dept, Amount: amount, Reason: reason}
	return s.record(ctx, a, fy, m)
}

// Transfer は部署から部署へ融通する。同じ財源の中だけ。
func (s *Service) Transfer(ctx context.Context, a Actor, fy uuid.UUID, src domain.Source, from, to string, amount int64, reason string) (MovementRow, error) {
	m := domain.Movement{Source: src, Kind: domain.KindTransfer, From: from, To: to, Amount: amount, Reason: reason}
	return s.record(ctx, a, fy, m)
}

// Reduce は部署の配当を減らして未配当へ戻す（配当の編集）。使った額と融通に出した額より下には減らせない。
func (s *Service) Reduce(ctx context.Context, a Actor, fy uuid.UUID, src domain.Source, dept string, amount int64, reason string) (MovementRow, error) {
	m := domain.Movement{Source: src, Kind: domain.KindReduction, From: dept, To: domain.UnallocatedDept, Amount: amount, Reason: reason}
	return s.record(ctx, a, fy, m)
}

// Reverse は融通を取り消す。元の動きは消さず、逆向きの融通を追記する。
func (s *Service) Reverse(ctx context.Context, a Actor, fy uuid.UUID, id uuid.UUID) (MovementRow, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return MovementRow{}, err
	}
	var out MovementRow
	err := s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		orig, err := s.Store.Movement(ctx, fy, id)
		if err != nil {
			return err
		}
		if orig.Movement.Kind != domain.KindTransfer {
			return ErrNotTransfer
		}
		l, err := s.Store.Ledger(ctx, fy)
		if err != nil {
			return err
		}
		rev := domain.Reversal(orig.Movement)
		if err := l.CheckMovement(rev); err != nil {
			return err
		}
		out = MovementRow{ID: s.newID(), Movement: rev, RequestedBy: a.PersonID, ConfirmedBy: a.PersonID, CreatedAt: s.now()}
		return s.Store.InsertMovement(ctx, fy, out)
	})
	return out, err
}

// ConfirmSpend は部署の支出を確定し、残りから引く。残りを超える支出は確定できない。
func (s *Service) ConfirmSpend(ctx context.Context, a Actor, fy uuid.UUID, sp domain.Spend) (uuid.UUID, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return uuid.Nil, err
	}
	sp.Confirmed = true
	id := s.newID()
	err := s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		l, err := s.Store.Ledger(ctx, fy)
		if err != nil {
			return err
		}
		if err := l.CheckSpend(sp); err != nil {
			return err
		}
		return s.Store.InsertSpend(ctx, fy, id, sp, a.PersonID, s.now())
	})
	return id, err
}

// StaffMember は会計の担当の一人。
type StaffMember struct {
	PersonID    uuid.UUID
	DisplayName string
}

// ErrNotAdmin は、会計の担当を決められるのは管理者だけのとき。
var ErrNotAdmin = errors.New("only an administrator can assign accounting staff")

// ListStaff は年度の会計の担当を返す（全部を見られる人。管理者・会計の担当・委員長）。
func (s *Service) ListStaff(ctx context.Context, a Actor, fy uuid.UUID) ([]StaffMember, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return nil, err
	}
	if !sc.All {
		return nil, ErrForbidden
	}
	return s.Store.ListStaff(ctx, fy)
}

// AddStaff は会計の担当を決める。管理者だけ。
func (s *Service) AddStaff(ctx context.Context, a Actor, fy, person uuid.UUID) error {
	if !a.IsAdmin {
		return ErrNotAdmin
	}
	return s.Store.AddStaff(ctx, fy, person, s.now())
}

// RemoveStaff は会計の担当を外す。管理者だけ。
func (s *Service) RemoveStaff(ctx context.Context, a Actor, fy, person uuid.UUID) error {
	if !a.IsAdmin {
		return ErrNotAdmin
	}
	return s.Store.RemoveStaff(ctx, fy, person)
}

// BudgetView は、その人に見せてよい年度の予算。
type BudgetView struct {
	Scope     Scope
	Ledger    domain.Ledger
	Movements []MovementRow
	DeptNames map[string]string
	Sources   []SourceInfo // 財源（既定の3つ、続けて任意の財源）
}

// Budget は年度の予算の状態を返す。会計の担当・管理者・委員長は全部、部長は自分の部署だけ。
// 部長の場合の絞り込みは、Scope を見て HTTP の層で行う。
func (s *Service) Budget(ctx context.Context, a Actor, fy uuid.UUID) (BudgetView, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return BudgetView{}, err
	}
	l, err := s.Store.Ledger(ctx, fy)
	if err != nil {
		return BudgetView{}, err
	}
	rows, err := s.Store.MovementRows(ctx, fy)
	if err != nil {
		return BudgetView{}, err
	}
	names, err := s.Store.DepartmentNames(ctx)
	if err != nil {
		return BudgetView{}, err
	}
	srcs, err := s.SourceList(ctx, fy)
	if err != nil {
		return BudgetView{}, err
	}
	return BudgetView{Scope: sc, Ledger: l, Movements: rows, DeptNames: names, Sources: srcs}, nil
}

func (s *Service) record(ctx context.Context, a Actor, fy uuid.UUID, m domain.Movement) (MovementRow, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return MovementRow{}, err
	}
	var out MovementRow
	err := s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		l, err := s.Store.Ledger(ctx, fy)
		if err != nil {
			return err
		}
		if err := l.CheckMovement(m); err != nil {
			return err
		}
		out = MovementRow{ID: s.newID(), Movement: m, RequestedBy: a.PersonID, ConfirmedBy: a.PersonID, CreatedAt: s.now()}
		return s.Store.InsertMovement(ctx, fy, out)
	})
	return out, err
}
