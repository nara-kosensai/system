package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	domain "github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// 領収書のエラー
var (
	ErrReceiptConfirmed = errors.New("receipt is already confirmed")
	// ErrReceiptTotal は、明細と送料などの和が、領収書の合計と合わないとき
	ErrReceiptTotal = errors.New("receipt lines do not add up to the total")
	// ErrReceiptLine は、明細の行が正しくないとき（数量×単価が金額と合わない、など）
	ErrReceiptLine = errors.New("receipt line is invalid")
	// ErrSelfConfirm は、自分が登録した領収書を自分で確定しようとしたとき
	ErrSelfConfirm = errors.New("cannot confirm your own receipt")
	// ErrReceiptReturned は、差し戻し中の領収書を確定しようとしたとき（直して出し直してから）
	ErrReceiptReturned = errors.New("receipt is returned")
	// ErrNotDraftable は、提出した（確認待ちの）領収書を編集しようとしたとき（差し戻してもらってから直す）
	ErrNotDraftable = errors.New("receipt is submitted and cannot be edited")
	// ErrReceiptNotDraft は、下書きでない領収書を提出しようとしたとき
	ErrReceiptNotDraft = errors.New("receipt is not a draft")
	// ErrReceiptNotSubmitted は、提出していない領収書を確定・差し戻ししようとしたとき
	ErrReceiptNotSubmitted = errors.New("receipt is not submitted")
	// ErrReceiptNotDeletable は、提出した領収書（確認待ち・確定）を削除しようとしたとき
	ErrReceiptNotDeletable = errors.New("receipt is submitted and cannot be deleted")
	// ErrReceiptIncomplete は、提出に必要な項目（購入先・購入日・金額・明細・PDF）が足りないとき
	ErrReceiptIncomplete = errors.New("receipt is incomplete")
	// ErrReceiptDuplicate は、同じ PDF か同じ購入先・日付・金額の領収書がすでにあるとき
	ErrReceiptDuplicate = errors.New("receipt is a duplicate")
)

// 原本の種類
const (
	OriginalPaper = "paper"
	OriginalPDF   = "pdf"
)

// 払い方（計画書の「お金と書類の流れ」）
var paymentKinds = map[string]bool{"advance": true, "invoice": true, "cash_fund": true}

// 明細の行の種類
var lineKinds = map[string]bool{"item": true, "shipping": true, "discount": true, "point": true, "tax": true}

// ReceiptLine は明細の1行。品物は数量と単価を持ち、金額は数量×単価に一致する。送料・値引きなどは金額だけ。
type ReceiptLine struct {
	Seq       int
	Kind      string
	Name      string
	Quantity  string // 小数第3位まで（例: "2" や "1.5"）。品物だけ
	UnitPrice *int64 // 品物だけ
	Amount    int64  // 値引き・ポイントは負の数
	DeptID    string // 明細の部署（空なら領収書の部署）
}

// Receipt は領収書1件。確定すると番号が付き、合計と同じ額の支出になる（支出の id は領収書の id）。
type Receipt struct {
	ID            uuid.UUID
	Source        domain.Source
	DeptID        string
	DeptName      string
	PayerID       uuid.UUID
	PayerName     string
	Payee         string
	Addressee     string // 宛名（領収書の「様」の前）
	DocumentKind  string // receipt・invoice・other
	PurchasedOn   string // 2006-01-02。わからなければ空
	PaymentKind   string // advance・invoice・cash_fund
	Amount        int64
	OriginalKind  string
	PaperReceived bool
	Status        string // draft（下書き）・submitted（確認待ち）・returned（差し戻し）・confirmed（確定）
	ReturnReason  string // 差し戻しの理由（returned のとき）
	ReceiptNo     int    // 確定したときだけ 1 以上
	CreatedBy     uuid.UUID
	CreatedAt     time.Time
	Lines         []ReceiptLine
	FileID        uuid.UUID // 領収書の PDF（files のファイル）
	// DuplicateOf は、同じ PDF か同じ購入先・日付・金額の領収書（見える・見えないにかかわらず id だけ）
	DuplicateOf []uuid.UUID
	// 提出した人と日（確認待ちになったとき）
	SubmittedByName string
	SubmittedOn     string
}

