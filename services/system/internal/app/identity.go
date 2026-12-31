package app

import (
	"context"
	"fmt"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/web"
	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"
	"github.com/fumikun/hr/services/system/internal/api"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	lgapp "github.com/fumikun/hr/services/system/internal/licensegroup/app"
	mcpapp "github.com/fumikun/hr/services/system/internal/mcp/app"
)

// ProvideIdentityService は KOS の ID の側のユースケース（RP のセッション・人の状態・二者承認・招待）を組み立てる。
func ProvideIdentityService(cfg *config.Config, st *idpg.Store, r tx.Runner, c clock.Clock, ids idgen.Generator,
	rec auditport.Recorder, log *slog.Logger, ob outbox.Publisher) (*idapp.Service, error) {
	return &idapp.Service{Store: st, Runner: r, Clock: c, IDs: ids, Audit: rec, Log: log, DevLogin: cfg.DevLoginEnabled(),
		Events: ob}, nil
}

// ProvidePhotoService は人のアイコンの写真（Microsoft アカウントの写真の保存・取得・削除）を組み立てる。
func ProvidePhotoService(st *idpg.Store) *idapp.PhotoService { return &idapp.PhotoService{Store: st} }

func ProvideCookies(cfg *config.Config) web.Cookies { return web.Cookies{Secure: cfg.SecureCookies()} }

func ProvideAuditRecorder(r *tx.PgxRunner, c clock.Clock, ids idgen.Generator) auditport.Recorder {
	return auditpg.NewRecorder(r, c, ids)
}

// SessionMiddleware はセッションを読み込む。
type SessionMiddleware func(http.Handler) http.Handler

func ProvideSessionMiddleware(s *idapp.Service, c web.Cookies, log *slog.Logger) SessionMiddleware {
	return web.Middleware(s, c, log)
}

// IdentityHandler は KOS の ID の API（/api/v1/auth/dev-login・/me・/admin/people の停止・再開・セッション・休眠）。
type IdentityHandler struct {
	Svc     *idapp.Service
	Cookies web.Cookies
	Cfg     *config.Config
	// Accounts は Kosensai ID の内部 API（停止・再開を、ID の側にも反映する）
	Accounts *accountsclient.Client
	// Licenses は人の所属（高実・執行部・放送部。/me の出し分け。10-FR-58）
	Licenses *lgapp.Service
	// Photos は人のアイコンの写真（/me/photo と、/me の photoUrl）
	Photos *idapp.PhotoService
	// Aff は、ほかの人の写真を見てよい人（所属のある人）かを確かめる
	Aff *Affiliation
	// MCP は AI アプリ（MCP）の接続（人のセッションの一括の失効と一緒に取り消す。SPEC-24）
	MCP *mcpapp.Service
}

func (h *IdentityHandler) meta(ctx context.Context) (idapp.Meta, http.ResponseWriter, *http.Request) {
	w, r := web.HTTPFrom(ctx)
	return idapp.Meta{IP: web.ClientIP(r, h.Cfg.TrustProxy), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(ctx)}, w, r
}

func (h *IdentityHandler) me(ctx context.Context, p *port.Principal) (api.Me, error) {
	m := api.Me{
		Id: p.PersonID, Email: p.Email, Name: p.Name, IsAdmin: p.IsAdmin, Aal: api.MeAal(p.AAL), Amr: p.AMR,
	}
	if h.Licenses != nil {
		groups, err := h.Licenses.Groups(ctx, uuid.UUID(p.PersonID))
		if err != nil {
			return api.Me{}, err
		}
		gs := []api.LicenseGroupCode{}
		for _, g := range groups {
			gs = append(gs, api.LicenseGroupCode(g))
		}
		m.Groups = &gs
	}
	if m.Amr == nil {
		m.Amr = []string{}
	}
	m.Impersonator = impersonatorOf(p)
	if h.Photos != nil {
		// 写真があるときだけ URL を出す（v は置いた時刻。取り替えたら URL が変わり、キャッシュが新しくなる）
		at, ok, err := h.Photos.PhotoUpdatedAt(ctx, uuid.UUID(p.PersonID))
		if err != nil {
			return api.Me{}, err
		}
		if ok {
			u := fmt.Sprintf("/api/v1/me/photo?v=%d", at.Unix())
			m.PhotoUrl = &u
		}
	}
	return m, nil
}

