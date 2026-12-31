package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// memStore は Store の記憶実装（版の比較を含む）。
type memStore struct {
	recipients []Recipient
	answered   []json.RawMessage
	subs       map[uuid.UUID]Submission
	revs       map[uuid.UUID][]Revision
	rules      Rules
	stages     []Stage
	reviews    []Review
	inTxCalls  int
	tasks      []ReviewTask
	ownerDept  map[uuid.UUID]bool // 所管部門のスタッフの人（IsOwnerDeptOfRequirement 用）
	// holders は参加の役割ごとの人（確認の対象者用）。confirms は提出ごとの確認の記録
	holders      map[string][]uuid.UUID
	confirms     map[uuid.UUID]map[uuid.UUID]Confirmation
	revConfirms  []RevisionConfirmation
	confirmTasks []ConfirmTask
	earlier      []json.RawMessage          // 前の版の様式（公開後の編集）
	extended     map[uuid.UUID]DueExtension // 参加ごとの締切の延長
}

func (m *memStore) Holders(_ context.Context, _ uuid.UUID, roles []string) (map[string][]uuid.UUID, error) {
	out := map[string][]uuid.UUID{}
	for _, r := range roles {
		if p := m.holders[r]; len(p) > 0 {
			out[r] = p
		}
	}
	return out, nil
}

func (m *memStore) ConfirmationsOf(_ context.Context, id uuid.UUID) (map[uuid.UUID]Confirmation, error) {
	out := map[uuid.UUID]Confirmation{}
	for p, c := range m.confirms[id] {
		out[p] = c
	}
	return out, nil
}

// AddConfirmation は記録を書く。同じ人の記録は、同意した文と時刻を新しいものにする（本番と同じ）。
func (m *memStore) AddConfirmation(_ context.Context, id, person uuid.UUID, at time.Time, pledges []string) error {
	if m.confirms == nil {
		m.confirms = map[uuid.UUID]map[uuid.UUID]Confirmation{}
	}
	if m.confirms[id] == nil {
		m.confirms[id] = map[uuid.UUID]Confirmation{}
	}
	m.confirms[id][person] = Confirmation{At: at, Pledges: pledges}
	return nil
}

func (m *memStore) AddRevisionConfirmations(_ context.Context, revID uuid.UUID, list []RevisionConfirmation) error {
	for _, c := range list {
		c.RevisionID = revID
		m.revConfirms = append(m.revConfirms, c)
	}
	return nil
}

