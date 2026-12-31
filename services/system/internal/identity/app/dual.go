package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// DualRequest は二者承認の申請（03-FR-65）。
// 人の統合（people.merge）では Keep と Drop を使う。
// ほかのモジュールの操作（RequestAction）は Note と Data に中身を入れる（操作ごとの形の JSON）。
type DualRequest struct {
	ID         uuid.UUID
	Action     string
	Keep, Drop uuid.UUID
	// 人の統合の申請の時点の名前とメール（承認する人が、誰を消すか見て決められるように。同姓同名を見分けるためメールも出す）
	KeepName, KeepEmail string
	DropName, DropEmail string
	Note                string
	Data                json.RawMessage
	Status              string
	RequestedBy         uuid.UUID
	RequestedAt         time.Time
	ApprovedBy          *uuid.UUID
	DecidedAt           *time.Time
}

// DualPerformer は、承認された二者承認の申請の操作を行う（ほかのモジュールの操作）。
// Perform は承認と同じトランザクションで呼ばれる。失敗したら承認も取り消す。操作の記録は実装が書く。
type DualPerformer interface {
	Perform(ctx context.Context, approver *port.Principal, d DualRequest, id uuid.UUID, m Meta) error
}

// RegisterDual は、ほかのモジュールの二者承認の操作を登録する。同じ操作の名前は二度登録できない（起動のときに一度だけ呼ぶ）。
func (s *Service) RegisterDual(action string, p DualPerformer) {
	if s.performers == nil {
		s.performers = map[string]DualPerformer{}
	}
	if _, dup := s.performers[action]; dup {
		panic("identity: dual action registered twice: " + action)
	}
	s.performers[action] = p
}

// RequestAction は、ほかのモジュールの二者承認の申請を作る（管理者だけ。承認は別の管理者）。
// action は RegisterDual で登録した名前であること。note は理由（画面の承認の確認に出す）。
func (s *Service) RequestAction(ctx context.Context, pr *port.Principal, action, note string, data json.RawMessage, m Meta) (*DualRequest, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	if _, ok := s.performers[action]; !ok {
		return nil, domain.ErrNotFound
	}
	d := DualRequest{ID: s.IDs.New(), Action: action, Note: note, Data: data,
		Status: domain.DualPending, RequestedBy: uuid.UUID(pr.PersonID), RequestedAt: s.Clock.Now()}
	if err := s.Store.InsertDual(ctx, &d); err != nil {
		return nil, err
	}
	if err := s.audit(ctx, pr, m, "identity.dual.request", "dual_control", d.ID.String(), "success", "",
		map[string]any{"action": d.Action}); err != nil {
		return nil, err
	}
	return &d, nil
}

// MergePerson は人を統合する（10-FR-13）。管理者が一人で行え、別の管理者の承認は要らない（2026-12-28 の決定）。
// keep の人を残し、drop の人の資格情報・所属・提出・操作履歴を keep に付け替えて、drop を消す。
// 誰が何を統合したかを残すため、申請の記録も承認済みとして残す。統合が失敗すれば、申請の記録も残さない。
func (s *Service) MergePerson(ctx context.Context, pr *port.Principal, keep, drop uuid.UUID, m Meta) (*DualRequest, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	if keep == drop {
		return nil, domain.ErrMergeSame
	}
	if drop == uuid.UUID(pr.PersonID) {
		return nil, domain.ErrSelf // 操作している本人は消せない
	}
	keepP, err := s.Store.PersonByID(ctx, keep)
	if err != nil {
		return nil, err
	}
	dropP, err := s.Store.PersonByID(ctx, drop)
	if err != nil {
		return nil, err
	}
	d := DualRequest{ID: s.IDs.New(), Action: domain.ActionPersonMerge, Keep: keep, Drop: drop,
		KeepName: keepP.DisplayName, KeepEmail: keepP.Email,
		DropName: dropP.DisplayName, DropEmail: dropP.Email,
		Status: domain.DualPending, RequestedBy: uuid.UUID(pr.PersonID), RequestedAt: s.Clock.Now()}
	var done *DualRequest
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertDual(ctx, &d); err != nil {
			return err
		}
		if err := s.audit(ctx, pr, m, "identity.dual.request", "dual_control", d.ID.String(), "success", "",
			map[string]any{"action": d.Action, "keep": keep.String(), "drop": drop.String()}); err != nil {
			return err
		}
		if err := s.ApproveDual(ctx, pr, d.ID, m); err != nil {
			return err
		}
		var err error
		done, err = s.Store.DualByID(ctx, d.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return done, nil
}

// ListPendingDual は、決まっていない二者承認の申請（管理者）。
func (s *Service) ListPendingDual(ctx context.Context, pr *port.Principal) ([]DualRequest, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	return s.Store.ListPendingDual(ctx)
}

// ApproveDual は二者承認の申請を承認し、操作を行う。申請した人自身は承認できない（03-FR-65）。
// 人の統合だけは、申請した人も承認できる（二者承認をやめる前の申請が残っていても、一人で終えられるように）。
// 承認と操作は同じトランザクション。操作が失敗すれば、承認も取り消す。
func (s *Service) ApproveDual(ctx context.Context, pr *port.Principal, id uuid.UUID, m Meta) error {
	if pr == nil || !pr.IsAdmin {
		return domain.ErrNotAllowed
	}
	d, err := s.Store.DualByID(ctx, id)
	if err != nil {
		return err
	}
	if d.Status != domain.DualPending {
		return domain.ErrDualDecided
	}
	if d.Action == domain.ActionPersonMerge {
		if d.Drop == uuid.UUID(pr.PersonID) {
			return domain.ErrSelf // 操作している本人は消せない
		}
	} else if d.RequestedBy == uuid.UUID(pr.PersonID) {
		return domain.ErrSelf
	}
	approver := uuid.UUID(pr.PersonID)
	now := s.Clock.Now()
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		ok, err := s.Store.DecideDual(ctx, id, domain.DualApproved, &approver, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrDualDecided
		}
		switch d.Action {
		case domain.ActionPersonMerge:
			if err := s.Store.MergePersons(ctx, d.Keep, d.Drop); err != nil {
				return err
			}
		default:
			p, ok := s.performers[d.Action]
			if !ok {
				return domain.ErrNotFound
			}
			return p.Perform(ctx, pr, *d, id, m)
		}
		return s.audit(ctx, pr, m, "identity.person.merge", "person", d.Keep.String(), "success", "",
			map[string]any{"dropped": d.Drop.String(), "dual_control": id.String()})
	})
}

// RejectDual は二者承認の申請を却下する（管理者）。操作は行わない。
func (s *Service) RejectDual(ctx context.Context, pr *port.Principal, id uuid.UUID, m Meta) error {
	if pr == nil || !pr.IsAdmin {
		return domain.ErrNotAllowed
	}
	ok, err := s.Store.DecideDual(ctx, id, domain.DualRejected, nil, s.Clock.Now())
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrDualDecided
	}
	return s.audit(ctx, pr, m, "identity.dual.reject", "dual_control", id.String(), "success", "", nil)
}