// impersonatorOf は代理操作の元の管理者の応答（代理操作の中でなければ nil）。
func impersonatorOf(p *port.Principal) *api.Impersonator {
	if p == nil || p.Impersonator == nil {
		return nil
	}
	return &api.Impersonator{Id: p.Impersonator.PersonID, Name: p.Impersonator.Name}
}

// StartImpersonation は管理者が、人として操作を始める（代理操作。SPEC-09）。
func (h *IdentityHandler) StartImpersonation(ctx context.Context, req api.StartImpersonationRequestObject) (api.StartImpersonationResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.StartActing(ctx, port.PrincipalFrom(ctx), req.Id, m); err != nil {
		return nil, err
	}
	return api.StartImpersonation204Response{}, nil
}

// StopImpersonation は代理操作を終え、管理者に戻る（代理操作の中でなければ何もしない）。
func (h *IdentityHandler) StopImpersonation(ctx context.Context, _ api.StopImpersonationRequestObject) (api.StopImpersonationResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.StopActing(ctx, port.PrincipalFrom(ctx), m); err != nil {
		return nil, err
	}
	return api.StopImpersonation204Response{}, nil
}

func (h *IdentityHandler) login(ctx context.Context, l *idapp.Login) (api.Me, error) {
	w, _ := web.HTTPFrom(ctx)
	h.Cookies.SetSession(w, l.Token)
	return h.me(ctx, l.Principal)
}

