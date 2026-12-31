// Package app は提出のユースケース（SPEC-11 11-FR-20〜26）。
package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// TopicStatusChanged は提出の状態が変わったときのイベントのトピック（11-FR-26）。
const TopicStatusChanged = "submission.status_changed"

// 提出前の確認のイベント（11-FR-81）。開始で対象者の受信箱に todo を作り、確認・中止・提出で完了にする。
const (
	// TopicConfirmStarted は確認が始まったとき（対象者の受信箱に todo を作る）
	TopicConfirmStarted = "submission.confirm_started"
	// TopicConfirmEnded は確認の記録が消えたとき、または一人が確認したとき（その人の todo、または全員分を完了にする）
	TopicConfirmEnded = "submission.confirm_ended"
)

// Submission は提出（参加 × 要件ごとに1つ）。
type Submission struct {
	ID              uuid.UUID
	ParticipationID uuid.UUID
	RequirementID   uuid.UUID
	RespondentID    *uuid.UUID // アンケートで回答者を構成員ごとにするとき
	Status          string
	Reason          string
	CurrentStage    int // 審査プロセスの順番。0 は段がまだないこと
	Late            bool
	Draft           json.RawMessage
	DraftFileIDs    []uuid.UUID
	Version         int // 下書きの版（11-FR-20）
	// FormVersionID は下書きが従う様式の版（11-FR-82）。古い行は要件の版で読む
	FormVersionID uuid.UUID
	// ConfirmStartedAt は確認中の開始時刻（確認中でなければ nil。11-FR-81）
	ConfirmStartedAt *time.Time
	ConfirmStartedBy *uuid.UUID
	// DraftUpdatedBy は下書きを最後に保存した人（11-FR-83）
	DraftUpdatedBy *uuid.UUID
	SubmittedAt    *time.Time
	DecidedAt      *time.Time
	StageStartedAt *time.Time      // 今の段が始まった時刻（11-FR-35）
	ReviewerDraft  json.RawMessage // 審査者だけが書く項目の下書き（11-FR-34）
	UpdatedAt      time.Time
}

// Revision は改訂（提出内容の一版。提出のたびに増え、変えない）。
type Revision struct {
	ID           uuid.UUID
	SubmissionID uuid.UUID
	Number       int
	Data         json.RawMessage
	FileIDs      []uuid.UUID
	SubmittedBy  uuid.UUID
	SubmittedAt  time.Time
	// FormVersionID は提出のときの様式の版（11-FR-82。改訂は変えない）
	FormVersionID uuid.UUID
}

// Rules は提出に効く要件の設定（様式の版の定義を含む）。
type Rules struct {
	RequirementID        uuid.UUID
	Published            bool
	Schema               json.RawMessage // 要件が固定した様式の版の定義（11-FR-04）
	UISchema             json.RawMessage // 同じ版の画面の定義（11-FR-02。PDF の並びに使う）
	DueAt                *time.Time
	LatePolicy           string
	ResubmitFromReturned bool   // 再提出を差し戻した段から始めるか（11-FR-24）
	FormKind             string // 様式の型（form・file・custom。11-FR-01）
	FiscalYearID         uuid.UUID
	TargetKinds          []string                    // 空なら対象は問わない
	TargetConditions     []docdomain.TargetCondition // 対象の条件（追加項目の答えで絞る。11-FR-10）
	RespondentScope      string                      // participation（既定）か member（11-FR-72）
	RespondentRoles      []string                    // 構成員ごとのときの対象の役割（空なら構成員全員。11-FR-72）
	SubmitterRoles       []string                    // 提出できる役割（11-FR-10）
	Name                 string                      // 要件の名前
	Required             bool                        // 出展に必要か（10-FR-31）
	FormVersionID        uuid.UUID
	ConfirmRoles         []string        // 提出前に確認する役割（空なら確認なし。11-FR-81）
	ConfirmPledges       []domain.Pledge // 確認する役割ごとの宣誓（11-FR-85）
}

// Confirmation は確認の記録の一件（確認した人の、確認した時刻と同意した文）。
type Confirmation struct {
	At      time.Time
	Pledges []string
}

// RevisionConfirmation は提出の前に確認した人の記録（改訂と一緒に残る。11-FR-85）。
type RevisionConfirmation struct {
	RevisionID  uuid.UUID
	PersonID    uuid.UUID
	Name        string // 表示名（読むときに入る）
	Roles       []string
	Pledges     []string
	ConfirmedAt time.Time
}

