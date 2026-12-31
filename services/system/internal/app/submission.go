package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/pdf"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	subdomain "github.com/fumikun/hr/services/system/internal/documents/submission/domain"
	filespg "github.com/fumikun/hr/services/system/internal/files/adapter/out/pg"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
)

// SubmissionSet は提出（SPEC-11 11-FR-20〜26）の Provider。
var SubmissionSet = wire.NewSet(
	ProvideSubmission,
	ProvideStageDue,
	ProvidePDF,
	wire.Struct(new(SubmissionHandler), "*"),
)

// ProvideSubmission は提出のユースケースを組み立てる。添付の持ち主と検査の状態は files の DB から読む。
func ProvideSubmission(r *tx.PgxRunner, c clock.Clock, ob outbox.Publisher, pdfc *pdf.Client, log *slog.Logger, due subapp.DueCalc, notify *notifyapp.Service) *subapp.Service {
	st := pg.NewStore(r)
	s := &subapp.Service{Store: st, Comments: st, ReviewDrafts: st, RoleStore: st, Ledger: st, Files: submissionFiles{st: filespg.NewStore(r)}, Events: ob,
		Reviewers: pg.NewReviewers(r), Assignments: pg.NewReviewers(r), Participations: pg.NewReviewers(r), Members: pg.NewReviewers(r),
		Board: pg.NewBoard(r), Exports: pg.NewExports(r), Log: log, Now: c.Now,
		Due: due, Inbox: inboxTodos{svc: notify}}
	// GOTENBERG_URL が空なら PDF は作らない（JSON のまま入れる）。nil の値を入れると、変換の呼び出しで止まるため
	if pdfc != nil {
		s.PDF = pdfc
	}
	return s
}

// ProvidePDF は PDF の変換（Gotenberg）の窓口を作る。GOTENBERG_URL が空なら nil（PDF は無効）。
func ProvidePDF(cfg *config.Config) *pdf.Client {
	if cfg.GotenbergURL == "" {
		return nil
	}
	return &pdf.Client{BaseURL: cfg.GotenbergURL}
}

// submissionFiles は添付の持ち主と状態を files の保存先から返す（提出の Files port の実装）。
type submissionFiles struct{ st *filespg.Store }

func (f submissionFiles) FileStatus(ctx context.Context, id uuid.UUID) (uuid.UUID, string, error) {
	file, err := f.st.FileByID(ctx, id)
	if err != nil {
		return uuid.Nil, "", err
	}
	return file.OwnerID, file.Status, nil
}

// SubmissionHandler は /api/v1/submissions（SPEC-11）。読む・書くは、サービスで提出ごとに確かめる（11-FR-72）。
type SubmissionHandler struct {
	Svc *subapp.Service
	// Files は PDF に貼る画像の読み出し（閲覧の決まりは添付のダウンロードと同じ）
	Files *filesapp.Service
	// Audit は締切の延長の記録（11-FR-87）
	Audit auditport.Recorder
	Log   *slog.Logger
}

// errBadVersion は If-Match が版として読めないとき。
var errBadVersion = errors.New("submission: If-Match must be a version number")

// parseVersionHeader は If-Match（"3"・3・W/"3"）から版を読む。
func parseVersionHeader(v string) (int, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "W/")
	n, err := strconv.Atoi(strings.Trim(v, `"`))
	if err != nil || n < 1 {
		return 0, errBadVersion
	}
	return n, nil
}