// documentKinds は書類の種類の一覧
var documentKinds = map[string]bool{"receipt": true, "invoice": true, "other": true}

// lineDept は明細の部署（空なら領収書の部署）
func (r Receipt) lineDept(l ReceiptLine) string {
	if l.DeptID != "" {
		return l.DeptID
	}
	return r.DeptID
}

// parseMilli は数量（小数第3位まで）を、千分の一の単位の整数にする
func parseMilli(s string) (int64, bool) {
	whole, frac, hasFrac := strings.Cut(strings.TrimSpace(s), ".")
	if whole == "" || len(frac) > 3 || (hasFrac && frac == "") {
		return 0, false
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 {
		return 0, false
	}
	for len(frac) < 3 {
		frac += "0"
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, false
	}
	return w*1000 + f, true
}

// checkLines は明細の形と、和が合計に合うかを確かめる
func checkLines(lines []ReceiptLine, total int64) error {
	if len(lines) == 0 || len(lines) > 200 {
		return ErrReceiptLine
	}
	var sum int64
	for i, l := range lines {
		if l.Seq != i+1 || !lineKinds[l.Kind] || strings.TrimSpace(l.Name) == "" {
			return ErrReceiptLine
		}
		if l.Kind == "item" {
			q, ok := parseMilli(l.Quantity)
			if !ok || q <= 0 || l.UnitPrice == nil || *l.UnitPrice < 0 {
				return ErrReceiptLine
			}
			// 金額は数量×単価に一致する（千分の一の単位で比べる。端数は持たない）
			if q*(*l.UnitPrice) != l.Amount*1000 {
				return ErrReceiptLine
			}
		} else if l.Quantity != "" || l.UnitPrice != nil {
			return ErrReceiptLine
		}
		sum += l.Amount
	}
	if sum != total {
		return ErrReceiptTotal
	}
	return nil
}

// canRegister は、人がこの部署の領収書を登録できるか。委員長・副委員長（全部署）、会計、部長（自分の部署）
func canRegister(sc Scope, dept string) bool {
	return sc.CanManage || sc.All || sc.Depts[dept]
}

// RegisterReceipt は領収書を登録する（下書き）。明細の和が合計と合わなければ登録しない。
func (s *Service) RegisterReceipt(ctx context.Context, a Actor, fy uuid.UUID, r Receipt) (Receipt, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return Receipt{}, err
	}
	if !r.Source.Valid() {
		return Receipt{}, domain.ErrInvalidSource
	}
	if r.Amount < 0 {
		return Receipt{}, domain.ErrInvalidAmount
	}
	if r.DeptID == "" || r.DeptID == domain.UnallocatedDept || r.PayerID == uuid.Nil {
		return Receipt{}, domain.ErrInvalidMovement
	}
	if !canRegister(sc, r.DeptID) {
		return Receipt{}, ErrForbidden
	}
	if r.OriginalKind != OriginalPaper && r.OriginalKind != OriginalPDF {
		return Receipt{}, domain.ErrInvalidMovement
	}
	if !paymentKinds[r.PaymentKind] {
		return Receipt{}, domain.ErrInvalidMovement
	}
	// 下書きは PDF と基本の項目だけでよい。金額か明細を入れたときは、和が合うことを確かめる
	if r.Amount > 0 || len(r.Lines) > 0 {
		if err := checkLines(r.Lines, r.Amount); err != nil {
			return Receipt{}, err
		}
	}
	if r.DocumentKind == "" {
		r.DocumentKind = "receipt"
	}
	if !documentKinds[r.DocumentKind] || len([]rune(r.Addressee)) > 200 {
		return Receipt{}, domain.ErrInvalidMovement
	}
	r.ID = s.newID()
	r.Status = "draft"
	r.ReceiptNo = 0
	r.CreatedBy = a.PersonID
	r.CreatedAt = s.now()
	// 任意の財源が年度にあることを、年度の財源の変更と直列にして確かめてから保存する
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		if err := s.requireSource(ctx, fy, r.Source); err != nil {
			return err
		}
		return s.Store.InsertReceipt(ctx, fy, r)
	})
	if err != nil {
		return Receipt{}, err
	}
	return r, nil
}