func (m *memStore) RevisionConfirmations(_ context.Context, id uuid.UUID) ([]RevisionConfirmation, error) {
	var out []RevisionConfirmation
	for _, c := range m.revConfirms {
		for _, r := range m.revs[id] {
			if r.ID == c.RevisionID {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

func (m *memStore) ClearConfirmations(_ context.Context, id uuid.UUID) error {
	delete(m.confirms, id)
	return nil
}

func (m *memStore) LockSubmission(ctx context.Context, id uuid.UUID) (Submission, error) {
	return m.Get(ctx, id)
}

func (m *memStore) ConfirmTaskExists(_ context.Context, id uuid.UUID, version int, person uuid.UUID) (bool, error) {
	for _, t := range m.confirmTasks {
		if t.SubmissionID == id && t.Version == version && t.PersonID == person {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) AddConfirmTask(_ context.Context, t ConfirmTask) error {
	m.confirmTasks = append(m.confirmTasks, t)
	return nil
}

func (m *memStore) OpenConfirmTaskItems(_ context.Context, _ ConfirmTaskFilter) ([]uuid.UUID, error) {
	return nil, nil
}

func (m *memStore) IsOwnerDeptOfRequirement(_ context.Context, _, person uuid.UUID) (bool, error) {
	return m.ownerDept[person], nil
}

func (m *memStore) Stages(_ context.Context, _ uuid.UUID) ([]Stage, error) { return m.stages, nil }
func (m *memStore) AddReview(_ context.Context, r Review) error {
	m.reviews = append(m.reviews, r)
	return nil
}
func (m *memStore) Approvers(_ context.Context, revID uuid.UUID, stageOrd int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, r := range m.reviews {
		if r.RevisionID == revID && r.StageOrd == stageOrd && r.Decision == domain.DecisionApprove {
			out = append(out, r.ReviewerID)
		}
	}
	return out, nil
}

func newMemStore(r Rules) *memStore {
	return &memStore{subs: map[uuid.UUID]Submission{}, revs: map[uuid.UUID][]Revision{}, rules: r}
}

func (m *memStore) InTx(ctx context.Context, fn func(context.Context) error) error {
	m.inTxCalls++
	return fn(ctx)
}
func (m *memStore) Create(_ context.Context, s Submission) error { m.subs[s.ID] = s; return nil }
func (m *memStore) Get(_ context.Context, id uuid.UUID) (Submission, error) {
	s, ok := m.subs[id]
	if !ok {
		return Submission{}, domain.ErrNotFound
	}
	return s, nil
}
func (m *memStore) Update(_ context.Context, s Submission, expected int) error {
	if cur, ok := m.subs[s.ID]; !ok || cur.Version != expected {
		return domain.ErrConflict
	}
	m.subs[s.ID] = s
	return nil
}
func (m *memStore) AddRevision(_ context.Context, r Revision) error {
	m.revs[r.SubmissionID] = append(m.revs[r.SubmissionID], r)
	return nil
}
func (m *memStore) Revisions(_ context.Context, id uuid.UUID) ([]Revision, error) {
	return m.revs[id], nil
}
func (m *memStore) Rules(_ context.Context, _ uuid.UUID) (Rules, error) { return m.rules, nil }

func (m *memStore) ExtendedDue(_ context.Context, _, participationID uuid.UUID) (*time.Time, error) {
	if e, ok := m.extended[participationID]; ok && m.rules.DueAt != nil && e.DueAt.After(*m.rules.DueAt) {
		return &e.DueAt, nil
	}
	return nil, nil
}

func (m *memStore) DueExtensions(context.Context, uuid.UUID) ([]DueExtension, error) {
	out := []DueExtension{}
	for _, e := range m.extended {
		out = append(out, e)
	}
	return out, nil
}

func (m *memStore) RequirementParticipations(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for _, s := range m.subs {
		out = append(out, s.ParticipationID)
	}
	return out, nil
}

func (m *memStore) PutDueExtension(_ context.Context, e DueExtension) error {
	if m.extended == nil {
		m.extended = map[uuid.UUID]DueExtension{}
	}
	m.extended[e.ParticipationID] = e
	return nil
}

func (m *memStore) DeleteDueExtension(_ context.Context, _, participationID uuid.UUID) (bool, error) {
	_, ok := m.extended[participationID]
	delete(m.extended, participationID)
	return ok, nil
}

func (m *memStore) Responses(_ context.Context, _ uuid.UUID, _ ResponseFilter) ([]Response, error) {
	out := make([]Response, 0, len(m.answered))
	for _, d := range m.answered {
		out = append(out, Response{Status: domain.StatusApproved, Data: d})
	}
	return out, nil
}

func (m *memStore) PendingRevoke(_ context.Context, revID uuid.UUID) (Review, bool, error) {
	for i := len(m.reviews) - 1; i >= 0; i-- {
		if r := m.reviews[i]; r.RevisionID == revID && r.Decision == domain.DecisionRevoke {
			return r, true, nil
		}
	}
	return Review{}, false, nil
}

func (m *memStore) ListByParticipation(_ context.Context, part uuid.UUID) ([]Submission, error) {
	var out []Submission
	for _, s := range m.subs {
		if s.ParticipationID == part {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memStore) SubmissionOfRevision(_ context.Context, rev uuid.UUID) (uuid.UUID, error) {
	for sub, revs := range m.revs {
		for _, r := range revs {
			if r.ID == rev {
				return sub, nil
			}
		}
	}
	return uuid.Nil, domain.ErrNotFound
}

// memFiles は添付の持ち主と状態を持つ。
type memFiles map[uuid.UUID]struct {
	owner  uuid.UUID
	status string
}

func (m memFiles) FileStatus(_ context.Context, id uuid.UUID) (uuid.UUID, string, error) {
	f, ok := m[id]
	if !ok {
		return uuid.Nil, "", errors.New("not found")
	}
	return f.owner, f.status, nil
}

// recorder は outbox.Publisher の記録実装。
type recorder struct{ events []StatusChanged }

func (r *recorder) Publish(_ context.Context, topic string, _ uuid.UUID, payload any) error {
	if topic == TopicStageStarted || topic == TopicStageEnded || topic == TopicConfirmStarted || topic == TopicConfirmEnded || topic == TopicRequirementOpened {
		return nil
	}
	if topic != TopicStatusChanged {
		return errors.New("unexpected topic " + topic)
	}
	b, _ := json.Marshal(payload)
	var ev StatusChanged
	if err := json.Unmarshal(b, &ev); err != nil {
		return err
	}
	r.events = append(r.events, ev)
	return nil
}

const schemaJSON = `{"type":"object","required":["name"],"properties":{"name":{"type":"string"},"count":{"type":"integer"}}}`

type fixture struct {
	svc   *Service
	store *memStore
	rec   *recorder
	now   time.Time
	actor uuid.UUID
	files memFiles
	sub   uuid.UUID
}

func setup(t *testing.T, rules Rules) *fixture {
	t.Helper()
	f := &fixture{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), actor: uuid.New(), files: memFiles{}}
	f.store = newMemStore(rules)
	f.rec = &recorder{}
	f.svc = &Service{Store: f.store, Files: f.files, Events: f.rec, Comments: &memComments{}, Now: func() time.Time { return f.now }}
	id, err := f.svc.Create(context.Background(), uuid.New(), rules.RequirementID, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.sub = id
	return f
}

func baseRules() Rules {
	return Rules{RequirementID: uuid.New(), Published: true, Schema: json.RawMessage(schemaJSON), LatePolicy: domain.LatePolicyReject}
}

func TestSaveDraftAndConflict(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	s, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil)
	if err != nil || s.Status != domain.StatusDraft || s.Version != 2 {
		t.Fatalf("下書きの保存: %+v %v", s, err)
	}
	if len(f.rec.events) != 1 || f.rec.events[0].From != domain.StatusNotStarted || f.rec.events[0].To != domain.StatusDraft {
		t.Fatalf("未着手から下書きへのイベント: %+v", f.rec.events)
	}
	// 古い版で保存すると衝突し、今の提出を返す（11-FR-20）
	cur, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"別"}`), nil)
	if !errors.Is(err, domain.ErrConflict) || cur.Version != 2 {
		t.Fatalf("衝突を検出しなかった: %+v %v", cur, err)
	}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 2, json.RawMessage(`[1]`), nil); !errors.Is(err, ErrDraftInvalid) {
		t.Fatalf("オブジェクトでない下書きを通した: %v", err)
	}
	if len(f.rec.events) != 1 {
		t.Fatalf("下書きの保存で余分なイベント: %+v", f.rec.events)
	}
}

func TestSubmitValidatesSchemaAndAttachments(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"count":"x"}`), nil); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.Submit(ctx, f.actor, f.sub, 2)
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) == 0 {
		t.Fatalf("様式に合わないのを通した: %v", err)
	}
	pointers := map[string]bool{}
	for _, fe := range ve.Fields {
		pointers[fe.Pointer] = true
	}
	if !pointers["/count"] {
		t.Fatalf("項目の場所が出ていない: %+v", ve.Fields)
	}

	// 検査を通っていない添付は提出できない（11-FR-21・53）
	fid := uuid.New()
	f.files[fid] = struct {
		owner  uuid.UUID
		status string
	}{f.actor, "scanning"}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 2, json.RawMessage(`{"name":"模擬店"}`), []uuid.UUID{fid}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, 3); !errors.Is(err, domain.ErrAttachmentNotClean) {
		t.Fatalf("検査中の添付を通した: %v", err)
	}
}

func TestSubmitLateWithdrawAndResubmit(t *testing.T) {
	ctx := context.Background()
	due := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	rules := baseRules()
	rules.DueAt = &due
	f := setup(t, rules)
	f.store.stages = []Stage{{Position: 1, Role: "department_staff", PassRule: "one"}}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil); err != nil {
		t.Fatal(err)
	}
	// 締切後・受け付けない設定
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, 2); !errors.Is(err, domain.ErrLate) {
		t.Fatalf("締切後を受け付けた: %v", err)
	}
	f.store.rules.LatePolicy = domain.LatePolicyAcceptLate
	s, err := f.svc.Submit(ctx, f.actor, f.sub, 2)
	if err != nil || s.Status != domain.StatusSubmitted || !s.Late || s.CurrentStage != 1 {
		t.Fatalf("遅延の受け付け: %+v %v", s, err)
	}
	revs, _ := f.svc.Revisions(ctx, f.sub)
	if len(revs) != 1 || revs[0].Number != 1 {
		t.Fatalf("改訂: %+v", revs)
	}

	// 審査が始まる前なら取り下げられる（11-FR-23）
	s, err = f.svc.Withdraw(ctx, f.sub, s.Version)
	if err != nil || s.Status != domain.StatusDraft {
		t.Fatalf("取り下げ: %+v %v", s, err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, s.Version); err != nil {
		t.Fatalf("取り下げたあとの提出: %v", err)
	}
	// 審査中の取り下げは拒否
	f.store.subs[f.sub] = func() Submission { x := f.store.subs[f.sub]; x.Status = domain.StatusReviewing; return x }()
	cur := f.store.subs[f.sub]
	if _, err := f.svc.Withdraw(ctx, f.sub, cur.Version); !errors.Is(err, domain.ErrWithdrawNotAllowed) {
		t.Fatalf("審査中に取り下げた: %v", err)
	}
	// 差し戻し → 再提出は新しい改訂を作り、設定に従って段から始める（11-FR-24）
	cur.Status, cur.CurrentStage = domain.StatusReturned, 3
	f.store.subs[f.sub] = cur
	f.store.rules.ResubmitFromReturned = true
	s, err = f.svc.Submit(ctx, f.actor, f.sub, cur.Version)
	if err != nil || s.Status != domain.StatusSubmitted || s.CurrentStage != 3 {
		t.Fatalf("再提出: %+v %v", s, err)
	}
	revs, _ = f.svc.Revisions(ctx, f.sub)
	if len(revs) != 3 || revs[2].Number != 3 {
		t.Fatalf("再提出の改訂: %+v", revs)
	}
}

func TestApprovedIsLockedAndRevokeNeedsTwoApprovers(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	f.store.stages = []Stage{{Position: 1, Role: "department_staff", PassRule: "one"}}
	cur := f.store.subs[f.sub]
	cur.Status, cur.Version = domain.StatusApproved, 5
	f.store.subs[f.sub] = cur
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 5, json.RawMessage(`{"name":"x"}`), nil); !errors.Is(err, domain.ErrNotEditable) {
		t.Fatalf("承認済みを変えられた: %v", err)
	}
	a, b := uuid.New(), uuid.New()
	if _, err := f.svc.RevokeApproval(ctx, f.sub, "誤り", a, a); !errors.Is(err, domain.ErrRevokeApprovers) {
		t.Fatalf("同じ人の二者承認を通した: %v", err)
	}
	s, err := f.svc.RevokeApproval(ctx, f.sub, "金額の誤り", a, b)
	if err != nil || s.Status != domain.StatusReturned || s.Reason != "金額の誤り" {
		t.Fatalf("承認の取り消し: %+v %v", s, err)
	}
	last := f.rec.events[len(f.rec.events)-1]
	if last.From != domain.StatusApproved || last.To != domain.StatusReturned || last.Reason != "金額の誤り" {
		t.Fatalf("取り消しのイベント: %+v", last)
	}
}

