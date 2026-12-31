package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 提出前の確認（SPEC-11 11-FR-81）。確認中は下書きを書けない。確認の記録は版を変えない。

// ConfirmStarted は確認が始まったイベントの中身（対象者の受信箱の todo に使う）。
type ConfirmStarted struct {
	SubmissionID      uuid.UUID `json:"submissionId"`
	Version           int       `json:"version"`
	ParticipationID   uuid.UUID `json:"participationId"`
	RequirementID     uuid.UUID `json:"requirementId"`
	RequirementName   string    `json:"requirementName"`
	OrganizationName  string    `json:"organizationName"`
	ParticipationName string    `json:"participationName"`
	StartedAt         time.Time `json:"startedAt"`
}

// ConfirmEnded は確認の todo を完了にするイベントの中身。PersonID が Nil なら全員分。
type ConfirmEnded struct {
	SubmissionID uuid.UUID `json:"submissionId"`
	PersonID     uuid.UUID `json:"personId"`
}

// ConfirmTask は確認の「やること」の対応表の一行（提出・版・人で一つ）。
type ConfirmTask struct {
	SubmissionID uuid.UUID
	Version      int
	PersonID     uuid.UUID
	ItemID       uuid.UUID
	At           time.Time
}

// ConfirmTaskFilter は未完了の確認の「やること」の絞り込み。nil の項目は絞らない。
type ConfirmTaskFilter struct {
	SubmissionID *uuid.UUID
	PersonID     *uuid.UUID
}

// ConfirmerView は確認の対象者の一人（画面に出す形）。Pledges は、この人が確認するときに同意する文。
type ConfirmerView struct {
	PersonID    uuid.UUID
	Name        string
	Roles       []string
	Pledges     []string
	ConfirmedAt *time.Time
}

// ConfirmationView は提出の確認の状態（GET /submissions/{id}/confirmation）。
type ConfirmationView struct {
	Confirming    bool
	Version       int
	StartedAt     *time.Time
	StartedByName string
	Confirmers    []ConfirmerView
	MissingRoles  []string
	CanConfirm    bool
	Complete      bool
}

// StartConfirmation は確認を始める（11-FR-81）。書ける人だけ。提出と同じ検査を先に通し、
// 確認の役割に人が一人もいなければ domain.ErrConfirmerMissing。版を一つ上げ、対象者に todo を作るイベントを同じ変更で書く。
func (s *Service) StartConfirmation(ctx context.Context, v Viewer, id uuid.UUID, expectedVersion int) (Submission, error) {
	cur, err := s.EditableSubmission(ctx, v, id)
	if err != nil {
		return Submission{}, err
	}
	chk, err := s.checkSubmittable(ctx, cur, expectedVersion)
	if err != nil {
		return cur, err
	}
	rules := chk.rules
	if len(rules.ConfirmRoles) == 0 {
		return cur, domain.ErrNoConfirmation
	}
	if cur.ConfirmStartedAt != nil {
		return cur, domain.ErrConfirming
	}
	holders, err := s.Store.Holders(ctx, cur.ParticipationID, rules.ConfirmRoles)
	if err != nil {
		return cur, err
	}
	if _, missing := domain.Confirmers(rules.ConfirmRoles, holders, rules.ConfirmPledges); len(missing) > 0 {
		return cur, domain.ErrConfirmerMissing
	}
	part, err := s.Store.ParticipationInfo(ctx, cur.ParticipationID)
	if err != nil {
		return cur, err
	}
	now := s.Now()
	next := cur
	next.ConfirmStartedAt, next.ConfirmStartedBy, next.UpdatedAt = &now, &v.PersonID, now
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.commit(ctx, &next, cur.Status, expectedVersion, ""); err != nil {
			return err
		}
		return s.Events.Publish(ctx, TopicConfirmStarted, id, ConfirmStarted{SubmissionID: id, Version: next.Version,
			ParticipationID: cur.ParticipationID, RequirementID: cur.RequirementID, RequirementName: rules.Name,
			OrganizationName: part.OrganizationName, ParticipationName: part.Name, StartedAt: now})
	})
	if err != nil {
		return cur, err
	}
	return next, nil
}

// CancelConfirmation は確認を中止する（書ける人だけ）。確認の記録を消し、確認中を解除する。版は一つ上がる。
func (s *Service) CancelConfirmation(ctx context.Context, v Viewer, id uuid.UUID, expectedVersion int) (Submission, error) {
	cur, err := s.EditableSubmission(ctx, v, id)
	if err != nil {
		return Submission{}, err
	}
	if cur.ConfirmStartedAt == nil {
		return cur, domain.ErrNotConfirming
	}
	if cur.Version != expectedVersion {
		return cur, domain.ErrConflict
	}
	next := cur
	next.ConfirmStartedAt, next.ConfirmStartedBy, next.UpdatedAt = nil, nil, s.Now()
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.commit(ctx, &next, cur.Status, expectedVersion, ""); err != nil {
			return err
		}
		return s.endConfirmation(ctx, id, uuid.Nil)
	})
	if err != nil {
		return cur, err
	}
	return next, nil
}