// UpdateReceipt は、登録した本人が下書き・差し戻しの領収書を直す。直したあとは下書きになる。
// 金額か明細を入れるときは、和が合うことを確かめる。提出したあとは、差し戻されるまで直せない。
func (s *Service) UpdateReceipt(ctx context.Context, a Actor, fy, id uuid.UUID, in Receipt) (Receipt, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return Receipt{}, err
	}
	r, err := s.Store.Receipt(ctx, fy, id)
	if err != nil {
		return Receipt{}, err
	}
	if !visible(sc, a, r) {
		return Receipt{}, ErrNotFound
	}
	if r.CreatedBy != a.PersonID {
		return Receipt{}, ErrForbidden
	}
	if r.Status == "confirmed" {
		return Receipt{}, ErrReceiptConfirmed
	}
	if r.Status == "submitted" {
		return Receipt{}, ErrNotDraftable
	}
	if in.Amount < 0 {
		return Receipt{}, domain.ErrInvalidAmount
	}
	if in.Amount > 0 || len(in.Lines) > 0 {
		if err := checkLines(in.Lines, in.Amount); err != nil {
			return Receipt{}, err
		}
	}
	if !sc.CanManage && !sc.All && !canRegister(sc, in.DeptID) {
		return Receipt{}, ErrForbidden
	}
	if in.OriginalKind != OriginalPaper && in.OriginalKind != OriginalPDF {
		return Receipt{}, domain.ErrInvalidMovement
	}
	if !paymentKinds[in.PaymentKind] {
		return Receipt{}, domain.ErrInvalidMovement
	}
	next := r
	next.Source, next.DeptID, next.PayerID = in.Source, in.DeptID, in.PayerID
	next.Payee, next.PurchasedOn, next.PaymentKind = in.Payee, in.PurchasedOn, in.PaymentKind
	next.Addressee, next.DocumentKind = in.Addressee, in.DocumentKind
	if next.DocumentKind == "" {
		next.DocumentKind = "receipt"
	}
	if !documentKinds[next.DocumentKind] || len([]rune(next.Addressee)) > 200 {
		return Receipt{}, domain.ErrInvalidMovement
	}
	next.Amount, next.OriginalKind, next.PaperReceived = in.Amount, in.OriginalKind, in.PaperReceived
	next.Lines = in.Lines
	if in.FileID != uuid.Nil {
		next.FileID = in.FileID
	}
	next.Status, next.ReturnReason = "draft", ""
	next.DuplicateOf = nil
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		if err := s.requireSource(ctx, fy, next.Source); err != nil {
			return err
		}
		return s.Store.UpdateReceipt(ctx, fy, next)
	})
	if err != nil {
		return Receipt{}, err
	}
	return next, nil
}

// CanDelete は、この人がこの領収書を削除できるか（登録した本人だけ。提出する前と、差し戻されたあとだけ）。
func (r Receipt) CanDelete(a Actor) bool {
	return r.CreatedBy == a.PersonID && (r.Status == "draft" || r.Status == "returned")
}

// DeleteReceipt は、登録した本人が下書き・差し戻しの領収書を削除する。提出したもの（確認待ち・確定）は削除できない。
// PDF は、どこからも使われなくなるので、添付の後始末（files）が片づける。
func (s *Service) DeleteReceipt(ctx context.Context, a Actor, fy, id uuid.UUID) error {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return err
	}
	r, err := s.Store.Receipt(ctx, fy, id)
	if err != nil {
		return err
	}
	if !visible(sc, a, r) {
		return ErrNotFound
	}
	if r.CreatedBy != a.PersonID {
		return ErrForbidden
	}
	if !r.CanDelete(a) {
		return ErrReceiptNotDeletable
	}
	return s.Store.DeleteReceipt(ctx, fy, id)
}

