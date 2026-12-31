package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// signingKey は ES256 の署名鍵（秘密鍵を含む。署名のときだけ使う）。
type signingKey struct {
	kid string
	key *ecdsa.PrivateKey
}

func (k signingKey) SignatureAlgorithm() jose.SignatureAlgorithm { return jose.ES256 }
func (k signingKey) Key() any                                    { return k.key }
func (k signingKey) ID() string                                  { return k.kid }

// publicKey は JWKS に出す公開鍵。
type publicKey struct {
	kid string
	pub any
}

func (k publicKey) ID() string                         { return k.kid }
func (k publicKey) Algorithm() jose.SignatureAlgorithm { return jose.ES256 }
func (k publicKey) Use() string                        { return "sig" }
func (k publicKey) Key() any                           { return k.pub }

// newKey は新しい署名鍵を作る。公開鍵は JWK、秘密鍵は crypto.Envelope で封じる（06-FR-53）。
func (s *Service) newKey(ctx context.Context, state domain.KeyState, now time.Time) (KeyRow, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return KeyRow{}, err
	}
	raw, err := randomBytes(16)
	if err != nil {
		return KeyRow{}, err
	}
	kid := b64(raw)
	pubJWK, err := json.Marshal(jose.JSONWebKey{Key: &priv.PublicKey, KeyID: kid, Algorithm: string(jose.ES256), Use: "sig"})
	if err != nil {
		return KeyRow{}, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return KeyRow{}, err
	}
	sealed, err := s.Env.Seal(ctx, crypto.PurposeOIDC, der)
	if err != nil {
		return KeyRow{}, err
	}
	k := KeyRow{KID: kid, PublicJWK: pubJWK, PrivateEnc: sealed, State: state, CreatedAt: now}
	if state == domain.KeyActive {
		k.ActivatedAt = &now
	}
	return k, nil
}

// domainKeys は store の行を、状態機械の形にする。
func domainKeys(rows []KeyRow) []domain.Key {
	out := make([]domain.Key, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.Key{KID: r.KID, State: r.State, CreatedAt: r.CreatedAt, ActivatedAt: r.ActivatedAt, RetiredAt: r.RetiredAt})
	}
	return out
}

// RotateKeys は鍵の状態機械を1回進める（06-FR-53）。日次の job と、鍵がないときの初回から呼ぶ。
// 同時に動いても一度に一つだけ進むように、鍵の表のロックを取る。
func (s *Service) RotateKeys(ctx context.Context) (domain.Plan, error) {
	if !s.Ready() {
		return domain.Plan{}, ErrUnavailable
	}
	var plan domain.Plan
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.LockKeys(ctx); err != nil {
			return err
		}
		now := s.now()
		rows, err := s.Store.Keys(ctx)
		if err != nil {
			return err
		}
		plan = domain.PlanRotation(domainKeys(rows), now)
		if plan.Empty() {
			return nil
		}
		return s.applyPlan(ctx, plan, now)
	})
	return plan, err
}

func (s *Service) applyPlan(ctx context.Context, plan domain.Plan, now time.Time) error {
	if plan.CreateActive {
		k, err := s.newKey(ctx, domain.KeyActive, now)
		if err != nil {
			return err
		}
		if err := s.Store.InsertKey(ctx, k); err != nil {
			return err
		}
		if err := s.record(ctx, port.Caller{}, actKeyCreate, "success", "", "oidc_signing_key", k.KID, map[string]any{"state": "active"}); err != nil {
			return err
		}
	}
	if plan.CreateNext {
		k, err := s.newKey(ctx, domain.KeyNext, now)
		if err != nil {
			return err
		}
		if err := s.Store.InsertKey(ctx, k); err != nil {
			return err
		}
		if err := s.record(ctx, port.Caller{}, actKeyCreate, "success", "", "oidc_signing_key", k.KID, map[string]any{"state": "next"}); err != nil {
			return err
		}
	}
	// 旧い現役を先に retired にする（現役は一つだけ。部分一意の索引）
	if plan.Retire != "" {
		if err := s.Store.SetKeyState(ctx, plan.Retire, domain.KeyRetired, now); err != nil {
			return err
		}
	}
	if plan.Promote != "" {
		if err := s.Store.SetKeyState(ctx, plan.Promote, domain.KeyActive, now); err != nil {
			return err
		}
		if err := s.record(ctx, port.Caller{}, actKeyPromote, "success", "", "oidc_signing_key", plan.Promote,
			map[string]any{"retired": plan.Retire}); err != nil {
			return err
		}
	}
	for _, kid := range plan.Expire {
		if err := s.Store.DeleteKey(ctx, kid); err != nil {
			return err
		}
		if err := s.record(ctx, port.Caller{}, actKeyExpire, "success", "", "oidc_signing_key", kid, nil); err != nil {
			return err
		}
	}
	return nil
}