// ResponseFilter はアンケートの回答の絞り込み（11-FR-76）。
type ResponseFilter struct {
	ParticipationKind string // 参加の種類（exhibit・shop・stage）。空なら問わない
	Answered          *bool  // nil なら問わない。true は承認済み（回答済み）だけ、false はそれ以外
	OwnerDepartmentID string // 所管部門で絞る（参加の所管部門。空なら問わない。11-FR-76）
}

// Response は要件の提出の一つ（回答の一覧・集計の材料）。
type Response struct {
	Status            string
	SubmittedAt       *time.Time
	OrganizationName  string
	ParticipationName string
	ParticipationKind string
	RespondentName    string          // 回答者（構成員ごとのアンケートのとき）。見せるかは呼ぶ側で決める（11-FR-77）
	Data              json.RawMessage // 承認済みの最新の改訂の中身。ほかは nil
}

// Store は提出の保存先。
type Store interface {
	// InTx は fn を一つのトランザクションで行う（イベントの書き込みと同じ単位）
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// Create は未着手の提出を作る
	Create(ctx context.Context, s Submission) error
	// Get は提出を一つ返す。なければ domain.ErrNotFound
	Get(ctx context.Context, id uuid.UUID) (Submission, error)
	// Update は提出を書き換える。保存されている版が expectedVersion と違えば domain.ErrConflict
	Update(ctx context.Context, s Submission, expectedVersion int) error
	// AddRevision は改訂を一つ足す（書いたあとは変えない）
	AddRevision(ctx context.Context, r Revision) error
	// Revisions は提出の改訂を番号の順に返す
	Revisions(ctx context.Context, submissionID uuid.UUID) ([]Revision, error)
	// Rules は要件の設定と、固定された様式の版を返す。なければ domain.ErrNotFound
	Rules(ctx context.Context, requirementID uuid.UUID) (Rules, error)
	// ExtendedDue は参加に効いている延長の締切を返す。なければ nil（11-FR-87）
	ExtendedDue(ctx context.Context, requirementID, participationID uuid.UUID) (*time.Time, error)
	// DueExtensions は要件の締切の延長を、団体名の順に返す
	DueExtensions(ctx context.Context, requirementID uuid.UUID) ([]DueExtension, error)
	// RequirementParticipations は要件の提出がある参加（却下を除く）を返す
	RequirementParticipations(ctx context.Context, requirementID uuid.UUID) ([]uuid.UUID, error)
	// PutDueExtension は延長を書く（あれば置き換える）
	PutDueExtension(ctx context.Context, e DueExtension) error
	// DeleteDueExtension は延長を消す。なければ false
	DeleteDueExtension(ctx context.Context, requirementID, participationID uuid.UUID) (bool, error)
	// Stages は要件の審査プロセスを順番に返す（11-FR-11）
	Stages(ctx context.Context, requirementID uuid.UUID) ([]Stage, error)
	// AddReview は判断を一つ足す（書いたあとは変えない）
	AddReview(ctx context.Context, r Review) error
	// Approvers は改訂の段の承認者（重複あり）を返す
	Approvers(ctx context.Context, revisionID uuid.UUID, stageOrd int) ([]uuid.UUID, error)
	// Responses は要件の提出を、参加の種類・回答の有無で絞って返す（回答の一覧・集計の材料）。
	// Data は承認済みの最新の改訂の中身だけ。回答者の名前は RespondentName で返す（見せるかは呼ぶ側で決める）
	Responses(ctx context.Context, requirementID uuid.UUID, f ResponseFilter) ([]Response, error)
	// PendingRevoke は改訂の承認の取り消しの依頼（一人目。decision = revoke）を返す。なければ false（11-FR-25）
	PendingRevoke(ctx context.Context, revisionID uuid.UUID) (Review, bool, error)
	// ListByParticipation は参加の提出を要件・ID の順に返す
	ListByParticipation(ctx context.Context, participationID uuid.UUID) ([]Submission, error)
	// SubmissionOfRevision は改訂が属する提出の ID を返す。なければ domain.ErrNotFound
	SubmissionOfRevision(ctx context.Context, revisionID uuid.UUID) (uuid.UUID, error)
	// IsOwnerDeptOfRequirement は人が、要件の提出を持つ参加のどれかの所管部門のスタッフ（今の年度）かを返す（11-FR-76）
	IsOwnerDeptOfRequirement(ctx context.Context, requirementID, personID uuid.UUID) (bool, error)
	// SubmissionsWithFile はファイルを下書きか改訂に添付している提出の ID を返す（11-FR-53）
	SubmissionsWithFile(ctx context.Context, fileID uuid.UUID) ([]uuid.UUID, error)
	// SubmissionsOfFormVersion は、その版を固定した要件の提出の ID を返す（11-FR-06 の雛形の閲覧）
	SubmissionsOfFormVersion(ctx context.Context, formVersionID uuid.UUID) ([]uuid.UUID, error)
	// PendingRequired は参加の、まだ出展可を妨げる必要な要件の ID を返す（10-FR-31）
	PendingRequired(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error)
	// PublishedTargets は参加に効く公開済みの要件を返す（同じ年度で、対象の種類が空か参加と同じもの）。
	// 参加が却下されていれば空（11-FR-13）
	PublishedTargets(ctx context.Context, participationID uuid.UUID) ([]Target, error)
	// InsertIfAbsent は未着手の提出を作る。同じ参加・要件・回答者の提出があれば作らず false を返す（11-FR-13）
	InsertIfAbsent(ctx context.Context, s Submission) (bool, error)
	// ParticipationInfo は参加の表示に要る項目（団体名を含む）を返す。なければ domain.ErrNotFound
	ParticipationInfo(ctx context.Context, participationID uuid.UUID) (ParticipationInfo, error)
	// PersonNames は人の表示名を、人の ID ごとに返す（いない人は入らない）
	PersonNames(ctx context.Context, personIDs []uuid.UUID) (map[uuid.UUID]string, error)
	// ReviewRecords は提出の判断の履歴を、新しい順に返す（改訂の番号・段・審査者の名前つき）
	ReviewRecords(ctx context.Context, submissionID uuid.UUID) ([]ReviewRecord, error)
	// QueueRows は年度の、審査が要る提出の行を返す（今の段の役割と、人が担当か・承認済みか）
	QueueRows(ctx context.Context, fiscalYearID, personID uuid.UUID) ([]QueueRow, error)
	// LastTwoData は提出ごとの最後の二つの改訂の中身を、渡した提出の分をまとめて一回の問い合わせで返す（改訂が二つ揃った提出だけ）
	LastTwoData(ctx context.Context, submissionIDs []uuid.UUID) (map[uuid.UUID]RevisionPair, error)
	// DecidedSubmissions は人が判断（承認・差し戻し・却下）した提出の ID を、年度の中で返す（判断の履歴から）
	DecidedSubmissions(ctx context.Context, fiscalYearID, personID uuid.UUID) ([]uuid.UUID, error)
	// CurrentFiscalYear は今の年度の ID を返す。なければ ok が偽
	CurrentFiscalYear(ctx context.Context) (id uuid.UUID, ok bool, err error)
	// ReviewerInYear は人が年度の審査者か（役割表の担当、または参加の担当教員）
	ReviewerInYear(ctx context.Context, fiscalYearID, personID uuid.UUID) (bool, error)
	// TaskExists は審査の「やること」が、この改訂・段・人で作られているかを返す（11-FR-30）
	TaskExists(ctx context.Context, revisionID uuid.UUID, position int, personID uuid.UUID) (bool, error)
	// AddTask は審査の「やること」の対応表に一件足す
	AddTask(ctx context.Context, t ReviewTask) error
	// OpenTaskItems は未完了の「やること」の受信箱の項目の ID を返す（絞り込みは TaskFilter）
	OpenTaskItems(ctx context.Context, f TaskFilter) ([]uuid.UUID, error)
	// Holders は参加の、役割ごとの人（今の名簿）を返す。supervising_teacher は担当教員（11-FR-81）
	Holders(ctx context.Context, participationID uuid.UUID, roles []string) (map[string][]uuid.UUID, error)
	// ConfirmationsOf は提出の確認の記録（確認した人の時刻と同意した文）を返す
	ConfirmationsOf(ctx context.Context, submissionID uuid.UUID) (map[uuid.UUID]Confirmation, error)
	// AddConfirmation は確認の記録を一件書く。同じ人の記録があれば、同意した文と時刻を新しいものにする
	AddConfirmation(ctx context.Context, submissionID, personID uuid.UUID, at time.Time, pledges []string) error
	// AddRevisionConfirmations は改訂の確認の記録を書く（提出のとき。書いたあとは変えない）
	AddRevisionConfirmations(ctx context.Context, revisionID uuid.UUID, list []RevisionConfirmation) error
	// RevisionConfirmations は提出の改訂ごとの確認の記録を返す（名前は入らない）
	RevisionConfirmations(ctx context.Context, submissionID uuid.UUID) ([]RevisionConfirmation, error)
	// ClearConfirmations は提出の確認の記録を消す（中止・提出・状態の変化）
	ClearConfirmations(ctx context.Context, submissionID uuid.UUID) error
	// LockSubmission は提出を行ロック（FOR UPDATE）して返す。なければ domain.ErrNotFound
	LockSubmission(ctx context.Context, id uuid.UUID) (Submission, error)
	// ConfirmTaskExists は確認の「やること」が、この版・人で作られているかを返す
	ConfirmTaskExists(ctx context.Context, submissionID uuid.UUID, version int, personID uuid.UUID) (bool, error)
	// AddConfirmTask は確認の「やること」の対応表に一件足す
	AddConfirmTask(ctx context.Context, t ConfirmTask) error
	// OpenConfirmTaskItems は未完了の確認の「やること」の受信箱の項目の ID を返す（絞り込みは ConfirmTaskFilter）
	OpenConfirmTaskItems(ctx context.Context, f ConfirmTaskFilter) ([]uuid.UUID, error)
	// ShareRequirement は要件の行を共有ロックする（公開後の編集が終わるまで待つ。11-FR-82）
	ShareRequirement(ctx context.Context, requirementID uuid.UUID) error
	// FormDefinition は様式の版の定義と画面の定義を返す。なければ domain.ErrNotFound
	FormDefinition(ctx context.Context, versionID uuid.UUID) (schema, ui json.RawMessage, err error)
	// EarlierSchemas は、同じ様式の、この版より前の版の定義を返す
	EarlierSchemas(ctx context.Context, versionID uuid.UUID) ([]json.RawMessage, error)
	// PinFormVersion は、要件の提出と改訂のうち、様式の版を持たない行に版を入れる
	PinFormVersion(ctx context.Context, requirementID, versionID uuid.UUID) error
	// LockSubmissionsOf は要件の提出の全部を行ロックして、ID の順に返す
	LockSubmissionsOf(ctx context.Context, requirementID uuid.UUID) ([]Submission, error)
	// RepointDrafts は提出の様式の版だけを変える（下書きの版は上げない）
	RepointDrafts(ctx context.Context, ids []uuid.UUID, versionID uuid.UUID) error
	// LatestAnswers は要件の提出ごとの、最新の改訂の中身を返す
	LatestAnswers(ctx context.Context, requirementID uuid.UUID) ([]json.RawMessage, error)
	// RevisionRecipients は要件の対象者（参加の回答は提出できる役割の人、構成員ごとは回答者）を返す
	RevisionRecipients(ctx context.Context, requirementID uuid.UUID) ([]Recipient, error)
	// SubmissionRecipients は一つの提出を出せる人（回答者ごとなら本人）を返す
	SubmissionRecipients(ctx context.Context, submissionID uuid.UUID) ([]Recipient, error)
}

