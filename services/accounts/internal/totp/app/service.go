// Package app は2段階認証（TOTP）の登録・解除・リカバリーコード（SPEC-05 の 05-FR-02〜09、05-FR-17 の通知を除く）。
package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	qrcode "github.com/skip2/go-qrcode"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/totp/domain"
)

// AuditActor は操作履歴に書く本人の情報（要求から作る）。
type AuditActor struct {
	Person    uuid.UUID
	Session   uuid.UUID
	RequestID string
	IP        string
}

func (s *Service) audit(ctx context.Context, a *AuditActor, action, result string) error {
	e := auditport.Event{Action: action, ResourceKind: "totp", ResourceID: "", Result: result}
	if a != nil {
		e.ActorPersonID, e.ActorSessionID = a.Person, a.Session
		e.RequestID, e.IP = a.RequestID, a.IP
	}
	return s.Audit.Record(ctx, e)
}

// Factor は利用者の TOTP の登録（確定前も含む）。
type Factor struct {
	PersonID     uuid.UUID
	SecretEnc    []byte
	LastUsedStep *int64
	FailedCount  int
	LockedUntil  *time.Time
	ConfirmedAt  *time.Time
	CreatedAt    time.Time
}

// Store は永続化。見つからないときは ErrNotFound を返す。
type Store interface {
	Factor(ctx context.Context, person uuid.UUID) (*Factor, error)
	// PutPending は未確定の登録を作り直す（確定済みのものは上書きしない）。
	PutPending(ctx context.Context, f Factor) error
	// Confirm は確定し、リカバリーコード（第1世代）を入れる。
	Confirm(ctx context.Context, person uuid.UUID, at time.Time, codes [][]byte) error
	// SetFailure は失敗の回数と止める期限を書く。
	SetFailure(ctx context.Context, person uuid.UUID, failed int, lockedUntil *time.Time) error
	// Delete は登録とリカバリーコードを消す。
	Delete(ctx context.Context, person uuid.UUID) error
	// ReplaceCodes は古いリカバリーコードをすべて無効にして、新しい世代を入れる（05-FR-09）。
	ReplaceCodes(ctx context.Context, person uuid.UUID, codes [][]byte) error
	// AcceptStep は受け付けたステップを記録し、失敗の回数と止めた期限を戻す（05-FR-05）。
	AcceptStep(ctx context.Context, person uuid.UUID, step int64) error
	// ConsumeRecoveryCode は現行の世代の未使用のコードを1つ使用済みにする。無ければ false。
	ConsumeRecoveryCode(ctx context.Context, person uuid.UUID, hash []byte, now time.Time) (bool, error)
	// UnusedCodes は現行の世代の未使用のコードの数を返す（05-FR-16）。
	UnusedCodes(ctx context.Context, person uuid.UUID) (int, error)
}

// Service はユースケース。
type Service struct {
	Store  Store
	Runner tx.Runner
	Clock  clock.Clock
	Sealer crypto.Envelope
	Audit  auditport.Recorder
	Log    *slog.Logger
	// Issuer は QR と URI に出す表示用の名前（「高専祭」。アカウント名は本人のメール）
	Account func(ctx context.Context, person uuid.UUID) (string, error)
}

// Begin は登録を始める（05-FR-03）。QR の SVG と手入力のキーを返す。確定は Confirm で。
type Begin struct {
	OTPAuthURI string
	Base32     string
	QRSVG      string
}

