package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/documents/adapter/out/pg"
	docapp "github.com/fumikun/hr/services/system/internal/documents/app"
	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/printlayout"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	filespg "github.com/fumikun/hr/services/system/internal/files/adapter/out/pg"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	filesdomain "github.com/fumikun/hr/services/system/internal/files/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// DocumentsSet は書類の様式（SPEC-11）の Provider。
var DocumentsSet = wire.NewSet(
	ProvideDocuments,
	wire.Struct(new(DocumentsHandler), "*"),
)

// ProvideDocuments は書類の様式のユースケースを組み立てる。
func ProvideDocuments(r *tx.PgxRunner, c clock.Clock) *docapp.Service {
	return &docapp.Service{Store: pg.NewStore(r), Files: templateFiles{st: filespg.NewStore(r)}, Now: c.Now}
}

// templateFiles は雛形のファイルの持ち主と検査の状態を files の保存先から返す（様式の Files port の実装）。
type templateFiles struct{ st *filespg.Store }

func (f templateFiles) TemplateFile(ctx context.Context, id uuid.UUID) (uuid.UUID, string, bool, error) {
	file, err := f.st.FileByID(ctx, id)
	if errors.Is(err, filesdomain.ErrNotFound) {
		return uuid.Nil, "", false, nil
	}
	if err != nil {
		return uuid.Nil, "", false, err
	}
	return file.OwnerID, file.Status, true, nil
}

// DocumentsHandler は /api/v1/form-templates・/api/v1/form-versions（SPEC-11、管理者。雛形の配布は参加も）。
type DocumentsHandler struct {
	Svc *docapp.Service
	// Submissions は要件を公開したときに、対象の参加ごとの提出を作る（SPEC-11 11-FR-13）。雛形を配ってよいかも見る（11-FR-06）
	Submissions *subapp.Service
	// Files は雛形のファイルの中身を読む（11-FR-06）
	Files *filesapp.Service
	Tx    *tx.PgxRunner
}

// docActor は要求の人を様式の操作の主体にする。
func docActor(by *port.Principal) docapp.Actor {
	return docapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}
}

// documentsProblem は書類の様式のエラーを応答に対応させる（problemOf から呼ぶ）。
func documentsProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, docdomain.ErrPublished):
		return http.StatusConflict, "published-version", "a published version cannot be changed", true
	case errors.Is(err, docdomain.ErrDraftExists):
		return http.StatusConflict, "draft-exists", "there is an unpublished version", true
	case errors.Is(err, docdomain.ErrSchemaInvalid):
		return http.StatusBadRequest, "invalid-schema", "the form definition must be a JSON object", true
	case errors.Is(err, docdomain.ErrUISchemaInvalid):
		return http.StatusBadRequest, "invalid-ui-schema", "the UI definition must be a JSON object", true
	case errors.Is(err, printlayout.ErrInvalid):
		// どの部品が違うかを、作った管理者に見せる（利用者の入力は入らない）
		return http.StatusBadRequest, "invalid-print-layout", strings.TrimPrefix(err.Error(), "documents: "), true
	case errors.Is(err, docdomain.ErrNameRequired):
		return http.StatusBadRequest, "name-required", "form name is required", true
	case errors.Is(err, docdomain.ErrRequirementInvalid):
		return http.StatusBadRequest, "invalid-requirement", "invalid requirement", true
	case errors.Is(err, docdomain.ErrStageInvalid):
		return http.StatusBadRequest, "invalid-stage", "invalid review stage", true
	case errors.Is(err, docdomain.ErrRequirementLocked):
		return http.StatusConflict, "requirement-published", "review of a published requirement cannot be changed", true
	case errors.Is(err, docdomain.ErrAlreadyPublished):
		return http.StatusConflict, "already-published", "already published", true
	case errors.Is(err, docdomain.ErrNotPublished):
		return http.StatusConflict, "requirement-not-published", "the requirement is not published", true
	case errors.Is(err, docdomain.ErrRequirementChanged):
		return http.StatusConflict, "requirement-changed", "the requirement was changed by someone else; reload it", true
	case errors.Is(err, docdomain.ErrLockedField):
		return http.StatusConflict, "requirement-locked-field", "this setting cannot be changed after publishing", true
	case errors.Is(err, docdomain.ErrItemIncompatible):
		return http.StatusUnprocessableEntity, "item-incompatible", "an item changes its value type or reuses a retired name", true
	case errors.Is(err, docdomain.ErrTemplateFile):
		return http.StatusBadRequest, "invalid-template-file", "the template file is unknown, not scanned clean, or not yours", true
	case errors.Is(err, docdomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	}
	return 0, "", "", false
}

func schemaBytes(m map[string]interface{}) (json.RawMessage, error) {
	if m == nil {
		return nil, docdomain.ErrSchemaInvalid
	}
	return json.Marshal(m)
}

