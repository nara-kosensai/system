package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/libs/go/rp/web"
	accountingpg "github.com/fumikun/hr/services/system/internal/accounting/adapter/out/pg"
	accountingapp "github.com/fumikun/hr/services/system/internal/accounting/app"
	"github.com/fumikun/hr/services/system/internal/api"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	mcppg "github.com/fumikun/hr/services/system/internal/mcp/adapter/out/pg"
	mcpapp "github.com/fumikun/hr/services/system/internal/mcp/app"
	mcpdomain "github.com/fumikun/hr/services/system/internal/mcp/domain"
)

// MCPSet は AI アプリ（MCP）の接続の Provider（SPEC-24）。
var MCPSet = wire.NewSet(
	ProvideMCPService,
	ProvideMCPPDF,
	ProvideMCPOps,
	ProvideMCPHTTP,
	wire.Struct(new(MCPHandler), "*"),
)

// MCPHandler は接続の管理の口（管理者の画面。/api/v1/mcp/connections）。
type MCPHandler struct {
	Svc *mcpapp.Service
	Cfg *config.Config
}

// mcpPeople は、人が今、管理者として MCP を使えるかを KOS の人の表で確かめる（sessions と同じ規則）。
type mcpPeople struct {
	S   *idpg.Store
	Acc *accountingpg.Store // 幹部かどうか（予算を見られる人と同じ判定）
}

func (p mcpPeople) Usable(ctx context.Context, person uuid.UUID, now time.Time) (*principal.Principal, error) {
	sp, err := p.S.PersonByID(ctx, [16]byte(person))
	if errors.Is(err, session.ErrNotFound) {
		return nil, mcpdomain.ErrNotUsable
	}
	if err != nil {
		return nil, err
	}
	ok, err := p.S.Activated(ctx, sp, now)
	if err != nil {
		return nil, err
	}
	if err := sp.CanLogin(ok); err != nil {
		return nil, mcpdomain.ErrNotUsable
	}
	// 管理者、または幹部。役割は本人のまま（API の権限の確認をそのまま通す）
	if !sp.IsAdmin {
		exec, err := p.Acc.ExecutiveNow(ctx, uuid.UUID(sp.ID))
		if err != nil {
			return nil, err
		}
		if !exec {
			return nil, mcpdomain.ErrNotUsable
		}
	}
	return &principal.Principal{PersonID: uuid.UUID(sp.ID), LegacyID: sp.LegacyID, Email: sp.Email, Name: sp.DisplayName,
		IsAdmin: sp.IsAdmin, AdminSince: sp.AdminSince, AAL: "aal1"}, nil
}

// ProvideMCPService は接続のユースケースを組み立てる。
func ProvideMCPService(r *tx.PgxRunner, c clock.Clock, ids idgen.Generator, rec auditport.Recorder, log *slog.Logger,
	cfg *config.Config, st *idpg.Store) *mcpapp.Service {
	return &mcpapp.Service{Store: mcppg.NewStore(r), People: mcpPeople{S: st, Acc: accountingpg.NewStore(r)}, Runner: r, Clock: c, IDs: ids, Audit: rec, Log: log,
		Origin: ownOrigin(cfg), Redirect: cfg.MCPRedirectURIs}
}

// mcpMeta は要求の付帯情報（監査用）。
func mcpMeta(ctx context.Context, trust int) principal.Meta {
	_, r := web.HTTPFrom(ctx)
	if r == nil {
		return principal.Meta{RequestID: httpx.RequestID(ctx)}
	}
	return principal.Meta{IP: web.ClientIP(r, trust), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(ctx)}
}