// Confirm は対象者本人が確認したことを記録する（11-FR-81）。対象者でなければ ErrConfirmNotAllowed。
// agreed は同意した宣誓の文。今の自分の宣誓をすべて含まなければ domain.ErrPledgesRequired（11-FR-85）。
// 行を固定してから版と確認中を見る。確認が済んでいる人の二度目は、時刻を変えずに成功。版は変えない。
func (s *Service) Confirm(ctx context.Context, v Viewer, id uuid.UUID, expectedVersion int, agreed []string) (ConfirmationView, error) {
	if _, err := s.ReadableSubmission(ctx, v, id); err != nil {
		return ConfirmationView{}, err
	}
	err := s.Store.InTx(ctx, func(ctx context.Context) error {
		locked, err := s.Store.LockSubmission(ctx, id)
		if err != nil {
			return err
		}
		if locked.Version != expectedVersion {
			return domain.ErrConflict
		}
		if locked.ConfirmStartedAt == nil {
			return domain.ErrNotConfirming
		}
		rules, err := s.Store.Rules(ctx, locked.RequirementID)
		if err != nil {
			return err
		}
		confirmers, recs, err := s.confirmState(ctx, locked, rules)
		if err != nil {
			return err
		}
		c, ok := confirmerOf(confirmers, v.PersonID)
		if !ok {
			return domain.ErrConfirmNotAllowed
		}
		if confirmedOf(confirmers, recs)[v.PersonID] {
			return nil // 確認が済んでいる。時刻と記録は変えない
		}
		if err := domain.RequireAgreed(c, agreed); err != nil {
			return err
		}
		// 記録には今の宣誓（求められている文）だけを残す。送られた余計な文は残さない
		if err := s.Store.AddConfirmation(ctx, id, v.PersonID, s.Now(), c.Pledges); err != nil {
			return err
		}
		return s.Events.Publish(ctx, TopicConfirmEnded, id, ConfirmEnded{SubmissionID: id, PersonID: v.PersonID})
	})
	if err != nil {
		return ConfirmationView{}, err
	}
	return s.ConfirmationOf(ctx, v, id)
}

// ConfirmationOf は提出の確認の状態を返す。読める人だけ（確認の対象者は読める。書けるようにはならない）。
func (s *Service) ConfirmationOf(ctx context.Context, v Viewer, id uuid.UUID) (ConfirmationView, error) {
	sub, err := s.ReadableSubmission(ctx, v, id)
	if err != nil {
		return ConfirmationView{}, err
	}
	rules, err := s.Store.Rules(ctx, sub.RequirementID)
	if err != nil {
		return ConfirmationView{}, err
	}
	out := ConfirmationView{Confirming: sub.ConfirmStartedAt != nil, Version: sub.Version, StartedAt: sub.ConfirmStartedAt}
	if len(rules.ConfirmRoles) == 0 {
		return out, nil
	}
	holders, err := s.Store.Holders(ctx, sub.ParticipationID, rules.ConfirmRoles)
	if err != nil {
		return ConfirmationView{}, err
	}
	list, missing := domain.Confirmers(rules.ConfirmRoles, holders, rules.ConfirmPledges)
	recs, err := s.Store.ConfirmationsOf(ctx, sub.ID)
	if err != nil {
		return ConfirmationView{}, err
	}
	ids := []uuid.UUID{}
	for _, c := range list {
		ids = append(ids, c.PersonID)
	}
	if sub.ConfirmStartedBy != nil {
		ids = append(ids, *sub.ConfirmStartedBy)
	}
	names, err := s.Store.PersonNames(ctx, ids)
	if err != nil {
		return ConfirmationView{}, err
	}
	confirmed := confirmedOf(list, recs)
	for _, c := range list {
		view := ConfirmerView{PersonID: c.PersonID, Name: names[c.PersonID], Roles: c.Roles, Pledges: c.Pledges}
		if confirmed[c.PersonID] {
			t := recs[c.PersonID].At
			view.ConfirmedAt = &t
		}
		out.Confirmers = append(out.Confirmers, view)
	}
	if out.Confirmers == nil {
		out.Confirmers = []ConfirmerView{}
	}
	out.MissingRoles = missing
	if out.MissingRoles == nil {
		out.MissingRoles = []string{}
	}
	if sub.ConfirmStartedBy != nil {
		out.StartedByName = names[*sub.ConfirmStartedBy]
	}
	_, mine := confirmerOf(list, v.PersonID)
	out.CanConfirm = out.Confirming && mine && !confirmed[v.PersonID]
	out.Complete = out.Confirming && domain.AllConfirmed(list, confirmed)
	return out, nil
}

