package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Board は提出状況（SPEC-13）の読み書きの port。pg の実装は adapter/out/pg/board.go。
type Board interface {
	// IsStaff は人が年度の審査の担当（役割表に載っている）かを返す（13-FR-03 の利用者）
	IsStaff(ctx context.Context, personID, fiscalYearID uuid.UUID) (bool, error)
	// MatrixColumns は年度の公開済みの要件を、締切の順に返す。f.DueBefore があれば、それまでの締切の要件だけ
	MatrixColumns(ctx context.Context, fiscalYearID uuid.UUID, f MatrixFilter) ([]MatrixRequirement, error)
	// MatrixParticipations は年度の参加（却下を除く）を団体名・種類の順に返す。種類・所管・状態で絞る
	MatrixParticipations(ctx context.Context, fiscalYearID uuid.UUID, f MatrixFilter) ([]MatrixParticipation, error)
	// ConditionMatches は年度の、対象の条件がある公開済みの要件について、その答えに合う参加の組を返す（11-FR-10）
	ConditionMatches(ctx context.Context, fiscalYearID uuid.UUID) ([]ConditionMatch, error)
	// MatrixSubmissions は年度の提出の行を返す（今の段の役割を付ける）
	MatrixSubmissions(ctx context.Context, fiscalYearID uuid.UUID) ([]MatrixSubmission, error)
	// ReviewScope は人の審査の材料（役割表の役割・担当教員の参加・所属の参加）を年度の中で返す
	ReviewScope(ctx context.Context, fiscalYearID, personID uuid.UUID) (ReviewScope, error)
	// RequirementSubmissions は要件の提出を、最新の改訂の中身つきで返す
	RequirementSubmissions(ctx context.Context, requirementID uuid.UUID) ([]RequirementSubmission, error)
	// CreateJob は一括操作のジョブを running で作る
	CreateJob(ctx context.Context, job BulkJob) error
	// FinishJob はジョブを終える（状態・結果・終わった時刻）
	FinishJob(ctx context.Context, job BulkJob) error
	// Job はジョブを一つ返す。なければ domain.ErrNotFound
	Job(ctx context.Context, id uuid.UUID) (BulkJob, error)
}

// MatrixFilter は提出状況の絞り込み（13-FR-03）。空の値は絞らない。
type MatrixFilter struct {
	Kind                string     // 参加の種類
	OwnerDepartmentID   *uuid.UUID // 所管部門
	ParticipationStatus string     // 参加の状態
	CellStatus          string     // セルの状態（その状態のセルを一つでも持つ参加だけ残す）
	DueBefore           *time.Time // この時刻までの締切の要件だけ（締切を過ぎたものも含む）
}

// MatrixRequirement は列（要件）。
type MatrixRequirement struct {
	ID          uuid.UUID
	Name        string
	DueAt       *time.Time
	Required    bool
	TargetKinds []string // 空なら対象は問わない
	Conditioned bool     // 対象の条件がある（答えに合う参加だけが対象。ConditionMatches で判定する）
	StageRoles  []string // 段の役割（上から順。読めるかの判定に使う）
}

// ConditionMatch は対象の条件に合う参加の組（要件と参加）。
type ConditionMatch struct {
	RequirementID   uuid.UUID
	ParticipationID uuid.UUID
}

// MatrixParticipation は行（参加）。
type MatrixParticipation struct {
	ID               uuid.UUID
	OrganizationName string
	Name             string
	Kind             string
	Status           string
}

// MatrixSubmission は提出の一行（集計の材料）。StageRole は今の段の役割（段がなければ空）。
type MatrixSubmission struct {
	ID              uuid.UUID
	ParticipationID uuid.UUID
	RequirementID   uuid.UUID
	RespondentID    *uuid.UUID
	Status          string
	Late            bool
	StageRole       string
	ExtendedDueAt   *time.Time // 参加だけに延ばした締切（11-FR-87）
}

// RequirementSubmission は要件の表の一行。Data は最新の改訂の中身（改訂がなければ空）。
type RequirementSubmission struct {
	MatrixSubmission
	OrganizationName  string
	ParticipationName string
	RevisionNumber    *int
	Data              json.RawMessage
}

// ReviewScope は人の審査の材料。Roles は役割表の役割、Teaching は担当教員の参加、Member は所属の参加。
type ReviewScope struct {
	Roles    map[string]bool
	Teaching map[uuid.UUID]bool
	Member   map[uuid.UUID]bool
}

