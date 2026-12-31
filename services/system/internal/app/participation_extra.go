package app

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/system/internal/api"
	relpolicy "github.com/fumikun/hr/services/system/internal/authz"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// GetParticipationExtraSchema は年度・種類の追加項目の定義（項目と画面。管理者。10-FR-21）。
func (h *DirectoryHandler) GetParticipationExtraSchema(ctx context.Context, req api.GetParticipationExtraSchemaRequestObject) (api.GetParticipationExtraSchemaResponseObject, error) {
	def, err := h.Svc.GetExtraSchema(ctx, req.Id, domain.Kind(req.Kind))
	if err != nil {
		return nil, err
	}
	schema, err := extraObject(def.Schema)
	if err != nil {
		return nil, err
	}
	ui, err := extraObject(def.UISchema)
	if err != nil {
		return nil, err
	}
	return api.GetParticipationExtraSchema200JSONResponse{Schema: schema, UiSchema: ui}, nil
}

// SetParticipationExtraSchema は年度・種類の追加項目の定義を置き換える（管理者。10-FR-21）。
// schema と uiSchema はどちらもオブジェクトで、schema は JSON Schema 2020-12 として正しく、ファイルの項目を含まないこと（合わなければ 400）。
func (h *DirectoryHandler) SetParticipationExtraSchema(ctx context.Context, req api.SetParticipationExtraSchemaRequestObject) (api.SetParticipationExtraSchemaResponseObject, error) {
	if req.Body == nil || req.Body.Schema == nil || req.Body.UiSchema == nil {
		return nil, domain.ErrInvalidSchema
	}
	schema, err := json.Marshal(req.Body.Schema)
	if err != nil {
		return nil, domain.ErrInvalidSchema
	}
	ui, err := json.Marshal(req.Body.UiSchema)
	if err != nil {
		return nil, domain.ErrInvalidSchema
	}
	def := dirapp.ExtraDefinition{Schema: schema, UISchema: ui}
	if err := h.Svc.SetExtraSchema(ctx, req.Id, domain.Kind(req.Kind), def); err != nil {
		return nil, err
	}
	return api.SetParticipationExtraSchema204Response{}, nil
}

// GetParticipationExtra は参加の追加項目の定義と答え（参加を見られる人。10-FR-21）。
// staffSide は管理者か所管部門（委員会だけが書ける項目も書ける）。canEdit は答えてよいか（participation:answer）。
func (h *DirectoryHandler) GetParticipationExtra(ctx context.Context, req api.GetParticipationExtraRequestObject) (api.GetParticipationExtraResponseObject, error) {
	v, err := h.Svc.ParticipationExtra(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	rels, err := h.rels(ctx, port.PrincipalFrom(ctx), req.Id)
	if err != nil {
		return nil, err
	}
	out, err := extraJSON(v, rels)
	if err != nil {
		return nil, err
	}
	return api.GetParticipationExtra200JSONResponse(out), nil
}

// SaveParticipationExtra は参加の追加項目に答える（代表者・所管部門・管理者。If-Match は読んだ版。10-FR-21）。
// 代表者は、委員会だけが書ける項目（x-editableBy が reviewer）を変えられない（送られた値は無視して今の値を残す）。
func (h *DirectoryHandler) SaveParticipationExtra(ctx context.Context, req api.SaveParticipationExtraRequestObject) (api.SaveParticipationExtraResponseObject, error) {
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	if req.Body == nil || req.Body.Data == nil {
		return nil, domain.ErrInvalidInput
	}
	raw, err := json.Marshal(req.Body.Data)
	if err != nil {
		return nil, domain.ErrInvalidInput
	}
	p := port.PrincipalFrom(ctx)
	rels, err := h.rels(ctx, p, req.Id)
	if err != nil {
		return nil, err
	}
	_, keys, err := h.Svc.SaveParticipationExtra(ctx, req.Id, v, raw, staffSideOf(rels))
	if err != nil {
		return nil, err
	}
	h.recordExtra(ctx, p, req.Id, keys)
	// 保存のあとの画面を返す（版と答えを読み直す）
	view, err := h.Svc.ParticipationExtra(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out, err := extraJSON(view, rels)
	if err != nil {
		return nil, err
	}
	return api.SaveParticipationExtra200JSONResponse(out), nil
}

// extraJSON は画面の応答を作る。
func extraJSON(v dirapp.ParticipationExtraView, rels relpolicy.Relations) (api.ParticipationExtra, error) {
	schema, err := extraObject(v.Definition.Schema)
	if err != nil {
		return api.ParticipationExtra{}, err
	}
	ui, err := extraObject(v.Definition.UISchema)
	if err != nil {
		return api.ParticipationExtra{}, err
	}
	data, err := extraObject(nonEmpty(v.Participation.Extra))
	if err != nil {
		return api.ParticipationExtra{}, err
	}
	return api.ParticipationExtra{
		CanEdit:   relpolicy.Check("participation:answer", rels) == nil,
		Data:      data,
		Schema:    schema,
		StaffSide: staffSideOf(rels),
		UiSchema:  ui,
		Version:   v.Participation.Version,
	}, nil
}

// rels は、人と参加の関係を引く。主体がなければ空（認可の方針で拒まれている）。
func (h *DirectoryHandler) rels(ctx context.Context, p *port.Principal, id uuid.UUID) (relpolicy.Relations, error) {
	if p == nil || h.Rels == nil {
		return relpolicy.Relations{}, nil
	}
	return h.Rels.Resolve(ctx, p.PersonID, relpolicy.Resource{Kind: relpolicy.KindParticipation, ID: id}, p.IsAdmin)
}

// staffSideOf は、委員会の側（管理者か所管部門）かを返す。委員会だけが書ける項目を書けるのはこの側。
func staffSideOf(rels relpolicy.Relations) bool {
	return rels[relpolicy.RelAdmin] || rels[relpolicy.RelOwnerDept]
}

// recordExtra は追加項目の答えの変更を操作履歴に残す。値は入れず、項目の名前だけ入れる。
func (h *DirectoryHandler) recordExtra(ctx context.Context, by *port.Principal, participationID uuid.UUID, keys []string) {
	if h.Audit == nil || by == nil {
		return
	}
	ev := auditport.Event{
		ActorPersonID:  by.PersonID,
		ActorSessionID: by.SessionID,
		Action:         "participation.extra.update",
		ResourceKind:   "participation",
		ResourceID:     participationID.String(),
		Result:         "success",
		RequestID:      httpx.RequestID(ctx),
		Changes:        map[string]any{"fields": keys},
	}
	if err := h.Audit.Record(ctx, ev); err != nil && h.Log != nil {
		h.Log.ErrorContext(ctx, "追加項目の変更を操作履歴に記録できませんでした", "err", err)
	}
}

// extraObject は JSON の値を、そのまま応答に入れる形（オブジェクト）にする。空なら {}。
func extraObject(raw json.RawMessage) (map[string]any, error) {
	m := map[string]any{}
	if len(raw) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// nonEmpty は空の JSON を {} にする。
func nonEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("{}")
	}
	return raw
}
