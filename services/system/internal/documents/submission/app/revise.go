package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// TopicFormRevised は公開後の編集を対象者に知らせるとき（11-FR-82。知らせないを選んだら出さない）
const TopicFormRevised = "requirement.revised"

// FormRevised は公開後の編集の通知のイベントの中身。
type FormRevised struct {
	RequirementID uuid.UUID `json:"requirementId"`
	Name          string    `json:"name"`
	Message       string    `json:"message"`
}

// TopicRequirementOpened は、要件を公開して対象の参加に提出を作ったとき（11-FR-86。対象者への通知の元）
const TopicRequirementOpened = "requirement.opened"

// RequirementOpened は公開の通知のイベントの中身。
type RequirementOpened struct {
	RequirementID uuid.UUID  `json:"requirementId"`
	Name          string     `json:"name"`
	DueAt         *time.Time `json:"dueAt,omitempty"`
}

// Recipient は通知を受ける人と、開く先の参加。
type Recipient struct {
	PersonID        uuid.UUID
	ParticipationID uuid.UUID
}

// RevisionInput は公開後の編集を、提出に反映するための入力。
type RevisionInput struct {
	RequirementID                uuid.UUID
	OldVersionID, NewVersionID   uuid.UUID
	OldSchema, NewSchema         json.RawMessage
	SchemaChanged                bool
	Removed                      []docdomain.ItemRef
	ConfirmRolesChanged, Widened bool // Widened は対象の種類を足したとき
	Notify                       bool
	Name, Message                string
	DryRun                       bool
}

// RemovedImpact は消した項目に、値がある回答（最新の改訂）と下書きの数。
type RemovedImpact struct {
	docdomain.ItemRef
	Answers int
	Drafts  int
}

// RevisionImpact は公開後の編集の影響。
type RevisionImpact struct {
	Removed       []RemovedImpact
	ChangedDrafts int // 値が消える下書きの数
}

// ApplyRevision は公開後の編集を提出に反映する（11-FR-82）。要件の行をロックしたトランザクションの中で呼ぶ。
// 編集できる提出の下書きを新しい様式に合わせ、確認中なら解除する。改訂と、審査中などの提出には触らない。
func (s *Service) ApplyRevision(ctx context.Context, in RevisionInput) (RevisionImpact, error) {
	if err := compiles(in.NewSchema); err != nil {
		return RevisionImpact{}, err
	}
	stages, err := s.Store.Stages(ctx, in.RequirementID)
	if err != nil {
		return RevisionImpact{}, err
	}
	if !in.DryRun {
		// 版を持たない行（更新の途中の古い Pod が書いたもの）は、差し替える前の版で提出されたもの
		if err := s.Store.PinFormVersion(ctx, in.RequirementID, in.OldVersionID); err != nil {
			return RevisionImpact{}, err
		}
	}
	subs, err := s.Store.LockSubmissionsOf(ctx, in.RequirementID)
	if err != nil {
		return RevisionImpact{}, err
	}
	out := RevisionImpact{Removed: []RemovedImpact{}}
	for _, r := range in.Removed {
		out.Removed = append(out.Removed, RemovedImpact{ItemRef: r})
	}
	if len(in.Removed) > 0 {
		answers, err := s.Store.LatestAnswers(ctx, in.RequirementID)
		if err != nil {
			return RevisionImpact{}, err
		}
		for _, raw := range answers {
			countValues(raw, out.Removed, func(r *RemovedImpact) { r.Answers++ })
		}
	}
	var same []uuid.UUID
	for _, cur := range subs {
		answered := len(stages) == 0 && cur.Status == domain.StatusApproved
		if !domain.CanEdit(cur.Status) && !answered {
			continue
		}
		next := cur
		changed, err := conform(&next, in.OldSchema, in.NewSchema)
		if err != nil {
			return RevisionImpact{}, err
		}
		if !answered { // 回答済みの下書きは回答の写しなので、回答のほうで数える
			countValues(cur.Draft, out.Removed, func(r *RemovedImpact) { r.Drafts++ })
			if changed {
				out.ChangedDrafts++
			}
		}
		if in.DryRun {
			continue
		}
		stop := cur.ConfirmStartedAt != nil && (in.SchemaChanged || in.ConfirmRolesChanged)
		if !in.SchemaChanged && !stop {
			// 画面の並びや設定だけの変更では、書いている人の保存や確認を止めない（下書きの版を上げない）
			same = append(same, cur.ID)
			continue
		}
		next.FormVersionID = in.NewVersionID
		if stop {
			next.ConfirmStartedAt, next.ConfirmStartedBy = nil, nil
		}
		if err := s.commit(ctx, &next, cur.Status, cur.Version, ""); err != nil {
			return RevisionImpact{}, err
		}
		if stop {
			if err := s.endConfirmation(ctx, cur.ID, uuid.Nil); err != nil {
				return RevisionImpact{}, err
			}
		}
	}
	if in.DryRun {
		return out, nil
	}
	if len(same) > 0 && in.NewVersionID != in.OldVersionID {
		if err := s.Store.RepointDrafts(ctx, same, in.NewVersionID); err != nil {
			return RevisionImpact{}, err
		}
	}
	if in.Widened {
		if err := s.openMissing(ctx, in.RequirementID); err != nil {
			return RevisionImpact{}, err
		}
	}
	if in.Notify {
		if err := s.Events.Publish(ctx, TopicFormRevised, in.RequirementID,
			FormRevised{RequirementID: in.RequirementID, Name: in.Name, Message: in.Message}); err != nil {
			return RevisionImpact{}, err
		}
	}
	return out, nil
}

