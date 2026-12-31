// Package app は Buddycom の利用の許可の写し（KOS から同期する）の操作。SAML の判定は saml が、この写しを読んで行う。
package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/services/accounts/internal/buddycom/domain"
)

// ErrPersonNotFound は同期の対象の人が Kosensai ID にいないとき（KOS の人と、ID の人が一致していない）。
var ErrPersonNotFound = errors.New("buddycom: person not found")

// ErrTenantNotSet はテナントのドメインがまだ設定されていないとき（SAML の応答は作らない。fail closed）。
var ErrTenantNotSet = errors.New("buddycom: tenant domain is not set")

// LoginRecord は Buddycom へのログインの発行・拒否の記録（buddycom_login）。
type LoginRecord struct {
	ID            uuid.UUID // 記録の id（新しく書くときは空でよい）
	EntitlementID *uuid.UUID
	PersonID      uuid.UUID
	Result        string // issued | denied
	Reason        string
	SessionID     *uuid.UUID
	At            time.Time
}

// Store は写しの永続化。
type Store interface {
	AccountExists(ctx context.Context, person uuid.UUID) (bool, error)
	// ReplaceFor は人の割り当ての全体を置き換える（同じトランザクションで）
	ReplaceFor(ctx context.Context, person uuid.UUID, items []domain.Entitlement, now time.Time) error
	DeleteFor(ctx context.Context, person uuid.UUID) error
	ListFor(ctx context.Context, person uuid.UUID) ([]domain.Entitlement, error)
	Tenant(ctx context.Context) (string, error)
	SetTenant(ctx context.Context, domainName string) error
	RecordLogin(ctx context.Context, in LoginRecord) error
	Logins(ctx context.Context, person uuid.UUID, limit int) ([]LoginRecord, error)
}

// Service は KOS からの同期（全体の置き換え・削除・テナント）と、ログインの記録の読み出し。
type Service struct {
	Store Store
	Clock clock.Clock
}

// Replace は人の割り当ての全体を、渡されたものに置き換える（KOS の正を写す。空の配列なら全部消す）。
// 人がいなければ ErrPersonNotFound。中身が規則に反する項目が1つでもあれば、何も変えない。
func (s *Service) Replace(ctx context.Context, person uuid.UUID, items []domain.Entitlement) error {
	for i := range items {
		if items[i].PersonID != person.String() {
			return domain.ErrInvalid
		}
		if err := items[i].Validate(); err != nil {
			return err
		}
	}
	ok, err := s.Store.AccountExists(ctx, person)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPersonNotFound
	}
	return s.Store.ReplaceFor(ctx, person, items, s.Clock.Now())
}

// Delete は人の割り当てを全部消す（KOS で割り当てがなくなった人）。
func (s *Service) Delete(ctx context.Context, person uuid.UUID) error {
	ok, err := s.Store.AccountExists(ctx, person)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPersonNotFound
	}
	return s.Store.DeleteFor(ctx, person)
}

// Usable は人が今使ってよい ID（承認済み・未取り消し・有効期間と配布期間の中。08-FR-20・26）。
func (s *Service) Usable(ctx context.Context, person uuid.UUID, now time.Time) ([]domain.Entitlement, error) {
	all, err := s.Store.ListFor(ctx, person)
	if err != nil {
		return nil, err
	}
	var out []domain.Entitlement
	for _, e := range all {
		if e.Active(now) && e.WindowOpen(now) {
			out = append(out, e)
		}
	}
	return out, nil
}

// Unapproved は、有効期間の中で KOS がまだ承認していない割り当てがあるか（拒否の理由を分けるため。08-FR-26）。
func (s *Service) Unapproved(ctx context.Context, person uuid.UUID, now time.Time) (bool, error) {
	all, err := s.Store.ListFor(ctx, person)
	if err != nil {
		return false, err
	}
	for _, e := range all {
		if !e.Approved && !e.Revoked && e.InValidity(now) {
			return true, nil
		}
	}
	return false, nil
}

// WindowClosed は、使える割り当て（承認済み・未取り消し・有効期間の中）はあるのに、どれも配布期間の外にあるか（period-closed。08-FR-20）。
func (s *Service) WindowClosed(ctx context.Context, person uuid.UUID, now time.Time) (bool, error) {
	all, err := s.Store.ListFor(ctx, person)
	if err != nil {
		return false, err
	}
	any := false
	for _, e := range all {
		if !e.Active(now) {
			continue
		}
		any = true
		if e.WindowOpen(now) {
			return false, nil
		}
	}
	return any, nil
}

// List は人の割り当ての写し（KOS の画面の確認に使う）。
func (s *Service) List(ctx context.Context, person uuid.UUID) ([]domain.Entitlement, error) {
	return s.Store.ListFor(ctx, person)
}

// SetTenant はテナントのドメインを設定する（NameID の @ より後ろ）。
func (s *Service) SetTenant(ctx context.Context, domainName string) error {
	if domainName == "" || len(domainName) > 253 {
		return domain.ErrInvalid
	}
	return s.Store.SetTenant(ctx, domainName)
}

// TenantDomain は設定されているテナントのドメイン。未設定なら ErrTenantNotSet。
func (s *Service) TenantDomain(ctx context.Context) (string, error) {
	d, err := s.Store.Tenant(ctx)
	if err != nil {
		return "", err
	}
	if d == "" {
		return "", ErrTenantNotSet
	}
	return d, nil
}

// Logins は人のログインの記録（新しい順）。KOS の人のページで読む。
func (s *Service) Logins(ctx context.Context, person uuid.UUID, limit int) ([]LoginRecord, error) {
	return s.Store.Logins(ctx, person, limit)
}

// RecordLogin は Buddycom のログインの記録（発行・拒否）を書く。応答と同じトランザクションで呼ばれる。
func (s *Service) RecordLogin(ctx context.Context, in LoginRecord) error {
	if in.At.IsZero() {
		in.At = s.Clock.Now()
	}
	return s.Store.RecordLogin(ctx, in)
}