// RevisionConfirmations は提出の改訂ごとの確認の記録を、表示名つきで返す（11-FR-85）。
// 読めるかは提出（改訂）と同じ。名前は人の表示名を一度にまとめて読む（人ごとに読まない）。
func (s *Service) RevisionConfirmations(ctx context.Context, submissionID uuid.UUID) (map[uuid.UUID][]RevisionConfirmation, error) {
	list, err := s.Store.RevisionConfirmations(ctx, submissionID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.PersonID)
	}
	names, err := s.Store.PersonNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]RevisionConfirmation{}
	for _, c := range list {
		c.Name = names[c.PersonID]
		out[c.RevisionID] = append(out[c.RevisionID], c)
	}
	return out, nil
}

// confirmerOf は人が対象者の一人なら、その対象者を返す。
func confirmerOf(list []domain.Confirmer, person uuid.UUID) (domain.Confirmer, bool) {
	for _, c := range list {
		if c.PersonID == person {
			return c, true
		}
	}
	return domain.Confirmer{}, false
}

// ConfirmTasks は確認の「やること」を、開始と確認・中止・提出に合わせて作り、完了にする（11-FR-81）。
type ConfirmTasks struct {
	Store Store
	Inbox Inbox
}

// Started は確認がまだの対象者の受信箱に、やることを一件ずつ作る（まだなければ）。
// 届いた時点で、同じ版の確認中のときだけ作る（遅れて届いた古いイベントは捨てる）。
func (t *ConfirmTasks) Started(ctx context.Context, ev ConfirmStarted) error {
	return tx.Bypass(ctx, func(ctx context.Context) error { return t.started(ctx, ev) })
}

func (t *ConfirmTasks) started(ctx context.Context, ev ConfirmStarted) error {
	cur, err := t.Store.Get(ctx, ev.SubmissionID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		return err
	}
	if cur.ConfirmStartedAt == nil || cur.Version != ev.Version {
		return nil
	}
	rules, err := t.Store.Rules(ctx, cur.RequirementID)
	if err != nil {
		return err
	}
	holders, err := t.Store.Holders(ctx, cur.ParticipationID, rules.ConfirmRoles)
	if err != nil {
		return err
	}
	list, _ := domain.Confirmers(rules.ConfirmRoles, holders, rules.ConfirmPledges)
	recs, err := t.Store.ConfirmationsOf(ctx, cur.ID)
	if err != nil {
		return err
	}
	confirmed := confirmedOf(list, recs)
	link := "/orgs/" + ev.ParticipationID.String() + "/submissions/" + ev.RequirementID.String()
	for _, c := range list {
		if confirmed[c.PersonID] {
			continue
		}
		person := c.PersonID
		err := t.Store.InTx(ctx, func(ctx context.Context) error {
			ok, err := t.Store.ConfirmTaskExists(ctx, cur.ID, ev.Version, person)
			if err != nil || ok {
				return err
			}
			id := uuid.New()
			if err := t.Inbox.AddTodo(ctx, TodoItem{ID: id, PersonID: person,
				Title:  inboxTitle("確認待ち: ", ev.RequirementName),
				Body:   ev.OrganizationName + "・" + ev.ParticipationName,
				Link:   link,
				Source: "documents",
			}); err != nil {
				return err
			}
			return t.Store.AddConfirmTask(ctx, ConfirmTask{SubmissionID: cur.ID, Version: ev.Version, PersonID: person, ItemID: id, At: ev.StartedAt})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Ended は確認の「やること」を完了にする。PersonID が Nil なら、その提出の全員分。
func (t *ConfirmTasks) Ended(ctx context.Context, ev ConfirmEnded) error {
	f := ConfirmTaskFilter{}
	id := ev.SubmissionID
	f.SubmissionID = &id
	if ev.PersonID != uuid.Nil {
		person := ev.PersonID
		f.PersonID = &person
	}
	return t.Store.InTx(ctx, func(ctx context.Context) error {
		ids, err := t.Store.OpenConfirmTaskItems(ctx, f)
		if err != nil {
			return err
		}
		for _, item := range ids {
			if err := t.Inbox.CompleteTodo(ctx, item); err != nil {
				return err
			}
		}
		return nil
	})
}