// CanReview は、人が今の段（役割）で審査できる提出かを返す（13-FR-07）。
// Reviewers.Assignees と同じ決まり: 担当教員は参加の担当、ほかは年度の役割表。所属の団体でも、段の担当なら審査できる（11-FR-32 は廃止）。
func (sc ReviewScope) CanReview(participationID uuid.UUID, status, stageRole string) bool {
	if status != domain.StatusSubmitted && status != domain.StatusReviewing {
		return false
	}
	if stageRole == "" {
		return false
	}
	if stageRole == "supervising_teacher" {
		return sc.Teaching[participationID]
	}
	return sc.Roles[stageRole]
}

// MatrixCell は行と列の一つの組。SubmissionID は member の要件（複数の提出）と未着手では nil。
type MatrixCell struct {
	RequirementID uuid.UUID
	SubmissionID  *uuid.UUID
	Status        string
	Late          bool
	ExtendedDueAt *time.Time // 参加だけに延ばした締切（11-FR-87）
	Reviewable    bool
	Readable      bool // 見る人がその提出を読めるか（submissionId が空なら偽）
}

// MatrixRow は参加の一行とそのセル（列の順）。
type MatrixRow struct {
	Participation MatrixParticipation
	Cells         []MatrixCell
}

// Matrix は提出状況の表。Requirements の件数（承認・対象）は、返す Rows から数えた値。
type Matrix struct {
	Requirements []MatrixRequirementCount
	Rows         []MatrixRow
}

// MatrixRequirementCount は列の見出し（要件と集計）。
type MatrixRequirementCount struct {
	MatrixRequirement
	Approved int // 承認済みのセルの数
	Targets  int // 対象のセルの数（対象外を除く）
}

// ErrBulkSize は一括承認の件数が 1〜500 の外のとき（13-FR-11）。
var ErrBulkSize = errors.New("submission: submissionIds must have 1 to 500 items")

// MaxBulkApprove は一括承認の一度に扱う件数の上限。
const MaxBulkApprove = 500

// BulkJobKindApprove は一括承認のジョブの種類。
const BulkJobKindApprove = "bulk-approve"

// BulkJob は一括操作のジョブ（13-FR-14）。Result は BulkResult の JSON。
type BulkJob struct {
	ID          uuid.UUID
	Kind        string
	Params      json.RawMessage
	RequestedBy uuid.UUID
	State       string
	Result      json.RawMessage
	CreatedAt   time.Time
	FinishedAt  *time.Time
}

// BulkItem は一件の結果。Error は失敗の種類（問題の type）。
type BulkItem struct {
	SubmissionID uuid.UUID `json:"submissionId"`
	OK           bool      `json:"ok"`
	Error        string    `json:"error,omitempty"`
}

// BulkResult は一括承認の結果（ジョブの結果にも残す）。
type BulkResult struct {
	JobID    uuid.UUID  `json:"jobId"`
	Approved int        `json:"approved"`
	Failed   int        `json:"failed"`
	Items    []BulkItem `json:"items"`
}

// IsStaff は人が年度の審査の担当かを返す（役割表に載っている人。部門の所属だけでは通さない。管理者は別に見る）。
func (s *Service) IsStaff(ctx context.Context, personID, fiscalYearID uuid.UUID) (bool, error) {
	return s.Board.IsStaff(ctx, personID, fiscalYearID)
}

