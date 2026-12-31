package app

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// DueCalc は審査プロセスの期限を、開始の時刻と営業日の数から求める（12-FR-21。暦は通知と同じ）。
type DueCalc interface {
	StageDue(ctx context.Context, started time.Time, businessDays int) (time.Time, error)
}

// Inbox は受信箱の口（審査の「やること」を作り、完了にする。notify が実装し、組み立て役が繋ぐ）。
type Inbox interface {
	// AddTodo は人の受信箱にやることを一つ作る（ID は呼ぶ側が決める）
	AddTodo(ctx context.Context, it TodoItem) error
	// CompleteTodo はやることを完了にする
	CompleteTodo(ctx context.Context, id uuid.UUID) error
}

// TodoItem は受信箱に作るやること。
type TodoItem struct {
	ID       uuid.UUID
	PersonID uuid.UUID
	Title    string
	Body     string
	Link     string
	DueAt    *time.Time
	Source   string
}

// ParticipationInfo は参加の表示に要る項目（団体名つき）。
type ParticipationInfo struct {
	ID               uuid.UUID
	Name             string
	Kind             string
	Status           string
	OrganizationName string
	Location         string
	CustomerCode     string
}

// ReviewRecord は判断の履歴の一件（審査者の名前つき）。
type ReviewRecord struct {
	RevisionNumber int
	StagePosition  int
	ReviewerID     uuid.UUID
	ReviewerName   string
	Decision       string
	Reason         string
	// ReasonSegments は理由の部分ごとの書いた人（記録がなければ nil）。ReasonParts は名前つきの形（reviewContext が入れる）
	ReasonSegments []domain.Segment
	ReasonParts    []SegmentView
	ReviewerData   json.RawMessage
	At             time.Time
}

// QueueRow は審査が要る提出の一行（SQL で一度に読む材料）。
type QueueRow struct {
	ID                uuid.UUID
	RequirementID     uuid.UUID
	RequirementName   string
	ParticipationID   uuid.UUID
	ParticipationName string
	ParticipationKind string
	OrganizationName  string
	Status            string
	Late              bool
	SubmittedAt       *time.Time
	StageStartedAt    *time.Time
	CurrentStage      int // 段の順番（段がまだなければ 1）
	StageCount        int
	StageRole         string // 今の段の役割（段がなければ空）
	StageRoleName     string // 今の段の担当の名前
	DeadlineDays      int    // 今の段の期限（営業日）
	Assignee          bool   // 人が今の段の担当か
	ApprovedByMe      bool   // 人が今の改訂の今の段をもう承認したか
}

// ReviewItem は審査待ちの一行（11-FR-30）。
type ReviewItem struct {
	SubmissionID      uuid.UUID
	RequirementID     uuid.UUID
	RequirementName   string
	ParticipationID   uuid.UUID
	ParticipationName string
	ParticipationKind string
	OrganizationName  string
	Status            string
	Late              bool
	SubmittedAt       time.Time
	StagePosition     int
	StageCount        int
	StageRole         string
	StageRoleName     string
	StageDueAt        *time.Time
	// ChangedCount は再提出で変わった項目の数（直前の改訂と今の改訂の差分の件数。初めての提出は 0）
	ChangedCount int
}

// ReviewSummary は人の審査の概要（ナビのバッジと、審査の項目の出し分け）。
type ReviewSummary struct {
	FiscalYearID *uuid.UUID
	Reviewer     bool
	Staff        bool
	Pending      int
}

// ReviewStage は審査プロセス（画面に出す形）。
type ReviewStage struct {
	Position             int
	Role                 string
	RoleName             string
	PassRule             string
	DeadlineBusinessDays int
}

// ReviewContext は審査の画面の材料（審査者と管理者だけ）。
type ReviewContext struct {
	RevokeRequest   *Review // 承認の取り消しの依頼（二人目の承認を待っている。なければ nil。11-FR-25）
	SubmissionID    uuid.UUID
	Participation   ParticipationInfo
	RequirementID   uuid.UUID
	RequirementName string
	Stages          []ReviewStage
	CurrentStage    int
	StageDueAt      *time.Time
	CanReview       bool
	ApprovedByMe    bool
	// ChangedCount は再提出で変わった項目の数（直前の改訂と今の改訂の差分の件数）
	ChangedCount    int
	ReviewerData    json.RawMessage
	SubmittedByID   uuid.UUID
	SubmittedByName string
	Reviews         []ReviewRecord
}

