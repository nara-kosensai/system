package app

import (
	"context"
	"errors"
	"fmt"
	idDomain "github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/accounts/internal/api"
	authz "github.com/fumikun/hr/services/accounts/internal/authz/port"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
	totpdomain "github.com/fumikun/hr/services/accounts/internal/totp/domain"
)

// opRule は OpenAPI の x-authz・x-step-up を読んだもの。
type opRule struct {
	Public bool
	Action string
	StepUp *stepUpRule
	// NoCompress は x-no-compress: true（秘密の値を本文で返す応答。BREACH 対策で圧縮しない。SPEC-01 §7）
	NoCompress bool
}

type stepUpRule struct {
	MaxAge            time.Duration
	Factors           []string
	PasskeyAbsentOnly bool
}

// OpRules は operationId ごとの規則。
type OpRules map[string]opRule

// ProvideOpRules は埋め込んだ OpenAPI から規則を読む。読めない宣言があれば起動しない（fail closed）。
func ProvideOpRules() (OpRules, error) {
	sw, err := api.GetSwagger()
	if err != nil {
		return nil, err
	}
	out := OpRules{}
	for path, item := range sw.Paths.Map() {
		for method, op := range item.Operations() {
			var r opRule
			switch v := op.Extensions["x-authz"].(type) {
			case string:
				r.Public = v == "public"
				if !r.Public {
					return nil, fmt.Errorf("authz: invalid x-authz for %s %s", method, path)
				}
			case map[string]any:
				r.Action, _ = v["action"].(string)
				if _, ok := authz.Actions[r.Action]; !ok {
					return nil, fmt.Errorf("authz: invalid x-authz for %s %s", method, path)
				}
			default:
				return nil, fmt.Errorf("authz: x-authz is missing for %s %s", method, path)
			}
			if v, ok := op.Extensions["x-no-compress"]; ok {
				b, isBool := v.(bool)
				if !isBool {
					return nil, fmt.Errorf("authz: x-no-compress for %s %s must be true or false", method, path)
				}
				r.NoCompress = b
			}
			if v, ok := op.Extensions["x-step-up"].(map[string]any); ok {
				sec, _ := v["max_age"].(float64)
				su := &stepUpRule{MaxAge: time.Duration(sec) * time.Second}
				su.PasskeyAbsentOnly, _ = v["passkey_absent_only"].(bool)
				fs, _ := v["factors"].([]any)
				for _, f := range fs {
					if s, ok := f.(string); ok {
						su.Factors = append(su.Factors, s)
					}
				}
				if su.MaxAge <= 0 || len(su.Factors) == 0 {
					return nil, fmt.Errorf("authz: invalid x-step-up for %s %s", method, path)
				}
				r.StepUp = su
			}
			out[op.OperationID] = r
		}
	}
	return out, nil
}

// AuthzMiddleware は各オペレーションの前に認可とステップアップを検査する（SPEC-09・03-FR-60）。
// 生成した strict ハンドラから Cookie を扱えるよう、応答と要求も ctx に入れる。
func AuthzMiddleware(rules OpRules, steps port.StepUpChecker, log *slog.Logger) api.StrictMiddlewareFunc {
	return func(f api.StrictHandlerFunc, opID string) api.StrictHandlerFunc {
		rule, known := rules[opID]
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
			ctx = web.WithHTTP(ctx, w, r)
			if rule.NoCompress {
				httpx.SkipCompression(r.Context())
			}
			if !known {
				httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "this operation is not allowed", "")
				return nil, nil
			}
			if rule.Public {
				return f(ctx, w, r, req)
			}
			p := port.PrincipalFrom(ctx)
			var sub *authz.Subject
			if p != nil {
				sub = &authz.Subject{IsAdmin: p.IsAdmin}
			}
			if sp := authz.ServiceFrom(ctx); sp != nil {
				// 内部 API の token（人の Cookie とは別。bearer を確かめた後に入る）
				sub = &authz.Subject{IsService: true, Scopes: sp.Scopes}
			}
			switch authz.Decide(rule.Action, sub) {
			case authz.Allow:
			case authz.Unauthenticated:
				httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthorized", "please sign in", "")
				return nil, nil
			default:
				httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "you do not have permission for this operation", "")
				return nil, nil
			}
			if su := rule.StepUp; su != nil {
				ok, err := steps.StepUpSatisfied(ctx, p, su.MaxAge, su.Factors, su.PasskeyAbsentOnly)
				if err != nil && !errors.Is(err, domain.ErrNotFound) {
					return nil, err
				}
				if !ok {
					w.Header().Set("WWW-Authenticate", fmt.Sprintf(`StepUp factors="%s", max_age=%d`, strings.Join(su.Factors, " "), int(su.MaxAge.Seconds())))
					httpx.WriteProblem(w, r, http.StatusUnauthorized, "step-up-required", "please verify your identity again", "")
					return nil, nil
				}
			}
			return f(ctx, w, r, req)
		}
	}
}