// openMissing は、対象に入った参加（まだ提出のないもの）に未着手の提出を作る。
func (s *Service) openMissing(ctx context.Context, requirementID uuid.UUID) error {
	rules, err := s.Store.Rules(ctx, requirementID)
	if err != nil {
		return err
	}
	parts, err := s.Participations.ParticipationsFor(ctx, rules.FiscalYearID, rules.TargetKinds, rules.TargetConditions)
	if err != nil {
		return err
	}
	for _, pid := range parts {
		respondents := []*uuid.UUID{nil}
		if rules.RespondentScope == "member" {
			people, err := s.Participations.MemberPersons(ctx, pid, rules.RespondentRoles)
			if err != nil {
				return err
			}
			respondents = respondents[:0]
			for i := range people {
				respondents = append(respondents, &people[i])
			}
		}
		for _, r := range respondents {
			if _, err := s.insertIfAbsent(ctx, pid, requirementID, r); err != nil {
				return err
			}
		}
	}
	return nil
}

// compiles は様式が JSON Schema として読めるかを確かめる。読めない様式を公開すると、だれも提出できなくなる。
func compiles(schema json.RawMessage) error {
	err := validateDraft(schema, json.RawMessage(`{}`))
	var ve *ValidationError
	if err == nil || errors.As(err, &ve) {
		return nil
	}
	return errors.Join(docdomain.ErrSchemaInvalid, err)
}

func countValues(raw json.RawMessage, removed []RemovedImpact, hit func(*RemovedImpact)) {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	for i := range removed {
		if docdomain.HasValue(m, removed[i].Key) {
			hit(&removed[i])
		}
	}
}

// conform は下書きを、様式 old から next に合わせる。値と一緒に消えた添付は、添付の一覧からも外す。
func conform(sub *Submission, old, next json.RawMessage) (bool, error) {
	if len(sub.Draft) == 0 {
		return false, nil
	}
	draft, changed, err := docdomain.ConformDraft(old, next, sub.Draft)
	if err != nil || !changed {
		return false, err
	}
	before, after := string(sub.Draft), string(draft)
	kept := make([]uuid.UUID, 0, len(sub.DraftFileIDs))
	for _, id := range sub.DraftFileIDs {
		if strings.Contains(before, id.String()) && !strings.Contains(after, id.String()) {
			continue
		}
		kept = append(kept, id)
	}
	sub.Draft, sub.DraftFileIDs = draft, kept
	return true, nil
}

// conformToCurrent は下書きを、要件の今の様式に合わせる。昔の版で消した項目を、古い画面が送り返しても残さない。
func (s *Service) conformToCurrent(ctx context.Context, sub *Submission, rules Rules) error {
	earlier, err := s.Store.EarlierSchemas(ctx, rules.FormVersionID)
	if err != nil {
		return err
	}
	for _, old := range earlier {
		if _, err := conform(sub, old, rules.Schema); err != nil {
			return err
		}
	}
	sub.FormVersionID = rules.FormVersionID
	return nil
}

// conformReopened は、審査から編集できる状態に戻る提出（取り下げ・差し戻し・承認の取り消し）を、今の様式に合わせる。
// 要件の行を共有ロックしてから読むので、同時に進む公開後の編集とは、どちらが先でも今の様式に揃う。
func (s *Service) conformReopened(ctx context.Context, from string, next *Submission) error {
	if domain.CanEdit(from) || !domain.CanEdit(next.Status) {
		return nil
	}
	if err := s.Store.ShareRequirement(ctx, next.RequirementID); err != nil {
		return err
	}
	rules, err := s.Store.Rules(ctx, next.RequirementID)
	if err != nil || rules.FormVersionID == next.FormVersionID {
		return err
	}
	return s.conformToCurrent(ctx, next, rules)
}

// FormNotices はフォームの公開・公開後の編集・審査の結果を、団体の受信箱に知らせる（11-FR-82・86）。
type FormNotices struct {
	Store Store
	Inbox NoticeBox
}

// NoticeBox は受信箱にお知らせを入れる口。
type NoticeBox interface {
	AddNotice(ctx context.Context, it TodoItem) error
}