// Files は添付ファイルの持ち主と検査の状態を返す（SPEC-11 の files モジュールの port）。
// ファイルがなければエラーを返す。
type Files interface {
	FileStatus(ctx context.Context, id uuid.UUID) (ownerID uuid.UUID, status string, err error)
}

// StatusChanged は提出の状態が変わったときのイベントの中身（11-FR-26）。
type StatusChanged struct {
	SubmissionID    uuid.UUID `json:"submission_id"`
	ParticipationID uuid.UUID `json:"participation_id"`
	RequirementID   uuid.UUID `json:"requirement_id"`
	From            string    `json:"from"`
	To              string    `json:"to"`
	Late            bool      `json:"late"`
	Reason          string    `json:"reason"`
	At              time.Time `json:"at"`
}

// FieldError は項目ごとの検査の結果（11-FR-21）。Pointer は JSON Pointer。
type FieldError struct {
	Pointer string `json:"pointer"`
	Message string `json:"message"`
	Keyword string `json:"keyword"` // 外れた検査の名前（required・type・minLength など）
}

// ValidationError は提出内容が様式に合わないとき（11-FR-21）。項目ごとのエラーを持つ。
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string { return "submission: the draft does not match the form" }

// ErrDraftInvalid は下書きが JSON のオブジェクトでないとき。
var ErrDraftInvalid = errors.New("submission: the draft must be a JSON object")