// Begin は未確定の登録を作る。確定済みなら ErrAlreadyOn（05-FR-04: 作り直しは解除してから）。
func (s *Service) Begin(ctx context.Context, person uuid.UUID) (*Begin, error) {
	now := s.Clock.Now()
	if f, err := s.Store.Factor(ctx, person); err == nil && f.ConfirmedAt != nil {
		return nil, domain.ErrAlreadyOn
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	secret, err := domain.NewSecret()
	if err != nil {
		return nil, err
	}
	enc, err := s.Sealer.Seal(ctx, crypto.PurposeTOTP, secret)
	if err != nil {
		return nil, err
	}
	if err := s.Store.PutPending(ctx, Factor{PersonID: person, SecretEnc: enc, CreatedAt: now}); err != nil {
		return nil, err
	}
	account, err := s.Account(ctx, person)
	if err != nil {
		return nil, err
	}
	uri := domain.OTPAuthURI(secret, account)
	svg, err := qrSVG(uri)
	if err != nil {
		return nil, err
	}
	return &Begin{OTPAuthURI: uri, Base32: domain.Base32(secret), QRSVG: svg}, nil
}

// Confirm は登録を確定する。コードを1回入力して正しければ、リカバリーコード10個を返す（一度だけ表示）。
// 失敗の回数は、エラーを返しても残す必要があるため、トランザクションの外で書く（05-FR-07）。
func (s *Service) Confirm(ctx context.Context, person uuid.UUID, code string, actor *AuditActor) ([]string, error) {
	now := s.Clock.Now()
	f, err := s.Store.Factor(ctx, person)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotConfigured
	}
	if err != nil {
		return nil, err
	}
	if f.ConfirmedAt != nil {
		return nil, domain.ErrAlreadyOn
	}
	// 05-FR-03: 未確定のまま30分過ぎたら消す
	if now.Sub(f.CreatedAt) > domain.PendingTTL {
		if err := s.Store.Delete(ctx, person); err != nil {
			return nil, err
		}
		return nil, domain.ErrNotConfigured
	}
	step, err := s.check(ctx, f, code, now, nil)
	if err != nil {
		return nil, err
	}
	codes, hashes, err := newCodes()
	if err != nil {
		return nil, err
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		// 登録に使ったコードは、そのステップの間はログインにも使わせない（05-FR-05）
		if err := s.Store.AcceptStep(ctx, person, step); err != nil {
			return err
		}
		if err := s.Store.Confirm(ctx, person, now, hashes); err != nil {
			return err
		}
		return s.audit(ctx, actor, "totp.enroll", "success")
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// Delete は登録を解除する（05-FR-15。本人のステップアップは呼び出し側の認可で確かめる）。
func (s *Service) Delete(ctx context.Context, person uuid.UUID, actor *AuditActor) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		f, err := s.Store.Factor(ctx, person)
		if errors.Is(err, domain.ErrNotFound) || (err == nil && f.ConfirmedAt == nil) {
			return domain.ErrNotConfigured
		}
		if err != nil {
			return err
		}
		if err := s.Store.Delete(ctx, person); err != nil {
			return err
		}
		return s.audit(ctx, actor, "totp.delete", "success")
	})
}

// RegenerateCodes はリカバリーコードを作り直す（05-FR-09。古いものはすべて無効）。
func (s *Service) RegenerateCodes(ctx context.Context, person uuid.UUID, actor *AuditActor) ([]string, error) {
	var out []string
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		f, err := s.Store.Factor(ctx, person)
		if errors.Is(err, domain.ErrNotFound) || (err == nil && f.ConfirmedAt == nil) {
			return domain.ErrNotConfigured
		}
		if err != nil {
			return err
		}
		codes, hashes, err := newCodes()
		if err != nil {
			return err
		}
		if err := s.Store.ReplaceCodes(ctx, person, hashes); err != nil {
			return err
		}
		out = codes
		return s.audit(ctx, actor, "totp.recovery_codes.regenerate", "success")
	})
	return out, err
}

// VerifyLogin は、ログインの2つ目の要素として TOTP のコードを検査する（05-FR-10・11）。
// 確定済みの登録がなければ ErrNotConfigured。
func (s *Service) VerifyLogin(ctx context.Context, person uuid.UUID, code string) error {
	f, err := s.confirmed(ctx, person)
	if err != nil {
		return err
	}
	step, err := s.check(ctx, f, code, s.Clock.Now(), f.LastUsedStep)
	if err != nil {
		return err
	}
	if err := s.Store.AcceptStep(ctx, person, step); err != nil {
		return err
	}
	return nil
}