func (h *DocumentsHandler) CreateFormTemplate(ctx context.Context, req api.CreateFormTemplateRequestObject) (api.CreateFormTemplateResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("documents: not authenticated")
	}
	raw, err := schemaBytes(req.Body.Schema)
	if err != nil {
		return nil, err
	}
	kind := ""
	if req.Body.Kind != nil {
		kind = string(*req.Body.Kind)
	}
	id, v, err := h.Svc.CreateTemplate(ctx, docActor(by), req.Body.Name, kind, raw)
	if err != nil {
		return nil, err
	}
	return api.CreateFormTemplate201JSONResponse{Id: id, VersionId: v}, nil
}

// ListFormTemplates は様式の一覧（版の番号の順）。型は様式の型の列（11-FR-01）。
func (h *DocumentsHandler) ListFormTemplates(ctx context.Context, _ api.ListFormTemplatesRequestObject) (api.ListFormTemplatesResponseObject, error) {
	items, err := h.Svc.Templates(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListFormTemplates200JSONResponse, 0, len(items))
	for _, it := range items {
		sum := api.FormTemplateSummary{Id: it.Template.ID, Name: it.Template.Name, Type: api.FormTemplateSummaryType(it.Template.Kind), Versions: []api.FormVersionRef{}}
		for _, v := range it.Versions {
			sum.Versions = append(sum.Versions, api.FormVersionRef{Id: v.ID, Number: v.Number, Published: v.Published()})
		}
		out = append(out, sum)
	}
	return out, nil
}

func (h *DocumentsHandler) CreateFormVersion(ctx context.Context, req api.CreateFormVersionRequestObject) (api.CreateFormVersionResponseObject, error) {
	id, n, err := h.Svc.NewDraft(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.CreateFormVersion201JSONResponse{Id: id, Number: n}, nil
}

func (h *DocumentsHandler) GetFormVersion(ctx context.Context, req api.GetFormVersionRequestObject) (api.GetFormVersionResponseObject, error) {
	v, err := h.Svc.Version(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	var schema map[string]interface{}
	if err := json.Unmarshal(v.Schema, &schema); err != nil {
		return nil, err
	}
	out := api.GetFormVersion200JSONResponse{Id: v.ID, TemplateId: v.TemplateID, Number: v.Number, Schema: schema, Published: v.Published()}
	if len(v.UISchema) > 0 {
		ui := map[string]interface{}{}
		if err := json.Unmarshal(v.UISchema, &ui); err != nil {
			return nil, err
		}
		out.UiSchema = &ui
	}
	return out, nil
}

func (h *DocumentsHandler) UpdateFormVersionDraft(ctx context.Context, req api.UpdateFormVersionDraftRequestObject) (api.UpdateFormVersionDraftResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("documents: not authenticated")
	}
	raw, err := schemaBytes(req.Body.Schema)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.UpdateDraft(ctx, docActor(by), req.Id, raw); err != nil {
		return nil, err
	}
	// 画面と印刷の並び（11-FR-02）。省けば変えない
	if req.Body.UiSchema != nil {
		ui, err := json.Marshal(*req.Body.UiSchema)
		if err != nil {
			return nil, err
		}
		if err := h.Svc.UpdateUISchema(ctx, req.Id, ui); err != nil {
			return nil, err
		}
	}
	return api.UpdateFormVersionDraft204Response{}, nil
}

// DownloadFormVersionTemplate は様式の雛形のファイルを返す（11-FR-06）。
// 様式の定義に雛形として書かれたファイルで、その様式を使う要件の提出を読める人（管理者を含む）にだけ配る。
func (h *DocumentsHandler) DownloadFormVersionTemplate(ctx context.Context, req api.DownloadFormVersionTemplateRequestObject) (api.DownloadFormVersionTemplateResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("documents: not authenticated")
	}
	// 雛形として様式の定義に書かれていなければ、ほかのファイルは配らない（存在を隠して 404）
	ok, err := h.Svc.TemplateReferenced(ctx, req.Id, req.FileId)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, docdomain.ErrNotFound
	}
	readable, err := h.Submissions.ReadableFormVersion(ctx, subapp.Viewer{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, req.Id)
	if err != nil {
		return nil, err
	}
	if !readable {
		return nil, docdomain.ErrNotFound
	}
	data, f, err := h.Files.Template(ctx, req.FileId)
	if err != nil {
		return nil, err
	}
	return templateResponse{file: f, data: data}, nil
}

// templateResponse は雛形の中身を書く応答。ヘッダーは raw の中身と同じ（attachment・nosniff・no-store）。
type templateResponse struct {
	file filesapp.File
	data []byte
}

