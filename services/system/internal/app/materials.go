package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/google/wire"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/materials/adapter/out/pg"
	materialsapp "github.com/fumikun/hr/services/system/internal/materials/app"
	materialsdomain "github.com/fumikun/hr/services/system/internal/materials/domain"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	notifydomain "github.com/fumikun/hr/services/system/internal/notify/domain"
)

// MaterialsSet は団体に見せる資料（SPEC-25）の Provider。
var MaterialsSet = wire.NewSet(
	ProvideMaterials,
	wire.Struct(new(MaterialsHandler), "*"),
)

// ProvideMaterials は資料のユースケースを組み立てる。
func ProvideMaterials(r *tx.PgxRunner, c clock.Clock, inbox *notifyapp.Service) *materialsapp.Service {
	return &materialsapp.Service{Store: pg.NewStore(r), Inbox: materialInbox{svc: inbox}, Now: c.Now}
}

// materialInbox は資料の通知を受信箱に入れる（materials の Inbox の実装）。
type materialInbox struct{ svc *notifyapp.Service }

func (i materialInbox) Notice(ctx context.Context, person uuid.UUID, title, body, link string) error {
	_, err := i.svc.Add(ctx, notifyapp.NewItem{PersonID: person, Kind: notifydomain.KindNotice, Title: title, Body: body, Link: link, Source: "materials"})
	return err
}

// MaterialsHandler は /api/v1/materials と、参加の資料。
type MaterialsHandler struct {
	Svc   *materialsapp.Service
	Audit auditport.Recorder
	Log   *slog.Logger
}

// materialsProblem は資料のエラーを応答に対応させる（problemOf から呼ぶ）。
func materialsProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, materialsdomain.ErrInvalid):
		return http.StatusBadRequest, "invalid-material", "invalid material", true
	case errors.Is(err, materialsdomain.ErrInvalidFile):
		return http.StatusBadRequest, "invalid-material-file", "invalid file", true
	case errors.Is(err, materialsdomain.ErrNotAllowed):
		return http.StatusForbidden, "material-not-allowed", "not allowed to manage materials", true
	case errors.Is(err, materialsdomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, materialsdomain.ErrStale):
		return http.StatusConflict, "material-replaced", "the material was replaced", true
	}
	return 0, "", "", false
}

func materialActor(ctx context.Context) (materialsapp.Actor, *port.Principal, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return materialsapp.Actor{}, nil, errors.New("materials: not authenticated")
	}
	return materialsapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, by, nil
}

func materialFileOut(f materialsapp.File) api.NoticeAttachment {
	return api.NoticeAttachment{Id: f.ID, Name: f.Name, Kind: api.NoticeAttachmentKind(f.Kind), Size: f.Size}
}

func materialOut(m materialsapp.Material) api.Material {
	out := api.Material{Id: m.ID, Title: m.Title, Description: m.Description, AskConfirm: m.AskConfirm, Version: m.Version, File: materialFileOut(m.File),
		UpdatedAt: m.UpdatedAt, TargetCount: m.TargetCount, ConfirmedCount: m.ConfirmedCount,
		TargetKinds: make([]api.MaterialTargetKinds, 0, len(m.Kinds)), TargetConditions: make([]api.TargetCondition, 0, len(m.Conditions))}
	for _, k := range m.Kinds {
		out.TargetKinds = append(out.TargetKinds, api.MaterialTargetKinds(k))
	}
	for _, c := range m.Conditions {
		out.TargetConditions = append(out.TargetConditions, api.TargetCondition{Key: c.Key, Values: c.Values})
	}
	return out
}

// materialContent は要求の内容をドメインの形にする。
func materialContent[K ~string](title, description string, kinds []K, conds []api.TargetCondition, ask bool) materialsdomain.Content {
	c := materialsdomain.Content{Title: title, Description: description, AskConfirm: ask}
	for _, k := range kinds {
		c.Kinds = append(c.Kinds, string(k))
	}
	for _, x := range conds {
		c.Conditions = append(c.Conditions, materialsdomain.Condition{Key: x.Key, Values: x.Values})
	}
	return c
}