// emergencyRotate は漏えいの疑いのある鍵を即時に外し、新しい鍵を現役にする（二者承認の承認で行う。06-FR-54）。
// 外した鍵は JWKS から即時に消える（保持しない）。準備中の鍵はそのまま。
func (s *Service) emergencyRotate(ctx context.Context, c port.Caller, d DualAction) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.LockKeys(ctx); err != nil {
			return err
		}
		now := s.now()
		removed, err := s.Store.DeleteActiveKeys(ctx)
		if err != nil {
			return err
		}
		k, err := s.newKey(ctx, domain.KeyActive, now)
		if err != nil {
			return err
		}
		if err := s.Store.InsertKey(ctx, k); err != nil {
			return err
		}
		return s.record(ctx, c, actKeyEmergency, "success", "", "oidc_signing_key", k.KID,
			map[string]any{"dual_control": d.ID.String(), "removed_active": removed})
	})
}

// ensureActive は現役の鍵がなければ作る（初回の自動作成。06-FR-53）。
func (s *Service) ensureActive(ctx context.Context) ([]KeyRow, error) {
	rows, err := s.Store.Keys(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.State == domain.KeyActive {
			return rows, nil
		}
	}
	if _, err := s.RotateKeys(ctx); err != nil {
		return nil, err
	}
	return s.Store.Keys(ctx)
}

// SigningKey は現役の署名鍵（秘密鍵を開く）。
func (s *Service) SigningKey(ctx context.Context) (signingKey, error) {
	if !s.Ready() {
		return signingKey{}, ErrUnavailable
	}
	rows, err := s.ensureActive(ctx)
	if err != nil {
		return signingKey{}, err
	}
	for _, r := range rows {
		if r.State != domain.KeyActive {
			continue
		}
		der, err := s.Env.Open(ctx, crypto.PurposeOIDC, r.PrivateEnc)
		if err != nil {
			return signingKey{}, err
		}
		k, err := x509.ParsePKCS8PrivateKey(der)
		if err != nil {
			return signingKey{}, err
		}
		ec, ok := k.(*ecdsa.PrivateKey)
		if !ok {
			return signingKey{}, fmt.Errorf("oidc: signing key %s is not ECDSA", r.KID)
		}
		return signingKey{kid: r.KID, key: ec}, nil
	}
	return signingKey{}, ErrUnavailable
}

// PublishedKeys は JWKS に出す公開鍵（現役・準備中・切り替えから30日以内の旧い鍵）。
func (s *Service) PublishedKeys(ctx context.Context) ([]publicKey, error) {
	if !s.Ready() {
		return nil, ErrUnavailable
	}
	rows, err := s.ensureActive(ctx)
	if err != nil {
		return nil, err
	}
	pub := map[string]bool{}
	for _, kid := range domain.Published(domainKeys(rows), s.now()) {
		pub[kid] = true
	}
	var out []publicKey
	for _, r := range rows {
		if !pub[r.KID] {
			continue
		}
		var j jose.JSONWebKey
		if err := json.Unmarshal(r.PublicJWK, &j); err != nil {
			return nil, err
		}
		out = append(out, publicKey{kid: r.KID, pub: j.Key})
	}
	return out, nil
}

// KeyView は鍵の一覧の1件（秘密は含まない。管理画面用）。
type KeyView struct {
	KID         string
	State       domain.KeyState
	CreatedAt   time.Time
	ActivatedAt *time.Time
	RetiredAt   *time.Time
}

// ListKeys は署名鍵の一覧（管理画面用。秘密は含まない）。
func (s *Service) ListKeys(ctx context.Context) ([]KeyView, error) {
	rows, err := s.Store.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyView, 0, len(rows))
	for _, r := range rows {
		out = append(out, KeyView{KID: r.KID, State: r.State, CreatedAt: r.CreatedAt, ActivatedAt: r.ActivatedAt, RetiredAt: r.RetiredAt})
	}
	return out, nil
}