// Service は提出のユースケース。
type Service struct {
	Store       Store
	Files       Files
	Events      outbox.Publisher
	Reviewers   Reviewers
	Assignments Assignments
	Comments    CommentStore
	// ReviewDrafts は審査の下書きの保存先（段の担当で共有する。11-FR-37）。nil なら下書きは使えない
	ReviewDrafts ReviewDraftStore
	// RoleStore は審査の担当の保存先（11-FR-11）
	RoleStore      ReviewerRoleStore
	Participations Participations
	// Members は人の所属の役割を返す（閲覧と提出の許可。11-FR-20・72）
	Members Members
	// Board は提出状況の表と一括操作の port（SPEC-13）
	Board Board
	// Ledger は台帳の値（x-prefill。11-FR-03）。nil なら台帳からは入れない
	Ledger Ledger
	// Due は審査プロセスの期限を、営業日と暦から求める（12-FR-21 と同じ決まり）。nil なら期限は出さない
	Due DueCalc
	// Inbox は受信箱の口（審査の「やること」）。nil なら「やること」は作らない
	Inbox Inbox
	// Exports は出力（13-FR-20・23・24）の保存先と材料
	Exports ExportStore
	// PDF は入力フォームの提出を PDF にする変換（13-FR-25）。nil なら PDF は作らず JSON を入れる
	PDF PDFMaker
	// Log は出力の失敗などを書く。nil なら既定のロガー
	Log *slog.Logger
	Now func() time.Time
}

