package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"

	"github.com/fumikun/hr/services/system/internal/api"
	relpolicy "github.com/fumikun/hr/services/system/internal/authz"
	authz "github.com/fumikun/hr/services/system/internal/authz/port"
	bcapp "github.com/fumikun/hr/services/system/internal/buddycom/app"
	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/rp/web"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// opRule は OpenAPI の x-authz・x-step-up を読んだもの。
type opRule struct {
	Public bool
	Action string
	// Policy は関係に基づく操作（authz.Policies の action）。Resource のパスパラメータの資源（Kind の種類）に対して判定する（SPEC-09）
	Policy   bool
	Resource string
	Kind     relpolicy.Kind
	StepUp   *stepUpRule
	// NoCompress は x-no-compress: true（秘密の値と利用者の値を両方含む応答。BREACH 対策で圧縮しない。SPEC-01 §7）
	NoCompress bool
}

type stepUpRule struct {
	MaxAge  time.Duration
	Factors []string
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
			case map[string]any:
				r.Action, _ = v["action"].(string)
			}
			if !r.Public {
				_, inActions := authz.Actions[r.Action]
				_, inPolicies := relpolicy.Policies[r.Action]
				if !inActions && !inPolicies {
					return nil, fmt.Errorf("authz: invalid x-authz for %s %s", method, path)
				}
				m, _ := op.Extensions["x-authz"].(map[string]any)
				if inPolicies {
					// 関係に基づく操作は、資源の id をパスのパラメータとして書く。kind は省けば方針の先頭の種類。書けなければ起動しない（fail closed）
					res, _ := m["resource"].(string)
					if res == "" || !strings.Contains(path, "{"+res+"}") {
						return nil, fmt.Errorf("authz: policy %s needs a resource path parameter for %s %s", r.Action, method, path)
					}
					kind := relpolicy.Policies[r.Action].Kinds[0]
					if k, ok := m["kind"].(string); ok {
						kind = relpolicy.Kind(k)
						if !relpolicy.AllowsKind(r.Action, kind) {
							return nil, fmt.Errorf("authz: invalid kind %q for policy %s at %s %s", k, r.Action, method, path)
						}
					}
					r.Policy, r.Resource, r.Kind = true, res, kind
				} else if _, ok := m["kind"]; ok {
					return nil, fmt.Errorf("authz: kind is only for policies, at %s %s", method, path)
				}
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

// actingRecorder は代理操作の中の変更を、管理者の操作として記録する（idapp.Service が実装する）
type actingRecorder interface {
	RecordActing(ctx context.Context, pr *port.Principal, m idapp.Meta, operation, result string) error
}

// operationID は操作の名前を OpenAPI の operationId（先頭を小文字）にする。
func operationID(name string) string {
	if name == "" {
		return name
	}
	return strings.ToLower(name[:1]) + name[1:]
}

// ImpersonationForbiddenOps は代理操作の間に拒む操作の一覧（テストが OpenAPI に実在するかを確かめる）。
func ImpersonationForbiddenOps() []string {
	out := make([]string, 0, len(impersonationForbidden))
	for op := range impersonationForbidden {
		out = append(out, op)
	}
	sort.Strings(out)
	return out
}

// impersonationForbidden は代理操作の間に拒む操作（x-step-up の操作も拒む）。
// 二人の管理者の確認・監査の閲覧・本人だけの同意・管理者の端末への通知など、代理された人の立場では扱わせないもの（SPEC-09）。
// 鍵は生成した strict ハンドラの操作の名前（PascalCase。OpenAPI の operationId の先頭を大文字にしたもの）
var impersonationForbidden = map[string]bool{
	"StartImpersonation":     true,
	"ApproveDualControl":     true,
	"RejectDualControl":      true,
	"RequestPersonMerge":     true,
	"RequestRevokeApproval":  true,
	"ListAuditEvents":        true,
	"ListAdminAudit":         true,
	"AuthorizeMcpConnection": true,
	"RevokeMcpConnection":    true,
	"SubscribeInboxPush":     true,
	"WithdrawMe":             true,
	"ConfirmMeOnboarding":    true,
	"ConfirmSubmission":      true,
}

// AuthzMiddleware は各オペレーションの前に認可とステップアップを検査する（SPEC-09・03-FR-60）。
// 生成した strict ハンドラから Cookie を扱えるよう、応答と要求も ctx に入れる。
// 代理操作の中の変更（GET 以外）は、操作のあとに管理者の操作として記録する（09-FR-49）。
func AuthzMiddleware(rules OpRules, steps port.StepUpChecker, acts actingRecorder, rels relpolicy.Resolver, log *slog.Logger, trust int) api.StrictMiddlewareFunc {
	return func(f api.StrictHandlerFunc, opID string) api.StrictHandlerFunc {
		rule, known := rules[opID]
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, req any) (any, error) {
			ctx = web.WithHTTP(ctx, w, r)
			// 要求の中で同じ関係を二度引かないよう、入れ物を作る（09-FR-07）
			ctx = relpolicy.WithRequestCache(ctx)
			if rule.NoCompress {
				httpx.SkipCompression(r.Context())
			}
			if !known {
				httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "this operation is not allowed", "")
				return nil, nil
			}
			p := port.PrincipalFrom(ctx)
			acting := p != nil && p.Impersonator != nil
			if acting && (rule.StepUp != nil || impersonationForbidden[opID]) {
				httpx.WriteProblem(w, r, http.StatusForbidden, "impersonation-forbidden", "this operation cannot be done while acting as another person", "")
				return nil, nil
			}
			if rule.Public {
				return f(ctx, w, r, req)
			}
			if rule.Policy {
				ok, err := policyAllows(ctx, w, r, rule, p, rels)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, nil
				}
			} else {
				var sub *authz.Subject
				if p != nil {
					sub = &authz.Subject{IsAdmin: p.IsAdmin}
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
			}
			if su := rule.StepUp; su != nil {
				ok, err := steps.StepUpSatisfied(ctx, p, su.MaxAge, su.Factors)
				if err != nil && !errors.Is(err, domain.ErrNotFound) {
					return nil, err
				}
				if !ok {
					w.Header().Set("WWW-Authenticate", fmt.Sprintf(`StepUp factors="%s", max_age=%d`, strings.Join(su.Factors, " "), int(su.MaxAge.Seconds())))
					httpx.WriteProblem(w, r, http.StatusUnauthorized, "step-up-required", "please verify your identity again", "")
					return nil, nil
				}
			}
			resp, err := f(ctx, w, r, req)
			if acting && opID != "StopImpersonation" && r.Method != http.MethodGet && r.Method != http.MethodHead {
				result := "success"
				if err != nil {
					result = "error"
				}
				m := idapp.Meta{IP: web.ClientIP(r, trust), RequestID: httpx.RequestID(ctx)}
				if rerr := acts.RecordActing(context.WithoutCancel(ctx), p, m, operationID(opID), result); rerr != nil {
					log.ErrorContext(ctx, "impersonation: 代理操作の記録に失敗しました", "err", rerr, "operation", opID)
				}
			}
			return resp, err
		}
	}
}

