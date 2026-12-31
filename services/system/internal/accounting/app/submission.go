package app

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrSubmitted は、領収書がすでに別の提出に入っているとき
	ErrSubmitted = errors.New("receipt is already in a submission")
	// ErrNotEligible は、提出に入れられない領収書（確定していない・原本がない）を選んだとき
	ErrNotEligible = errors.New("receipt cannot be submitted yet")
	// ErrNoReceipts は、領収書を1枚も選ばなかったとき
	ErrNoReceipts = errors.New("choose at least one receipt")
	// ErrSubmissionRecorded は、記録ずみの提出を変えようとしたとき
	ErrSubmissionRecorded = errors.New("submission is already recorded")
	// ErrSubmissionInvalid は、題が長すぎる・振込日の形が違うとき
	ErrSubmissionInvalid = errors.New("submission title or pay date is invalid")
)

// SubmissionRow は提出の一覧の1件
type SubmissionRow struct {
	ID           uuid.UUID
	Title        string
	CreatedOn    string
	PayOn        string // 振込日（空なら未定）
	Recorded     bool   // 提出を記録ずみ（false は作成中）
	ReceiptCount int
	AmountYen    int64
}

// Candidate は、提出に選べる（または選べない理由つきの）立替の領収書
type Candidate struct {
	Receipt  Receipt
	Eligible bool
	Reason   string // 選べない理由（選べるときは空）
}

// eligibility は、立替の領収書が提出に入れられるかを決める。
// 決まり: 立替・確定済み・紙の原本なら受け取り済み・まだどの提出にも入っていない。
func eligibility(r Receipt, inSubmission bool) (bool, string) {
	switch {
	case inSubmission:
		return false, "提出済み"
	case r.Status != "confirmed":
		return false, "確定していません"
	case r.OriginalKind == OriginalPaper && !r.PaperReceived:
		return false, "原本が届いていません"
	}
	return true, ""
}

// SubmissionCandidates は、立替の領収書を提出候補として返す（会計の担当・管理者だけ）。
func (s *Service) SubmissionCandidates(ctx context.Context, a Actor, fy uuid.UUID) ([]Candidate, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return nil, err
	}
	all, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return nil, err
	}
	used, err := s.Store.SubmittedReceiptIDs(ctx, fy)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, r := range all {
		if r.PaymentKind != "advance" {
			continue
		}
		ok, reason := eligibility(r, used[r.ID])
		out = append(out, Candidate{Receipt: r, Eligible: ok, Reason: reason})
	}
	return out, nil
}

// CreateSubmission は選んだ領収書を1回の提出にまとめる。任意のタイトル（100 字まで）。
// 選んだものは全部、提出できる状態でなければならない（1つでも違えば何も作らない）。
func (s *Service) CreateSubmission(ctx context.Context, a Actor, fy uuid.UUID, title, payOn string, ids []uuid.UUID) (uuid.UUID, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return uuid.Nil, err
	}
	title = strings.TrimSpace(title)
	if err := checkTitleAndPayOn(title, payOn); err != nil {
		return uuid.Nil, err
	}
	if len(ids) == 0 {
		return uuid.Nil, ErrNoReceipts
	}
	cands, err := s.SubmissionCandidates(ctx, a, fy)
	if err != nil {
		return uuid.Nil, err
	}
	byID := map[uuid.UUID]Candidate{}
	for _, c := range cands {
		byID[c.Receipt.ID] = c
	}
	for _, id := range ids {
		c, ok := byID[id]
		if !ok || !c.Eligible {
			return uuid.Nil, ErrNotEligible
		}
	}
	sid := s.newID()
	if err := s.Store.InsertSubmission(ctx, fy, sid, title, payOn, ids, a.PersonID, s.now()); err != nil {
		return uuid.Nil, err
	}
	return sid, nil
}

// Submissions は年度の提出の一覧（新しい順）
func (s *Service) Submissions(ctx context.Context, a Actor, fy uuid.UUID) ([]SubmissionRow, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return nil, err
	}
	rows, err := s.Store.SubmissionRows(ctx, fy)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].CreatedOn > rows[j].CreatedOn })
	return rows, nil
}

// SubmissionDoc は提出1件の中身（明細書と、立替者ごとの金額に使う）
type SubmissionDoc struct {
	Row      SubmissionRow
	Receipts []Receipt
}

