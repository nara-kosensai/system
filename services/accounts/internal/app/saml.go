package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/api"
	bcapp "github.com/fumikun/hr/services/accounts/internal/buddycom/app"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	iddomain "github.com/fumikun/hr/services/accounts/internal/identity/domain"
	idport "github.com/fumikun/hr/services/accounts/internal/identity/port"
	samlhttp "github.com/fumikun/hr/services/accounts/internal/saml/adapter/in/http"
	samlpg "github.com/fumikun/hr/services/accounts/internal/saml/adapter/out/pg"
	samlapp "github.com/fumikun/hr/services/accounts/internal/saml/app"
	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	samlport "github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// ProvideSAML は SAML の IdP のサービスを作る。署名鍵の封じ鍵（ENC_KEYS_SAML）がなければ、入口は 503 になる。
// 許可（使ってよい Buddycom の ID）は Kosensai ID の写し（buddycom_entitlement）だけで決める（KOS を呼ばない）。
// 二者承認の操作（SP の登録・変更、鍵の切り替え）は identity の二者承認に登録する（08-FR-42）。
func ProvideSAML(r *tx.PgxRunner, rec auditport.Recorder, kr *crypto.Keyring, cfg *config.Config, c clock.Clock,
	bc *bcapp.Service, ident *idapp.Service, mailer idapp.Mailer) *samlapp.Service {
	bcs := samlBuddycom{BC: bc}
	s := &samlapp.Service{
		Store: samlpg.NewStore(r), Runner: r, Audit: rec,
		Directory:  samlDirectory{R: r},
		Identities: bcs,
		Periods:    bcs,
		Sessions:   samlSessions{Ident: ident},
		Tenant:     bcs,
		Logins:     bcs,
		Origin:     cfg.IDOrigin(),
		Now:        c.Now,
		IDs:        idgen.V7{},
		Dual:       samlDual{Ident: ident},
		Admins:     samlAdmins{R: r},
		Notify:     samlNotifier{R: r, Mailer: mailer},
	}
	if kr != nil && kr.Has(crypto.PurposeSAML) {
		s.Env = kr
	}
	registerDualActions(ident, s)
	return s
}

// registerDualActions は、二者承認の承認のときに行う操作を identity に登録する（SAML の SP と鍵）。
func registerDualActions(ident *idapp.Service, s *samlapp.Service) {
	sp := samlDualPerformer{Svc: s}
	for _, a := range []string{domain.ActionSPCreate, domain.ActionSPUpdate, domain.ActionKeyActivate} {
		ident.RegisterDual(a, sp)
	}
}

// samlDual は二者承認の申請を identity に作らせる（SAML の口）。申請した人は、要求の人（ログイン中の管理者）。
type samlDual struct{ Ident *idapp.Service }

var _ samlport.Dual = samlDual{}

func (d samlDual) Request(ctx context.Context, _ samlport.Caller, action string, data []byte) (samlport.DualRequest, error) {
	pr := idport.PrincipalFrom(ctx)
	if pr == nil {
		return samlport.DualRequest{}, iddomain.ErrNotAllowed
	}
	r, err := d.Ident.RequestAction(ctx, pr, action, "", data, idapp.Meta{RequestID: httpx.RequestID(ctx)})
	if err != nil {
		return samlport.DualRequest{}, err
	}
	return samlport.DualRequest{ID: r.ID, Action: r.Action, Status: r.Status, RequestedBy: r.RequestedBy, RequestedAt: r.RequestedAt}, nil
}

// samlDualPerformer は承認された SAML の操作（SP・鍵）を行う（identity の二者承認から呼ぶ）。
type samlDualPerformer struct{ Svc *samlapp.Service }

var _ idapp.DualPerformer = samlDualPerformer{}

func (p samlDualPerformer) Perform(ctx context.Context, approver *idport.Principal, d idapp.DualRequest, id uuid.UUID, m idapp.Meta) error {
	return p.Svc.ApplyDual(ctx, samlCallerOf(approver, m), samlapp.DualAction{ID: id, Action: d.Action, Data: d.Data, RequestedBy: d.RequestedBy})
}