// ReturnReceipt は、会計の担当・管理者が確認待ちの領収書を理由つきで差し戻す。
func (s *Service) ReturnReceipt(ctx context.Context, a Actor, fy, id uuid.UUID, reason string) (Receipt, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return Receipt{}, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 500 {
		return Receipt{}, domain.ErrInvalidMovement
	}
	r, err := s.Store.Receipt(ctx, fy, id)
	if err != nil {
		return Receipt{}, err
	}
	if r.Status == "confirmed" {
		return Receipt{}, ErrReceiptConfirmed
	}
	if r.Status != "submitted" {
		return Receipt{}, ErrReceiptNotSubmitted
	}
	if err := s.Store.MarkReceiptReturned(ctx, fy, id, reason, a.PersonID, s.now()); err != nil {
		return Receipt{}, err
	}
	r.Status, r.ReturnReason = "returned", reason
	return r, nil
}

// SubmitReceipt は、下書きの領収書を確認待ちにする。登録した本人だけが出せる。
// 購入先・購入日・金額・明細（和が合う）・PDF がそろっていて、同じものがまだなければ出せる。
func (s *Service) SubmitReceipt(ctx context.Context, a Actor, fy, id uuid.UUID) (Receipt, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return Receipt{}, err
	}
	r, err := s.Store.Receipt(ctx, fy, id)
	if err != nil {
		return Receipt{}, err
	}
	if !visible(sc, a, r) {
		return Receipt{}, ErrNotFound
	}
	if r.CreatedBy != a.PersonID {
		return Receipt{}, ErrForbidden
	}
	if r.Status != "draft" {
		return Receipt{}, ErrReceiptNotDraft
	}
	if r.Payee == "" || r.PurchasedOn == "" || r.Amount <= 0 || len(r.Lines) == 0 || r.FileID == uuid.Nil {
		return Receipt{}, ErrReceiptIncomplete
	}
	if err := checkLines(r.Lines, r.Amount); err != nil {
		return Receipt{}, err
	}
	sameFile, _, err := s.duplicates(ctx, fy, r, func(o Receipt) bool { return o.Status != "draft" })
	if err != nil {
		return Receipt{}, err
	}
	if len(sameFile) > 0 {
		return Receipt{}, ErrReceiptDuplicate
	}
	if err := s.Store.SubmitReceipt(ctx, fy, id, a.PersonID, s.now()); err != nil {
		return Receipt{}, err
	}
	r.Status = "submitted"
	return r, nil
}

// SetPaperReceived は、紙の原本を受け取ったかを残す。会計の担当・管理者だけ。紙の原本の領収書だけに使う。
func (s *Service) SetPaperReceived(ctx context.Context, a Actor, fy, id uuid.UUID, received bool) (Receipt, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return Receipt{}, err
	}
	r, err := s.Store.Receipt(ctx, fy, id)
	if err != nil {
		return Receipt{}, err
	}
	if r.OriginalKind != OriginalPaper {
		return Receipt{}, ErrReceiptLine
	}
	if err := s.Store.SetPaperReceived(ctx, fy, id, received); err != nil {
		return Receipt{}, err
	}
	r.PaperReceived = received
	return r, nil
}

// duplicates は、別の領収書との重なりを返す。同じ PDF（止める）と、同じ購入先・購入日・金額（止めない。
// 同じ店で同じ額を2回買うこともあるので、会計の担当が見て確定する）。対象は関数 want が選ぶもの
// （提出は流れに乗っているもの、確定は確定したもの、詳細は全部）。
func (s *Service) duplicates(ctx context.Context, fy uuid.UUID, r Receipt, want func(Receipt) bool) (sameFile, sameBody []uuid.UUID, err error) {
	all, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return nil, nil, err
	}
	for _, o := range all {
		if o.ID == r.ID || !want(o) {
			continue
		}
		if r.FileID != uuid.Nil && o.FileID == r.FileID {
			sameFile = append(sameFile, o.ID)
			continue
		}
		if r.Payee != "" && o.Payee == r.Payee && o.PurchasedOn == r.PurchasedOn && o.PurchasedOn != "" && o.Amount == r.Amount && o.Amount > 0 {
			sameBody = append(sameBody, o.ID)
		}
	}
	return sameFile, sameBody, nil
}

// visible は、この人に領収書が見えるか。全部見られる人と、部長（自分の部署と自分の登録）
func visible(sc Scope, a Actor, r Receipt) bool {
	return sc.All || sc.CanManage || sc.Depts[r.DeptID] || r.CreatedBy == a.PersonID
}

