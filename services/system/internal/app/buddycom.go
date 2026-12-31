package app

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	bcpg "github.com/fumikun/hr/services/system/internal/buddycom/adapter/out/pg"
	bcapp "github.com/fumikun/hr/services/system/internal/buddycom/app"
	"github.com/fumikun/hr/services/system/internal/buddycom/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// ProvideBuddycom は Buddycom の配布の Provider（16-FR-10〜13。旧 Hono の buddycom）。
// 鍵（ENC_KEYS_BUDDYCOM）がなければ Enabled が偽になり、すべての経路が 404 になる（旧 Hono の BUDDYCOM_ENC_KEY と同じ）。
// 旧い形の暗号文を読むための鍵（BUDDYCOM_ENC_KEY）は cfg.BuddycomLegacyKey。
func ProvideBuddycom(r *tx.PgxRunner, rec auditport.Recorder, kr *crypto.Keyring, legacy BuddycomLegacyKey, c clock.Clock) *bcapp.Service {
	s := &bcapp.Service{Store: bcpg.NewStore(r), Runner: r, Audit: rec, Legacy: legacy, Now: c.Now}
	if kr != nil && kr.Has(crypto.PurposeBuddycom) {
		s.Env = kr
	}
	return s
}

// BuddycomLegacyKey は旧い鍵（BUDDYCOM_ENC_KEY の生の 32 バイト。nil なら旧い暗号文は読めない）。
type BuddycomLegacyKey []byte

// BuddycomHandler は Buddycom の配布の API。旧 URL は legacy_buddycom.go が書き換えて、ここに届ける。
// エラーの形は旧 Hono と同じ {error: ...}。鍵がないときは 404（ErrDisabled）。
type BuddycomHandler struct {
	Svc *bcapp.Service
}

func buddycomActor(ctx context.Context) bcapp.Actor {
	a := bcapp.Actor{RequestID: httpx.RequestID(ctx)}
	if p := port.PrincipalFrom(ctx); p != nil {
		a.Person, a.Session = p.PersonID, p.SessionID
	}
	return a
}

var (
	bcDigitsOnly = regexp.MustCompile(`^\d+$`)
	bcGroupID    = regexp.MustCompile(`^[^\s;,@"'#]+$`)
	bcDeptKey    = regexp.MustCompile(`^\d+$`)
)

const bcMaxCSV = 1_000_000

func bcErr(code string) api.LegacyErrorJSONResponse { return legacyErr(code) }

func bcNotFound() api.LegacyErrorJSONResponse { return legacyErr("not_found") }

func bcCardDTO(v bcapp.CardView) api.BuddycomMyCard {
	out := api.BuddycomMyCard{LoginId: v.LoginID, Password: v.Password, ClosesAt: v.ClosesAt, ViewedAt: v.ViewedAt}
	return out
}

func bcSummaryDTO(s bcapp.Summary) api.BuddycomPreview {
	out := api.BuddycomPreview{Accounts: s.Accounts, Matched: s.Matched, Excluded: s.Others, Ignored: s.Ignored,
		Errors: bcErrorsDTO(s.Errors)}
	for _, u := range s.Unmatched {
		out.Unmatched = append(out.Unmatched, struct {
			DisplayName string `json:"displayName"`
			StudentNo   string `json:"studentNo"`
		}{DisplayName: u.DisplayName, StudentNo: u.StudentNo})
	}
	for _, m := range s.EmailMismatches {
		out.EmailMismatches = append(out.EmailMismatches, struct {
			AppEmail  string `json:"appEmail"`
			CsvEmail  string `json:"csvEmail"`
			StudentNo string `json:"studentNo"`
		}{AppEmail: m.AppEmail, CsvEmail: m.CSVEmail, StudentNo: m.StudentNo})
	}
	for _, w := range s.WithoutAccount {
		out.WithoutAccount = append(out.WithoutAccount, struct {
			Name   string `json:"name"`
			UserId int    `json:"userId"`
		}{Name: w.Name, UserId: w.UserID})
	}
	return out
}