// 審査者だけが書ける項目は、提出者の下書きには書けない（11-FR-03）
func TestSubmitterCannotWriteReviewerOnlyField(t *testing.T) {
	ctx := context.Background()
	rules := baseRules()
	rules.Schema = json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"score":{"type":"number","x-editableBy":"reviewer"}}}`)
	f := setup(t, rules)
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店","score":5}`), nil); err != ErrReviewerOnlyField {
		t.Fatalf("審査者だけの項目を書けた: %v", err)
	}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil); err != nil {
		t.Fatalf("審査者だけの項目がなければ保存できるはず: %v", err)
	}
}

// PendingRequired は記憶実装では空を返す（参加の必須の要件の検査は pg の試験で確かめる）。
func (m *memStore) PendingRequired(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

// SubmissionsOfFormVersion は記憶実装では、すべての提出を返す（記憶実装は要件を一つしか持たない）。
func (m *memStore) SubmissionsOfFormVersion(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	out := []uuid.UUID{}
	for id := range m.subs {
		out = append(out, id)
	}
	return out, nil
}

// SubmissionsWithFile は下書きか改訂に添付している提出を返す（記憶実装）。
func (m *memStore) SubmissionsWithFile(_ context.Context, fileID uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for id, s := range m.subs {
		if slices.Contains(s.DraftFileIDs, fileID) {
			out = append(out, id)
			continue
		}
		for _, r := range m.revs[id] {
			if slices.Contains(r.FileIDs, fileID) {
				out = append(out, id)
				break
			}
		}
	}
	return out, nil
}

// 下書きに新しく足す添付は本人の上げたものだけ。ほかの人が先に足した添付は、別の人が保存・提出してもよい（11-FR-53）。
func TestSaveDraftChecksNewAttachmentOwner(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	other := uuid.New()
	theirs, mine := uuid.New(), uuid.New()
	f.files[theirs] = struct {
		owner  uuid.UUID
		status string
	}{other, "clean"}
	f.files[mine] = struct {
		owner  uuid.UUID
		status string
	}{f.actor, "clean"}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), []uuid.UUID{theirs}); !errors.Is(err, ErrAttachmentNotOwned) {
		t.Fatalf("他人の添付を足せた: %v", err)
	}
	if _, err := f.svc.SaveDraft(ctx, other, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), []uuid.UUID{theirs}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 2, json.RawMessage(`{"name":"模擬店"}`), []uuid.UUID{theirs, mine}); err != nil {
		t.Fatalf("前からある添付を残して保存できない: %v", err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, 3); err != nil {
		t.Fatalf("ほかの構成員の添付を含む提出: %v", err)
	}
}