// CommentView は見る人から見たコメント（11-FR-40・41）。
// AuthorSide は書いた人の側（団体の構成員か回答者なら submitter、ほかは reviewer）。
// AuthorName は見る人が管理者か審査の担当のとき、または同じ側の人のときだけ入る。
type CommentView struct {
	Comment
	AuthorSide string
	Mine       bool
	// Named は、見る人に書いた人（ID・名前）を見せてよいか（AuthorName と同じ条件）
	Named      bool
	AuthorName string
	// Segments は部分ごとの書いた人（審査者と管理者だけ。下書きから公開したものだけ入る）
	Segments []SegmentView
}

// 審査の側の印（コメントの AuthorSide）
const (
	SideSubmitter = "submitter"
	SideReviewer  = "reviewer"
)

// stageRoleSupervisingTeacher は担当教員の段の役割（参加ごとに決める）。
const stageRoleSupervisingTeacher = "supervising_teacher"

// ReviewQueue は人の審査待ちを返す（11-FR-30）。
// 自分が今の段の担当で、今の段をまだ承認していない提出。段の期限の早い順（期限なしは後）、提出の早い順。
func (s *Service) ReviewQueue(ctx context.Context, personID, fiscalYearID uuid.UUID) ([]ReviewItem, error) {
	var out []ReviewItem
	err := tx.Bypass(ctx, func(ctx context.Context) (err error) {
		out, err = s.reviewQueue(ctx, personID, fiscalYearID)
		return err
	})
	return out, err
}

// reviewQueue は審査待ちを、呼ぶ側の認可のあとで読む（SQL が担当の人だけに絞る）。
func (s *Service) reviewQueue(ctx context.Context, personID, fiscalYearID uuid.UUID) ([]ReviewItem, error) {
	rows, err := s.Store.QueueRows(ctx, fiscalYearID, personID)
	if err != nil {
		return nil, err
	}
	out := make([]ReviewItem, 0, len(rows))
	for _, r := range rows {
		if !r.Assignee || r.ApprovedByMe || r.SubmittedAt == nil {
			continue
		}
		it, err := s.queueItem(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b ReviewItem) int {
		switch {
		case a.StageDueAt == nil && b.StageDueAt != nil:
			return 1
		case a.StageDueAt != nil && b.StageDueAt == nil:
			return -1
		case a.StageDueAt != nil && b.StageDueAt != nil && !a.StageDueAt.Equal(*b.StageDueAt):
			return a.StageDueAt.Compare(*b.StageDueAt)
		}
		return a.SubmittedAt.Compare(b.SubmittedAt)
	})
	return s.withChanged(ctx, out)
}

// queueItem は一覧の行を審査待ちの一行にする（段の期限を含む）。
func (s *Service) queueItem(ctx context.Context, r QueueRow) (ReviewItem, error) {
	it := ReviewItem{SubmissionID: r.ID, RequirementID: r.RequirementID, RequirementName: r.RequirementName,
		ParticipationID: r.ParticipationID, ParticipationName: r.ParticipationName,
		ParticipationKind: r.ParticipationKind, OrganizationName: r.OrganizationName, Status: r.Status,
		Late: r.Late, StagePosition: r.CurrentStage, StageCount: r.StageCount,
		StageRole: r.StageRole, StageRoleName: r.StageRoleName}
	if r.SubmittedAt != nil {
		it.SubmittedAt = *r.SubmittedAt
	}
	if due, ok, err := s.stageDueOf(ctx, r.SubmittedAt, r.StageStartedAt, r.DeadlineDays, r.StageRole); err != nil {
		return ReviewItem{}, err
	} else if ok {
		it.StageDueAt = &due
	}
	return it, nil
}