// problemOf はユースケースのエラーを応答に対応させる。対応がなければ ok=false（500）。
func problemOf(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, idDomain.ErrEmailTaken):
		return http.StatusConflict, "email-taken", "the email is used by another person", true
	case errors.Is(err, idDomain.ErrRetainedInvalid):
		return http.StatusBadRequest, "invalid-retained", "the retained list is empty or its time is not valid", true
	case errors.Is(err, idDomain.ErrRetainedStale):
		return http.StatusConflict, "retained-stale", "the retained list is missing or older than 48 hours; nobody was made dormant", true
	case errors.Is(err, idDomain.ErrRetainedOlder):
		return http.StatusConflict, "retained-older", "a newer retained list is already stored", true
	case errors.Is(err, idDomain.ErrWithdrawnPerson):
		return http.StatusConflict, "withdrawn", "this person has withdrawn and cannot be changed", true
	case errors.Is(err, idDomain.ErrInactive):
		return http.StatusConflict, "inactive", "this person is not active", true
	case errors.Is(err, domain.ErrLoginFailed), errors.Is(err, domain.ErrFlagged):
		return http.StatusUnauthorized, "login-failed", "sign-in failed", true
	case errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest, "invalid-request", "the request is invalid", true
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, domain.ErrLastCredential):
		return http.StatusConflict, "last-credential", "the last sign-in method cannot be removed", true
	case errors.Is(err, domain.ErrSignupTicket):
		return http.StatusGone, "signup-ticket-invalid", "the signup ticket is invalid, expired, or already used", true
	case errors.Is(err, domain.ErrNotAllowed):
		return http.StatusForbidden, "forbidden", "not allowed", true
	case errors.Is(err, domain.ErrRateLimited):
		return http.StatusTooManyRequests, "rate-limited", "please wait a moment and try again", true
	case errors.Is(err, domain.ErrStepUpRequired):
		return http.StatusUnauthorized, "step-up-required", "please verify your identity again", true
	case errors.Is(err, domain.ErrSearchQuery):
		return http.StatusBadRequest, "invalid-query", "the search query must be 2 to 100 characters", true
	case errors.Is(err, domain.ErrSelf):
		return http.StatusConflict, "self", "cannot be done on yourself", true
	case errors.Is(err, domain.ErrDualDecided):
		return http.StatusConflict, "already-decided", "this request was already decided", true
	case errors.Is(err, domain.ErrVerificationInvalid):
		return http.StatusBadRequest, "invalid-verification", "the verification method is invalid, or the note is missing or too long", true
	case errors.Is(err, domain.ErrAnonymised):
		return http.StatusConflict, "anonymised", "this person has withdrawn and cannot be recovered", true
	case errors.Is(err, domain.ErrTOTPResetNotAllowed):
		return http.StatusConflict, "totp-reset-not-allowed", "the authenticator app can be removed by an admin only when it is registered and the person has no recovery codes or passkey", true
	}
	if st, typ, title, ok := problemOfTOTP(err); ok {
		return st, typ, title, true
	}
	return buddycomProblem(err)
}

// problemOfTOTP は2段階認証（totp）のエラーを応答に対応させる。
func problemOfTOTP(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, totpdomain.ErrInvalidCode), errors.Is(err, totpdomain.ErrReplayed):
		return http.StatusBadRequest, "invalid-code", "the code is incorrect", true
	case errors.Is(err, totpdomain.ErrLocked):
		return http.StatusTooManyRequests, "rate-limited", "please wait a moment and try again", true
	case errors.Is(err, totpdomain.ErrNotConfigured):
		return http.StatusConflict, "totp-not-registered", "the authenticator app is not registered", true
	case errors.Is(err, totpdomain.ErrAlreadyOn):
		return http.StatusConflict, "totp-already-registered", "the authenticator app is already registered; remove it first to set it up again", true
	}
	return 0, "", "", false
}