// PublishedTargets と InsertIfAbsent は記憶実装では空・素通しにする（同期の試験は pg の試験で確かめる）。
func (m *memStore) PublishedTargets(_ context.Context, _ uuid.UUID) ([]Target, error) {
	return nil, nil
}

func (m *memStore) InsertIfAbsent(_ context.Context, s Submission) (bool, error) {
	m.subs[s.ID] = s
	return true, nil
}

// 審査の材料の記憶実装（テストの既定。値の中身は各テストが決める）。
func (m *memStore) ParticipationInfo(_ context.Context, id uuid.UUID) (ParticipationInfo, error) {
	return ParticipationInfo{ID: id, Name: "企画", Kind: "shop", Status: "approved", OrganizationName: "団体"}, nil
}
func (m *memStore) PersonNames(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		out[id] = "人"
	}
	return out, nil
}
func (m *memStore) ReviewRecords(context.Context, uuid.UUID) ([]ReviewRecord, error) { return nil, nil }
func (m *memStore) QueueRows(context.Context, uuid.UUID, uuid.UUID) ([]QueueRow, error) {
	return nil, nil
}
func (m *memStore) LastTwoData(context.Context, []uuid.UUID) (map[uuid.UUID]RevisionPair, error) {
	return nil, nil
}
func (m *memStore) DecidedSubmissions(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}
func (m *memStore) CurrentFiscalYear(context.Context) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}
func (m *memStore) ReviewerInYear(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}
func (m *memStore) TaskExists(_ context.Context, rev uuid.UUID, pos int, person uuid.UUID) (bool, error) {
	for _, t := range m.tasks {
		if t.RevisionID == rev && t.Position == pos && t.PersonID == person {
			return true, nil
		}
	}
	return false, nil
}
func (m *memStore) AddTask(_ context.Context, t ReviewTask) error {
	m.tasks = append(m.tasks, t)
	return nil
}
func (m *memStore) OpenTaskItems(context.Context, TaskFilter) ([]uuid.UUID, error) { return nil, nil }