// Create は参加と要件の組に、未着手の提出を作る。要件の公開のときに呼ぶ（11-FR-13）。
func (s *Service) Create(ctx context.Context, participationID, requirementID uuid.UUID, respondentID *uuid.UUID) (uuid.UUID, error) {
	sub := Submission{ID: uuid.New(), ParticipationID: participationID, RequirementID: requirementID, RespondentID: respondentID,
		Status: domain.StatusNotStarted, Draft: json.RawMessage(`{}`), Version: 1, UpdatedAt: s.Now()}
	if err := s.Store.Create(ctx, sub); err != nil {
		return uuid.Nil, err
	}
	return sub.ID, nil
}

// Get は提出を返す。
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Submission, error) {
	return s.Store.Get(ctx, id)
}

// Revisions は提出の改訂を番号の順に返す。
func (s *Service) Revisions(ctx context.Context, id uuid.UUID) ([]Revision, error) {
	return s.Store.Revisions(ctx, id)
}

// SaveDraft は下書きを自動保存する（11-FR-20）。expectedVersion は呼ぶ側が見た版（If-Match）。
// 版が違えば domain.ErrConflict と、今の提出を返す（呼ぶ側が差分を見せて選ばせる）。
// 承認済みや審査中の提出は変えられない（11-FR-25）。確認中は書けない（11-FR-81）。
func (s *Service) SaveDraft(ctx context.Context, actor, id uuid.UUID, expectedVersion int, draft json.RawMessage, fileIDs []uuid.UUID) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	rules, err := s.rulesFor(ctx, cur)
	if err != nil {
		return cur, err
	}
	if !domain.CanEdit(cur.Status) {
		stages, err := s.Store.Stages(ctx, cur.RequirementID)
		if err != nil {
			return cur, err
		}
		if !domain.CanReanswer(len(stages), cur.Status, rules.DueAt, s.Now()) {
			return cur, domain.ErrNotEditable
		}
	}
	if cur.ConfirmStartedAt != nil {
		return cur, domain.ErrConfirming
	}
	if cur.Version != expectedVersion {
		return cur, domain.ErrConflict
	}
	if err := checkObject(draft); err != nil {
		return cur, err
	}
	if cur.Status == domain.StatusNotStarted {
		// 下書きを始めるときは、台帳の値を入れる（11-FR-03）。項目は団体が直せる
		if draft, err = s.prefilledDraft(ctx, cur.ParticipationID, rules.Schema, draft); err != nil {
			return cur, err
		}
	}
	next := cur
	next.Draft, next.DraftFileIDs, next.UpdatedAt = draft, fileIDs, s.Now()
	if err := s.conformToCurrent(ctx, &next, rules); err != nil {
		return cur, err
	}
	if err := checkSubmitterDraft(rules.Schema, next.Draft); err != nil {
		return cur, err
	}
	if err := s.checkNewFiles(ctx, actor, cur.DraftFileIDs, next.DraftFileIDs); err != nil {
		return cur, err
	}
	next.DraftUpdatedBy = &actor
	from := cur.Status
	if from == domain.StatusNotStarted {
		next.Status = domain.StatusDraft
	}
	if err := s.commit(ctx, &next, from, expectedVersion, ""); err != nil {
		return cur, err
	}
	return next, nil
}

// submitCheck は提出と確認の開始に共通の検査の結果（11-FR-21・22・24・81）。
type submitCheck struct {
	rules   Rules
	stages  []Stage
	late    bool
	version int
}