func (r templateResponse) VisitDownloadFormVersionTemplateResponse(w http.ResponseWriter) error {
	setRawFileHeaders(w.Header(), r.file, false)
	w.Header().Set("Content-Length", strconv.Itoa(len(r.data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(r.data)
	return err
}

func (h *DocumentsHandler) PublishFormVersion(ctx context.Context, req api.PublishFormVersionRequestObject) (api.PublishFormVersionResponseObject, error) {
	if err := h.Svc.Publish(ctx, req.Id); err != nil {
		return nil, err
	}
	return api.PublishFormVersion204Response{}, nil
}

// requirementInput は要件の本文を、作るときと変えるときの入力にする（省いた項目は既定）。
func requirementInput(fiscalYearID uuid.UUID, b api.CreateRequirementRequest) docapp.NewRequirementInput {
	in := docapp.NewRequirementInput{
		FiscalYearID:  fiscalYearID,
		Name:          b.Name,
		FormVersionID: b.FormVersionId,
		Required:      true, // 既定は必須（11-FR-78）
		OpensAt:       b.OpensAt,
		DueAt:         b.DueAt,
	}
	if b.Required != nil {
		in.Required = *b.Required
	}
	if b.TargetKinds != nil {
		for _, k := range *b.TargetKinds {
			in.TargetKinds = append(in.TargetKinds, string(k))
		}
	}
	if b.TargetConditions != nil {
		for _, c := range *b.TargetConditions {
			in.TargetConditions = append(in.TargetConditions, docdomain.TargetCondition{Key: c.Key, Values: c.Values})
		}
	}
	if b.SubmitterRoles != nil {
		for _, r := range *b.SubmitterRoles {
			in.SubmitterRoles = append(in.SubmitterRoles, string(r))
		}
	}
	if b.LatePolicy != nil {
		in.LatePolicy = string(*b.LatePolicy)
	}
	if b.RespondentScope != nil {
		in.RespondentScope = string(*b.RespondentScope)
	}
	if b.RespondentRoles != nil {
		for _, r := range *b.RespondentRoles {
			in.RespondentRoles = append(in.RespondentRoles, string(r))
		}
	}
	if b.ConfirmRoles != nil {
		for _, r := range *b.ConfirmRoles {
			in.ConfirmRoles = append(in.ConfirmRoles, string(r))
		}
	}
	if b.ConfirmPledges != nil {
		for _, p := range *b.ConfirmPledges {
			in.ConfirmPledges = append(in.ConfirmPledges, docdomain.ConfirmPledge{Role: string(p.Role), Statements: p.Statements})
		}
	}
	if b.ResubmitFromReturnedStage != nil {
		in.ResubmitFromReturnedStage = *b.ResubmitFromReturnedStage
	}
	return in
}

func (h *DocumentsHandler) CreateRequirement(ctx context.Context, req api.CreateRequirementRequestObject) (api.CreateRequirementResponseObject, error) {
	id, err := h.Svc.CreateRequirement(ctx, requirementInput(req.Id, *req.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateRequirement201JSONResponse{Id: id}, nil
}

// ListRequirements は年度の要件の一覧（作った順）。
func (h *DocumentsHandler) ListRequirements(ctx context.Context, req api.ListRequirementsRequestObject) (api.ListRequirementsResponseObject, error) {
	rs, err := h.Svc.Requirements(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListRequirements200JSONResponse, 0, len(rs))
	for _, r := range rs {
		out = append(out, requirementResponse(r))
	}
	return out, nil
}

// UpdateRequirement は下書きの要件の属性を変える（公開した要件は 409）。
func (h *DocumentsHandler) UpdateRequirement(ctx context.Context, req api.UpdateRequirementRequestObject) (api.UpdateRequirementResponseObject, error) {
	// 年度は要件の今のものを使う（Service が読む）。ここでは入力の年度を空にしておく
	if err := h.Svc.UpdateRequirement(ctx, req.Id, requirementInput(uuid.Nil, *req.Body)); err != nil {
		return nil, err
	}
	return api.UpdateRequirement204Response{}, nil
}

// ReplaceReviewStages は要件の審査プロセスを全部置き換える（下書きだけ。11-FR-11）。
func (h *DocumentsHandler) ReplaceReviewStages(ctx context.Context, req api.ReplaceReviewStagesRequestObject) (api.ReplaceReviewStagesResponseObject, error) {
	in := make([]docapp.StageInput, 0, len(req.Body.Stages))
	for _, st := range req.Body.Stages {
		in = append(in, docapp.StageInput{Role: string(st.Role), PassRule: string(st.PassRule), DeadlineBusinessDays: st.DeadlineBusinessDays})
	}
	if err := h.Svc.ReplaceStages(ctx, req.Id, in); err != nil {
		return nil, err
	}
	return api.ReplaceReviewStages204Response{}, nil
}

// requirementResponse は要件を応答の形にする（一覧と読みで同じ）。
func requirementResponse(r docapp.Requirement) api.Requirement {
	out := api.Requirement{Id: r.ID, FiscalYearId: r.FiscalYearID, Name: r.Name,
		FormVersionId: r.FormVersionID, Required: r.Required, OpensAt: r.OpensAt, DueAt: r.DueAt, Status: api.RequirementStatus(r.Status),
		FormName: &r.FormName, FormVersionNumber: &r.FormNumber}
	kinds := make([]api.RequirementTargetKinds, 0, len(r.TargetKinds))
	for _, k := range r.TargetKinds {
		kinds = append(kinds, api.RequirementTargetKinds(k))
	}
	out.TargetKinds = &kinds
	conds := make([]api.TargetCondition, 0, len(r.TargetConditions))
	for _, c := range r.TargetConditions {
		conds = append(conds, api.TargetCondition{Key: c.Key, Values: c.Values})
	}
	out.TargetConditions = &conds
	roles := make([]api.RequirementSubmitterRoles, 0, len(r.SubmitterRoles))
	for _, role := range r.SubmitterRoles {
		roles = append(roles, api.RequirementSubmitterRoles(role))
	}
	out.SubmitterRoles = &roles
	lp := api.RequirementLatePolicy(r.LatePolicy)
	out.LatePolicy = &lp
	rs := api.RequirementRespondentScope(r.RespondentScope)
	out.RespondentScope = &rs
	out.ResubmitFromReturnedStage = &r.ResubmitFromReturnedStage
	if len(r.RespondentRoles) > 0 {
		rr := make([]api.RequirementRespondentRoles, 0, len(r.RespondentRoles))
		for _, role := range r.RespondentRoles {
			rr = append(rr, api.RequirementRespondentRoles(role))
		}
		out.RespondentRoles = &rr
	}
	if len(r.ConfirmRoles) > 0 {
		cr := make([]api.RequirementConfirmRoles, 0, len(r.ConfirmRoles))
		for _, role := range r.ConfirmRoles {
			cr = append(cr, api.RequirementConfirmRoles(role))
		}
		out.ConfirmRoles = &cr
	}
	if len(r.ConfirmPledges) > 0 {
		cp := make([]api.ConfirmPledge, 0, len(r.ConfirmPledges))
		for _, p := range r.ConfirmPledges {
			cp = append(cp, api.ConfirmPledge{Role: api.ConfirmPledgeRole(p.Role), Statements: p.Statements})
		}
		out.ConfirmPledges = &cp
	}
	return out
}

func (h *DocumentsHandler) GetRequirement(ctx context.Context, req api.GetRequirementRequestObject) (api.GetRequirementResponseObject, error) {
	r, err := h.Svc.GetRequirement(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetRequirement200JSONResponse(requirementResponse(r)), nil
}

func (h *DocumentsHandler) PublishRequirement(ctx context.Context, req api.PublishRequirementRequestObject) (api.PublishRequirementResponseObject, error) {
	// 公開と提出の作成は一つのトランザクション（どちらか片方だけ残らない）
	err := h.Tx.Run(ctx, func(ctx context.Context) error {
		if err := h.Svc.PublishRequirement(ctx, req.Id); err != nil {
			return err
		}
		_, err := h.Submissions.OpenRequirement(ctx, req.Id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return api.PublishRequirement204Response{}, nil
}

func (h *DocumentsHandler) AddReviewStage(ctx context.Context, req api.AddReviewStageRequestObject) (api.AddReviewStageResponseObject, error) {
	days := 0
	if req.Body.DeadlineBusinessDays != nil {
		days = *req.Body.DeadlineBusinessDays
	}
	pos, err := h.Svc.AddStage(ctx, req.Id, string(req.Body.Role), string(req.Body.PassRule), days)
	if err != nil {
		return nil, err
	}
	return api.AddReviewStage201JSONResponse{Position: pos}, nil
}

func (h *DocumentsHandler) ListReviewStages(ctx context.Context, req api.ListReviewStagesRequestObject) (api.ListReviewStagesResponseObject, error) {
	stages, err := h.Svc.Stages(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListReviewStages200JSONResponse, 0, len(stages))
	for _, st := range stages {
		out = append(out, api.ReviewStage{Position: st.Position, Role: st.Role, PassRule: api.ReviewStagePassRule(st.PassRule), DeadlineBusinessDays: st.DeadlineBusinessDays})
	}
	return out, nil
}

func (h *DocumentsHandler) CopyRequirement(ctx context.Context, req api.CopyRequirementRequestObject) (api.CopyRequirementResponseObject, error) {
	id, err := h.Svc.CopyRequirement(ctx, req.Id, req.Body.FiscalYearId, time.Duration(req.Body.ShiftDays)*24*time.Hour)
	if err != nil {
		return nil, err
	}
	return api.CopyRequirement201JSONResponse{Id: id}, nil
}
