package app

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/api"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	subdomain "github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// GetMyReviewSummary は自分の審査の概要を返す（ナビのバッジと項目の出し分け。11-FR-30・33）。
func (h *SubmissionHandler) GetMyReviewSummary(ctx context.Context, _ api.GetMyReviewSummaryRequestObject) (api.GetMyReviewSummaryResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	sum, err := h.Svc.ReviewSummaryOf(ctx, v)
	if err != nil {
		return nil, err
	}
	return api.GetMyReviewSummary200JSONResponse{FiscalYearId: sum.FiscalYearID, Reviewer: sum.Reviewer,
		Staff: sum.Staff, Pending: sum.Pending}, nil
}

// ListMyReviews は自分の審査待ちを返す（edition を省けば今の年度。今の年度がなければ空）。
func (h *SubmissionHandler) ListMyReviews(ctx context.Context, req api.ListMyReviewsRequestObject) (api.ListMyReviewsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	fy := req.Params.Edition
	if fy == nil {
		cur, ok, err := h.Svc.CurrentEdition(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			return api.ListMyReviews200JSONResponse{}, nil
		}
		fy = &cur
	}
	items, err := h.Svc.ReviewQueue(ctx, v.PersonID, *fy)
	if req.Params.State != nil && *req.Params.State != "waiting" {
		// 直し待ち・終わった: 自分が判断した提出から引く（今も担当の人だけ）
		items, err = h.Svc.DecidedQueue(ctx, v.PersonID, *fy)
	}
	if err != nil {
		return nil, err
	}
	if req.Params.State != nil {
		st, ok := stateParam(string(*req.Params.State))
		if !ok {
			return nil, subdomain.ErrNotFound
		}
		items = subapp.FilterByState(items, st)
	}
	out := make(api.ListMyReviews200JSONResponse, 0, len(items))
	for _, it := range items {
		out = append(out, reviewItemDTO(it))
	}
	return out, nil
}

// GetMyReviewCounts は、自分の審査の件数（審査待ち・直し待ち・終わった）を返す。一覧と同じ範囲を数える。
func (h *SubmissionHandler) GetMyReviewCounts(ctx context.Context, req api.GetMyReviewCountsRequestObject) (api.GetMyReviewCountsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	fy := req.Params.Edition
	if fy == nil {
		cur, ok, err := h.Svc.CurrentEdition(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			return api.GetMyReviewCounts200JSONResponse{}, nil
		}
		fy = &cur
	}
	waiting, err := h.Svc.ReviewQueue(ctx, v.PersonID, *fy)
	if err != nil {
		return nil, err
	}
	decided, err := h.Svc.DecidedQueue(ctx, v.PersonID, *fy)
	if err != nil {
		return nil, err
	}
	return api.GetMyReviewCounts200JSONResponse{
		Waiting: len(waiting),
		Fixing:  len(subapp.FilterByState(decided, subdomain.QueueFixing)),
		Done:    len(subapp.FilterByState(decided, subdomain.QueueDone)),
	}, nil
}

// GetSubmissionReviewContext は審査の画面の材料を返す（管理者か、その要件の段の担当だけ。ほかは 404）。
func (h *SubmissionHandler) GetSubmissionReviewContext(ctx context.Context, req api.GetSubmissionReviewContextRequestObject) (api.GetSubmissionReviewContextResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	rc, err := h.Svc.ReviewContextOf(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetSubmissionReviewContext200JSONResponse(reviewContextDTO(rc)), nil
}

func reviewItemDTO(it subapp.ReviewItem) api.ReviewItem {
	return api.ReviewItem{SubmissionId: it.SubmissionID, RequirementId: it.RequirementID, RequirementName: it.RequirementName,
		ParticipationId: it.ParticipationID, ParticipationName: it.ParticipationName,
		ParticipationKind: it.ParticipationKind, OrganizationName: it.OrganizationName, Status: api.ReviewItemStatus(it.Status),
		Late: it.Late, SubmittedAt: it.SubmittedAt, StagePosition: it.StagePosition, StageCount: it.StageCount,
		StageRole: it.StageRole, StageRoleName: it.StageRoleName, StageDueAt: it.StageDueAt,
		ChangedCount: it.ChangedCount}
}

func reviewContextDTO(rc subapp.ReviewContext) api.ReviewContext {
	out := api.ReviewContext{
		SubmissionId: rc.SubmissionID, RequirementId: rc.RequirementID, RequirementName: rc.RequirementName,
		Participation: api.ReviewParticipation{Id: rc.Participation.ID, Name: rc.Participation.Name, Kind: rc.Participation.Kind,
			Status: rc.Participation.Status, OrganizationName: rc.Participation.OrganizationName},
		CurrentStage: rc.CurrentStage, StageDueAt: rc.StageDueAt, CanReview: rc.CanReview, ApprovedByMe: rc.ApprovedByMe,
		ReviewerData: rawMap(rc.ReviewerData), Stages: []api.ReviewContextStage{}, Reviews: []api.ReviewRecord{},
	}
	changed := rc.ChangedCount
	out.ChangedCount = &changed
	if rc.Participation.Location != "" {
		loc := rc.Participation.Location
		out.Participation.Location = &loc
	}
	if rc.Participation.CustomerCode != "" {
		code := rc.Participation.CustomerCode
		out.Participation.CustomerCode = &code
	}
	if rc.SubmittedByName != "" {
		name := rc.SubmittedByName
		id := rc.SubmittedByID
		out.SubmittedByName, out.SubmittedById = &name, &id
	}
	if rc.RevokeRequest != nil {
		req := revokeRequestDTO(*rc.RevokeRequest)
		out.RevokeRequest = &req
	}
	for _, st := range rc.Stages {
		out.Stages = append(out.Stages, api.ReviewContextStage{Position: st.Position, Role: st.Role, RoleName: st.RoleName,
			PassRule: api.ReviewContextStagePassRule(st.PassRule), DeadlineBusinessDays: st.DeadlineBusinessDays})
	}
	for _, r := range rc.Reviews {
		rec := api.ReviewRecord{RevisionNumber: r.RevisionNumber, StagePosition: r.StagePosition,
			Decision: api.ReviewRecordDecision(r.Decision), ReviewerName: r.ReviewerName,
			ReviewerData: rawMap(r.ReviewerData), At: r.At}
		if r.ReviewerID != uuid.Nil {
			id := r.ReviewerID
			rec.ReviewerId = &id
		}
		if r.Reason != "" {
			reason := r.Reason
			rec.Reason = &reason
		}
		if r.ReasonParts != nil {
			segs := textSegmentsDTO(r.ReasonParts)
			rec.ReasonSegments = &segs
		}
		out.Reviews = append(out.Reviews, rec)
	}
	return out
}

// rawMap は JSON のオブジェクトを map にする（壊れていれば空）。
func rawMap(raw json.RawMessage) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	return m
}

// stateParam は一覧の状態の文字を読む（審査待ち・直し待ち・終わった）。
func stateParam(v string) (subdomain.QueueState, bool) {
	switch subdomain.QueueState(v) {
	case subdomain.QueueWaiting, subdomain.QueueFixing, subdomain.QueueDone:
		return subdomain.QueueState(v), true
	}
	return "", false
}