// requireStaff は管理者かスタッフだけを通す。ほかは domain.ErrNotFound（存在を隠す。13-FR-03）。
func (s *Service) requireStaff(ctx context.Context, v Viewer, fiscalYearID uuid.UUID) error {
	if v.IsAdmin {
		return nil
	}
	ok, err := s.IsStaff(ctx, v.PersonID, fiscalYearID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}

// SubmissionMatrix は年度の提出状況の表を返す（13-FR-01・03・07）。スタッフと管理者だけ。
// 絞り込みの cellStatus は行を残すだけで、見出しの件数は残った行から数える。
func (s *Service) SubmissionMatrix(ctx context.Context, v Viewer, fiscalYearID uuid.UUID, f MatrixFilter) (Matrix, error) {
	if err := s.requireStaff(ctx, v, fiscalYearID); err != nil {
		return Matrix{}, err
	}
	cols, err := s.Board.MatrixColumns(ctx, fiscalYearID, f)
	if err != nil {
		return Matrix{}, err
	}
	matches, err := s.Board.ConditionMatches(ctx, fiscalYearID)
	if err != nil {
		return Matrix{}, err
	}
	parts, err := s.Board.MatrixParticipations(ctx, fiscalYearID, f)
	if err != nil {
		return Matrix{}, err
	}
	subs, err := s.Board.MatrixSubmissions(ctx, fiscalYearID)
	if err != nil {
		return Matrix{}, err
	}
	scope, err := s.Board.ReviewScope(ctx, fiscalYearID, v.PersonID)
	if err != nil {
		return Matrix{}, err
	}

	// 参加 × 要件ごとに提出をまとめる
	type key struct{ part, req uuid.UUID }
	matched := map[key]bool{}
	for _, m := range matches {
		matched[key{m.ParticipationID, m.RequirementID}] = true
	}
	byCell := map[key][]MatrixSubmission{}
	for _, sub := range subs {
		k := key{sub.ParticipationID, sub.RequirementID}
		byCell[k] = append(byCell[k], sub)
	}

	var out Matrix
	for _, p := range parts {
		row := MatrixRow{Participation: p, Cells: make([]MatrixCell, 0, len(cols))}
		for _, c := range cols {
			// 対象の条件があるときは、答えに合う参加だけが対象（合わなければ対象外）
			applies := !c.Conditioned || matched[key{p.ID, c.ID}]
			row.Cells = append(row.Cells, cellOf(v, c, p, byCell[key{p.ID, c.ID}], scope, applies))
		}
		if f.CellStatus != "" && !hasCellStatus(row.Cells, f.CellStatus) {
			continue
		}
		out.Rows = append(out.Rows, row)
	}
	out.Requirements = countColumns(cols, out.Rows)
	return out, nil
}

// cellOf は一つのセルを作る（対象外・未着手・提出の集計）。
func cellOf(v Viewer, c MatrixRequirement, p MatrixParticipation, subs []MatrixSubmission, scope ReviewScope, applies bool) MatrixCell {
	cell := MatrixCell{RequirementID: c.ID, Status: domain.CellNotApplicable}
	if !applies || !domain.ApplicableTo(c.TargetKinds, p.Kind) {
		return cell
	}
	statuses := make([]string, 0, len(subs))
	for _, sub := range subs {
		statuses = append(statuses, sub.Status)
		cell.ExtendedDueAt = sub.ExtendedDueAt
		if sub.Late {
			cell.Late = true
		}
		if scope.CanReview(p.ID, sub.Status, sub.StageRole) {
			cell.Reviewable = true
		}
	}
	cell.Status = domain.AggregateCellStatus(statuses)
	if len(subs) == 1 {
		id := subs[0].ID
		cell.SubmissionID = &id
		cell.Readable = readableBy(v, scope, subs[0], c.StageRoles)
	}
	return cell
}

func hasCellStatus(cells []MatrixCell, status string) bool {
	for _, c := range cells {
		if c.Status == status {
			return true
		}
	}
	return false
}

// countColumns は列ごとに承認と対象の数を、残った行から数える。
func countColumns(cols []MatrixRequirement, rows []MatrixRow) []MatrixRequirementCount {
	out := make([]MatrixRequirementCount, len(cols))
	for i, c := range cols {
		out[i].MatrixRequirement = c
		for _, r := range rows {
			switch cell := r.Cells[i]; cell.Status {
			case domain.CellNotApplicable:
			case domain.StatusApproved:
				out[i].Approved++
				out[i].Targets++
			default:
				out[i].Targets++
			}
		}
	}
	return out
}

// RequirementSubmissionsTable は要件の提出の表を返す（13-FR-10）。スタッフと管理者だけ。
func (s *Service) RequirementSubmissionsTable(ctx context.Context, v Viewer, requirementID uuid.UUID) ([]RequirementSubmissionRow, error) {
	rules, err := s.Store.Rules(ctx, requirementID)
	if err != nil {
		return nil, err
	}
	if err := s.requireStaff(ctx, v, rules.FiscalYearID); err != nil {
		return nil, err
	}
	rows, err := s.Board.RequirementSubmissions(ctx, requirementID)
	if err != nil {
		return nil, err
	}
	scope, err := s.Board.ReviewScope(ctx, rules.FiscalYearID, v.PersonID)
	if err != nil {
		return nil, err
	}
	stages, err := s.Store.Stages(ctx, requirementID)
	if err != nil {
		return nil, err
	}
	stageRoles := make([]string, 0, len(stages))
	for _, st := range stages {
		stageRoles = append(stageRoles, st.Role)
	}
	out := make([]RequirementSubmissionRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, RequirementSubmissionRow{RequirementSubmission: r,
			Reviewable: scope.CanReview(r.ParticipationID, r.Status, r.StageRole),
			Readable:   readableBy(v, scope, r.MatrixSubmission, stageRoles)})
	}
	return out, nil
}

// RequirementSubmissionRow は表の一行（審査できるかを付けたもの）。
type RequirementSubmissionRow struct {
	RequirementSubmission
	Reviewable bool
	Readable   bool
}