// DecidedQueue は人が判断した提出を、状態（直し待ち・終わった）の一覧で返す（A の案: 過去の判断から引く）。
// 今の段の担当でない人には出さない（担当を外れた人に、過去の判断が見え続けないように）。権限は広げない。
func (s *Service) DecidedQueue(ctx context.Context, personID, fiscalYearID uuid.UUID) ([]ReviewItem, error) {
	var out []ReviewItem
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		ids, err := s.Store.DecidedSubmissions(ctx, fiscalYearID, personID)
		if err != nil {
			return err
		}
		decided := make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			decided[id] = true
		}
		rows, err := s.Store.QueueRows(ctx, fiscalYearID, personID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if !decided[r.ID] || !r.Assignee || r.SubmittedAt == nil {
				continue
			}
			if _, ok := domain.StateOf(r.Status); !ok {
				continue
			}
			it, err := s.queueItem(ctx, r)
			if err != nil {
				return err
			}
			out = append(out, it)
		}
		slices.SortStableFunc(out, func(a, b ReviewItem) int { return a.SubmittedAt.Compare(b.SubmittedAt) })
		out, err = s.withChanged(ctx, out)
		return err
	})
	return out, err
}

// stageDueOf は段の期限を求める。段の役割がなければ求めない。段が始まっていなければ提出の時刻から数える（11-FR-30）。
func (s *Service) stageDueOf(ctx context.Context, submittedAt, startedAt *time.Time, days int, role string) (time.Time, bool, error) {
	if role == "" || s.Due == nil || submittedAt == nil {
		return time.Time{}, false, nil
	}
	start := *submittedAt
	if startedAt != nil {
		start = *startedAt
	}
	due, err := s.Due.StageDue(ctx, start, days)
	return due, err == nil, err
}

// CurrentEdition は今の年度の ID を返す（なければ ok が偽）。
func (s *Service) CurrentEdition(ctx context.Context) (uuid.UUID, bool, error) {
	return s.Store.CurrentFiscalYear(ctx)
}

// ReviewSummaryOf は人の審査の概要を返す。今の年度がなければ全部偽・0。
func (s *Service) ReviewSummaryOf(ctx context.Context, v Viewer) (ReviewSummary, error) {
	fy, ok, err := s.Store.CurrentFiscalYear(ctx)
	if err != nil || !ok {
		return ReviewSummary{}, err
	}
	out := ReviewSummary{FiscalYearID: &fy}
	if out.Reviewer, err = s.Store.ReviewerInYear(ctx, fy, v.PersonID); err != nil {
		return ReviewSummary{}, err
	}
	out.Staff = v.IsAdmin
	if !out.Staff && s.Board != nil {
		if out.Staff, err = s.Board.IsStaff(ctx, v.PersonID, fy); err != nil {
			return ReviewSummary{}, err
		}
	}
	items, err := s.ReviewQueue(ctx, v.PersonID, fy)
	if err != nil {
		return ReviewSummary{}, err
	}
	out.Pending = len(items)
	return out, nil
}

// ReviewContextOf は審査の画面の材料を返す（submission:review。管理者か、その要件のどれかの段の担当だけ）。
// ほかの人には domain.ErrNotFound（存在を隠す）。
func (s *Service) ReviewContextOf(ctx context.Context, v Viewer, id uuid.UUID) (ReviewContext, error) {
	var out ReviewContext
	err := tx.Bypass(ctx, func(ctx context.Context) (err error) {
		out, err = s.reviewContext(ctx, v, id)
		return err
	})
	return out, err
}

