package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/api"
	docapp "github.com/fumikun/hr/services/system/internal/documents/app"
	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// reviseMessageMax はお知らせの本文の上限（受信箱の本文と同じ）
const reviseMessageMax = 500

// ReviseRequirement は公開した要件を変える（11-FR-82）。様式の新しい版・要件・下書き・お知らせのイベントを、一つのトランザクションで書く。
func (h *DocumentsHandler) ReviseRequirement(ctx context.Context, req api.ReviseRequirementRequestObject) (api.ReviseRequirementResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("documents: not authenticated")
	}
	b := req.Body
	schema, err := schemaBytes(b.Schema)
	if err != nil {
		return nil, err
	}
	if b.UiSchema == nil {
		return nil, docdomain.ErrUISchemaInvalid
	}
	ui, err := json.Marshal(b.UiSchema)
	if err != nil {
		return nil, err
	}
	message := ""
	if b.Message != nil {
		message = *b.Message
	}
	if len([]rune(message)) > reviseMessageMax {
		return nil, docdomain.ErrRequirementInvalid
	}
	dry := b.DryRun != nil && *b.DryRun
	var out api.ReviseRequirement200JSONResponse
	err = h.Tx.Run(ctx, func(ctx context.Context) error {
		rev, err := h.Svc.ReviseRequirement(ctx, docActor(by), req.Id, docapp.ReviseInput{
			Requirement: requirementInput(uuid.Nil, b.Requirement), BaseFormVersionID: b.BaseFormVersionId,
			Schema: schema, UISchema: ui, DryRun: dry})
		if err != nil {
			return err
		}
		impact, err := h.Submissions.ApplyRevision(ctx, subapp.RevisionInput{RequirementID: req.Id,
			OldVersionID: rev.Old.ID, NewVersionID: rev.New.ID, OldSchema: rev.Old.Schema, NewSchema: rev.New.Schema,
			SchemaChanged: rev.SchemaChanged, Removed: rev.Removed,
			ConfirmRolesChanged: !slices.Equal(rev.Before.ConfirmRoles, rev.After.ConfirmRoles) || !slices.EqualFunc(rev.Before.ConfirmPledges, rev.After.ConfirmPledges, samePledge),
			// 対象を広げたとき（種類を足した・条件を外した）は、外れた人に未着手の提出を開く
			Widened: !slices.Equal(rev.Before.TargetKinds, rev.After.TargetKinds) ||
				(len(rev.Before.TargetConditions) > 0 && len(rev.After.TargetConditions) == 0),
			Notify: b.Notify, Name: rev.After.Name, Message: message, DryRun: dry})
		if err != nil {
			return err
		}
		out = reviseResult(rev, impact)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func reviseResult(rev docapp.Revised, impact subapp.RevisionImpact) api.ReviseRequirement200JSONResponse {
	out := api.ReviseRequirement200JSONResponse{FormVersionId: rev.After.FormVersionID, ChangedDrafts: impact.ChangedDrafts,
		Added: []api.RevisedItem{}, Removed: []api.RemovedItem{}}
	for _, a := range rev.Added {
		out.Added = append(out.Added, api.RevisedItem{Key: a.Key, Title: a.Title})
	}
	for _, r := range impact.Removed {
		out.Removed = append(out.Removed, api.RemovedItem{Key: r.Key, Title: r.Title, Answers: r.Answers, Drafts: r.Drafts})
	}
	return out
}

// samePledge は一つの役割の宣誓が同じかを返す（文の順も見る。宣誓が変わったら確認をやり直す）。
func samePledge(a, b docdomain.ConfirmPledge) bool {
	return a.Role == b.Role && slices.Equal(a.Statements, b.Statements)
}