func (h *MCPHandler) ListMcpConnections(ctx context.Context, _ api.ListMcpConnectionsRequestObject) (api.ListMcpConnectionsResponseObject, error) {
	pr := port.PrincipalFrom(ctx)
	conns, err := h.Svc.List(ctx, pr.PersonID)
	if err != nil {
		return nil, err
	}
	items := make([]api.McpConnection, 0, len(conns))
	for _, c := range conns {
		items = append(items, api.McpConnection{Id: c.ID, App: c.App, CreatedAt: c.CreatedAt, LastUsedAt: c.LastUsedAt, ExpiresAt: c.ExpiresAt})
	}
	return api.ListMcpConnections200JSONResponse{ServerUrl: h.Svc.ServerURL(), Items: items}, nil
}

func (h *MCPHandler) AuthorizeMcpConnection(ctx context.Context, req api.AuthorizeMcpConnectionRequestObject) (api.AuthorizeMcpConnectionResponseObject, error) {
	pr := port.PrincipalFrom(ctx)
	if req.Body == nil {
		return nil, mcpdomain.ErrInvalidRequest
	}
	b := req.Body
	ar := mcpapp.AuthRequest{ResponseType: b.ResponseType, ClientID: b.ClientId, RedirectURI: b.RedirectUri,
		CodeChallenge: b.CodeChallenge, CodeChallengeMethod: b.CodeChallengeMethod}
	if b.State != nil {
		ar.State = *b.State
	}
	if b.Resource != nil {
		ar.Resource = *b.Resource
	}
	u, err := h.Svc.Authorize(ctx, pr.PersonID, ar, mcpMeta(ctx, h.Cfg.TrustProxy))
	if err != nil {
		return nil, err
	}
	return api.AuthorizeMcpConnection201JSONResponse{RedirectUrl: u}, nil
}

func (h *MCPHandler) RevokeMcpConnection(ctx context.Context, req api.RevokeMcpConnectionRequestObject) (api.RevokeMcpConnectionResponseObject, error) {
	pr := port.PrincipalFrom(ctx)
	if err := h.Svc.Revoke(ctx, pr.PersonID, uuid.UUID(req.Id), mcpMeta(ctx, h.Cfg.TrustProxy)); err != nil {
		return nil, err
	}
	return api.RevokeMcpConnection204Response{}, nil
}

// mcpProblem は接続のユースケースのエラーを応答に対応させる。
func mcpProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, mcpdomain.ErrInvalidRequest):
		return http.StatusBadRequest, "invalid-mcp-request", "the authorization request cannot be used", true
	case errors.Is(err, mcpdomain.ErrNotUsable):
		return http.StatusForbidden, "forbidden", "you do not have permission for this operation", true
	case errors.Is(err, mcpdomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	}
	return 0, "", "", false
}

// MCPHTTP は AI アプリ（MCP）の HTTP の口（OAuth の発見・登録・トークン・/mcp）。Cookie は使わない（SPEC-24）。
type MCPHTTP struct {
	Svc     *mcpapp.Service
	Cfg     *config.Config
	Log     *slog.Logger
	Limiter *ratelimit.Limiter
	Ops     *MCPOps
	API     APIHandler
	Audit   auditport.Recorder
	Version Version
	PDF     *MCPPDF // AI アプリから領収書の PDF を付ける道（一度だけの送り先と ChatGPT の取得）
}

// ProvideMCPHTTP は /mcp と OAuth の口を組み立てる。道具が呼ぶ /api/v1 は、画面と同じく回数の上限をかける（apiH の内側）。
func ProvideMCPHTTP(svc *mcpapp.Service, cfg *config.Config, log *slog.Logger, limiter *ratelimit.Limiter, ops *MCPOps,
	apiH APIHandler, rec auditport.Recorder, v Version, pdf *MCPPDF) *MCPHTTP {
	api := APIHandler{RateLimit(limiter, log, rateTrust(cfg))(apiH)}
	return &MCPHTTP{Svc: svc, Cfg: cfg, Log: log, Limiter: limiter, Ops: ops, API: api, Audit: rec, Version: v, PDF: pdf}
}