// checkSubmittable は提出と同じ検査を行う: 編集できる状態、版、公開、様式、添付（clean）、締切。
// 提出（Submit）と確認の開始（StartConfirmation）で同じ応答になるように、ここにまとめる。
func (s *Service) checkSubmittable(ctx context.Context, cur Submission, expectedVersion int) (submitCheck, error) {
	rules, err := s.rulesFor(ctx, cur)
	if err != nil {
		return submitCheck{}, err
	}
	stages, err := s.Store.Stages(ctx, cur.RequirementID)
	if err != nil {
		return submitCheck{}, err
	}
	reanswer := domain.CanReanswer(len(stages), cur.Status, rules.DueAt, s.Now())
	if !reanswer {
		if err := domain.CheckSubmittable(cur.Status); err != nil {
			return submitCheck{}, err
		}
	}
	if cur.Version != expectedVersion {
		return submitCheck{}, domain.ErrConflict
	}
	if !rules.Published {
		return submitCheck{}, domain.ErrNotSubmittable
	}
	if err := validateDraft(rules.Schema, cur.Draft); err != nil {
		return submitCheck{}, err
	}
	for _, fid := range cur.DraftFileIDs {
		// 持ち主は下書きに足したときに確かめた（checkNewFiles）。ほかの構成員が足した添付もそのまま出せる
		_, status, err := s.Files.FileStatus(ctx, fid)
		if err != nil || status != "clean" {
			return submitCheck{}, domain.ErrAttachmentNotClean
		}
	}
	late, err := domain.CheckLate(rules.DueAt, s.Now(), rules.LatePolicy)
	if err != nil {
		return submitCheck{}, err
	}
	return submitCheck{rules: rules, stages: stages, late: late, version: expectedVersion}, nil
}

// Submit は下書きを提出する（11-FR-21・22・24）。改訂を一つ作り、審査は段から始める。
// 様式に合わない項目と、検査を通っていない添付は拒否する。確認の役割があれば、全員が確認してから（11-FR-81）。
func (s *Service) Submit(ctx context.Context, actor, id uuid.UUID, expectedVersion int) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	chk, err := s.checkSubmittable(ctx, cur, expectedVersion)
	if err != nil {
		return cur, err
	}
	rules, stages := chk.rules, chk.stages
	confirmers, recs, err := s.confirmState(ctx, cur, rules)
	if err != nil {
		return cur, err
	}
	if err := domain.RequireConfirmed(rules.ConfirmRoles, cur.ConfirmStartedAt != nil, confirmers, confirmedOf(confirmers, recs)); err != nil {
		return cur, err
	}
	now := s.Now()
	revs, err := s.Store.Revisions(ctx, id)
	if err != nil {
		return cur, err
	}
	if err := s.checkRemarks(ctx, revs); err != nil {
		return cur, err
	}
	next := cur
	from := cur.Status
	next.Status = domain.StatusSubmitted
	if domain.AnsweredOnSubmit(len(stages)) {
		next.Status, next.DecidedAt = domain.StatusApproved, &now
	}
	next.Late = chk.late
	next.CurrentStage = domain.StartStage(rules.ResubmitFromReturned, cur.CurrentStage)
	next.SubmittedAt, next.Reason, next.UpdatedAt = &now, "", now
	if next.Status != domain.StatusApproved {
		next.DecidedAt = nil
	}
	// 提出で確認は終わる（記録も消す）
	confirming := cur.ConfirmStartedAt != nil
	next.ConfirmStartedAt, next.ConfirmStartedBy = nil, nil
	next.FormVersionID = rules.FormVersionID
	rev := Revision{ID: uuid.New(), SubmissionID: id, Number: len(revs) + 1, Data: cur.Draft,
		FileIDs: cur.DraftFileIDs, SubmittedBy: actor, SubmittedAt: now, FormVersionID: rules.FormVersionID}
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.commit(ctx, &next, from, expectedVersion, "", &rev); err != nil {
			return err
		}
		if len(confirmers) > 0 {
			// 確認した人の記録を、提出した改訂と一緒に残す（記録は消す前に写す）
			list := make([]RevisionConfirmation, 0, len(confirmers))
			for _, c := range confirmers {
				list = append(list, RevisionConfirmation{RevisionID: rev.ID, PersonID: c.PersonID, Roles: c.Roles, Pledges: c.Pledges, ConfirmedAt: recs[c.PersonID].At})
			}
			if err := s.Store.AddRevisionConfirmations(ctx, rev.ID, list); err != nil {
				return err
			}
		}
		if confirming {
			if err := s.endConfirmation(ctx, id, uuid.Nil); err != nil {
				return err
			}
		}
		if next.Status != domain.StatusSubmitted {
			return nil
		}
		stage, ok := StageOf(stages, next.CurrentStage)
		if !ok {
			return nil
		}
		return s.publishStageStarted(ctx, next, rev.ID, stage, now, rules.Name)
	})
	if err != nil {
		return cur, err
	}
	return next, nil
}

