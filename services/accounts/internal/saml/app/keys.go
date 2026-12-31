package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// KeyView は署名鍵の一覧の1件（秘密鍵は含まない。08-FR-42）。
type KeyView struct {
	ID        uuid.UUID
	State     string
	CertPEM   string
	NotBefore time.Time
	NotAfter  time.Time
	CreatedAt time.Time
	// Valid は今の時刻が有効期間の中か
	Valid bool
}

// ListKeys は署名鍵の一覧（作った順）。
func (s *Service) ListKeys(ctx context.Context) ([]KeyView, error) {
	keys, err := s.Store.Keys(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]KeyView, 0, len(keys))
	for _, k := range keys {
		out = append(out, keyView(k, now))
	}
	return out, nil
}

func keyView(k SigningKey, now time.Time) KeyView {
	return KeyView{ID: k.ID, State: k.State, CertPEM: k.CertPEM, NotBefore: k.NotBefore, NotAfter: k.NotAfter,
		CreatedAt: k.CreatedAt, Valid: !now.Before(k.NotBefore) && now.Before(k.NotAfter)}
}

// PrepareKey は次の鍵を作る（準備。08-FR-42）。準備中の鍵は一度に一つ。作った鍵は、メタデータに並んで出る。
func (s *Service) PrepareKey(ctx context.Context, c port.Caller) (KeyView, error) {
	if s.Env == nil {
		return KeyView{}, ErrUnavailable
	}
	var out KeyView
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		k, err := s.newKey(ctx, domain.KeyNext)
		if err != nil {
			return err
		}
		if err := s.Store.InsertNextKey(ctx, k); err != nil {
			return err
		}
		out = keyView(k, s.now())
		return s.record(ctx, c, actKeyPrepare, "success", "", "saml_signing_key", k.ID.String(),
			map[string]any{"not_after": k.NotAfter})
	})
	return out, err
}

// RequestActivateKey は準備中の鍵への切り替えを申請する（二者承認。08-FR-42）。
// 準備中の鍵がなければ ErrNoNextKey。承認の時点でも、同じ準備中の鍵があるかを確かめる。
func (s *Service) RequestActivateKey(ctx context.Context, c port.Caller) (port.DualRequest, error) {
	next, err := s.Store.NextKeys(ctx)
	if err != nil {
		return port.DualRequest{}, err
	}
	if len(next) == 0 {
		return port.DualRequest{}, ErrNoNextKey
	}
	data, err := json.Marshal(keyActivateRequest{KeyID: next[0].ID})
	if err != nil {
		return port.DualRequest{}, err
	}
	return s.Dual.Request(ctx, c, domain.ActionKeyActivate, data)
}

// activateKey は承認された切り替えを行う。準備中の鍵を現役にし、現役だった鍵を retired にする。
// 以後の応答は新しい鍵で署名する（signingKey は現役の鍵を毎回読む）。
func (s *Service) activateKey(ctx context.Context, c port.Caller, keyID, dual uuid.UUID) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		next, err := s.Store.NextKeys(ctx)
		if err != nil {
			return err
		}
		if len(next) == 0 || next[0].ID != keyID {
			return ErrNoNextKey
		}
		cur, err := s.Store.ActiveKey(ctx)
		if err != nil {
			return err
		}
		ok, err := s.Store.ActivateNextKey(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNoNextKey
		}
		changes := map[string]any{"key": keyID.String(), "dual_control": dual.String()}
		if cur != nil {
			changes["retired"] = cur.ID.String()
		}
		return s.record(ctx, c, actKeyActivate, "success", "", "saml_signing_key", keyID.String(), changes)
	})
}

// RetireNextKey は準備中の鍵を捨てる（準備をやめる。08-FR-42）。準備中の鍵がなければ ErrNoNextKey。
func (s *Service) RetireNextKey(ctx context.Context, c port.Caller) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		next, err := s.Store.NextKeys(ctx)
		if err != nil {
			return err
		}
		if len(next) == 0 {
			return ErrNoNextKey
		}
		ok, err := s.Store.DeleteNextKey(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNoNextKey
		}
		return s.record(ctx, c, actKeyRetire, "success", "", "saml_signing_key", next[0].ID.String(), nil)
	})
}
