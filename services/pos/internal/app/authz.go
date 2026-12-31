package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/pos/internal/api"
	"github.com/fumikun/hr/services/pos/internal/authz"
)

// opRule は OpenAPI の x-authz・x-step-up・x-pos-device を読んだもの。
type opRule struct {
	Public bool
	Action string
	StepUp *stepUpRule
	// NoCompress は x-no-compress: true（秘密の値と利用者の値を両方含む応答。BREACH 対策で圧縮しない。SPEC-01 §7）
	NoCompress bool
	// Devices は x-pos-device: ログインしていない共用端末に許す用途（SPEC-21 21-FR-03）
	Devices []string
}

type stepUpRule struct {
	MaxAge  time.Duration
	Factors []string
}

// OpRules は operationId ごとの規則。
type OpRules map[string]opRule

// loadOpRules は埋め込んだ OpenAPI から規則を読む。読めない宣言があれば起動しない（fail closed）。
func loadOpRules() (OpRules, error) {
	sw, err := api.GetSwagger()
	if err != nil {
		return nil, err
	}
	out := OpRules{}
	for path, item := range sw.Paths.Map() {
		for method, op := range item.Operations() {
			r, err := parseOpRule(op.Extensions)
			if err != nil {
				return nil, fmt.Errorf("authz: %w for %s %s", err, method, path)
			}
			out[op.OperationID] = r
		}
	}
	return out, nil
}

func parseOpRule(ext map[string]any) (opRule, error) {
	var r opRule
	switch v := ext["x-authz"].(type) {
	case string:
		r.Public = v == "public"
	case map[string]any:
		r.Action, _ = v["action"].(string)
	}
	if !r.Public {
		if _, ok := authz.Actions[r.Action]; !ok {
			return r, errors.New("invalid x-authz")
		}
	}
	if v, ok := ext["x-pos-device"]; ok {
		list, _ := v.([]any)
		for _, x := range list {
			p, _ := x.(string)
			if p != "register" && p != "kitchen" && p != "display" {
				return r, errors.New("invalid x-pos-device")
			}
			r.Devices = append(r.Devices, p)
		}
		if len(r.Devices) == 0 || r.Public {
			return r, errors.New("invalid x-pos-device")
		}
	}
	if v, ok := ext["x-no-compress"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			return r, errors.New("x-no-compress must be true or false")
		}
		r.NoCompress = b
	}
	if raw, ok := ext["x-step-up"]; ok {
		v, _ := raw.(map[string]any)
		sec, _ := v["max_age"].(float64)
		su := &stepUpRule{MaxAge: time.Duration(sec) * time.Second}
		fs, _ := v["factors"].([]any)
		for _, f := range fs {
			if s, ok := f.(string); ok {
				su.Factors = append(su.Factors, s)
			}
		}
		if su.MaxAge <= 0 || len(su.Factors) == 0 {
			return r, errors.New("invalid x-step-up")
		}
		r.StepUp = su
	}
	return r, nil
}

// AuthzMiddleware は各オペレーションの前に認可とステップアップを検査する（SPEC-09・03-FR-60）。
// 生成した strict ハンドラから Cookie を扱えるよう、応答と要求も ctx に入れる。
// x-pos-device のあるオペレーションは、ログインしていない共用端末の Cookie でも通す。
func AuthzMiddleware(rules OpRules, steps principal.StepUpChecker, devices DeviceAuth) api.StrictMiddlewareFunc {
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
			p := principal.PrincipalFrom(ctx)
			if p == nil && len(rule.Devices) > 0 {
				if d, err := devices.Device(ctx, r); err != nil {
					return nil, err
				} else if d != nil {
					if !slices.Contains(rule.Devices, string(d.Purpose)) {
						httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "this operation is not allowed on this device", "")
						return nil, nil
					}
					return f(withPOSDevice(ctx, d), w, r, req)
				}
			}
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
			if su := rule.StepUp; su != nil {
				ok, err := steps.StepUpSatisfied(ctx, p, su.MaxAge, su.Factors)
				if err != nil && !errors.Is(err, session.ErrNotFound) {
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
