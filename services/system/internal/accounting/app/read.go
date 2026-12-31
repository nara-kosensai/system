package app

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// ReceiptReader は、領収書の PDF から下書きの候補を読み取る差し込み口。実装は外（今は Gemini）。
// 鍵がないときは ErrReaderUnavailable を返す。読み取った値は、人が確認して保存するまで保存しない。
type ReceiptReader interface {
	ReadReceipt(ctx context.Context, pdf []byte) (ReadSuggestion, error)
}

var (
	// ErrReaderUnavailable は読み取りが使えないとき（鍵がない・止まっている）。手で入力へ進む。
	ErrReaderUnavailable = errors.New("receipt reader unavailable")
	// ErrReadInvalid は読み取った値の形が決まりに合わないとき。手で入力へ進む。
	ErrReadInvalid = errors.New("receipt read result is invalid")
)

// ReadSuggestion は読み取りの結果（候補）。金額は円、数量は 3 桁までの文字列。
type ReadSuggestion struct {
	Payee       string
	PurchasedOn string // YYYY-MM-DD か空
	AmountYen   int64
	Lines       []ReadLine
}

// ReadLine は読み取った明細 1 行。
type ReadLine struct {
	Kind      string
	Name      string
	Quantity  string
	UnitPrice *int64
	Amount    int64
}

var readKinds = map[string]bool{"item": true, "shipping": true, "discount": true, "point": true, "tax": true}

// ValidateSuggestion は読み取り結果が決まりに合うかを確かめる。合わなければ ErrReadInvalid。
// 合計と明細の和が違うことは、ここでは弾かない（確認の画面で知らせる）。
func ValidateSuggestion(s ReadSuggestion) (ReadSuggestion, error) {
	s.Payee = strings.TrimSpace(s.Payee)
	if utf8.RuneCountInString(s.Payee) > 200 || s.AmountYen < 0 || len(s.Lines) > 200 {
		return s, ErrReadInvalid
	}
	if s.PurchasedOn != "" {
		if _, err := time.Parse(time.DateOnly, s.PurchasedOn); err != nil {
			return s, ErrReadInvalid
		}
	}
	for _, l := range s.Lines {
		if !readKinds[l.Kind] || strings.TrimSpace(l.Name) == "" || utf8.RuneCountInString(l.Name) > 200 || l.Amount < 0 {
			return s, ErrReadInvalid
		}
		if l.Kind == "item" && (l.Quantity == "" || l.UnitPrice == nil || *l.UnitPrice < 0) {
			return s, ErrReadInvalid
		}
	}
	return s, nil
}

// LinesMismatch は、明細がある領収書で、明細の和と合計が違うかを返す（確認の画面の注意に使う）。
func LinesMismatch(amount int64, lines []ReadLine) bool {
	if len(lines) == 0 {
		return false
	}
	var sum int64
	for _, l := range lines {
		sum += l.Amount
	}
	return sum != amount
}