// samlCallerOf は承認した人を、SAML の口の形にする。
func samlCallerOf(p *idport.Principal, m idapp.Meta) samlport.Caller {
	c := samlport.Caller{RequestID: m.RequestID}
	if p != nil {
		c.PersonID, c.SessionID, c.AAL, c.AMR = p.PersonID, p.SessionID, p.AAL, p.AMR
	}
	return c
}

// samlAdmins は有効な管理者の人（証明書の期限の通知の宛先）。人の表は identity の持ち物だが、読むだけの問い合わせをここでする。
type samlAdmins struct{ R *tx.PgxRunner }

var _ samlport.Admins = samlAdmins{}

// ActiveAdmins は有効な管理者の人の id を返す。
func (a samlAdmins) ActiveAdmins(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := a.R.Querier(ctx).Query(ctx, `SELECT id FROM account WHERE is_admin AND status = 'active' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// samlNotifier は本人にメールで知らせる（証明書の期限の通知。08-FR-41）。Kosensai ID はメールを accounts から直接送る（KOS の受信箱は使わない）。
type samlNotifier struct {
	R      *tx.PgxRunner
	Mailer idapp.Mailer
}

var _ samlport.Notifier = samlNotifier{}

func (n samlNotifier) Notify(ctx context.Context, person uuid.UUID, title, body string) error {
	if n.Mailer == nil {
		return errors.New("saml: mail is not configured")
	}
	var email string
	if err := n.R.Querier(ctx).QueryRow(ctx, `SELECT email FROM account WHERE id = $1`, person).Scan(&email); err != nil {
		return err
	}
	return n.Mailer.Send(ctx, email, title, body)
}

// samlExpiryHour は証明書の期限の通知を送る時刻（日本時間の朝8時）。
const samlExpiryHour = 8

// samlExpiryWorker は毎朝、現役の署名鍵の期限を確かめて管理者へ知らせる（08-FR-41）。同じ日に何度動いても、記録で一度だけになる。
func samlExpiryWorker(svc *samlapp.Service, log *slog.Logger, c clock.Clock) func(context.Context) {
	return func(ctx context.Context) {
		for {
			now := c.Now().In(jst)
			next := time.Date(now.Year(), now.Month(), now.Day(), samlExpiryHour, 0, 0, 0, jst)
			if !next.After(now) {
				next = next.AddDate(0, 0, 1)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(now)):
			}
			if n, err := svc.NotifyExpiry(ctx); err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "saml: certificate expiry notice", "err", err, "sent", n)
			}
		}
	}
}

// jst は日本時間（朝の作業の時刻に使う）。
var jst = time.FixedZone("JST", 9*60*60)

// ProvideSAMLHTTP は /saml/metadata と /saml/sso の入口。選択画面への送り先は同じ origin（ID_PUBLIC_ORIGIN）。
func ProvideSAMLHTTP(svc *samlapp.Service, cfg *config.Config, log *slog.Logger) *samlhttp.Handler {
	return &samlhttp.Handler{Svc: svc, Log: log, SPAOrigin: cfg.IDOrigin()}
}

// samlDirectory は人の状態を読む（停止・休眠の判定）。Kosensai ID は部門などの KOS の属性を持たない（06-FR-21）。
type samlDirectory struct{ R *tx.PgxRunner }

var _ samlport.Directory = samlDirectory{}

// PersonFacts は人の状態。いなければ有効でない（ログインさせない）。
func (d samlDirectory) PersonFacts(ctx context.Context, personID uuid.UUID) (samlport.Facts, error) {
	var status string
	err := d.R.Querier(ctx).QueryRow(ctx, `SELECT status FROM account WHERE id = $1`, personID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return samlport.Facts{}, nil
	}
	if err != nil {
		return samlport.Facts{}, err
	}
	return samlport.Facts{Active: status == "active"}, nil
}

// samlBuddycom は Buddycom の利用の許可（Kosensai ID の写し）を、SAML の口の形にする。判定は bcapp.Service が行う。
type samlBuddycom struct{ BC *bcapp.Service }

var (
	_ samlport.Identities = samlBuddycom{}
	_ samlport.Periods    = samlBuddycom{}
	_ samlport.Tenant     = samlBuddycom{}
	_ samlport.LoginLog   = samlBuddycom{}
)

// UsableIdentities は人が今使ってよい ID（08-FR-20・26）。
func (s samlBuddycom) UsableIdentities(ctx context.Context, personID uuid.UUID, now time.Time) ([]samlport.Identity, error) {
	ents, err := s.BC.Usable(ctx, personID, now)
	if err != nil {
		return nil, err
	}
	out := make([]samlport.Identity, 0, len(ents))
	for _, e := range ents {
		id, err := uuid.Parse(e.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, samlport.Identity{ID: id, LoginID: e.LoginID, Kind: e.Kind,
			DisplayName: e.DisplayName, Department: e.DepartmentName, Title: e.Title})
	}
	return out, nil
}

// HasUnapproved は、人に KOS が承認していない割り当てがあるか（08-FR-26）。
func (s samlBuddycom) HasUnapproved(ctx context.Context, personID uuid.UUID, now time.Time) (bool, error) {
	return s.BC.Unapproved(ctx, personID, now)
}

// Closed は、使える ID はあるのに配布期間の外にあるか（08-FR-20）。
func (s samlBuddycom) Closed(ctx context.Context, personID uuid.UUID, now time.Time) (bool, error) {
	return s.BC.WindowClosed(ctx, personID, now)
}

// TenantDomain はテナントのドメイン（未設定ならエラー。応答は作らない）。
func (s samlBuddycom) TenantDomain(ctx context.Context) (string, error) {
	return s.BC.TenantDomain(ctx)
}

// RecordLogin は Buddycom のログインの記録（発行・拒否）を書く。
func (s samlBuddycom) RecordLogin(ctx context.Context, in samlport.LoginRecord) error {
	return s.BC.RecordLogin(ctx, bcapp.LoginRecord{EntitlementID: in.IdentityID, PersonID: in.PersonID,
		Result: in.Result, Reason: in.Reason, SessionID: in.SessionID, At: in.At})
}

// samlSessions はセッションの本人確認の時刻（identity の口）。
type samlSessions struct{ Ident *idapp.Service }

func (s samlSessions) SessionAuthTime(ctx context.Context, id uuid.UUID) (time.Time, error) {
	return s.Ident.SessionAuthTime(ctx, id)
}

// SAMLHandler は SAML の IdP の API（管理の SP の登録と、本人の選択画面）。
type SAMLHandler struct {
	Svc *samlapp.Service
}

// samlCaller は要求した人（ログイン中の主体）を、SAML のサービスの口に渡す形にする。
func samlCaller(ctx context.Context) samlport.Caller {
	c := samlport.Caller{RequestID: httpx.RequestID(ctx)}
	if p := idport.PrincipalFrom(ctx); p != nil {
		c.PersonID, c.SessionID, c.AAL, c.AMR = p.PersonID, p.SessionID, p.AAL, p.AMR
	}
	return c
}

// samlProblem は SAML のエラーを、問題の応答の型に変える（承認の操作で起きたエラーも含む）。
func samlProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, samlapp.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, samlapp.ErrConflict):
		return http.StatusConflict, "conflict", "the request conflicts with the current state", true
	case errors.Is(err, samlapp.ErrNoNextKey):
		return http.StatusConflict, "no-prepared-key", "no prepared key; prepare the next key first", true
	case errors.Is(err, samlapp.ErrBadVariant):
		return http.StatusBadRequest, "invalid-request", "the submitted content is invalid", true
	case errors.Is(err, domain.ErrInvalidSP), errors.Is(err, samlapp.ErrBadRequest):
		return http.StatusBadRequest, "invalid-request", "the submitted content is invalid", true
	case errors.Is(err, samlapp.ErrUnavailable):
		return http.StatusServiceUnavailable, "saml-unavailable", "single sign-on is not available", true
	}
	return 0, "", "", false
}

// samlWritten は既知のエラーを問題の応答に書く。書いたら true（呼び出し側は nil, nil を返す）。
func samlWritten(ctx context.Context, err error) bool {
	w, r := web.HTTPFrom(ctx)
	var denied *samlapp.DeniedError
	switch {
	case errors.As(err, &denied):
		httpx.WriteProblemExt(w, r, http.StatusForbidden, "saml-denied", "the response cannot be given", "",
			map[string]any{"reason": denied.Reason})
	case errors.Is(err, samlapp.ErrNotFound):
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
	case errors.Is(err, samlapp.ErrConflict):
		httpx.WriteProblem(w, r, http.StatusConflict, "conflict", "the request conflicts with the current state", "")
	case errors.Is(err, samlapp.ErrNoNextKey):
		httpx.WriteProblem(w, r, http.StatusConflict, "no-prepared-key", "no prepared key; prepare the next key first", "")
	case errors.Is(err, samlapp.ErrBadVariant):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", "")
	case errors.Is(err, samlapp.ErrAlreadyAnswered):
		httpx.WriteProblem(w, r, http.StatusConflict, "already-answered", "this request was already answered", "")
	case errors.Is(err, samlapp.ErrNotUsable):
		httpx.WriteProblem(w, r, http.StatusForbidden, "not-usable", "this identity cannot be used", "")
	case errors.Is(err, samlapp.ErrStepUpRequired):
		w.Header().Set("WWW-Authenticate", `StepUp factors="passkey totp", max_age=300`)
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "step-up-required", "please verify your identity again", "")
	case errors.Is(err, domain.ErrInvalidSP), errors.Is(err, samlapp.ErrBadRequest):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", "")
	case errors.Is(err, samlapp.ErrUnavailable):
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "saml-unavailable", "single sign-on is not available", "")
	default:
		return false
	}
	return true
}

func samlSpDTO(sp samlapp.SP) api.SamlSp {
	out := api.SamlSp{Id: sp.ID, Name: sp.Name, EntityId: sp.EntityID, AcsUrl: sp.ACSURL, NameIdFormat: sp.NameIDFormat,
		SignResponse: sp.SignResponse, SignAssertion: sp.SignAssertion, Disabled: !sp.Enabled(),
		CreatedAt: sp.CreatedAt, UpdatedAt: sp.UpdatedAt}
	if sp.SPCertPEM != "" {
		c := sp.SPCertPEM
		out.SpCertPem = &c
	}
	return out
}

func samlSpInput(b *api.SamlSpInput) samlapp.SPInput {
	in := samlapp.SPInput{Name: b.Name, EntityID: b.EntityId, ACSURL: b.AcsUrl, NameIDFormat: string(b.NameIdFormat),
		SignResponse: b.SignResponse, SignAssertion: b.SignAssertion, Disabled: b.Disabled}
	if b.SpCertPem != nil {
		in.SPCertPEM = *b.SpCertPem
	}
	return in
}

// ListSamlSps は SP の一覧。
func (h *SAMLHandler) ListSamlSps(ctx context.Context, _ api.ListSamlSpsRequestObject) (api.ListSamlSpsResponseObject, error) {
	list, err := h.Svc.ListSPs(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListSamlSps200JSONResponse, 0, len(list))
	for _, sp := range list {
		out = append(out, samlSpDTO(sp))
	}
	return out, nil
}

// CreateSamlSp は SP の登録を申請する（二者承認。08-FR-42）。
func (h *SAMLHandler) CreateSamlSp(ctx context.Context, req api.CreateSamlSpRequestObject) (api.CreateSamlSpResponseObject, error) {
	if req.Body == nil {
		return nil, samlapp.ErrBadRequest
	}
	dr, err := h.Svc.RequestCreateSP(ctx, samlCaller(ctx), samlSpInput(req.Body))
	if err != nil {
		if samlWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	out := dualDTO(dr)
	out.Sp = req.Body
	return api.CreateSamlSp201JSONResponse(out), nil
}

// GetSamlSp は SP を1件見る。
func (h *SAMLHandler) GetSamlSp(ctx context.Context, req api.GetSamlSpRequestObject) (api.GetSamlSpResponseObject, error) {
	sp, err := h.Svc.GetSP(ctx, req.Id)
	if err != nil {
		if samlWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.GetSamlSp200JSONResponse(samlSpDTO(sp)), nil
}

// UpdateSamlSp は SP の内容の変更を申請する（二者承認。08-FR-42）。
func (h *SAMLHandler) UpdateSamlSp(ctx context.Context, req api.UpdateSamlSpRequestObject) (api.UpdateSamlSpResponseObject, error) {
	if req.Body == nil {
		return nil, samlapp.ErrBadRequest
	}
	dr, err := h.Svc.RequestUpdateSP(ctx, samlCaller(ctx), req.Id, samlSpInput(req.Body))
	if err != nil {
		if samlWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	out := dualDTO(dr)
	out.Sp, out.SpId = req.Body, &req.Id
	return api.UpdateSamlSp201JSONResponse(out), nil
}

// ListSamlKeys は署名鍵の一覧（状態と有効期間）。
func (h *SAMLHandler) ListSamlKeys(ctx context.Context, _ api.ListSamlKeysRequestObject) (api.ListSamlKeysResponseObject, error) {
	list, err := h.Svc.ListKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListSamlKeys200JSONResponse, 0, len(list))
	for _, k := range list {
		out = append(out, samlKeyDTO(k))
	}
	return out, nil
}

// RotateSamlKeys は鍵の更新の段階（08-FR-42）: prepare は次の鍵を作る。activate は切り替えを申請する（二者承認）。retire-next は準備中の鍵を捨てる。
func (h *SAMLHandler) RotateSamlKeys(ctx context.Context, req api.RotateSamlKeysRequestObject) (api.RotateSamlKeysResponseObject, error) {
	if req.Body == nil {
		return nil, samlapp.ErrBadRequest
	}
	var (
		out api.SamlKeyRotation
		err error
	)
	out.Step = api.SamlKeyRotationStep(req.Body.Step)
	switch req.Body.Step {
	case api.SamlKeyRotateRequestStepPrepare:
		var k samlapp.KeyView
		k, err = h.Svc.PrepareKey(ctx, samlCaller(ctx))
		if err == nil {
			dto := samlKeyDTO(k)
			out.Key = &dto
		}
	case api.SamlKeyRotateRequestStepActivate:
		var dr samlport.DualRequest
		dr, err = h.Svc.RequestActivateKey(ctx, samlCaller(ctx))
		if err == nil {
			dto := dualDTO(dr)
			out.DualRequest = &dto
		}
	case api.SamlKeyRotateRequestStepRetireNext:
		err = h.Svc.RetireNextKey(ctx, samlCaller(ctx))
	default:
		return nil, samlapp.ErrBadRequest
	}
	if err != nil {
		if samlWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.RotateSamlKeys200JSONResponse(out), nil
}

// GetSamlAdminMetadata は配布用のメタデータ（both は現役と準備中、next は準備中だけ）。
func (h *SAMLHandler) GetSamlAdminMetadata(ctx context.Context, req api.GetSamlAdminMetadataRequestObject) (api.GetSamlAdminMetadataResponseObject, error) {
	variant := samlapp.MetadataBoth
	if req.Params.Variant != nil {
		variant = string(*req.Params.Variant)
	}
	md, err := h.Svc.AdminMetadata(ctx, variant)
	if err != nil {
		if samlWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.GetSamlAdminMetadata200ApplicationxmlResponse{Body: bytes.NewReader(md), ContentLength: int64(len(md))}, nil
}

// GetSamlPending は選択画面の内容（本人の要求だけ）。
func (h *SAMLHandler) GetSamlPending(ctx context.Context, req api.GetSamlPendingRequestObject) (api.GetSamlPendingResponseObject, error) {
	c := samlCaller(ctx)
	v, err := h.Svc.Pending(ctx, c, req.Id)
	if err != nil {
		if samlWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.GetSamlPending200JSONResponse(samlPendingDTO(v)), nil
}

// samlPendingDTO は選択画面の内容を、API の形にする。reason は、入っているときだけ値を持つ（ほかは null）。
func samlPendingDTO(v samlapp.PendingView) api.SamlPending {
	out := api.SamlPending{SpName: v.SPName, Identities: []api.SamlPendingIdentity{}, DefaultIdentityId: v.DefaultIdentityID}
	if v.Reason != "" {
		r := v.Reason
		out.Reason = &r
	}
	for _, id := range v.Identities {
		out.Identities = append(out.Identities, api.SamlPendingIdentity{Id: id.ID, LoginId: id.LoginID,
			Kind: api.SamlPendingIdentityKind(id.Kind), DisplayName: id.DisplayName, Address: id.Address, NeedsStepUp: id.NeedsStepUp})
	}
	return out
}

// RespondSamlPending は選んだ ID で応答を作る（一度だけ）。
func (h *SAMLHandler) RespondSamlPending(ctx context.Context, req api.RespondSamlPendingRequestObject) (api.RespondSamlPendingResponseObject, error) {
	if req.Body == nil {
		return nil, samlapp.ErrBadRequest
	}
	out, err := h.Svc.Respond(ctx, samlCaller(ctx), req.Id, req.Body.IdentityId)
	if err != nil {
		if samlWritten(ctx, err) {
			return nil, nil
		}
		return nil, fmt.Errorf("saml respond: %w", err)
	}
	return api.RespondSamlPending200JSONResponse{AcsUrl: out.ACSURL, RelayState: out.RelayState, SamlResponse: out.SAMLResponse}, nil
}

// samlSpRequestJSON は SP の申請の中身（二者承認の data。saml/app の spRequest と同じ形）。承認する人の画面に出すために読む。
type samlSpRequestJSON struct {
	SPID          *uuid.UUID `json:"spId,omitempty"`
	Name          string     `json:"name"`
	EntityID      string     `json:"entityId"`
	ACSURL        string     `json:"acsUrl"`
	NameIDFormat  string     `json:"nameIdFormat"`
	SignResponse  bool       `json:"signResponse"`
	SignAssertion bool       `json:"signAssertion"`
	SPCertPEM     string     `json:"spCertPem,omitempty"`
	Disabled      bool       `json:"disabled"`
}

func (r samlSpRequestJSON) input() api.SamlSpInput {
	out := api.SamlSpInput{Name: r.Name, EntityId: r.EntityID, AcsUrl: r.ACSURL, NameIdFormat: api.SamlSpInputNameIdFormat(r.NameIDFormat),
		SignResponse: r.SignResponse, SignAssertion: r.SignAssertion, Disabled: r.Disabled}
	if r.SPCertPEM != "" {
		c := r.SPCertPEM
		out.SpCertPem = &c
	}
	return out
}

// dualDTO は申請の要約を応答の型にする（SAML の申請の結果）。
func dualDTO(d samlport.DualRequest) api.DualRequest {
	return api.DualRequest{Id: openapi_types.UUID(d.ID), Action: api.DualRequestAction(d.Action),
		Status: api.DualRequestStatus(d.Status), RequestedBy: openapi_types.UUID(d.RequestedBy), RequestedAt: d.RequestedAt}
}

// samlKeyDTO は署名鍵の1件（秘密鍵は含まない）。
func samlKeyDTO(k samlapp.KeyView) api.SamlSigningKey {
	return api.SamlSigningKey{Id: k.ID, State: api.SamlSigningKeyState(k.State), CertPem: k.CertPEM,
		NotBefore: k.NotBefore, NotAfter: k.NotAfter, Valid: k.Valid, CreatedAt: k.CreatedAt}
}