// Revised は対象者に、人ごとに一件のお知らせを入れる（配信は一度きりなので、二重には入らない）。
func (n *FormNotices) Revised(ctx context.Context, ev FormRevised) error {
	return n.notifyAll(ctx, ev.RequirementID, inboxTitle("フォーム更新: ", ev.Name), ev.Message)
}

// Opened は公開したフォームを、対象者に知らせる（11-FR-86）。締切があれば本文に入れる。
func (n *FormNotices) Opened(ctx context.Context, ev RequirementOpened) error {
	body := ""
	if ev.DueAt != nil {
		body = dueBody(*ev.DueAt)
	}
	return n.notifyAll(ctx, ev.RequirementID, inboxTitle("新しいフォーム: ", ev.Name), body)
}

// DueChanged は一つの参加の締切の変更を、その参加の対象者に知らせる（11-FR-87）。延ばした理由は入れない。
func (n *FormNotices) DueChanged(ctx context.Context, ev DueChanged) error {
	return tx.Bypass(ctx, func(ctx context.Context) error {
		rules, err := n.Store.Rules(ctx, ev.RequirementID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil // 消したフォーム
		}
		if err != nil {
			return err
		}
		list, err := n.Store.RevisionRecipients(ctx, ev.RequirementID)
		if err != nil {
			return err
		}
		list = slices.DeleteFunc(list, func(r Recipient) bool { return r.ParticipationID != ev.ParticipationID })
		return n.add(ctx, list, ev.RequirementID, inboxTitle("締切の変更: ", rules.Name), dueBody(ev.DueAt))
	})
}

func dueBody(at time.Time) string {
	return "締切: " + at.In(jst).Format("2006年1月2日 15時04分")
}

// notifyAll は要件の対象者に、人ごとに一件のお知らせを入れる。
func (n *FormNotices) notifyAll(ctx context.Context, requirementID uuid.UUID, title, body string) error {
	return tx.Bypass(ctx, func(ctx context.Context) error {
		list, err := n.Store.RevisionRecipients(ctx, requirementID)
		if err != nil {
			return err
		}
		return n.add(ctx, list, requirementID, title, body)
	})
}

// StatusChanged は審査の結果（差し戻し・承認・却下・承認の取り消し）を、その提出を出せる人に知らせる（11-FR-86）。
// 本人たちの操作（提出・取り下げ・審査のない回答）は知らせない。理由は個人の情報を含みうるので、本文に入れず画面で見せる（12-FR-12）。
func (n *FormNotices) StatusChanged(ctx context.Context, ev StatusChanged) error {
	prefix, ok := resultPrefix(ev.From, ev.To)
	if !ok {
		return nil
	}
	return tx.Bypass(ctx, func(ctx context.Context) error {
		rules, err := n.Store.Rules(ctx, ev.RequirementID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil // 消したフォーム
		}
		if err != nil {
			return err
		}
		part, err := n.Store.ParticipationInfo(ctx, ev.ParticipationID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil // 消した参加
		}
		if err != nil {
			return err
		}
		list, err := n.Store.SubmissionRecipients(ctx, ev.SubmissionID)
		if err != nil {
			return err
		}
		return n.add(ctx, list, ev.RequirementID, inboxTitle(prefix, rules.Name), part.OrganizationName+"・"+part.Name)
	})
}

// resultPrefix は審査の結果の見出し。知らせない移り変わりなら false。
func resultPrefix(from, to string) (string, bool) {
	switch {
	case to == domain.StatusReturned && from == domain.StatusApproved:
		return "承認の取り消し: ", true
	case to == domain.StatusReturned:
		return "差し戻し: ", true
	case to == domain.StatusRejected:
		return "却下: ", true
	case to == domain.StatusApproved && (from == domain.StatusSubmitted || from == domain.StatusReviewing):
		return "承認: ", true
	}
	return "", false
}

// add は人ごとに一件のお知らせを入れる。同じ人が複数の参加にいるときは、最初の参加へのリンクにする。
func (n *FormNotices) add(ctx context.Context, list []Recipient, requirementID uuid.UUID, title, body string) error {
	seen := map[uuid.UUID]bool{}
	for _, r := range list {
		if seen[r.PersonID] {
			continue
		}
		seen[r.PersonID] = true
		if err := n.Inbox.AddNotice(ctx, TodoItem{ID: uuid.New(), PersonID: r.PersonID, Title: title, Body: body, Source: "documents",
			Link: "/orgs/" + r.ParticipationID.String() + "/submissions/" + requirementID.String()}); err != nil {
			return err
		}
	}
	return nil
}

// inboxTitle は受信箱の見出しを作る。長い名前は、見出しの上限（200字）に収まるように切る。
func inboxTitle(prefix, name string) string {
	r := []rune(prefix + name)
	if len(r) > 200 {
		return string(r[:199]) + "…"
	}
	return string(r)
}