// submissionProblem は提出のエラーを応答に対応させる（problemOf から呼ぶ）。
func submissionProblem(err error) (status int, typ, title string, ok bool) {
	var ve *subapp.ValidationError
	switch {
	case errors.As(err, &ve):
		return http.StatusUnprocessableEntity, "invalid-draft", "the draft does not match the form", true
	case errors.Is(err, errBadVersion), errors.Is(err, subapp.ErrDraftInvalid):
		return http.StatusBadRequest, "invalid-request", "the request is invalid", true
	case errors.Is(err, subdomain.ErrConflict):
		return http.StatusPreconditionFailed, "version-mismatch", "the draft was changed by someone else; reload and try again", true
	case errors.Is(err, subdomain.ErrNotEditable):
		return http.StatusConflict, "not-editable", "the submission cannot be edited in its current status", true
	case errors.Is(err, subdomain.ErrNotSubmittable):
		return http.StatusConflict, "not-submittable", "the submission cannot be submitted in its current status", true
	case errors.Is(err, subdomain.ErrOpenRemarks):
		return http.StatusConflict, "open-remarks", "every remark must be resolved before resubmitting", true
	case errors.Is(err, subdomain.ErrLate):
		return http.StatusConflict, "late-not-accepted", "the deadline has passed and late submissions are not accepted", true
	case errors.Is(err, subdomain.ErrWithdrawNotAllowed):
		return http.StatusConflict, "withdraw-not-allowed", "the submission can only be withdrawn before review starts", true
	case errors.Is(err, subdomain.ErrInvalidTransition):
		return http.StatusConflict, "invalid-transition", "the submission cannot move to that status", true
	case errors.Is(err, subdomain.ErrAttachmentNotClean):
		return http.StatusUnprocessableEntity, "attachment-not-clean", "every attachment must be clean before submitting", true
	case errors.Is(err, subdomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, subapp.ErrAttachmentNotOwned):
		return http.StatusUnprocessableEntity, "attachment-not-owned", "attachments must be uploaded by yourself", true
	case errors.Is(err, subapp.ErrReviewerOnlyField):
		return http.StatusUnprocessableEntity, "reviewer-only-field", "a reviewer-only field cannot be written by the submitter", true
	case errors.Is(err, subapp.ErrNotPrintable):
		return http.StatusConflict, "not-printable", "there is no submitted answer to print", true
	case errors.Is(err, subapp.ErrPDFNotConfigured):
		return http.StatusServiceUnavailable, "pdf-unavailable", "the PDF service is not configured", true
	case errors.Is(err, subdomain.ErrReviewNotAllowed):
		return http.StatusForbidden, "review-not-allowed", "you cannot review this submission", true
	case errors.Is(err, subdomain.ErrNotReviewing), errors.Is(err, subdomain.ErrStartReviewNotAllowed):
		return http.StatusConflict, "not-reviewing", "the submission is not in a state that allows this review step", true
	case errors.Is(err, subdomain.ErrRevokeReasonRequired):
		return http.StatusUnprocessableEntity, "revoke-reason-required", "a reason is required to revoke an approval", true
	case errors.Is(err, subdomain.ErrRevokeApprovers):
		return http.StatusConflict, "revoke-needs-second-approver", "revoking an approval needs a second, different administrator", true
	case errors.Is(err, subdomain.ErrCommentRequired):
		return http.StatusUnprocessableEntity, "comment-required", "a comment is required to return or reject", true
	case errors.Is(err, subdomain.ErrDecisionInvalid):
		return http.StatusBadRequest, "invalid-request", "the request is invalid", true
	case errors.Is(err, subdomain.ErrCommentInvalid):
		return http.StatusBadRequest, "invalid-comment", "the comment is invalid", true
	case errors.Is(err, subdomain.ErrCommentResolveReply):
		return http.StatusConflict, "resolve-reply", "resolve the thread from its first comment", true
	case errors.Is(err, subdomain.ErrRoleInvalid):
		return http.StatusBadRequest, "invalid-role", "the role cannot be set in the role table", true
	case errors.Is(err, subdomain.ErrReviewerRoleNameTaken):
		return http.StatusConflict, "reviewer-role-name-taken", "a reviewer role with this name already exists", true
	case errors.Is(err, subdomain.ErrReviewerRoleBuiltin):
		return http.StatusConflict, "reviewer-role-builtin", "a builtin reviewer role cannot be renamed or deleted", true
	case errors.Is(err, subdomain.ErrReviewerRoleInUse):
		return http.StatusConflict, "reviewer-role-in-use", "the reviewer role is used by a review stage", true
	case errors.Is(err, subdomain.ErrInvalidRoleName):
		return http.StatusBadRequest, "invalid-role-name", "the reviewer role name must be 1 to 50 characters", true
	case errors.Is(err, subdomain.ErrReviewDraftsExist):
		return http.StatusConflict, "review-drafts-exist", "the stage has shared review drafts; review the submission one by one", true
	case errors.Is(err, subapp.ErrSubmitNotAllowed):
		return http.StatusForbidden, "submit-not-allowed", "you cannot edit or submit this submission", true
	case errors.Is(err, subapp.ErrDueExtension):
		return http.StatusBadRequest, "invalid-due-extension", "the new due date must be later than the form's due date and the current time", true
	case errors.Is(err, subapp.ErrBulkSize):
		return http.StatusBadRequest, "invalid-request", "the request is invalid", true
	case errors.Is(err, subapp.ErrExportExpired):
		return http.StatusGone, "export-expired", "the export can no longer be downloaded; request it again", true
	case errors.Is(err, subapp.ErrExportRequest):
		return http.StatusBadRequest, "invalid-request", "the request is invalid", true
	case errors.Is(err, subapp.ErrReviewersNotConfigured):
		return http.StatusServiceUnavailable, "reviewers-unavailable", "reviewer checks are not available yet", true
	}
	if st, typ, title, ok := confirmationProblem(err); ok {
		return st, typ, title, true
	}
	return 0, "", "", false
}