// ProvideMCPPDF は、AI アプリから領収書の PDF を付ける道を組み立てる（SPEC-24）。
func ProvideMCPPDF(cfg *config.Config, r *tx.PgxRunner, c clock.Clock, log *slog.Logger, acc *accountingapp.Service,
	files *filesapp.Service, svc *mcpapp.Service) *MCPPDF {
	return NewMCPPDF(acc, files, mcppg.NewUploadStore(r), svc.People, c.Now, cfg.MCPFileHosts, ownOrigin(cfg), log)
}

// Register は goMux に AI アプリの口を登録する。
func (h *MCPHTTP) Register(mux *http.ServeMux) {
	origin := ownOrigin(h.Cfg)
	meta := &oauthex.ProtectedResourceMetadata{Resource: origin + "/mcp", AuthorizationServers: []string{origin},
		ScopesSupported: []string{mcpdomain.Scope}, BearerMethodsSupported: []string{"header"}}
	resMeta := auth.ProtectedResourceMetadataHandler(meta)
	mux.Handle("/.well-known/oauth-protected-resource", resMeta)
	mux.Handle("/.well-known/oauth-protected-resource/mcp", resMeta)
	mux.Handle("/.well-known/oauth-authorization-server", h.authServerMeta(origin))
	mux.Handle("POST /oauth/register", h.register())
	mux.Handle("POST /oauth/token", h.token())
	mux.Handle("/mcp", h.mcp(origin))
	if h.PDF != nil {
		// 送り先の値で本人を決める（ログインはない）。回数は、AI アプリの道と同じ上限にかける
		mux.Handle("POST /mcp/upload/{token}", RateLimit(h.Limiter, h.Log, rateTrust(h.Cfg))(h.uploadPDF()))
	}
}

