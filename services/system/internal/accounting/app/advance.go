package app

import (
	"context"
	"sort"

	"github.com/google/uuid"
)

// AdvanceTotal は、立て替えた人ごとの合計（立替えの領収書だけ）。確定したものと、確認待ちのもの。
type AdvanceTotal struct {
	PayerID      uuid.UUID
	PayerName    string
	Count        int
	ConfirmedYen int64
	WaitingYen   int64
	// Receipts は、この人の立替の領収書（確認待ちと確定）
	Receipts []AdvanceReceipt
}

// AdvanceReceipt は立替の領収書1件（一覧の詳細に出す）
type AdvanceReceipt struct {
	ID            uuid.UUID
	ReceiptNo     int // 確定したときだけ 1 以上
	Payee         string
	PurchasedOn   string
	Amount        int64
	Status        string // submitted・confirmed
	OriginalKind  string // paper・pdf
	PaperReceived bool
}

// Advances は、立替の領収書を立て替えた人ごとにまとめる（会計の担当・管理者だけ）。下書きは含めない。
// 人の並びは名前順。
func (s *Service) Advances(ctx context.Context, a Actor, fy uuid.UUID) ([]AdvanceTotal, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return nil, err
	}
	all, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return nil, err
	}
	byPayer := map[uuid.UUID]*AdvanceTotal{}
	for _, r := range all {
		if r.PaymentKind != "advance" || r.Status == "draft" || r.Status == "returned" {
			continue
		}
		t := byPayer[r.PayerID]
		if t == nil {
			t = &AdvanceTotal{PayerID: r.PayerID, PayerName: r.PayerName}
			byPayer[r.PayerID] = t
		}
		t.Count++
		t.Receipts = append(t.Receipts, AdvanceReceipt{ID: r.ID, ReceiptNo: r.ReceiptNo, Payee: r.Payee, PurchasedOn: r.PurchasedOn,
			Amount: r.Amount, Status: r.Status, OriginalKind: r.OriginalKind, PaperReceived: r.PaperReceived})
		if r.Status == "confirmed" {
			t.ConfirmedYen += r.Amount
		} else {
			t.WaitingYen += r.Amount
		}
	}
	out := make([]AdvanceTotal, 0, len(byPayer))
	for _, t := range byPayer {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PayerName < out[j].PayerName })
	return out, nil
}