func submissionDTO(s subapp.Submission) api.Submission {
	data := map[string]any{}
	_ = json.Unmarshal(s.Draft, &data)
	out := api.Submission{
		Id: s.ID, ParticipationId: s.ParticipationID, RequirementId: s.RequirementID,
		Status: api.SubmissionStatus(s.Status), CurrentStage: s.CurrentStage, Late: s.Late,
		Version: s.Version, Data: data, FileIds: s.DraftFileIDs, SubmittedAt: s.SubmittedAt,
		DecidedAt: s.DecidedAt, UpdatedAt: s.UpdatedAt,
	}
	confirming := s.ConfirmStartedAt != nil
	out.Confirming = &confirming
	formVersion := s.FormVersionID
	out.FormVersionId = &formVersion
	if out.FileIds == nil {
		out.FileIds = []uuid.UUID{}
	}
	if s.Reason != "" {
		r := s.Reason
		out.Reason = &r
	}
	if s.RespondentID != nil {
		id := *s.RespondentID
		out.RespondentId = &id
	}
	return out
}

func actorOf(ctx context.Context) (uuid.UUID, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil {
		return uuid.Nil, errors.New("submission: not authenticated")
	}
	return p.PersonID, nil
}

// viewerOf は操作する人を返す（認可の判定に使う）。
func viewerOf(ctx context.Context) (subapp.Viewer, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil {
		return subapp.Viewer{}, errors.New("submission: not authenticated")
	}
	return subapp.Viewer{PersonID: p.PersonID, IsAdmin: p.IsAdmin}, nil
}