// ListMaterials は年度の資料を返す（25-FR-01）。
func (h *MaterialsHandler) ListMaterials(ctx context.Context, req api.ListMaterialsRequestObject) (api.ListMaterialsResponseObject, error) {
	by, _, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.Svc.List(ctx, by, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	out := api.ListMaterials200JSONResponse{Items: make([]api.Material, 0, len(list))}
	for _, m := range list {
		out.Items = append(out.Items, materialOut(m))
	}
	return out, nil
}

// GetMaterial は資料の版と、団体ごとの確認を返す（25-FR-03・06）。
func (h *MaterialsHandler) GetMaterial(ctx context.Context, req api.GetMaterialRequestObject) (api.GetMaterialResponseObject, error) {
	by, _, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.Svc.Detail(ctx, by, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.GetMaterial200JSONResponse{Material: materialOut(d.Material),
		Versions: make([]api.MaterialVersion, 0, len(d.Versions)), Organizations: make([]api.MaterialOrganization, 0, len(d.Organizations))}
	for _, v := range d.Versions {
		out.Versions = append(out.Versions, api.MaterialVersion{Number: v.Number, File: materialFileOut(v.File), CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt})
	}
	for _, o := range d.Organizations {
		out.Organizations = append(out.Organizations, api.MaterialOrganization{ParticipationId: o.ParticipationID, Name: o.Name,
			OrganizationName: o.OrganizationName, ConfirmedAt: o.ConfirmedAt, ConfirmedBy: o.ConfirmedBy})
	}
	return out, nil
}

// CreateMaterial は資料を載せる（25-FR-01）。
func (h *MaterialsHandler) CreateMaterial(ctx context.Context, req api.CreateMaterialRequestObject) (api.CreateMaterialResponseObject, error) {
	by, who, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	id, err := h.Svc.Create(ctx, by, materialsapp.CreateInput{FiscalYearID: b.FiscalYearId, FileID: b.FileId, Notify: b.Notify,
		Content: materialContent(b.Title, b.Description, b.TargetKinds, b.TargetConditions, b.AskConfirm)})
	if err != nil {
		return nil, err
	}
	h.record(ctx, who, "material.create", id, map[string]any{"title": b.Title, "notify": b.Notify})
	return api.CreateMaterial201JSONResponse{Id: id}, nil
}

// UpdateMaterial は名前・説明・対象・確認の要否を変える（25-FR-02）。
func (h *MaterialsHandler) UpdateMaterial(ctx context.Context, req api.UpdateMaterialRequestObject) (api.UpdateMaterialResponseObject, error) {
	by, who, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if err := h.Svc.Update(ctx, by, req.Id, materialContent(b.Title, b.Description, b.TargetKinds, b.TargetConditions, b.AskConfirm)); err != nil {
		return nil, err
	}
	h.record(ctx, who, "material.update", req.Id, map[string]any{"title": b.Title, "askConfirm": b.AskConfirm})
	return api.UpdateMaterial204Response{}, nil
}

// ReplaceMaterial はファイルを差し替える（25-FR-03）。
func (h *MaterialsHandler) ReplaceMaterial(ctx context.Context, req api.ReplaceMaterialRequestObject) (api.ReplaceMaterialResponseObject, error) {
	by, who, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	version, err := h.Svc.Replace(ctx, by, req.Id, req.Body.FileId, req.Body.Notify)
	if err != nil {
		return nil, err
	}
	h.record(ctx, who, "material.replace", req.Id, map[string]any{"version": version, "notify": req.Body.Notify})
	return api.ReplaceMaterial204Response{}, nil
}

// DeleteMaterial は資料を消す（25-FR-01）。
func (h *MaterialsHandler) DeleteMaterial(ctx context.Context, req api.DeleteMaterialRequestObject) (api.DeleteMaterialResponseObject, error) {
	by, who, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.Delete(ctx, by, req.Id); err != nil {
		return nil, err
	}
	h.record(ctx, who, "material.delete", req.Id, nil)
	return api.DeleteMaterial204Response{}, nil
}

// ListParticipationMaterials は参加から見える資料を返す（25-FR-04）。
func (h *MaterialsHandler) ListParticipationMaterials(ctx context.Context, req api.ListParticipationMaterialsRequestObject) (api.ListParticipationMaterialsResponseObject, error) {
	by, _, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	list, canConfirm, err := h.Svc.ShownTo(ctx, by, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.ListParticipationMaterials200JSONResponse{Items: make([]api.ParticipationMaterial, 0, len(list)), CanConfirm: canConfirm}
	for _, m := range list {
		out.Items = append(out.Items, api.ParticipationMaterial{Id: m.ID, Title: m.Title, Description: m.Description, Version: m.Version,
			File: materialFileOut(m.File), UpdatedAt: m.UpdatedAt, AskConfirm: m.AskConfirm, ConfirmedAt: m.ConfirmedAt})
	}
	return out, nil
}

// ConfirmMaterial は団体として資料を確認したと記録する（25-FR-05）。
func (h *MaterialsHandler) ConfirmMaterial(ctx context.Context, req api.ConfirmMaterialRequestObject) (api.ConfirmMaterialResponseObject, error) {
	by, who, err := materialActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.Confirm(ctx, by, req.Id, req.MaterialId, req.Body.Version); err != nil {
		return nil, err
	}
	h.record(ctx, who, "material.confirm", req.MaterialId, map[string]any{"participationId": req.Id.String(), "version": req.Body.Version})
	return api.ConfirmMaterial204Response{}, nil
}

// record は資料の操作を操作履歴に残す。操作の後の記録なので、失敗はログに残すだけにする。
func (h *MaterialsHandler) record(ctx context.Context, by *port.Principal, action string, id uuid.UUID, changes map[string]any) {
	e := auditport.Event{ActorPersonID: by.PersonID, ActorSessionID: by.SessionID, Action: action, ResourceKind: "material",
		ResourceID: id.String(), Result: "success", RequestID: httpx.RequestID(ctx), Changes: changes}
	if err := h.Audit.Record(ctx, e); err != nil && h.Log != nil {
		h.Log.ErrorContext(ctx, "資料の操作を操作履歴に記録できませんでした", "err", err)
	}
}