func bcErrorsDTO(es []domain.CSVError) []api.BuddycomCsvError {
	out := make([]api.BuddycomCsvError, 0, len(es))
	for _, e := range es {
		out = append(out, api.BuddycomCsvError{Line: e.Line, Message: e.Message})
	}
	return out
}

func (h *BuddycomHandler) GetMyBuddycom(ctx context.Context, _ api.GetMyBuddycomRequestObject) (api.GetMyBuddycomResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	v, err := h.Svc.MyCard(ctx, uid)
	switch {
	case err == nil:
		return api.GetMyBuddycom200JSONResponse(bcCardDTO(v)), nil
	case bcHasNotFound(err):
		return api.GetMyBuddycom404JSONResponse{LegacyErrorJSONResponse: bcNotFound()}, nil
	}
	return nil, err
}

func (h *BuddycomHandler) MarkMyBuddycomViewed(ctx context.Context, _ api.MarkMyBuddycomViewedRequestObject) (api.MarkMyBuddycomViewedResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	err := h.Svc.MarkViewed(ctx, uid)
	switch {
	case err == nil:
		return api.MarkMyBuddycomViewed200JSONResponse{Ok: true}, nil
	case bcHasNotFound(err):
		return api.MarkMyBuddycomViewed404JSONResponse{LegacyErrorJSONResponse: bcNotFound()}, nil
	}
	return nil, err
}

func (h *BuddycomHandler) PreviewBuddycomCsv(ctx context.Context, req api.PreviewBuddycomCsvRequestObject) (api.PreviewBuddycomCsvResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	if req.Body == nil || len(req.Body.Csv) > bcMaxCSV {
		return api.PreviewBuddycomCsv400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
	}
	_, sum, err := h.Svc.Analyze(ctx, req.Body.Csv)
	if err != nil {
		return nil, err
	}
	return api.PreviewBuddycomCsv200JSONResponse(bcSummaryDTO(sum)), nil
}

func (h *BuddycomHandler) ImportBuddycomCsv(ctx context.Context, req api.ImportBuddycomCsvRequestObject) (api.ImportBuddycomCsvResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	if req.Body == nil || len(req.Body.Csv) > bcMaxCSV {
		return api.ImportBuddycomCsv422JSONResponse(api.BuddycomCsvErrors{Errors: []api.BuddycomCsvError{}}), nil
	}
	sum, errs, err := h.Svc.Import(ctx, buddycomActor(ctx), req.Body.Csv)
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return api.ImportBuddycomCsv422JSONResponse(api.BuddycomCsvErrors{Errors: bcErrorsDTO(errs)}), nil
	}
	return api.ImportBuddycomCsv200JSONResponse{Imported: sum.Accounts, Matched: sum.Matched}, nil
}

func (h *BuddycomHandler) GetBuddycomStatus(ctx context.Context, _ api.GetBuddycomStatusRequestObject) (api.GetBuddycomStatusResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	st, err := h.Svc.Status(ctx)
	if err != nil {
		return nil, err
	}
	var out api.BuddycomStatus
	out.Summary.Accounts, out.Summary.Matched, out.Summary.Viewed, out.Summary.Unviewed = st.Accounts, st.Matched, st.Viewed, st.Unviewed
	out.Users = []struct {
		DepartmentIds []int                        `json:"departmentIds"`
		FirstViewedAt *time.Time                   `json:"firstViewedAt"`
		Name          string                       `json:"name"`
		State         api.BuddycomStatusUsersState `json:"state"`
		StudentNo     *string                      `json:"studentNo"`
		UserId        int                          `json:"userId"`
	}{}
	for _, u := range st.Users {
		ids := u.DepartmentIDs
		if ids == nil {
			ids = []int{}
		}
		out.Users = append(out.Users, struct {
			DepartmentIds []int                        `json:"departmentIds"`
			FirstViewedAt *time.Time                   `json:"firstViewedAt"`
			Name          string                       `json:"name"`
			State         api.BuddycomStatusUsersState `json:"state"`
			StudentNo     *string                      `json:"studentNo"`
			UserId        int                          `json:"userId"`
		}{DepartmentIds: ids, FirstViewedAt: u.FirstViewedAt, Name: u.Name, State: api.BuddycomStatusUsersState(u.State), StudentNo: u.StudentNo, UserId: u.UserID})
	}
	return api.GetBuddycomStatus200JSONResponse(out), nil
}