// authServerMeta は OAuth の認可サーバーの発見（RFC 8414）。authorization_endpoint は SPA の画面（サーバーには置かない）。
func (h *MCPHTTP) authServerMeta(origin string) http.Handler {
	doc := map[string]any{
		"issuer":                                         origin,
		"authorization_endpoint":                         origin + "/oauth/authorize",
		"token_endpoint":                                 origin + "/oauth/token",
		"registration_endpoint":                          origin + "/oauth/register",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"scopes_supported":                               []string{mcpdomain.Scope},
		"authorization_response_iss_parameter_supported": true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		switch r.Method {
		case http.MethodOptions:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(doc)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

// register は動的クライアント登録（RFC 7591）。記録は持たず、戻り先が許されたものなら共通の client_id を返す（24-FR-10）。
func (h *MCPHTTP) register() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var body struct {
			RedirectURIs []string `json:"redirect_uris"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		bad := func() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_redirect_uri"})
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.RedirectURIs) < 1 || len(body.RedirectURIs) > 10 {
			bad()
			return
		}
		for _, u := range body.RedirectURIs {
			if !mcpdomain.RedirectAllowed(u, h.Svc.Redirect) {
				bad()
				return
			}
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"client_id":                  mcpdomain.ClientID,
			"redirect_uris":              body.RedirectURIs,
			"token_endpoint_auth_method": "none",
			"grant_types":                []string{"authorization_code", "refresh_token"},
			"response_types":             []string{"code"},
		})
	})
}

// token は /oauth/token（RFC 6749）。IP ごとに毎分30回まで。圧縮しない。
func (h *MCPHTTP) token() http.Handler {
	rule := ratelimit.Rule{Name: "mcp-token", Limit: 30, Window: time.Minute}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.SkipCompression(r.Context())
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		ip := web.ClientIP(r, h.Cfg.TrustProxy)
		d, err := h.Limiter.Allow(r.Context(), rule, "ip:"+ip)
		if err != nil {
			h.Log.ErrorContext(r.Context(), "mcp: token の上限を記録できません", "err", err)
		} else if !d.Allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(d.RetryAfter.Seconds())+1))
			oauthError(w, http.StatusTooManyRequests, "invalid_request", "too many requests")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			oauthError(w, http.StatusBadRequest, "invalid_request", "the request body is invalid")
			return
		}
		f := r.PostForm
		var iss mcpapp.Issued
		switch f.Get("grant_type") {
		case "authorization_code":
			if f.Get("code") == "" || f.Get("code_verifier") == "" || f.Get("redirect_uri") == "" || f.Get("client_id") == "" {
				oauthError(w, http.StatusBadRequest, "invalid_request", "a parameter is missing")
				return
			}
			iss, err = h.Svc.Exchange(r.Context(), f.Get("code"), f.Get("code_verifier"), f.Get("redirect_uri"), f.Get("client_id"), f.Get("resource"))
		case "refresh_token":
			if f.Get("refresh_token") == "" || f.Get("client_id") == "" {
				oauthError(w, http.StatusBadRequest, "invalid_request", "a parameter is missing")
				return
			}
			iss, err = h.Svc.Refresh(r.Context(), f.Get("refresh_token"), f.Get("client_id"), f.Get("resource"))
		default:
			oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "the grant type is not supported")
			return
		}
		switch {
		case errors.Is(err, mcpdomain.ErrInvalidClient):
			oauthError(w, http.StatusUnauthorized, "invalid_client", "the client is not known")
		case errors.Is(err, mcpdomain.ErrInvalidGrant):
			oauthError(w, http.StatusBadRequest, "invalid_grant", "the grant is invalid, expired, or already used")
		case err != nil:
			h.Log.ErrorContext(r.Context(), "mcp: token", "err", err, "request_id", httpx.RequestID(r.Context()))
			oauthError(w, http.StatusInternalServerError, "server_error", "something went wrong on the server")
		default:
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token":  iss.AccessToken,
				"token_type":    "Bearer",
				"expires_in":    int(time.Until(iss.AccessExpires).Seconds()),
				"refresh_token": iss.RefreshToken,
				"scope":         mcpdomain.Scope,
			})
		}
	})
}

// mcp は /mcp（Streamable HTTP・状態なし）。接続元の Origin を検め、Bearer を確かめてから道具に渡す。
func (h *MCPHTTP) mcp(origin string) http.Handler {
	verify := func(ctx context.Context, token string, req *http.Request) (*auth.TokenInfo, error) {
		p, exp, err := h.Svc.Verify(ctx, token)
		if errors.Is(err, mcpapp.ErrInvalidToken) {
			return nil, fmt.Errorf("%w", auth.ErrInvalidToken)
		}
		if err != nil {
			// 内部の詳細は外に出さない（ログに残し、固定の文で返す）
			h.Log.ErrorContext(ctx, "mcp: verify", "err", err, "request_id", httpx.RequestID(ctx))
			return nil, errMCPVerify
		}
		return &auth.TokenInfo{Scopes: []string{mcpdomain.Scope}, Expiration: exp, UserID: p.PersonID.String(),
			Extra: map[string]any{tokenPrincipal: p, tokenRequest: req}}, nil
	}
	sdk := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return h.newServer() }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true,
		// DNS リバインディングの保護は、本番のリバースプロキシ越し（localhost で受けて Host が公開名）の要求を止めてしまう。
		// Bearer が要るので、ここでは外す（Origin の検査で補う）
		DisableLocalhostProtection: true,
	})
	bearer := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: origin + "/.well-known/oauth-protected-resource/mcp",
	})(sdk)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && o != origin && o != "https://claude.ai" && o != "https://claude.com" {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		bearer.ServeHTTP(w, r)
	})
}

// errMCPVerify は、トークンの確かめで内部のエラーが起きたとき（外には固定の文だけを出す）。
var errMCPVerify = errors.New("token verification is unavailable")

const (
	tokenPrincipal = "principal"
	tokenRequest   = "request"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}
