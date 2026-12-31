package app

import (
	"context"

	"github.com/fumikun/hr/services/system/internal/api"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	subdomain "github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// ListReviewDrafts は今の段の審査の下書きを返す（今の段の担当と管理者。ほかは 404）。
func (h *SubmissionHandler) ListReviewDrafts(ctx context.Context, req api.ListReviewDraftsRequestObject) (api.ListReviewDraftsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.Svc.ListReviewDrafts(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.ReviewDraftList{CanEdit: list.CanEdit, StagePosition: list.StagePosition, Items: make([]api.ReviewDraft, 0, len(list.Items))}
	for _, it := range list.Items {
		out.Items = append(out.Items, reviewDraftDTO(it))
	}
	return api.ListReviewDrafts200JSONResponse(out), nil
}

// CreateReviewDraft は今の段の下書きを足す（今の段の担当・審査中だけ）。
func (h *SubmissionHandler) CreateReviewDraft(ctx context.Context, req api.CreateReviewDraftRequestObject) (api.CreateReviewDraftResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, subapp.ErrDraftInvalid
	}
	in := subapp.ReviewDraftInput{Kind: string(req.Body.Kind), Body: req.Body.Body, ParentID: req.Body.ParentId}
	if req.Body.Pointer != nil {
		in.Pointer = *req.Body.Pointer
	}
	d, err := h.Svc.CreateReviewDraft(ctx, actor, req.Id, in)
	if err != nil {
		return nil, err
	}
	return api.CreateReviewDraft201JSONResponse(reviewDraftDTO(d)), nil
}

// UpdateReviewDraft は下書きの本文を書き換える。If-Match は読んだときの版。
func (h *SubmissionHandler) UpdateReviewDraft(ctx context.Context, req api.UpdateReviewDraftRequestObject) (api.UpdateReviewDraftResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(string(req.Params.IfMatch))
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, subapp.ErrDraftInvalid
	}
	d, err := h.Svc.UpdateReviewDraft(ctx, actor, req.Id, v, req.Body.Body)
	if err != nil {
		return nil, err
	}
	return api.UpdateReviewDraft200JSONResponse(reviewDraftDTO(d)), nil
}

// DeleteReviewDraft は下書きを消す。If-Match は読んだときの版。
func (h *SubmissionHandler) DeleteReviewDraft(ctx context.Context, req api.DeleteReviewDraftRequestObject) (api.DeleteReviewDraftResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(string(req.Params.IfMatch))
	if err != nil {
		return nil, err
	}
	if err := h.Svc.DeleteReviewDraft(ctx, actor, req.Id, v); err != nil {
		return nil, err
	}
	return api.DeleteReviewDraft204Response{}, nil
}

// PublishReviewDraft は下書きのコメントを、判断を待たずに公開する。If-Match は読んだときの版。
func (h *SubmissionHandler) PublishReviewDraft(ctx context.Context, req api.PublishReviewDraftRequestObject) (api.PublishReviewDraftResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(string(req.Params.IfMatch))
	if err != nil {
		return nil, err
	}
	if err := h.Svc.PublishReviewDraft(ctx, actor, req.Id, v); err != nil {
		return nil, err
	}
	return api.PublishReviewDraft204Response{}, nil
}

// ListReviewerRoles は審査の担当の一覧を返す（管理者）。
func (h *SubmissionHandler) ListReviewerRoles(ctx context.Context, _ api.ListReviewerRolesRequestObject) (api.ListReviewerRolesResponseObject, error) {
	rs, err := h.Svc.ReviewerRoles(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListReviewerRoles200JSONResponse, 0, len(rs))
	for _, r := range rs {
		out = append(out, reviewerRoleDTO(r))
	}
	return out, nil
}

// CreateReviewerRole は審査の担当を作る（管理者）。
func (h *SubmissionHandler) CreateReviewerRole(ctx context.Context, req api.CreateReviewerRoleRequestObject) (api.CreateReviewerRoleResponseObject, error) {
	if req.Body == nil {
		return nil, subdomain.ErrInvalidRoleName
	}
	r, err := h.Svc.CreateReviewerRole(ctx, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return api.CreateReviewerRole201JSONResponse(reviewerRoleDTO(r)), nil
}

// RenameReviewerRole は審査の担当の名前を変える（決まったものは変えられない）。
func (h *SubmissionHandler) RenameReviewerRole(ctx context.Context, req api.RenameReviewerRoleRequestObject) (api.RenameReviewerRoleResponseObject, error) {
	if req.Body == nil {
		return nil, subdomain.ErrInvalidRoleName
	}
	r, err := h.Svc.RenameReviewerRole(ctx, req.Key, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return api.RenameReviewerRole200JSONResponse(reviewerRoleDTO(r)), nil
}

// DeleteReviewerRole は審査の担当を消す（決まったものと、段で使っているものは消せない）。
func (h *SubmissionHandler) DeleteReviewerRole(ctx context.Context, req api.DeleteReviewerRoleRequestObject) (api.DeleteReviewerRoleResponseObject, error) {
	if err := h.Svc.DeleteReviewerRole(ctx, req.Key); err != nil {
		return nil, err
	}
	return api.DeleteReviewerRole204Response{}, nil
}

func reviewerRoleDTO(r subapp.ReviewerRole) api.ReviewerRole {
	return api.ReviewerRole{Key: r.Key, Name: r.Name, Builtin: r.Builtin, Assignable: r.Assignable(), InUse: r.InUse}
}

// reviewDraftDTO は下書きの応答（部分ごとの書いた人と、編集した人は名前つき）。
func reviewDraftDTO(d subapp.ReviewDraftView) api.ReviewDraft {
	out := api.ReviewDraft{Id: d.ID, Kind: api.ReviewDraftKind(d.Kind), Pointer: d.Pointer, ParentId: d.ParentID,
		Body: d.Body, Version: d.Version, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		Segments: make([]api.TextSegment, 0, len(d.Segments)), Editors: make([]api.ReviewDraftEditor, 0, len(d.Editors))}
	for _, s := range d.Segments {
		pid := s.PersonID
		out.Segments = append(out.Segments, api.TextSegment{Text: s.Text, PersonId: &pid, Name: s.Name, Mine: s.Mine})
	}
	for _, e := range d.Editors {
		pid := e.PersonID
		out.Editors = append(out.Editors, api.ReviewDraftEditor{At: e.At, Mine: e.Mine, Name: e.Name, PersonId: &pid})
	}
	return out
}

// textSegmentsDTO は理由や公開したコメントの部分ごとの書いた人（名前つき）を応答にする。
func textSegmentsDTO(segs []subapp.SegmentView) []api.TextSegment {
	out := make([]api.TextSegment, 0, len(segs))
	for _, s := range segs {
		pid := s.PersonID
		out = append(out, api.TextSegment{Text: s.Text, PersonId: &pid, Name: s.Name, Mine: s.Mine})
	}
	return out
}