// Receipts は年度の領収書の一覧（作った順）。見える範囲だけ。
func (s *Service) Receipts(ctx context.Context, a Actor, fy uuid.UUID) ([]Receipt, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return nil, err
	}
	all, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return nil, err
	}
	out := make([]Receipt, 0, len(all))
	for _, r := range all {
		if visible(sc, a, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Receipt は領収書1件（明細つき）。見えない人には ErrNotFound（ある事を知らせない）。
func (s *Service) Receipt(ctx context.Context, a Actor, fy, id uuid.UUID) (Receipt, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return Receipt{}, err
	}
	r, err := s.Store.Receipt(ctx, fy, id)
	if err != nil {
		return Receipt{}, err
	}
	if !visible(sc, a, r) {
		return Receipt{}, ErrNotFound
	}
	file, body, err := s.duplicates(ctx, fy, r, func(Receipt) bool { return true })
	if err != nil {
		return Receipt{}, err
	}
	r.DuplicateOf = append(file, body...)
	return r, nil
}

// ConfirmReceipt は領収書を確定する。番号を付け、部署ごとに残りから支出として引く。残りが足りなければ確定できない（融通してから）。
// 決まり: 自分が登録したものは自分では確定できない。会計の担当・管理者は、ほかの人のものを確定できる。
// 委員長・副委員長は、会計の担当が自分で立て替えたものだけ確定できる。
func (s *Service) ConfirmReceipt(ctx context.Context, a Actor, fy, id uuid.UUID) (Receipt, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return Receipt{}, err
	}
	var out Receipt
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		r, err := s.Store.Receipt(ctx, fy, id)
		if err != nil {
			return err
		}
		if r.Status == "returned" {
			return ErrReceiptReturned
		}
		if r.Status == "confirmed" {
			return ErrReceiptConfirmed
		}
		if r.Status != "submitted" {
			return ErrReceiptNotSubmitted
		}
		if r.Amount <= 0 || len(r.Lines) == 0 {
			return ErrReceiptLine
		}
		if err := checkLines(r.Lines, r.Amount); err != nil {
			return err
		}
		if r.CreatedBy == a.PersonID {
			return ErrSelfConfirm
		}
		sameFile, _, err := s.duplicates(ctx, fy, r, func(o Receipt) bool { return o.Status == "confirmed" })
		if err != nil {
			return err
		}
		if len(sameFile) > 0 {
			return ErrReceiptDuplicate
		}
		if !sc.CanManage {
			// 委員長・副委員長は、会計の担当が立て替えたものだけ
			creator, err := s.Store.Access(ctx, r.CreatedBy, fy)
			if err != nil {
				return err
			}
			if !sc.All || !creator.Accounting {
				return ErrForbidden
			}
		}
		// 部署ごとの支出（明細の部署を合わせる）
		byDept := map[string]int64{}
		var order []string
		for _, l := range r.Lines {
			d := r.lineDept(l)
			if _, ok := byDept[d]; !ok {
				order = append(order, d)
			}
			byDept[d] += l.Amount
		}
		l, err := s.Store.Ledger(ctx, fy)
		if err != nil {
			return err
		}
		for _, d := range order {
			if err := l.CheckSpend(domain.Spend{Source: r.Source, Dept: d, Amount: byDept[d], Confirmed: true}); err != nil {
				return err
			}
		}
		no, err := s.Store.NextReceiptNo(ctx, fy)
		if err != nil {
			return err
		}
		now := s.now()
		if err := s.Store.MarkReceiptConfirmed(ctx, fy, id, no, a.PersonID, now); err != nil {
			return err
		}
		for _, d := range order {
			spendID := s.newID()
			sp := domain.Spend{Source: r.Source, Dept: d, Amount: byDept[d], Confirmed: true}
			if err := s.Store.InsertSpend(ctx, fy, spendID, sp, a.PersonID, now); err != nil {
				return err
			}
			if err := s.Store.LinkSpend(ctx, spendID, id); err != nil {
				return err
			}
		}
		r.Status = "confirmed"
		r.ReceiptNo = no
		out = r
		return nil
	})
	return out, err
}
