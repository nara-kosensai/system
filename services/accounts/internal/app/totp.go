package app

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/api"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	iddomain "github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
	totppg "github.com/fumikun/hr/services/accounts/internal/totp/adapter/out/pg"
	totpapp "github.com/fumikun/hr/services/accounts/internal/totp/app"
	totpdomain "github.com/fumikun/hr/services/accounts/internal/totp/domain"
)

// ProvideTOTP は2段階認証の Service を作る。
func ProvideTOTP(r *tx.PgxRunner, pool *pgxpool.Pool, c clock.Clock, env crypto.Envelope, a auditport.Recorder, log *slog.Logger) *totpapp.Service {
	return &totpapp.Service{
		Store:  totppg.NewStore(r),
		Runner: r,
		Clock:  c,
		Sealer: env,
		Audit:  a,
		Log:    log,
		Account: func(ctx context.Context, person uuid.UUID) (string, error) {
			var email string
			err := pool.QueryRow(ctx, `SELECT email FROM account WHERE id = $1`, person).Scan(&email)
			return email, err
		},
	}
}

// TOTPHandler は2段階認証の登録・解除・リカバリーコード（SPEC-05）。
type TOTPHandler struct {
	Svc *totpapp.Service
	// Ident は今のセッションに認証アプリの要素を足す（登録を確かめた本人のログインの要素になる）
	Ident   *idapp.Service
	Cookies web.Cookies
	Cfg     *config.Config
	Log     *slog.Logger
}

func (h *TOTPHandler) actor(ctx context.Context) *totpapp.AuditActor {
	p := port.PrincipalFrom(ctx)
	_, r := web.HTTPFrom(ctx)
	a := &totpapp.AuditActor{RequestID: httpx.RequestID(ctx)}
	if p != nil {
		a.Person, a.Session = p.PersonID, p.SessionID
	}
	if r != nil {
		a.IP = web.ClientIP(r, h.Cfg.TrustProxy)
	}
	return a
}

func (h *TOTPHandler) BeginTotp(ctx context.Context, _ api.BeginTotpRequestObject) (api.BeginTotpResponseObject, error) {
	b, err := h.Svc.Begin(ctx, port.PrincipalFrom(ctx).PersonID)
	if err != nil {
		return nil, err
	}
	return api.BeginTotp200JSONResponse{OtpauthUri: b.OTPAuthURI, Base32: b.Base32, QrSvg: b.QRSVG}, nil
}

func (h *TOTPHandler) ConfirmTotp(ctx context.Context, req api.ConfirmTotpRequestObject) (api.ConfirmTotpResponseObject, error) {
	if req.Body == nil {
		return nil, totpdomain.ErrInvalidCode
	}
	p := port.PrincipalFrom(ctx)
	codes, err := h.Svc.Confirm(ctx, p.PersonID, req.Body.Code, h.actor(ctx))
	if err != nil {
		return nil, err
	}
	// 認証アプリのコードを確かめた今のログインに、その要素を足す（aal2 に上がる。作り直したトークンに入れ替える）
	w, r := web.HTTPFrom(ctx)
	m := idapp.Meta{RequestID: httpx.RequestID(ctx)}
	if r != nil {
		m.IP, m.UserAgent = web.ClientIP(r, h.Cfg.TrustProxy), r.UserAgent()
	}
	tok, err := h.Ident.RaiseSession(ctx, p, iddomain.FactorTOTP, m)
	if err != nil {
		return nil, err
	}
	if w != nil {
		h.Cookies.SetSession(w, tok)
	}
	return api.ConfirmTotp200JSONResponse{RecoveryCodes: codes}, nil
}

func (h *TOTPHandler) DeleteTotp(ctx context.Context, _ api.DeleteTotpRequestObject) (api.DeleteTotpResponseObject, error) {
	if err := h.Svc.Delete(ctx, port.PrincipalFrom(ctx).PersonID, h.actor(ctx)); err != nil {
		return nil, err
	}
	return api.DeleteTotp204Response{}, nil
}

func (h *TOTPHandler) RegenerateRecoveryCodes(ctx context.Context, _ api.RegenerateRecoveryCodesRequestObject) (api.RegenerateRecoveryCodesResponseObject, error) {
	codes, err := h.Svc.RegenerateCodes(ctx, port.PrincipalFrom(ctx).PersonID, h.actor(ctx))
	if err != nil {
		return nil, err
	}
	return api.RegenerateRecoveryCodes200JSONResponse{RecoveryCodes: codes}, nil
}

// totpAdmin は、管理者による認証アプリの解除（05-FR-16）の相手。totp の app を identity に渡す。
type totpAdmin struct{ svc *totpapp.Service }

func (t totpAdmin) Enrolled(ctx context.Context, person uuid.UUID) (bool, error) {
	return t.svc.Enrolled(ctx, person)
}

func (t totpAdmin) RecoveryCodesLeft(ctx context.Context, person uuid.UUID) (int, error) {
	return t.svc.RecoveryCodesLeft(ctx, person)
}

// Remove は登録とリカバリーコードを消す。操作の主体は管理者（pr）。
func (t totpAdmin) Remove(ctx context.Context, person uuid.UUID, pr *port.Principal, m idapp.Meta) error {
	a := &totpapp.AuditActor{RequestID: m.RequestID, IP: m.IP}
	if pr != nil {
		a.Person, a.Session = pr.PersonID, pr.SessionID
	}
	return t.svc.Delete(ctx, person, a)
}

// totpSecondFactor は、ログインの2つ目の要素を TOTP の app で満たす（SPEC-05 05-FR-10）。
type totpSecondFactor struct{ svc *totpapp.Service }

func (t totpSecondFactor) Enrolled(ctx context.Context, person uuid.UUID) (bool, error) {
	return t.svc.Enrolled(ctx, person)
}

func (t totpSecondFactor) VerifyTOTP(ctx context.Context, person uuid.UUID, code string) error {
	return t.svc.VerifyLogin(ctx, person, code)
}

func (t totpSecondFactor) UseRecoveryCode(ctx context.Context, person uuid.UUID, code string) error {
	return t.svc.UseRecoveryCode(ctx, person, code)
}