func (h *IdentityHandler) DevLogin(ctx context.Context, req api.DevLoginRequestObject) (api.DevLoginResponseObject, error) {
	m, _, _ := h.meta(ctx)
	l, err := h.Svc.DevLoginAs(ctx, req.Body.Email, m)
	if err != nil {
		return nil, err
	}
	me, err := h.login(ctx, l)
	return api.DevLogin200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

// ListDevUsers は開発用ログインの人の一覧（ログイン画面のテストアカウント）。無効なら 404。
func (h *IdentityHandler) ListDevUsers(ctx context.Context, _ api.ListDevUsersRequestObject) (api.ListDevUsersResponseObject, error) {
	us, err := h.Svc.DevUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListDevUsers200JSONResponse{}
	for _, u := range us {
		out = append(out, api.DevUser{Email: u.Email, Name: u.Name, IsAdmin: u.IsAdmin, Labels: u.Labels})
	}
	return out, nil
}

func (h *IdentityHandler) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	me, err := h.me(ctx, port.PrincipalFrom(ctx))
	return api.GetMe200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

// mePhotoResponse は、アイコンの写真（JPEG）を書く応答。ブラウザが持ってよい（private）。
type mePhotoResponse struct{ data []byte }

func (r mePhotoResponse) VisitGetMePhotoResponse(w http.ResponseWriter) error { return r.write(w) }

func (r mePhotoResponse) VisitGetPersonPhotoResponse(w http.ResponseWriter) error { return r.write(w) }

func (r mePhotoResponse) write(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(r.data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(r.data)
	return err
}

// GetMePhoto は自分のアイコンの写真を返す（写真がなければ 404）。本人だけ（主体の人の写真を読む）。
func (h *IdentityHandler) GetMePhoto(ctx context.Context, _ api.GetMePhotoRequestObject) (api.GetMePhotoResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil || h.Photos == nil {
		return nil, domain.ErrNotFound
	}
	data, _, err := h.Photos.Photo(ctx, uuid.UUID(p.PersonID))
	if err != nil {
		return nil, err
	}
	return mePhotoResponse{data: data}, nil
}

// GetPersonPhoto は人のアイコンの写真を返す。見てよいのは、本人・所属のある人・管理者（ほかの人には、ないものとして 404）。
func (h *IdentityHandler) GetPersonPhoto(ctx context.Context, req api.GetPersonPhotoRequestObject) (api.GetPersonPhotoResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil || h.Photos == nil {
		return nil, domain.ErrNotFound
	}
	if req.Id != uuid.UUID(p.PersonID) {
		if ok, err := h.Aff.has(ctx); err != nil {
			return nil, err
		} else if !ok {
			return nil, domain.ErrNotFound
		}
	}
	data, _, err := h.Photos.Photo(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return mePhotoResponse{data: data}, nil
}

// maxPhotoLookup は、一度に引ける人の数の上限（OpenAPI の maxItems と同じ）
const maxPhotoLookup = 200

// LookupPersonPhotos は、写真のある人の URL をまとめて返す（一覧の画面が、写真のない人の画像を取りに行かないため）。
func (h *IdentityHandler) LookupPersonPhotos(ctx context.Context, req api.LookupPersonPhotosRequestObject) (api.LookupPersonPhotosResponseObject, error) {
	out := api.LookupPersonPhotos200JSONResponse{}
	p := port.PrincipalFrom(ctx)
	if p == nil || h.Photos == nil || req.Body == nil {
		return out, nil
	}
	ids := req.Body.PersonIds
	if len(ids) > maxPhotoLookup {
		ids = ids[:maxPhotoLookup]
	}
	ok, err := h.Aff.has(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		// 所属のない人には、自分の分だけ
		me := uuid.UUID(p.PersonID)
		if !slices.Contains(ids, me) {
			return out, nil
		}
		ids = []uuid.UUID{me}
	}
	at, err := h.Photos.PhotosUpdatedAt(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, t := range at {
		out = append(out, api.PersonPhoto{PersonId: id, Url: fmt.Sprintf("/api/v1/people/%s/photo?v=%d", id, t.Unix())})
	}
	return out, nil
}

// DeleteMePhoto は自分のアイコンの写真を消す（写真がなくても 204）。
func (h *IdentityHandler) DeleteMePhoto(ctx context.Context, _ api.DeleteMePhotoRequestObject) (api.DeleteMePhotoResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil || h.Photos == nil {
		return nil, domain.ErrNotFound
	}
	if err := h.Photos.DeletePhoto(ctx, uuid.UUID(p.PersonID)); err != nil {
		return nil, err
	}
	return api.DeleteMePhoto204Response{}, nil
}

// SuspendPerson は人を停止する（Buddycom は KOS と連動しないので、ID の案内は出さない）。
func (h *IdentityHandler) SuspendPerson(ctx context.Context, req api.SuspendPersonRequestObject) (api.SuspendPersonResponseObject, error) {
	m, _, _ := h.meta(ctx)
	// Kosensai ID の側で止めてから、KOS の写しを止める（ID の側が失敗したら、KOS は変えない）
	if h.Accounts != nil {
		if err := h.Accounts.Suspend(ctx, uuid.UUID(req.Id)); err != nil {
			return nil, err
		}
	}
	if err := h.Svc.Suspend(ctx, port.PrincipalFrom(ctx), req.Id, m); err != nil {
		return nil, err
	}
	return api.SuspendPerson204Response{}, nil
}

func (h *IdentityHandler) ReactivatePerson(ctx context.Context, req api.ReactivatePersonRequestObject) (api.ReactivatePersonResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if h.Accounts != nil {
		if err := h.Accounts.Activate(ctx, uuid.UUID(req.Id)); err != nil {
			return nil, err
		}
	}
	if err := h.Svc.Reactivate(ctx, port.PrincipalFrom(ctx), req.Id, m); err != nil {
		return nil, err
	}
	return api.ReactivatePerson204Response{}, nil
}

func (h *IdentityHandler) RevokePersonSessions(ctx context.Context, req api.RevokePersonSessionsRequestObject) (api.RevokePersonSessionsResponseObject, error) {
	m, _, _ := h.meta(ctx)
	n, err := h.Svc.RevokeAll(ctx, port.PrincipalFrom(ctx), req.Id, m)
	if err != nil {
		return nil, err
	}
	// AI アプリ（MCP）の接続も取り消す（SPEC-24 24-FR-14）。人の全部のセッションを失効させるのと同じ
	if _, err := h.MCP.RevokeAll(ctx, uuid.UUID(req.Id)); err != nil {
		return nil, err
	}
	return api.RevokePersonSessions200JSONResponse{Revoked: n}, nil
}

// RunDormancy は年度末の休眠を行う（管理者。id は次の年度。03-FR-72）。
func (h *IdentityHandler) RunDormancy(ctx context.Context, req api.RunDormancyRequestObject) (api.RunDormancyResponseObject, error) {
	m, _, _ := h.meta(ctx)
	res, err := h.Svc.Dormancy(ctx, port.PrincipalFrom(ctx), uuid.UUID(req.Id), req.Body.DryRun, m)
	if err != nil {
		return nil, err
	}
	out := api.RunDormancy200JSONResponse{Count: res.Count, People: make([]api.DormancyPerson, 0, len(res.People))}
	for _, t := range res.People {
		out.People = append(out.People, api.DormancyPerson{PersonId: openapi_types.UUID(t.PersonID), DisplayName: t.DisplayName})
	}
	return out, nil
}