// 公開後の編集（11-FR-82）の口。様式の版が一つだけの試験では、何もしない。
func (m *memStore) ShareRequirement(context.Context, uuid.UUID) error { return nil }
func (m *memStore) FormDefinition(context.Context, uuid.UUID) (json.RawMessage, json.RawMessage, error) {
	return m.rules.Schema, m.rules.UISchema, nil
}
func (m *memStore) EarlierSchemas(context.Context, uuid.UUID) ([]json.RawMessage, error) {
	return m.earlier, nil
}
func (m *memStore) PinFormVersion(context.Context, uuid.UUID, uuid.UUID) error { return nil }
func (m *memStore) LockSubmissionsOf(_ context.Context, req uuid.UUID) ([]Submission, error) {
	var out []Submission
	for _, s := range m.subs {
		if s.RequirementID == req {
			out = append(out, s)
		}
	}
	return out, nil
}
func (m *memStore) RepointDrafts(context.Context, []uuid.UUID, uuid.UUID) error { return nil }
func (m *memStore) LatestAnswers(context.Context, uuid.UUID) ([]json.RawMessage, error) {
	return nil, nil
}
func (m *memStore) SubmissionRecipients(context.Context, uuid.UUID) ([]Recipient, error) {
	return m.recipients, nil
}

func (m *memStore) RevisionRecipients(context.Context, uuid.UUID) ([]Recipient, error) {
	return m.recipients, nil
}