// reviewContext は審査の材料を作る。読む先（担当・所属）は、ここで確かめた人の範囲に絞る。
func (s *Service) reviewContext(ctx context.Context, v Viewer, id uuid.UUID) (ReviewContext, error) {
	sub, err := s.Store.Get(ctx, id)
	if err != nil {
		return ReviewContext{}, err
	}
	rules, err := s.Store.Rules(ctx, sub.RequirementID)
	if err != nil {
		return ReviewContext{}, err
	}
	stages, err := s.Store.Stages(ctx, sub.RequirementID)
	if err != nil {
		return ReviewContext{}, err
	}
	cur := s.firstStage(sub, stages)
	assigned, atCurrent := false, false
	for _, st := range stages {
		assignees, err := s.Reviewers.Assignees(ctx, sub.ParticipationID, st.Role)
		if err != nil {
			return ReviewContext{}, err
		}
		if slices.Contains(assignees, v.PersonID) {
			assigned = true
			if st.Position == cur {
				atCurrent = true
			}
		}
	}
	if !v.IsAdmin && !assigned {
		return ReviewContext{}, domain.ErrNotFound
	}
	part, err := s.Store.ParticipationInfo(ctx, sub.ParticipationID)
	if err != nil {
		return ReviewContext{}, err
	}
	changed, err := s.ChangedSinceLast(ctx, sub.ID)
	if err != nil {
		return ReviewContext{}, err
	}
	out := ReviewContext{SubmissionID: sub.ID, RequirementID: sub.RequirementID, RequirementName: rules.Name,
		ChangedCount:  changed,
		Participation: part, ReviewerData: rawObjectOrEmpty(sub.ReviewerDraft)}
	for _, st := range stages {
		out.Stages = append(out.Stages, ReviewStage{Position: st.Position, Role: st.Role, RoleName: st.RoleName, PassRule: st.PassRule, DeadlineBusinessDays: st.DeadlineBusinessDays})
	}
	if stage, ok := StageOf(stages, cur); ok {
		out.CurrentStage = stage.Position
		started := sub.SubmittedAt
		if sub.StageStartedAt != nil {
			started = sub.StageStartedAt
		}
		if due, ok, err := s.stageDueOf(ctx, started, nil, stage.DeadlineBusinessDays, stage.Role); err != nil {
			return ReviewContext{}, err
		} else if ok {
			out.StageDueAt = &due
		}
	}
	out.CanReview = atCurrent && (sub.Status == domain.StatusSubmitted || sub.Status == domain.StatusReviewing)
	revs, err := s.Store.Revisions(ctx, sub.ID)
	if err != nil {
		return ReviewContext{}, err
	}
	if len(revs) > 0 {
		last := revs[len(revs)-1]
		approvers, err := s.Store.Approvers(ctx, last.ID, cur)
		if err != nil {
			return ReviewContext{}, err
		}
		out.ApprovedByMe = slices.Contains(approvers, v.PersonID)
		names, err := s.Store.PersonNames(ctx, []uuid.UUID{last.SubmittedBy})
		if err != nil {
			return ReviewContext{}, err
		}
		out.SubmittedByID, out.SubmittedByName = last.SubmittedBy, names[last.SubmittedBy]
	}
	if len(revs) > 0 {
		req, ok, err := s.Store.PendingRevoke(ctx, revs[len(revs)-1].ID)
		if err != nil {
			return ReviewContext{}, err
		}
		if ok {
			out.RevokeRequest = &req
		}
	}
	if out.Reviews, err = s.Store.ReviewRecords(ctx, sub.ID); err != nil {
		return ReviewContext{}, err
	}
	for i, r := range out.Reviews {
		if r.ReasonSegments != nil {
			out.Reviews[i].ReasonParts, err = s.segmentViews(ctx, v.PersonID, r.ReasonSegments)
			if err != nil {
				return ReviewContext{}, err
			}
		}
	}
	return out, nil
}

// segmentViews は部分ごとの書いた人を、見る人から見た形にする（名前は読む）。
func (s *Service) segmentViews(ctx context.Context, viewer uuid.UUID, segs []domain.Segment) ([]SegmentView, error) {
	ids := make([]uuid.UUID, 0, len(segs))
	for _, seg := range segs {
		ids = append(ids, seg.PersonID)
	}
	names, err := s.Store.PersonNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]SegmentView, 0, len(segs))
	for _, seg := range segs {
		out = append(out, SegmentView{PersonID: seg.PersonID, Name: names[seg.PersonID], Mine: seg.PersonID == viewer, Text: seg.Text})
	}
	return out, nil
}

// rawObjectOrEmpty は JSON のオブジェクトを返す。空や壊れていれば {}。
func rawObjectOrEmpty(raw json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &obj) != nil || obj == nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// CommentViewsOf は提出の最新の改訂のコメントを、見る人から見た形で作成順に返す（11-FR-40・41）。
// 名前は、見る人が管理者か審査の担当なら全員分、団体の人なら自分の側の人の分だけ。
func (s *Service) CommentViewsOf(ctx context.Context, v Viewer, sub Submission) ([]CommentView, error) {
	var out []CommentView
	err := tx.Bypass(ctx, func(ctx context.Context) (err error) {
		out, err = s.commentViews(ctx, v, sub)
		return err
	})
	return out, err
}