// BulkApprove は提出をまとめて承認する（13-FR-11〜14）。1件ずつ Decide で承認し、できないものは理由つきで残す。
// 同じ提出の重複は一度だけ扱う。ジョブを一つ作り、結果（件数と内訳）を残す。
func (s *Service) BulkApprove(ctx context.Context, v Viewer, ids []uuid.UUID, problemType func(error) string) (BulkResult, error) {
	seen := map[uuid.UUID]bool{}
	uniq := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 || len(uniq) > MaxBulkApprove {
		return BulkResult{}, ErrBulkSize
	}
	params, err := json.Marshal(map[string][]uuid.UUID{"submissionIds": uniq})
	if err != nil {
		return BulkResult{}, err
	}
	now := s.Now()
	job := BulkJob{ID: uuid.New(), Kind: BulkJobKindApprove, Params: params, RequestedBy: v.PersonID,
		State: "running", CreatedAt: now}
	if err := s.Board.CreateJob(ctx, job); err != nil {
		return BulkResult{}, err
	}
	res := BulkResult{JobID: job.ID, Items: make([]BulkItem, 0, len(uniq))}
	for _, id := range uniq {
		item := BulkItem{SubmissionID: id, OK: true}
		if err := s.approveOne(ctx, v, id); err != nil {
			item.OK = false
			item.Error = problemType(err)
			res.Failed++
		} else {
			res.Approved++
		}
		res.Items = append(res.Items, item)
	}
	result, err := json.Marshal(res)
	if err != nil {
		return BulkResult{}, err
	}
	job.State, job.Result, job.FinishedAt = "done", result, timePtr(s.Now())
	if err := s.Board.FinishJob(ctx, job); err != nil {
		return BulkResult{}, err
	}
	return res, nil
}

// approveOne は一件を承認する。年度のスタッフでなければ domain.ErrNotFound。担当でないなどは Decide が返す。
func (s *Service) approveOne(ctx context.Context, v Viewer, id uuid.UUID) error {
	sub, err := s.Store.Get(ctx, id)
	if err != nil {
		return err
	}
	rules, err := s.Store.Rules(ctx, sub.RequirementID)
	if err != nil {
		return err
	}
	if err := s.requireStaff(ctx, v, rules.FiscalYearID); err != nil {
		return err
	}
	// 提出のままの一件は、承認の前に審査を開く（開いたときに審査中になる。11-FR-30）
	if sub.Status == domain.StatusSubmitted {
		started, err := s.StartReview(ctx, v.PersonID, id, sub.Version)
		if err != nil {
			return err
		}
		sub = started
	}
	// 今の段に公開前の下書き（コメント）があれば、見ないまま公開することになるので止める
	if s.ReviewDrafts != nil {
		hasDraft, err := s.hasCommentDrafts(ctx, id, sub.CurrentStage)
		if err != nil {
			return err
		}
		if hasDraft {
			return domain.ErrReviewDraftsExist
		}
	}
	_, err = s.Decide(ctx, v.PersonID, id, sub.Version, domain.DecisionApprove, "")
	return err
}

// hasCommentDrafts は提出の最新の改訂の今の段に、コメントの下書きがあるかを返す。
func (s *Service) hasCommentDrafts(ctx context.Context, submissionID uuid.UUID, stageOrd int) (bool, error) {
	revs, err := s.Store.Revisions(ctx, submissionID)
	if err != nil || len(revs) == 0 {
		return false, err
	}
	var drafts []ReviewDraft
	err = tx.Bypass(ctx, func(ctx context.Context) (err error) {
		drafts, err = s.ReviewDrafts.Drafts(ctx, revs[len(revs)-1].ID, stageOrd)
		return err
	})
	if err != nil {
		return false, err
	}
	for _, d := range drafts {
		if d.Kind == DraftComment {
			return true, nil
		}
	}
	return false, nil
}

// BulkJobOf は一括操作のジョブを返す。依頼した人と管理者だけ。ほかは domain.ErrNotFound（13-FR-14）。
func (s *Service) BulkJobOf(ctx context.Context, v Viewer, id uuid.UUID) (BulkJob, error) {
	job, err := s.Board.Job(ctx, id)
	if err != nil {
		return BulkJob{}, err
	}
	if !v.IsAdmin && job.RequestedBy != v.PersonID {
		return BulkJob{}, domain.ErrNotFound
	}
	return job, nil
}

func timePtr(t time.Time) *time.Time { return &t }

// AssigneeOf は人が、要件の段のどれかの担当かを返す（参加の担当教員、または年度の役割表の役割）。
func (sc ReviewScope) AssigneeOf(participationID uuid.UUID, stageRoles []string) bool {
	for _, role := range stageRoles {
		if role == "supervising_teacher" {
			if sc.Teaching[participationID] {
				return true
			}
			continue
		}
		if sc.Roles[role] {
			return true
		}
	}
	return false
}
