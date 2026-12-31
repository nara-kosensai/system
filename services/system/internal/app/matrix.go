package app

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/api"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// 提出状況（SPEC-13 13-FR-01〜14）の HTTP。SubmissionHandler の一部。
// 認可はサービスで確かめる（スタッフと管理者だけ。ほかは 404）。

// ptrString は名前つきの文字列の絞り込みを、サービスの文字列の形にする（nil のまま）。
func ptrString[T ~string](p *T) *string {
	if p == nil {
		return nil
	}
	s := string(*p)
	return &s
}

// matrixFilter は問い合わせの絞り込みをサービスの形にする。締切の近さは今からの日数で渡す。
func (h *SubmissionHandler) matrixFilter(kind, pstatus, cstatus *string, owner *uuid.UUID, days *int) subapp.MatrixFilter {
	f := subapp.MatrixFilter{OwnerDepartmentID: owner}
	if kind != nil {
		f.Kind = *kind
	}
	if pstatus != nil {
		f.ParticipationStatus = *pstatus
	}
	if cstatus != nil {
		f.CellStatus = *cstatus
	}
	if days != nil {
		t := h.Svc.Now().Add(time.Duration(*days) * 24 * time.Hour)
		f.DueBefore = &t
	}
	return f
}

// GetSubmissionMatrix は年度の提出状況の表（13-FR-01・03・07）。
func (h *SubmissionHandler) GetSubmissionMatrix(ctx context.Context, req api.GetSubmissionMatrixRequestObject) (api.GetSubmissionMatrixResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	f := h.matrixFilter(ptrString(p.Kind), ptrString(p.ParticipationStatus), ptrString(p.CellStatus), p.OwnerDepartmentId, p.DueWithinDays)
	m, err := h.Svc.SubmissionMatrix(ctx, v, req.Id, f)
	if err != nil {
		return nil, err
	}
	return api.GetSubmissionMatrix200JSONResponse(matrixDTO(m)), nil
}

// ExportSubmissionMatrixCsv は表示している状態の提出状況の CSV（13-FR-06）。
func (h *SubmissionHandler) ExportSubmissionMatrixCsv(ctx context.Context, req api.ExportSubmissionMatrixCsvRequestObject) (api.ExportSubmissionMatrixCsvResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	f := h.matrixFilter(ptrString(p.Kind), ptrString(p.ParticipationStatus), ptrString(p.CellStatus), p.OwnerDepartmentId, p.DueWithinDays)
	body, err := h.Svc.SubmissionMatrixCSV(ctx, v, req.Id, f)
	if err != nil {
		return nil, err
	}
	return csvDownload{name: "submission-matrix.csv", body: body}, nil
}

// VisitExportSubmissionMatrixCsvResponse は CSV の応答（directory の書き出しと同じ添付の形）。
func (d csvDownload) VisitExportSubmissionMatrixCsvResponse(w http.ResponseWriter) error {
	return d.write(w)
}

// ListRequirementSubmissionsTable は要件の提出の表（13-FR-10）。
func (h *SubmissionHandler) ListRequirementSubmissionsTable(ctx context.Context, req api.ListRequirementSubmissionsTableRequestObject) (api.ListRequirementSubmissionsTableResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.Svc.RequirementSubmissionsTable(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListRequirementSubmissionsTable200JSONResponse, 0, len(rows))
	for _, r := range rows {
		data := map[string]any{}
		_ = json.Unmarshal(r.Data, &data)
		out = append(out, api.RequirementSubmissionRow{
			SubmissionId: r.ID, ParticipationId: r.ParticipationID, OrganizationName: r.OrganizationName,
			ParticipationName: r.ParticipationName, RespondentId: r.RespondentID, Status: api.RequirementSubmissionRowStatus(r.Status),
			Late: r.Late, ExtendedDueAt: r.ExtendedDueAt, RevisionNumber: r.RevisionNumber, Data: data, Reviewable: r.Reviewable, Readable: r.Readable,
		})
	}
	return out, nil
}

// BulkApproveSubmissions は提出のまとめての承認（13-FR-11〜14）。件数の内訳を返す。
func (h *SubmissionHandler) BulkApproveSubmissions(ctx context.Context, req api.BulkApproveSubmissionsRequestObject) (api.BulkApproveSubmissionsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, subapp.ErrBulkSize
	}
	res, err := h.Svc.BulkApprove(ctx, v, req.Body.SubmissionIds, problemTypeOf)
	if err != nil {
		return nil, err
	}
	out := api.BulkApproveResult{JobId: res.JobID, Approved: res.Approved, Failed: res.Failed, Items: make([]api.BulkApproveItem, 0, len(res.Items))}
	for _, it := range res.Items {
		item := api.BulkApproveItem{SubmissionId: it.SubmissionID, Ok: it.OK}
		if it.Error != "" {
			e := it.Error
			item.Error = &e
		}
		out.Items = append(out.Items, item)
	}
	return api.BulkApproveSubmissions200JSONResponse(out), nil
}

// problemTypeOf は一件の失敗を問題の type にする（submissionProblem と同じ）。知らない失敗は internal-error。
func problemTypeOf(err error) string {
	_, typ, _, ok := submissionProblem(err)
	if !ok {
		return "internal-error"
	}
	return typ
}

// GetBulkJob は一括操作のジョブ（依頼した人と管理者だけ。13-FR-14）。
func (h *SubmissionHandler) GetBulkJob(ctx context.Context, req api.GetBulkJobRequestObject) (api.GetBulkJobResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	job, err := h.Svc.BulkJobOf(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.BulkJob{Id: job.ID, Kind: job.Kind, State: api.BulkJobState(job.State), CreatedAt: job.CreatedAt, FinishedAt: job.FinishedAt}
	if len(job.Result) > 0 {
		var r api.BulkApproveResult
		if err := json.Unmarshal(job.Result, &r); err != nil {
			return nil, err
		}
		out.Result = &r
	}
	return api.GetBulkJob200JSONResponse(out), nil
}

// matrixDTO は提出状況の表を応答の形にする。
func matrixDTO(m subapp.Matrix) api.SubmissionMatrix {
	out := api.SubmissionMatrix{Requirements: make([]api.MatrixRequirement, 0, len(m.Requirements)), Rows: make([]api.MatrixRow, 0, len(m.Rows))}
	for _, c := range m.Requirements {
		out.Requirements = append(out.Requirements, api.MatrixRequirement{
			Id: c.ID, Name: c.Name, DueAt: c.DueAt, Required: c.Required,
			Approved: c.Approved, Targets: c.Targets,
		})
	}
	for _, r := range m.Rows {
		row := api.MatrixRow{ParticipationId: r.Participation.ID, OrganizationName: r.Participation.OrganizationName,
			ParticipationName: r.Participation.Name, Kind: api.MatrixRowKind(r.Participation.Kind), Status: r.Participation.Status,
			Cells: make([]api.MatrixCell, 0, len(r.Cells))}
		for _, c := range r.Cells {
			row.Cells = append(row.Cells, api.MatrixCell{RequirementId: c.RequirementID, SubmissionId: c.SubmissionID,
				Status: api.MatrixCellStatus(c.Status), Late: c.Late, ExtendedDueAt: c.ExtendedDueAt, Reviewable: c.Reviewable, Readable: c.Readable})
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}