func (h *BuddycomHandler) RevealBuddycomUser(ctx context.Context, req api.RevealBuddycomUserRequestObject) (api.RevealBuddycomUserResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	id, ok := parseBCID(req.Id)
	if !ok {
		return api.RevealBuddycomUser404JSONResponse{LegacyErrorJSONResponse: bcNotFound()}, nil
	}
	login, pw, err := h.Svc.AdminView(ctx, buddycomActor(ctx), id)
	switch {
	case err == nil:
		return api.RevealBuddycomUser200JSONResponse{LoginId: login, Password: pw}, nil
	case bcHasNotFound(err):
		return api.RevealBuddycomUser404JSONResponse{LegacyErrorJSONResponse: bcNotFound()}, nil
	}
	return nil, err
}

func (h *BuddycomHandler) UpsertBuddycomUser(ctx context.Context, req api.UpsertBuddycomUserRequestObject) (api.UpsertBuddycomUserResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	id, ok := parseBCID(req.Id)
	if !ok {
		return api.UpsertBuddycomUser404JSONResponse{Error: "not_found"}, nil
	}
	b := req.Body
	if b == nil {
		return api.UpsertBuddycomUser400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
	}
	in := bcapp.AccountInput{}
	pw := strings.TrimSpace(b.Password)
	if pw == "" || len([]rune(pw)) > 200 {
		return api.UpsertBuddycomUser400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
	}
	in.Password = pw
	if b.LoginId != nil {
		l := strings.TrimSpace(*b.LoginId)
		if len([]rune(l)) > 200 {
			return api.UpsertBuddycomUser400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
		}
		in.LoginID = &l
	}
	if b.DisplayName != nil {
		n := strings.TrimSpace(*b.DisplayName)
		if n == "" || len([]rune(n)) > 100 {
			return api.UpsertBuddycomUser400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
		}
		in.DisplayName = &n
	}
	login, err := h.Svc.UpsertUser(ctx, buddycomActor(ctx), id, in)
	switch {
	case err == nil:
		return api.UpsertBuddycomUser200JSONResponse{Ok: true, LoginId: login}, nil
	case errors.Is(err, bcapp.ErrLoginIDRequired):
		return api.UpsertBuddycomUser400JSONResponse{LegacyErrorJSONResponse: bcErr("login_id_required")}, nil
	case bcHasNotFound(err):
		return api.UpsertBuddycomUser404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

func bcStateOf(s domain.State) api.BuddycomPeriodStateState { return api.BuddycomPeriodStateState(s) }

func (h *BuddycomHandler) GetBuddycomPeriods(ctx context.Context, _ api.GetBuddycomPeriodsRequestObject) (api.GetBuddycomPeriodsResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	v, err := h.Svc.Periods(ctx)
	if err != nil {
		return nil, err
	}
	out := api.BuddycomPeriods{Global: api.BuddycomPeriodState{OpensAt: v.Global.OpensAt, ClosesAt: v.Global.ClosesAt, State: bcStateOf(v.GlobalState)}}
	out.Departments = []struct {
		ClosesAt     *time.Time `json:"closesAt"`
		DepartmentId int        `json:"departmentId"`
		Effective    struct {
			ClosesAt *time.Time                                   `json:"closesAt"`
			From     api.BuddycomPeriodsDepartmentsEffectiveFrom  `json:"from"`
			OpensAt  *time.Time                                   `json:"opensAt"`
			State    api.BuddycomPeriodsDepartmentsEffectiveState `json:"state"`
		} `json:"effective"`
		Name    string     `json:"name"`
		OpensAt *time.Time `json:"opensAt"`
		Target  int        `json:"target"`
		Viewed  int        `json:"viewed"`
	}{}
	for _, d := range v.Departments {
		row := struct {
			ClosesAt     *time.Time `json:"closesAt"`
			DepartmentId int        `json:"departmentId"`
			Effective    struct {
				ClosesAt *time.Time                                   `json:"closesAt"`
				From     api.BuddycomPeriodsDepartmentsEffectiveFrom  `json:"from"`
				OpensAt  *time.Time                                   `json:"opensAt"`
				State    api.BuddycomPeriodsDepartmentsEffectiveState `json:"state"`
			} `json:"effective"`
			Name    string     `json:"name"`
			OpensAt *time.Time `json:"opensAt"`
			Target  int        `json:"target"`
			Viewed  int        `json:"viewed"`
		}{DepartmentId: d.DepartmentID, Name: d.Name, OpensAt: d.Own.OpensAt, ClosesAt: d.Own.ClosesAt, Target: d.Target, Viewed: d.Viewed}
		row.Effective.OpensAt, row.Effective.ClosesAt = d.Effective.OpensAt, d.Effective.ClosesAt
		row.Effective.From = api.BuddycomPeriodsDepartmentsEffectiveFrom(d.Effective.From)
		row.Effective.State = api.BuddycomPeriodsDepartmentsEffectiveState(d.EffState)
		out.Departments = append(out.Departments, row)
	}
	return api.GetBuddycomPeriods200JSONResponse(out), nil
}

func (h *BuddycomHandler) SetBuddycomPeriod(ctx context.Context, req api.SetBuddycomPeriodRequestObject) (api.SetBuddycomPeriodResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	if req.Body == nil {
		return api.SetBuddycomPeriod400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
	}
	p, ok := bcPeriodOf(*req.Body)
	if !ok {
		return api.SetBuddycomPeriod400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
	}
	if err := h.Svc.SetGlobalPeriod(ctx, buddycomActor(ctx), p); err != nil {
		return nil, err
	}
	return api.SetBuddycomPeriod200JSONResponse{Ok: true}, nil
}

func (h *BuddycomHandler) SetBuddycomDepartmentPeriod(ctx context.Context, req api.SetBuddycomDepartmentPeriodRequestObject) (api.SetBuddycomDepartmentPeriodResponseObject, error) {
	if !h.Svc.Enabled() {
		return nil, bcDisabled()
	}
	id, ok := parseBCID(req.DepartmentId)
	if !ok {
		return api.SetBuddycomDepartmentPeriod404JSONResponse{Error: "not_found"}, nil
	}
	if req.Body == nil {
		return api.SetBuddycomDepartmentPeriod400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
	}
	p, ok := bcPeriodOf(*req.Body)
	if !ok {
		return api.SetBuddycomDepartmentPeriod400JSONResponse{LegacyErrorJSONResponse: bcErr("invalid")}, nil
	}
	err := h.Svc.SetDeptPeriod(ctx, buddycomActor(ctx), id, p)
	switch {
	case err == nil:
		return api.SetBuddycomDepartmentPeriod200JSONResponse{Ok: true}, nil
	case bcHasNotFound(err):
		return api.SetBuddycomDepartmentPeriod404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

// bcNow は判定の時刻（テストでは Svc.Now を使う）。
func (h *BuddycomHandler) bcNow() time.Time {
	if h.Svc.Now != nil {
		return h.Svc.Now()
	}
	return time.Now()
}

func bcPeriodOf(b api.BuddycomPeriodRequest) (domain.Period, bool) {
	if (b.OpensAt == nil) != (b.ClosesAt == nil) {
		return domain.Period{}, false
	}
	if b.OpensAt != nil && !b.ClosesAt.After(*b.OpensAt) {
		return domain.Period{}, false
	}
	return domain.Period{OpensAt: b.OpensAt, ClosesAt: b.ClosesAt}, true
}

func bcDisabled() error { return bcapp.ErrDisabled }

// bcServiceErr は共通のエラーを、応答の型に合わせる。対応のないものは nil（呼び出し側で扱う）。
func bcHasNotFound(err error) bool { return errors.Is(err, bcapp.ErrNotFound) }

func parseBCID(s string) (int, bool) { return shiftID(s) }