// Submission は提出1件の中身を返す。なければ ErrNotFound。
func (s *Service) Submission(ctx context.Context, a Actor, fy, id uuid.UUID) (SubmissionDoc, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return SubmissionDoc{}, err
	}
	rows, err := s.Store.SubmissionRows(ctx, fy)
	if err != nil {
		return SubmissionDoc{}, err
	}
	var row *SubmissionRow
	for i := range rows {
		if rows[i].ID == id {
			row = &rows[i]
		}
	}
	if row == nil {
		return SubmissionDoc{}, ErrNotFound
	}
	ids, err := s.Store.SubmissionReceiptIDs(ctx, fy, id)
	if err != nil {
		return SubmissionDoc{}, err
	}
	doc := SubmissionDoc{Row: *row}
	for _, rid := range ids {
		r, err := s.Store.Receipt(ctx, fy, rid)
		if err != nil {
			return SubmissionDoc{}, err
		}
		doc.Receipts = append(doc.Receipts, r)
	}
	return doc, nil
}

// PayeeTotal は、立替えた人ごとの合計（提出の中の）
type PayeeTotal struct {
	PayerName string
	Count     int
	AmountYen int64
}

// PayeeTotals は提出の中の領収書を、立替えた人ごとにまとめる（名前順）
func (d SubmissionDoc) PayeeTotals() []PayeeTotal {
	byName := map[string]*PayeeTotal{}
	for _, r := range d.Receipts {
		t := byName[r.PayerName]
		if t == nil {
			t = &PayeeTotal{PayerName: r.PayerName}
			byName[r.PayerName] = t
		}
		t.Count++
		t.AmountYen += r.Amount
	}
	out := make([]PayeeTotal, 0, len(byName))
	for _, t := range byName {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PayerName < out[j].PayerName })
	return out
}

// RecordSubmission は提出を記録する（提出を記録すると、中身は変えられなくなる）
func (s *Service) RecordSubmission(ctx context.Context, a Actor, fy, id uuid.UUID) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	doc, err := s.Submission(ctx, a, fy, id)
	if err != nil {
		return err
	}
	if doc.Row.Recorded {
		return ErrSubmissionRecorded
	}
	return s.Store.RecordSubmission(ctx, fy, id, a.PersonID, s.now())
}

// checkTitleAndPayOn は題（100 字まで）と振込日（空か YYYY-MM-DD）を確かめる
func checkTitleAndPayOn(title, payOn string) error {
	if len([]rune(title)) > 100 {
		return ErrSubmissionInvalid
	}
	if payOn != "" {
		if _, err := time.Parse(time.DateOnly, payOn); err != nil {
			return ErrSubmissionInvalid
		}
	}
	return nil
}

// UpdateSubmission は作成中の提出を変える（題・振込日・領収書）。記録ずみは変えられない。
// 領収書は、この提出に入っているものか、どの提出にも入っていない確定済みのものだけ選べる。
func (s *Service) UpdateSubmission(ctx context.Context, a Actor, fy, id uuid.UUID, title, payOn string, ids []uuid.UUID) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if err := checkTitleAndPayOn(title, payOn); err != nil {
		return err
	}
	if len(ids) == 0 {
		return ErrNoReceipts
	}
	doc, err := s.Submission(ctx, a, fy, id)
	if err != nil {
		return err
	}
	if doc.Row.Recorded {
		return ErrSubmissionRecorded
	}
	ours, err := s.Store.SubmissionReceiptIDs(ctx, fy, id)
	if err != nil {
		return err
	}
	mine := map[uuid.UUID]bool{}
	for _, rid := range ours {
		mine[rid] = true
	}
	used, err := s.Store.SubmittedReceiptIDs(ctx, fy)
	if err != nil {
		return err
	}
	all, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return err
	}
	byID := map[uuid.UUID]Receipt{}
	for _, r := range all {
		byID[r.ID] = r
	}
	for _, rid := range ids {
		r, ok := byID[rid]
		if !ok || r.PaymentKind != "advance" {
			return ErrNotEligible
		}
		inOther := used[rid] && !mine[rid]
		if ok, _ := eligibility(r, inOther); !ok {
			return ErrNotEligible
		}
	}
	return s.Store.UpdateSubmission(ctx, fy, id, title, payOn, ids)
}