func (h *SubmissionHandler) GetSubmission(ctx context.Context, req api.GetSubmissionRequestObject) (api.GetSubmissionResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.ReadableSubmission(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	out := submissionDTO(s)
	if s.DraftUpdatedBy != nil {
		// 団体で共有する下書きを、最後に保存した人（11-FR-83）
		names, err := h.Svc.Store.PersonNames(ctx, []uuid.UUID{*s.DraftUpdatedBy})
		if err != nil {
			return nil, err
		}
		if name, ok := names[*s.DraftUpdatedBy]; ok {
			out.DraftUpdatedByName = &name
		}
	}
	return api.GetSubmission200JSONResponse(out), nil
}

func (h *SubmissionHandler) SaveSubmissionDraft(ctx context.Context, req api.SaveSubmissionDraftRequestObject) (api.SaveSubmissionDraftResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.requireEditable(ctx, req.Id); err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	if req.Body == nil || req.Body.Data == nil {
		return nil, subapp.ErrDraftInvalid
	}
	raw, err := json.Marshal(req.Body.Data)
	if err != nil {
		return nil, err
	}
	var files []uuid.UUID
	if req.Body.FileIds != nil {
		files = *req.Body.FileIds
	}
	s, err := h.Svc.SaveDraft(ctx, actor, req.Id, v, raw, files)
	if err != nil {
		return nil, err
	}
	return api.SaveSubmissionDraft200JSONResponse(submissionDTO(s)), nil
}

func (h *SubmissionHandler) SubmitSubmission(ctx context.Context, req api.SubmitSubmissionRequestObject) (api.SubmitSubmissionResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.requireEditable(ctx, req.Id); err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.Submit(ctx, actor, req.Id, v)
	if err != nil {
		return nil, err
	}
	return api.SubmitSubmission200JSONResponse(submissionDTO(s)), nil
}

// requireEditable は書ける提出かを確かめる（読めなければ 404、読めるだけなら 403）。
func (h *SubmissionHandler) requireEditable(ctx context.Context, id uuid.UUID) error {
	v, err := viewerOf(ctx)
	if err != nil {
		return err
	}
	_, err = h.Svc.EditableSubmission(ctx, v, id)
	return err
}

// requireReadable は読める提出かを確かめる。
func (h *SubmissionHandler) requireReadable(ctx context.Context, id uuid.UUID) error {
	v, err := viewerOf(ctx)
	if err != nil {
		return err
	}
	_, err = h.Svc.ReadableSubmission(ctx, v, id)
	return err
}

func (h *SubmissionHandler) WithdrawSubmission(ctx context.Context, req api.WithdrawSubmissionRequestObject) (api.WithdrawSubmissionResponseObject, error) {
	if err := h.requireEditable(ctx, req.Id); err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.Withdraw(ctx, req.Id, v)
	if err != nil {
		return nil, err
	}
	return api.WithdrawSubmission200JSONResponse(submissionDTO(s)), nil
}

func (h *SubmissionHandler) ListSubmissionRevisions(ctx context.Context, req api.ListSubmissionRevisionsRequestObject) (api.ListSubmissionRevisionsResponseObject, error) {
	if err := h.requireReadable(ctx, req.Id); err != nil {
		return nil, err
	}
	revs, err := h.Svc.Revisions(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	confs, err := h.Svc.RevisionConfirmations(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListSubmissionRevisions200JSONResponse, 0, len(revs))
	for _, r := range revs {
		data := map[string]any{}
		_ = json.Unmarshal(r.Data, &data)
		fids := r.FileIDs
		if fids == nil {
			fids = []uuid.UUID{}
		}
		cs := []api.RevisionConfirmation{}
		for _, c := range confs[r.ID] {
			roles := c.Roles
			if roles == nil {
				roles = []string{}
			}
			cs = append(cs, api.RevisionConfirmation{PersonId: c.PersonID, Name: c.Name, Roles: roles, Pledges: nonNilList(c.Pledges), ConfirmedAt: c.ConfirmedAt.UTC().Truncate(time.Microsecond)})
		}
		out = append(out, api.Revision{FormVersionId: r.FormVersionID, Number: r.Number, Data: data, FileIds: fids, SubmittedBy: r.SubmittedBy, SubmittedAt: r.SubmittedAt.UTC().Truncate(time.Microsecond), Confirmations: cs})
	}
	return out, nil
}

func (h *SubmissionHandler) StartSubmissionReview(ctx context.Context, req api.StartSubmissionReviewRequestObject) (api.StartSubmissionReviewResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.StartReview(ctx, actor, req.Id, v)
	if err != nil {
		return nil, err
	}
	return api.StartSubmissionReview200JSONResponse(submissionDTO(s)), nil
}

func (h *SubmissionHandler) DecideSubmission(ctx context.Context, req api.DecideSubmissionRequestObject) (api.DecideSubmissionResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, subdomain.ErrDecisionInvalid
	}
	reason := ""
	if req.Body.Reason != nil {
		reason = *req.Body.Reason
	}
	s, err := h.Svc.Decide(ctx, actor, req.Id, v, string(req.Body.Decision), reason)
	if err != nil {
		return nil, err
	}
	return api.DecideSubmission200JSONResponse(submissionDTO(s)), nil
}

func (h *SubmissionHandler) SetRoleAssignments(ctx context.Context, req api.SetRoleAssignmentsRequestObject) (api.SetRoleAssignmentsResponseObject, error) {
	if req.Body == nil {
		return nil, subapp.ErrDraftInvalid
	}
	if err := h.Svc.SetRoleAssignments(ctx, req.Id, string(req.Role), req.Body.PersonIds); err != nil {
		return nil, err
	}
	return api.SetRoleAssignments204Response{}, nil
}

func (h *SubmissionHandler) SaveReviewerData(ctx context.Context, req api.SaveReviewerDataRequestObject) (api.SaveReviewerDataResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	if req.Body == nil || req.Body.Data == nil {
		return nil, subapp.ErrDraftInvalid
	}
	raw, err := json.Marshal(req.Body.Data)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.SaveReviewerData(ctx, actor, req.Id, v, raw)
	if err != nil {
		return nil, err
	}
	return api.SaveReviewerData200JSONResponse(submissionDTO(s)), nil
}

func (h *SubmissionHandler) DiffSubmissionRevisions(ctx context.Context, req api.DiffSubmissionRevisionsRequestObject) (api.DiffSubmissionRevisionsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.Svc.ComparableSubmission(ctx, v, req.Id); err != nil {
		return nil, err
	}
	changes, err := h.Svc.DiffRevisions(ctx, req.Id, req.Params.From, req.Params.To)
	if err != nil {
		return nil, err
	}
	out := make(api.DiffSubmissionRevisions200JSONResponse, 0, len(changes))
	for _, c := range changes {
		out = append(out, api.SubmissionChange{Pointer: c.Pointer, Kind: api.SubmissionChangeKind(c.Kind), Old: c.Old, New: c.New})
	}
	return out, nil
}

func (h *SubmissionHandler) ListSubmissionComments(ctx context.Context, req api.ListSubmissionCommentsRequestObject) (api.ListSubmissionCommentsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	sub, err := h.Svc.ReadableSubmission(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	views, err := h.Svc.CommentViewsOf(ctx, v, sub)
	if err != nil {
		return nil, err
	}
	out := make(api.ListSubmissionComments200JSONResponse, 0, len(views))
	for _, c := range views {
		out = append(out, commentViewDTO(c))
	}
	return out, nil
}

func (h *SubmissionHandler) ListPreviousSubmissionComments(ctx context.Context, req api.ListPreviousSubmissionCommentsRequestObject) (api.ListPreviousSubmissionCommentsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	sub, err := h.Svc.ReadableSubmission(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	views, err := h.Svc.PreviousCommentViewsOf(ctx, v, sub)
	if err != nil {
		return nil, err
	}
	out := make(api.ListPreviousSubmissionComments200JSONResponse, 0, len(views))
	for _, c := range views {
		out = append(out, commentViewDTO(c))
	}
	return out, nil
}

func (h *SubmissionHandler) AddSubmissionComment(ctx context.Context, req api.AddSubmissionCommentRequestObject) (api.AddSubmissionCommentResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.requireReadable(ctx, req.Id); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, subapp.ErrDraftInvalid
	}
	var parent *uuid.UUID
	if req.Body.ParentId != nil {
		p := *req.Body.ParentId
		parent = &p
	}
	pointer := ""
	if req.Body.Pointer != nil {
		pointer = *req.Body.Pointer
	}
	id, err := h.Svc.AddComment(ctx, actor, req.Id, pointer, parent, req.Body.Body)
	if err != nil {
		return nil, err
	}
	return api.AddSubmissionComment201JSONResponse{Id: id}, nil
}

func (h *SubmissionHandler) ResolveComment(ctx context.Context, req api.ResolveCommentRequestObject) (api.ResolveCommentResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.ResolveAs(ctx, v, req.Id); err != nil {
		return nil, err
	}
	return api.ResolveComment204Response{}, nil
}

// commentViewDTO は見る人から見たコメントの応答（書いた人の側・自分か・名前）。
func commentViewDTO(c subapp.CommentView) api.SubmissionComment {
	out := commentDTO(c.Comment)
	out.AuthorSide = api.SubmissionCommentAuthorSide(c.AuthorSide)
	out.Mine = c.Mine
	// 書いた人（ID・名前）は、見る人が審査者か管理者か、同じ側の人のときだけ（決まり6）
	if c.Named {
		id := c.AuthorID
		out.AuthorId = &id
		if c.AuthorName != "" {
			name := c.AuthorName
			out.AuthorName = &name
		}
	}
	if c.Segments != nil {
		segs := textSegmentsDTO(c.Segments)
		out.Segments = &segs
	}
	return out
}

func commentDTO(c subapp.Comment) api.SubmissionComment {
	out := api.SubmissionComment{Id: c.ID, RevisionId: c.RevisionID, Pointer: c.Pointer,
		Body: c.Body, CreatedAt: c.CreatedAt, ResolvedAt: c.ResolvedAt}
	if c.ParentID != nil {
		p := *c.ParentID
		out.ParentId = &p
	}
	return out
}

func (h *SubmissionHandler) ListRoleAssignments(ctx context.Context, req api.ListRoleAssignmentsRequestObject) (api.ListRoleAssignmentsResponseObject, error) {
	as, err := h.Svc.RoleAssignments(ctx, req.Id, string(req.Role))
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(as))
	people := make([]api.PersonHit, 0, len(as))
	for _, a := range as {
		ids = append(ids, a.ID)
		people = append(people, api.PersonHit{Id: a.ID, DisplayName: a.DisplayName, Email: a.Email, Affiliation: api.PersonHitAffiliation(a.Affiliation)})
	}
	return api.ListRoleAssignments200JSONResponse{PersonIds: ids, People: people}, nil
}

func idsOrEmpty(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// ListParticipationSubmissions は参加の提出を返す（11-FR-20・72）。
func (h *SubmissionHandler) ListParticipationSubmissions(ctx context.Context, req api.ListParticipationSubmissionsRequestObject) (api.ListParticipationSubmissionsResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	subs, err := h.Svc.ParticipationSubmissions(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListParticipationSubmissions200JSONResponse, 0, len(subs))
	for _, s := range subs {
		out = append(out, submissionDTO(s))
	}
	return out, nil
}

// GetRequirementSurveyAggregate はアンケートの項目ごとの集計を返す（11-FR-76・77）。
// 管理者と所管部門のスタッフだけが読める（回答者は出さない）。
func (h *SubmissionHandler) GetRequirementSurveyAggregate(ctx context.Context, req api.GetRequirementSurveyAggregateRequestObject) (api.GetRequirementSurveyAggregateResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := h.Svc.CanReadResponses(ctx, subapp.Viewer{PersonID: v.PersonID, IsAdmin: v.IsAdmin}, req.Id)
	if err != nil {
		return nil, err
	}
	if !owner {
		return nil, subdomain.ErrNotFound
	}
	tallies, err := h.Svc.AggregateAnswers(ctx, req.Id, responseFilterOf(ptrString(req.Params.ParticipationKind), req.Params.Answered, req.Params.OwnerDepartmentId))
	if err != nil {
		return nil, err
	}
	out := make(api.GetRequirementSurveyAggregate200JSONResponse, 0, len(tallies))
	for _, t := range tallies {
		var sum *float32
		if t.Numbers > 0 {
			v := float32(t.Sum)
			sum = &v
		}
		var numbers *int
		if t.Numbers > 0 {
			n := t.Numbers
			numbers = &n
		}
		var counts *map[string]int
		if len(t.Counts) > 0 {
			c := t.Counts
			counts = &c
		}
		var texts *[]string
		if len(t.Texts) > 0 {
			x := t.Texts
			texts = &x
		}
		out = append(out, api.Tally{Field: t.Field, Counts: counts, Sum: sum, Numbers: numbers, Answers: t.Answers, Texts: texts})
	}
	return out, nil
}

// RequestRevokeApproval は承認の取り消しの依頼（一人目）か、取り消し（二人目の承認）をする（11-FR-25）。
func (h *SubmissionHandler) RequestRevokeApproval(ctx context.Context, req api.RequestRevokeApprovalRequestObject) (api.RequestRevokeApprovalResponseObject, error) {
	actor, err := actorOf(ctx)
	if err != nil {
		return nil, err
	}
	reason := ""
	if req.Body != nil && req.Body.Reason != nil {
		reason = *req.Body.Reason
	}
	s, pending, err := h.Svc.RequestRevokeApproval(ctx, actor, req.Id, reason)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		return api.RequestRevokeApproval202JSONResponse(revokeRequestDTO(*pending)), nil
	}
	return api.RequestRevokeApproval200JSONResponse(submissionDTO(s)), nil
}

// revokeRequestDTO は承認の取り消しの依頼を画面の形にする。
func revokeRequestDTO(r subapp.Review) api.RevokeRequest {
	return api.RevokeRequest{RequestedBy: r.ReviewerID, Reason: r.Reason, At: r.At}
}

// responseFilterOf はアンケートの絞り込みを、サービスの形にする（11-FR-76）。
func responseFilterOf(kind *string, answered *bool, owner *api.SurveyOwnerDepartment) subapp.ResponseFilter {
	f := subapp.ResponseFilter{Answered: answered}
	if kind != nil {
		f.ParticipationKind = *kind
	}
	if owner != nil {
		f.OwnerDepartmentID = owner.String()
	}
	return f
}

// OpenSubmission は未着手の提出を下書きにする。台帳の値を x-prefill の項目に入れる（11-FR-03）。
func (h *SubmissionHandler) OpenSubmission(ctx context.Context, req api.OpenSubmissionRequestObject) (api.OpenSubmissionResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.Svc.OpenDraft(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	return api.OpenSubmission200JSONResponse(submissionDTO(s)), nil
}

// submissionSyncSubscriber は参加の作成と所属の追加を受けて、その参加の提出を作り足す（11-FR-13・72）。
// 要件の公開のあとにできた参加や、あとから加わった構成員にも提出を作るため。
type submissionSyncSubscriber struct {
	svc   *subapp.Service
	name  string
	topic string
}

// Name は購読の名前（トピックごとに別の名前にする）。
func (r submissionSyncSubscriber) Name() string { return r.name }

// Topic は購読するトピック。
func (r submissionSyncSubscriber) Topic() string { return r.topic }

func (r submissionSyncSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p struct {
		ParticipationID string `json:"participationId"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil // 壊れたイベントは捨てる
	}
	id, err := uuid.Parse(p.ParticipationID)
	if err != nil {
		return nil
	}
	_, err = r.svc.SyncParticipation(ctx, id)
	return err
}

// newSubmissionSyncSubscribers は、参加の作成と所属の追加に提出の同期を付ける購読者を返す。
func newSubmissionSyncSubscribers(svc *subapp.Service) []outbox.Subscriber {
	return []outbox.Subscriber{
		submissionSyncSubscriber{svc: svc, name: "documents.sync-participation", topic: dirapp.TopicParticipationCreated},
		submissionSyncSubscriber{svc: svc, name: "documents.sync-member", topic: dirapp.TopicMembershipChanged},
		// 追加項目の答えが変わったときも、フォームの対象の条件が変わりうるので提出を同期する（10-FR-21・11-FR-13）
		submissionSyncSubscriber{svc: svc, name: "documents.sync-participation-extra", topic: dirapp.TopicParticipationExtraChanged},
	}
}

// ListParticipationSubmissionSummaries は参加の書類の要約を返す（読める提出だけ。11-FR-20・72）。
func (h *SubmissionHandler) ListParticipationSubmissionSummaries(ctx context.Context, req api.ListParticipationSubmissionSummariesRequestObject) (api.ListParticipationSubmissionSummariesResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.Svc.Summaries(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListParticipationSubmissionSummaries200JSONResponse, 0, len(list))
	for _, x := range list {
		d := submissionSummaryDTO(x)
		out = append(out, d)
	}
	return out, nil
}

func submissionSummaryDTO(x subapp.Summary) api.SubmissionSummary {
	d := api.SubmissionSummary{
		Id: x.ID, RequirementId: x.RequirementID, Name: x.RequirementName,
		Required: x.Required, DueAt: x.DueAt,
		LatePolicy: api.SubmissionSummaryLatePolicy(x.LatePolicy), Status: api.SubmissionSummaryStatus(x.Status),
		Late: x.Late, CanEdit: x.CanEdit, Confirming: x.ConfirmStartedAt != nil, SubmittedAt: x.SubmittedAt, UpdatedAt: x.UpdatedAt,
	}
	if x.Reason != "" {
		r := x.Reason
		d.Reason = &r
	}
	return d
}

// PrintSubmission は提出の最新の版を PDF で返す（13-FR-28）。読めない提出は 404。
func (h *SubmissionHandler) PrintSubmission(ctx context.Context, req api.PrintSubmissionRequestObject) (api.PrintSubmissionResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	name, data, err := h.Svc.PrintSubmission(ctx, v, req.Id, func(ctx context.Context, id uuid.UUID) (subapp.FileContent, bool) {
		data, f, err := h.Files.Download(ctx, v.PersonID, v.IsAdmin, id)
		if err != nil {
			return subapp.FileContent{}, false
		}
		return subapp.FileContent{Name: f.Name, Data: data, Encrypted: f.Encrypted}, true
	})
	if err != nil {
		return nil, err
	}
	return pdfResponse{name: name, data: data}, nil
}

// pdfResponse は提出の PDF を書く応答。個人の書類なので、共有のキャッシュに残さない。
type pdfResponse struct {
	name string
	data []byte
}

func (p pdfResponse) VisitPrintSubmissionResponse(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Content-Disposition", httpx.ContentDisposition("attachment", p.name))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Length", strconv.Itoa(len(p.data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(p.data)
	return err
}

// GetSubmissionForm は提出の様式と画面の定義を返す。値は返さない（11-FR-02）。
// 読めない提出は 404（ReadableSubmission と同じ）。
func (h *SubmissionHandler) GetSubmissionForm(ctx context.Context, req api.GetSubmissionFormRequestObject) (api.GetSubmissionFormResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	f, err := h.Svc.Form(ctx, v, req.Id, req.Params.Revision)
	if err != nil {
		return nil, err
	}
	r := f.Rules
	out := api.SubmissionForm{
		SubmissionId: f.Submission.ID, RequirementId: f.Submission.RequirementID, ParticipationId: f.Submission.ParticipationID,
		Name: r.Name, Required: r.Required, DueAt: r.DueAt,
		LatePolicy: api.SubmissionFormLatePolicy(r.LatePolicy), RespondentScope: api.SubmissionFormRespondentScope(r.RespondentScope),
		FormVersionId: r.FormVersionID,
		Schema:        rawObject(r.Schema), UiSchema: rawObject(r.UISchema), FormKind: api.SubmissionFormFormKind(r.FormKind),
		CanEdit: f.CanEdit, StageCount: f.StageCount,
	}
	for _, role := range r.ConfirmRoles {
		out.ConfirmRoles = append(out.ConfirmRoles, api.SubmissionFormConfirmRoles(role))
	}
	if out.ConfirmRoles == nil {
		out.ConfirmRoles = []api.SubmissionFormConfirmRoles{}
	}
	return api.GetSubmissionForm200JSONResponse(out), nil
}

// rawObject は JSON のオブジェクトを読む。オブジェクトでなければ空（様式は公開のときに検査済み）。
func rawObject(raw json.RawMessage) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	if m == nil {
		m = map[string]any{}
	}
	return m
}

// ExportSurveyResponsesCsv はアンケートの回答を一人ずつ CSV にする（管理者と所管部門のスタッフ。11-FR-76・77）。
func (h *SubmissionHandler) ExportSurveyResponsesCsv(ctx context.Context, req api.ExportSurveyResponsesCsvRequestObject) (api.ExportSurveyResponsesCsvResponseObject, error) {
	f, err := h.surveyExportFilter(ctx, req.Id, ptrString(req.Params.ParticipationKind), req.Params.Answered, req.Params.OwnerDepartmentId)
	if err != nil {
		return nil, err
	}
	body, err := h.Svc.SurveyResponsesCSV(ctx, req.Id, f)
	if err != nil {
		return nil, err
	}
	return csvDownload{name: "survey-responses.csv", body: body}, nil
}

// ExportSurveyResponsesXlsx はアンケートの回答を一人ずつ XLSX にする（CSV と同じ権限と中身。11-FR-76・77）。
func (h *SubmissionHandler) ExportSurveyResponsesXlsx(ctx context.Context, req api.ExportSurveyResponsesXlsxRequestObject) (api.ExportSurveyResponsesXlsxResponseObject, error) {
	f, err := h.surveyExportFilter(ctx, req.Id, ptrString(req.Params.ParticipationKind), req.Params.Answered, req.Params.OwnerDepartmentId)
	if err != nil {
		return nil, err
	}
	body, err := h.Svc.SurveyResponsesXLSX(ctx, req.Id, f)
	if err != nil {
		return nil, err
	}
	return xlsxDownload{name: "survey-responses.xlsx", body: body}, nil
}

// surveyExportFilter は出力の権限を確かめ、絞り込みを返す。管理者と所管部門のスタッフだけ（ほかは存在を隠す。11-FR-76）。
func (h *SubmissionHandler) surveyExportFilter(ctx context.Context, id uuid.UUID, kind *string, answered *bool, owner *api.SurveyOwnerDepartment) (subapp.ResponseFilter, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return subapp.ResponseFilter{}, err
	}
	ok, err := h.Svc.CanReadResponses(ctx, subapp.Viewer{PersonID: v.PersonID, IsAdmin: v.IsAdmin}, id)
	if err != nil {
		return subapp.ResponseFilter{}, err
	}
	if !ok {
		return subapp.ResponseFilter{}, subdomain.ErrNotFound
	}
	return responseFilterOf(kind, answered, owner), nil
}

// VisitExportSurveyResponsesCsvResponse は CSV の応答（提出状況の CSV と同じ添付の形）。
func (d csvDownload) VisitExportSurveyResponsesCsvResponse(w http.ResponseWriter) error {
	return d.write(w)
}