// commentViews は見る人から見たコメントを作る（所属の人の一覧は membership を読むので、RLS を迂回して読む）。
func (s *Service) commentViews(ctx context.Context, v Viewer, sub Submission) ([]CommentView, error) {
	revs, err := s.Store.Revisions(ctx, sub.ID)
	if err != nil || len(revs) == 0 {
		return []CommentView{}, err
	}
	return s.commentViewsOfRevision(ctx, v, sub, revs[len(revs)-1])
}

// PreviousCommentViewsOf は、ひとつ前の改訂のコメントを、見る人から見た形で作成順に返す。
// 再提出の審査で、前回の指摘が直ったかを出すため。見られるのは、今の提出を読める人だけ（同じ規則）。
func (s *Service) PreviousCommentViewsOf(ctx context.Context, v Viewer, sub Submission) ([]CommentView, error) {
	var out []CommentView
	err := tx.Bypass(ctx, func(ctx context.Context) (err error) {
		revs, err := s.Store.Revisions(ctx, sub.ID)
		if err != nil || len(revs) < 2 {
			out = []CommentView{}
			return err
		}
		out, err = s.commentViewsOfRevision(ctx, v, sub, revs[len(revs)-2])
		return err
	})
	return out, err
}

// commentViewsOfRevision は、指定した改訂のコメントを見る人から見た形にする。
func (s *Service) commentViewsOfRevision(ctx context.Context, v Viewer, sub Submission, rev Revision) ([]CommentView, error) {
	cs, err := s.CommentsOf(ctx, rev.ID)
	if err != nil {
		return nil, err
	}
	members, err := s.Participations.MemberPersons(ctx, sub.ParticipationID, nil)
	if err != nil {
		return nil, err
	}
	if sub.RespondentID != nil {
		members = append(members, *sub.RespondentID)
	}
	stages, err := s.Store.Stages(ctx, sub.RequirementID)
	if err != nil {
		return nil, err
	}
	reviewerView := v.IsAdmin
	for _, st := range stages {
		assignees, err := s.Reviewers.Assignees(ctx, sub.ParticipationID, st.Role)
		if err != nil {
			return nil, err
		}
		reviewerView = reviewerView || slices.Contains(assignees, v.PersonID)
	}
	submitterView := slices.Contains(members, v.PersonID)
	ids := make([]uuid.UUID, 0, len(cs))
	for _, c := range cs {
		ids = append(ids, c.AuthorID)
	}
	names, err := s.Store.PersonNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]CommentView, 0, len(cs))
	for _, c := range cs {
		// 段の番号が残っているコメントは、書いた人が構成員でも審査の側（決まり6）
		side := SideReviewer
		if c.StageOrd == nil && slices.Contains(members, c.AuthorID) {
			side = SideSubmitter
		}
		view := CommentView{Comment: c, AuthorSide: side, Mine: c.AuthorID == v.PersonID}
		if reviewerView || (submitterView && side == SideSubmitter) {
			view.Named = true
			view.AuthorName = names[c.AuthorID]
		}
		if reviewerView && c.Segments != nil {
			if view.Segments, err = s.segmentViews(ctx, v.PersonID, c.Segments); err != nil {
				return nil, err
			}
		}
		out = append(out, view)
	}
	return out, nil
}

// readableBy は、人がその提出を Access で読めるかを、一覧の材料だけで返す（行ごとの問い合わせを増やさない）。
// roles は要件の段の役割。sc は人の審査の材料（同じ年度）。Access と同じ決まりにそろえる。
func readableBy(v Viewer, sc ReviewScope, sub MatrixSubmission, roles []string) bool {
	if v.IsAdmin {
		return true
	}
	if sub.RespondentID != nil && *sub.RespondentID == v.PersonID {
		return true
	}
	if sub.RespondentID == nil && sc.Member[sub.ParticipationID] {
		return true
	}
	return sc.AssigneeOf(sub.ParticipationID, roles)
}