// policyAllows は関係に基づく操作を判定する（SPEC-09 09-FR-04・06）。拒んだときは応答を書いて false を返す。
func policyAllows(ctx context.Context, w http.ResponseWriter, r *http.Request, rule opRule, p *port.Principal, rels relpolicy.Resolver) (bool, error) {
	if p == nil {
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthorized", "please sign in", "")
		return false, nil
	}
	id, err := uuid.Parse(r.PathValue(rule.Resource))
	if err != nil {
		// 資源の id が読めなければ、存在しないものとして扱う
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
		return false, nil
	}
	got, err := rels.Resolve(ctx, p.PersonID, relpolicy.Resource{Kind: rule.Kind, ID: id}, p.IsAdmin)
	if err != nil {
		return false, err
	}
	switch err := relpolicy.Check(rule.Action, got); {
	case err == nil:
		return true, nil
	case errors.Is(err, relpolicy.ErrNotFound):
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
	default:
		httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "you do not have permission for this operation", "")
	}
	return false, nil
}

// problemOf はユースケースのエラーを応答に対応させる。対応がなければ ok=false（500）。
func problemOf(err error) (status int, typ, title string, ok bool) {
	if errors.Is(err, accountsclient.ErrUnavailable) {
		return http.StatusServiceUnavailable, "identity-unavailable", "the account service is temporarily unavailable", true
	}
	if errors.Is(err, accountsclient.ErrConflict) {
		return http.StatusConflict, "account-conflict", "the account service rejected the change (the email may be used by another person)", true
	}
	if errors.Is(err, accountsclient.ErrNotFound) {
		return http.StatusNotFound, "not-found", "not found", true
	}
	if st, t, ti, ok := inviteProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := stagingAccessProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := mcpProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := directoryProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := documentsProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := submissionProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := materialsProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := accountingProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := notifyProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := privacyProblem(err); ok {
		return st, t, ti, true
	}
	if st, t, ti, ok := filesProblem(err); ok {
		return st, t, ti, true
	}
	if errors.Is(err, bcapp.ErrDisabled) {
		return http.StatusNotFound, "not-found", "not found", true
	}
	switch {
	case errors.Is(err, domain.ErrLoginFailed), errors.Is(err, domain.ErrFlagged):
		return http.StatusUnauthorized, "login-failed", "sign-in failed", true
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, domain.ErrLastCredential):
		return http.StatusConflict, "last-credential", "the last sign-in method cannot be removed", true
	case errors.Is(err, domain.ErrInvitationInvalid):
		return http.StatusGone, "invitation-invalid", "the invitation is invalid, expired, or already used", true
	case errors.Is(err, domain.ErrDormancyByAccounts):
		return http.StatusConflict, "dormancy-by-accounts", "dormancy is run by Kosensai ID from the list KOS sends; use the dry run here", true
	case errors.Is(err, domain.ErrNotAllowed):
		return http.StatusForbidden, "forbidden", "not allowed", true
	case errors.Is(err, domain.ErrRateLimited):
		return http.StatusTooManyRequests, "rate-limited", "please wait a moment and try again", true
	case errors.Is(err, domain.ErrStepUpRequired):
		return http.StatusUnauthorized, "step-up-required", "please verify your identity again", true
	case errors.Is(err, domain.ErrSelf):
		return http.StatusConflict, "self", "cannot be done on yourself", true
	case errors.Is(err, domain.ErrDualDecided):
		return http.StatusConflict, "already-decided", "this request was already decided", true
	case errors.Is(err, domain.ErrMergeSame):
		return http.StatusConflict, "merge-same", "cannot merge a person into the same person", true
	case errors.Is(err, domain.ErrMergeLegacy):
		return http.StatusConflict, "merge-legacy", "this person is linked to a legacy account and cannot be merged yet", true
	case errors.Is(err, domain.ErrMergeConflict):
		return http.StatusConflict, "merge-conflict", "the two people have rows that cannot be combined; nothing was changed", true
	case errors.Is(err, domain.ErrPersonInactive):
		return http.StatusConflict, "person-inactive", "the person is not active", true
	case errors.Is(err, domain.ErrActingAlready):
		return http.StatusConflict, "already-acting", "already acting as another person", true
	}
	return 0, "", "", false
}
