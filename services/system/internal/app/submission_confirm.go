package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/services/system/internal/api"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	subdomain "github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 提出前の確認（SPEC-11 11-FR-81）の HTTP。認可はサービスで確かめる（対象者・書ける人）。

// confirmerItem は確認の対象者の一人（api.SubmissionConfirmation の Confirmers の項目と同じ形）。
type confirmerItem = struct {
	ConfirmedAt *time.Time                                  `json:"confirmedAt,omitempty"`
	Name        string                                      `json:"name"`
	PersonId    openapi_types.UUID                          `json:"personId"`
	Pledges     []string                                    `json:"pledges"`
	Roles       []api.SubmissionConfirmationConfirmersRoles `json:"roles"`
}

// nonNilList は文字列の並びを、JSON で [] にするために nil を空にする。
func nonNilList(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// confirmationDTO は確認の状態を API の形にする。
func confirmationDTO(v subapp.ConfirmationView) api.SubmissionConfirmation {
	out := api.SubmissionConfirmation{Confirming: v.Confirming, Version: v.Version, StartedAt: v.StartedAt,
		CanConfirm: v.CanConfirm, Complete: v.Complete, MissingRoles: []api.SubmissionConfirmationMissingRoles{},
		Confirmers: []confirmerItem{}}
	if v.StartedByName != "" {
		name := v.StartedByName
		out.StartedByName = &name
	}
	for _, m := range v.MissingRoles {
		out.MissingRoles = append(out.MissingRoles, api.SubmissionConfirmationMissingRoles(m))
	}
	for _, c := range v.Confirmers {
		item := confirmerItem{ConfirmedAt: c.ConfirmedAt, Name: c.Name, PersonId: c.PersonID, Pledges: nonNilList(c.Pledges), Roles: []api.SubmissionConfirmationConfirmersRoles{}}
		for _, r := range c.Roles {
			item.Roles = append(item.Roles, api.SubmissionConfirmationConfirmersRoles(r))
		}
		out.Confirmers = append(out.Confirmers, item)
	}
	return out
}

// GetSubmissionConfirmation は提出前の確認の状態を返す（読める人）。
func (h *SubmissionHandler) GetSubmissionConfirmation(ctx context.Context, req api.GetSubmissionConfirmationRequestObject) (api.GetSubmissionConfirmationResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	view, err := h.Svc.ConfirmationOf(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetSubmissionConfirmation200JSONResponse(confirmationDTO(view)), nil
}

// StartSubmissionConfirmation は提出前の確認を始める（書ける人。版が一つ上がる）。
func (h *SubmissionHandler) StartSubmissionConfirmation(ctx context.Context, req api.StartSubmissionConfirmationRequestObject) (api.StartSubmissionConfirmationResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	ver, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.StartConfirmation(ctx, v, req.Id, ver)
	if err != nil {
		return nil, err
	}
	return api.StartSubmissionConfirmation200JSONResponse(submissionDTO(s)), nil
}

// CancelSubmissionConfirmation は確認を中止する（書ける人。版が一つ上がる）。
func (h *SubmissionHandler) CancelSubmissionConfirmation(ctx context.Context, req api.CancelSubmissionConfirmationRequestObject) (api.CancelSubmissionConfirmationResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	ver, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.CancelConfirmation(ctx, v, req.Id, ver)
	if err != nil {
		return nil, err
	}
	return api.CancelSubmissionConfirmation200JSONResponse(submissionDTO(s)), nil
}

// ConfirmSubmission は対象者本人の確認を記録する。版は変えない。
func (h *SubmissionHandler) ConfirmSubmission(ctx context.Context, req api.ConfirmSubmissionRequestObject) (api.ConfirmSubmissionResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	ver, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	var agreed []string
	if req.Body != nil && req.Body.Pledges != nil {
		agreed = *req.Body.Pledges
	}
	view, err := h.Svc.Confirm(ctx, v, req.Id, ver, agreed)
	if err != nil {
		return nil, err
	}
	return api.ConfirmSubmission200JSONResponse(confirmationDTO(view)), nil
}

// confirmationProblem は確認の失敗を HTTP の応答にする（submissionProblem から呼ぶ）。
func confirmationProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, subdomain.ErrConfirming):
		return http.StatusConflict, "confirming", "the submission is being confirmed; cancel the confirmation to edit it", true
	case errors.Is(err, subdomain.ErrNotConfirming):
		return http.StatusConflict, "not-confirming", "the submission is not being confirmed", true
	case errors.Is(err, subdomain.ErrNoConfirmation):
		return http.StatusConflict, "confirmation-not-required", "the form has no confirmation", true
	case errors.Is(err, subdomain.ErrConfirmerMissing):
		return http.StatusConflict, "confirmer-missing", "a confirm role has nobody in it", true
	case errors.Is(err, subdomain.ErrConfirmationRequired):
		return http.StatusConflict, "confirmation-required", "every confirmer must confirm before submitting", true
	case errors.Is(err, subdomain.ErrConfirmNotAllowed):
		return http.StatusForbidden, "confirm-not-allowed", "only a confirmer may confirm this submission", true
	case errors.Is(err, subdomain.ErrPledgesRequired):
		return http.StatusConflict, "pledges-required", "agree to every pledge of your roles before confirming", true
	}
	return 0, "", "", false
}