// UseRecoveryCode は、ログインの2つ目の要素としてリカバリーコードを1回使う（05-FR-08・11）。
// 間違いは TOTP と同じ回数に数える（5回で15分止める）。
func (s *Service) UseRecoveryCode(ctx context.Context, person uuid.UUID, code string) error {
	now := s.Clock.Now()
	f, err := s.confirmed(ctx, person)
	if err != nil {
		return err
	}
	if f.LockedUntil != nil && now.Before(*f.LockedUntil) {
		return domain.ErrLocked
	}
	ok, err := s.Store.ConsumeRecoveryCode(ctx, person, domain.HashRecoveryCode(code), now)
	if err != nil {
		return err
	}
	if !ok {
		return s.recordFailure(ctx, f, now)
	}
	return s.Store.SetFailure(ctx, person, 0, nil)
}

// RecoveryCodesLeft は、使えるリカバリーコード（現行の世代で未使用のもの）の数を返す（05-FR-16）。
func (s *Service) RecoveryCodesLeft(ctx context.Context, person uuid.UUID) (int, error) {
	return s.Store.UnusedCodes(ctx, person)
}

// Enrolled は確定済みの TOTP があるかを返す（ログインの2つ目の要素を求めるかの判定）。
func (s *Service) Enrolled(ctx context.Context, person uuid.UUID) (bool, error) {
	f, err := s.Store.Factor(ctx, person)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return f.ConfirmedAt != nil, nil
}

func (s *Service) confirmed(ctx context.Context, person uuid.UUID) (*Factor, error) {
	f, err := s.Store.Factor(ctx, person)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && f.ConfirmedAt == nil) {
		return nil, domain.ErrNotConfigured
	}
	if err != nil {
		return nil, err
	}
	return f, nil
}

// check はコードを検査し、受け付けたステップを返す。失敗は回数に数え、5回で15分止める（05-FR-07）。
// 止まっている間は比べない。last が同じか古いステップなら再利用として ErrReplayed を返す（05-FR-05）。
func (s *Service) check(ctx context.Context, f *Factor, code string, now time.Time, last *int64) (int64, error) {
	if f.LockedUntil != nil && now.Before(*f.LockedUntil) {
		return 0, domain.ErrLocked
	}
	secret, err := s.Sealer.Open(ctx, crypto.PurposeTOTP, f.SecretEnc)
	if err != nil {
		return 0, err
	}
	step, err := domain.Verify(secret, code, now, last)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidCode) {
			return 0, s.recordFailure(ctx, f, now)
		}
		return 0, err
	}
	return step, nil
}

// recordFailure は失敗を1回数える。上限に達したら止めて ErrLocked を返す。
func (s *Service) recordFailure(ctx context.Context, f *Factor, now time.Time) error {
	failed := f.FailedCount + 1
	var until *time.Time
	if failed >= domain.MaxFailures {
		t := now.Add(domain.LockFor)
		until = &t
		failed = 0
	}
	if err := s.Store.SetFailure(ctx, f.PersonID, failed, until); err != nil {
		return err
	}
	if until != nil {
		return domain.ErrLocked
	}
	return domain.ErrInvalidCode
}

func newCodes() ([]string, [][]byte, error) {
	codes := make([]string, 0, domain.RecoveryCodeCount)
	hashes := make([][]byte, 0, domain.RecoveryCodeCount)
	for range domain.RecoveryCodeCount {
		c, err := domain.NewRecoveryCode()
		if err != nil {
			return nil, nil, err
		}
		codes = append(codes, c)
		hashes = append(hashes, domain.HashRecoveryCode(c))
	}
	return codes, hashes, nil
}

// qrSVG は URI を QR コードの SVG にする（05-FR-03: サーバーで作る）。
func qrSVG(uri string) (string, error) {
	q, err := qrcode.New(uri, qrcode.Medium)
	if err != nil {
		return "", err
	}
	bm := q.Bitmap()
	n := len(bm)
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="認証アプリ用の QR コード">`, n+8, n+8)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/>`, n+8, n+8)
	for y, row := range bm {
		for x, on := range row {
			if on {
				fmt.Fprintf(&b, `<rect x="%d" y="%d" width="1" height="1"/>`, x+4, y+4)
			}
		}
	}
	b.WriteString(`</svg>`)
	return strings.TrimSpace(b.String()), nil
}