// confirmState は確認の対象者（今の名簿と宣誓）と、確認の記録を返す。確認の役割がなければ空。
func (s *Service) confirmState(ctx context.Context, sub Submission, rules Rules) ([]domain.Confirmer, map[uuid.UUID]Confirmation, error) {
	if len(rules.ConfirmRoles) == 0 {
		return nil, nil, nil
	}
	holders, err := s.Store.Holders(ctx, sub.ParticipationID, rules.ConfirmRoles)
	if err != nil {
		return nil, nil, err
	}
	list, _ := domain.Confirmers(rules.ConfirmRoles, holders, rules.ConfirmPledges)
	recs, err := s.Store.ConfirmationsOf(ctx, sub.ID)
	if err != nil {
		return nil, nil, err
	}
	return list, recs, nil
}

// confirmedOf は対象者ごとに、確認が済んでいるかを返す（判断は domain.Confirmed）。
func confirmedOf(list []domain.Confirmer, recs map[uuid.UUID]Confirmation) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	for _, c := range list {
		r, ok := recs[c.PersonID]
		out[c.PersonID] = domain.Confirmed(c, r.Pledges, ok)
	}
	return out
}

// endConfirmation は確認の記録を消し、確認の「やること」を完了にする。person が Nil なら全員分。
// 同じトランザクションで呼ぶ（記録と受信箱を揃える）。
func (s *Service) endConfirmation(ctx context.Context, id, person uuid.UUID) error {
	if person == uuid.Nil {
		if err := s.Store.ClearConfirmations(ctx, id); err != nil {
			return err
		}
	}
	return s.Events.Publish(ctx, TopicConfirmEnded, id, ConfirmEnded{SubmissionID: id, PersonID: person})
}

// PendingRequired は参加の、まだ出展可を妨げる必要な要件の ID を返す（10-FR-31・11-FR-78）。
// 公開済み・必須・同じ年度・対象の種類が合う要件で、承認されていない（提出がないものを含む）ものを返す。
func (s *Service) PendingRequired(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error) {
	return s.Store.PendingRequired(ctx, participationID)
}

// Withdraw は審査が始まる前の提出を、下書きに戻す（11-FR-23）。
func (s *Service) Withdraw(ctx context.Context, id uuid.UUID, expectedVersion int) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	if err := domain.CheckWithdrawable(cur.Status); err != nil {
		return cur, err
	}
	if cur.Version != expectedVersion {
		return cur, domain.ErrConflict
	}
	next := cur
	next.Status, next.SubmittedAt, next.UpdatedAt = domain.StatusDraft, nil, s.Now()
	if err := s.commit(ctx, &next, cur.Status, expectedVersion, ""); err != nil {
		return cur, err
	}
	return next, nil
}

// RevokeApproval は承認済みの提出の承認を取り消し、差し戻しにする（11-FR-25）。
// 理由は必須、承認した二人は別々の人。
func (s *Service) RevokeApproval(ctx context.Context, id uuid.UUID, reason string, approverA, approverB uuid.UUID) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	if err := domain.CheckTransit(cur.Status, domain.StatusReturned); err != nil {
		return cur, err
	}
	a, b := "", ""
	if approverA != uuid.Nil {
		a = approverA.String()
	}
	if approverB != uuid.Nil {
		b = approverB.String()
	}
	if err := domain.CheckRevoke(reason, a, b); err != nil {
		return cur, err
	}
	next := cur
	next.Status, next.Reason, next.DecidedAt, next.UpdatedAt = domain.StatusReturned, reason, nil, s.Now()
	if err := s.commit(ctx, &next, cur.Status, cur.Version, reason); err != nil {
		return cur, err
	}
	return next, nil
}

// RequestRevokeApproval は承認済みの提出の承認を取り消す依頼をする（11-FR-25）。
// 取り消しには二人の別の管理者が要る。一人目は理由つきで依頼を残すだけ（提出は承認済みのまま。pending を返す）。
// 二人目の別の管理者が同じ依頼に承認すると、差し戻しになる（取り消した提出を返す。pending は nil）。
// 同じ人がもう一度依頼しても、二人目にはならない。
func (s *Service) RequestRevokeApproval(ctx context.Context, actor, id uuid.UUID, reason string) (Submission, *Review, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, nil, err
	}
	if err := domain.CheckTransit(cur.Status, domain.StatusReturned); err != nil {
		return cur, nil, err
	}
	revs, err := s.Store.Revisions(ctx, id)
	if err != nil {
		return cur, nil, err
	}
	if len(revs) == 0 {
		return cur, nil, domain.ErrInvalidTransition
	}
	latest := revs[len(revs)-1]
	prev, ok, err := s.Store.PendingRevoke(ctx, latest.ID)
	if err != nil {
		return cur, nil, err
	}
	if ok && prev.ReviewerID == actor {
		return cur, nil, domain.ErrRevokeApprovers
	}
	if ok {
		next, err := s.RevokeApproval(ctx, id, prev.Reason, prev.ReviewerID, actor)
		return next, nil, err
	}
	if err := domain.CheckRevokeReason(reason); err != nil {
		return cur, nil, err
	}
	req := Review{ID: uuid.New(), RevisionID: latest.ID, StageOrd: cur.CurrentStage, ReviewerID: actor,
		Decision: domain.DecisionRevoke, Reason: reason, At: s.Now()}
	if err := s.Store.AddReview(ctx, req); err != nil {
		return cur, nil, err
	}
	return cur, &req, nil
}

// commit は提出を書き、状態が変わったら同じトランザクションでイベントを書く（11-FR-26）。
// 改訂があれば一緒に書く。移り変わりが許されていなければ何も書かない。
func (s *Service) commit(ctx context.Context, next *Submission, from string, expectedVersion int, reason string, revs ...*Revision) error {
	if next.Status != from {
		if err := domain.CheckTransit(from, next.Status); err != nil {
			return err
		}
	}
	next.Version = expectedVersion + 1
	// 状態が変わると確認は続けられない（確認中の提出は、状態を変えずに確認を解除してから動く）
	endConfirm := next.Status != from && next.ConfirmStartedAt != nil
	if endConfirm {
		next.ConfirmStartedAt, next.ConfirmStartedBy = nil, nil
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.conformReopened(ctx, from, next); err != nil {
			return err
		}
		if err := s.Store.Update(ctx, *next, expectedVersion); err != nil {
			return err
		}
		for _, r := range revs {
			if err := s.Store.AddRevision(ctx, *r); err != nil {
				return err
			}
		}
		if endConfirm {
			if err := s.endConfirmation(ctx, next.ID, uuid.Nil); err != nil {
				return err
			}
		}
		if next.Status == from {
			return nil
		}
		return s.Events.Publish(ctx, TopicStatusChanged, next.ID, StatusChanged{
			SubmissionID: next.ID, ParticipationID: next.ParticipationID, RequirementID: next.RequirementID,
			From: from, To: next.Status, Late: next.Late, Reason: reason, At: next.UpdatedAt,
		})
	})
}

// checkObject は下書きが JSON のオブジェクトかを確かめる。
func checkObject(raw json.RawMessage) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return ErrDraftInvalid
	}
	return nil
}

// ErrAttachmentNotOwned は、下書きに新しく足した添付が本人の上げたものでないとき。
// 他人のファイルの ID を下書きに入れて、添付先の閲覧権限で読むことを防ぐ（11-FR-53）。
var ErrAttachmentNotOwned = errors.New("submission: attachments must be uploaded by yourself")

// checkNewFiles は、今の下書きになかった添付が actor の上げたものかを確かめる。
func (s *Service) checkNewFiles(ctx context.Context, actor uuid.UUID, prev, next []uuid.UUID) error {
	for _, fid := range next {
		if slices.Contains(prev, fid) {
			continue
		}
		if s.Files == nil {
			return ErrAttachmentNotOwned
		}
		owner, _, err := s.Files.FileStatus(ctx, fid)
		if err != nil || owner != actor {
			return ErrAttachmentNotOwned
		}
	}
	return nil
}

// checkRemarks は、直前の改訂に未解決の指摘が残っていないかを見る（再提出の規則。判定は domain.CheckRemarksResolved）。
func (s *Service) checkRemarks(ctx context.Context, revs []Revision) error {
	if len(revs) == 0 {
		return nil
	}
	cs, err := s.Comments.Comments(ctx, revs[len(revs)-1].ID)
	if err != nil {
		return err
	}
	open := 0
	for _, c := range cs {
		if c.ParentID == nil && c.ResolvedAt == nil {
			open++
		}
	}
	return domain.CheckRemarksResolved(open)
}
