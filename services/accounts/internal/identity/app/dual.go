package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// DualRequest は二者承認の申請（03-FR-65）。
// 人の統合（people.merge）では Keep と Drop を使う。回復の招待（people.recovery）と認証アプリの解除（people.totp_reset）では Person・Verification・Note を使う。
// ほかのモジュールの操作（RequestAction）は Data に中身を入れる（操作ごとの形の JSON）。
type DualRequest struct {
	ID           uuid.UUID
	Action       string
	Keep, Drop   uuid.UUID
	Person       uuid.UUID
	PersonName   string // 承認の画面に出す、対象の人の名前（ListPendingDual が入れる）
	Verification string
	Note         string
	Data         json.RawMessage
	Status       string
	RequestedBy  uuid.UUID
	RequestedAt  time.Time
	ApprovedBy   *uuid.UUID
	DecidedAt    *time.Time
}

// DualPerformer は、承認された二者承認の申請の操作を行う（ほかのモジュールの操作。SAML の鍵の切り替えなど）。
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

// noteMax は回復の申請の理由（「その他」の本人確認の説明）の最大の長さ（文字数）
const noteMax = 500

// RequestTOTPReset は、認証アプリを管理者が解除する申請をする（05-FR-16）。管理者だけ。承認は、申請と別の管理者が行う。
// 解除できるのは、登録が確定していて、リカバリーコードもパスキーもない人だけ。
func (s *Service) RequestTOTPReset(ctx context.Context, pr *port.Principal, person uuid.UUID, verification, note string, m Meta) (*DualRequest, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	if err := checkVerification(verification, note); err != nil {
		return nil, err
	}
	p, err := s.Store.PersonByID(ctx, person)
	if err != nil {
		return nil, err
	}
	if p.Anonymised() {
		return nil, domain.ErrAnonymised
	}
	if err := s.totpResetable(ctx, person); err != nil {
		return nil, err
	}
	d := DualRequest{ID: s.IDs.New(), Action: domain.ActionPersonTOTPReset, Person: person,
		Verification: verification, Note: note,
		Status: domain.DualPending, RequestedBy: uuid.UUID(pr.PersonID), RequestedAt: s.Clock.Now()}
	if err := s.Store.InsertDual(ctx, &d); err != nil {
		return nil, err
	}
	if err := s.audit(ctx, pr, m, "identity.dual.request", "dual_control", d.ID.String(), "success", "",
		map[string]any{"action": d.Action, "person": person.String(), "verification": verification}); err != nil {
		return nil, err
	}
	return &d, nil
}

// totpResetable は、認証アプリを管理者が解除してよい状態かを確かめる。
// 確定した登録があり、使えるリカバリーコードもパスキーもないこと（05-FR-16）。
func (s *Service) totpResetable(ctx context.Context, person uuid.UUID) error {
	if s.TOTP == nil {
		return domain.ErrTOTPResetNotAllowed
	}
	on, err := s.TOTP.Enrolled(ctx, person)
	if err != nil {
		return err
	}
	if !on {
		return domain.ErrTOTPResetNotAllowed
	}
	n, err := s.TOTP.RecoveryCodesLeft(ctx, person)
	if err != nil {
		return err
	}
	if n > 0 {
		return domain.ErrTOTPResetNotAllowed
	}
	keys, err := s.Store.Passkeys(ctx, person)
	if err != nil {
		return err
	}
	if len(keys) > 0 {
		return domain.ErrTOTPResetNotAllowed
	}
	return nil
}

// performTOTPReset は承認された認証アプリの解除を行う（05-FR-16）。
// 登録とリカバリーコードを消し、全セッションを失効させ、本人に通知する。本人確認の方法は操作の記録に残す。
func (s *Service) performTOTPReset(ctx context.Context, pr *port.Principal, d DualRequest, id uuid.UUID, m Meta) error {
	p, err := s.Store.PersonByID(ctx, d.Person)
	if err != nil {
		return err
	}
	// 申請のあとに匿名化されたり、リカバリーコードやパスキーが増えたりしたかもしれないので、もう一度見る
	if p.Anonymised() {
		return domain.ErrAnonymised
	}
	if err := s.totpResetable(ctx, d.Person); err != nil {
		return err
	}
	if err := s.TOTP.Remove(ctx, d.Person, pr, m); err != nil {
		return err
	}
	if _, err := s.Store.RevokeAllSessions(ctx, d.Person, s.Clock.Now()); err != nil {
		return err
	}
	if err := s.publishEnded(ctx, d.Person, nil, "revoked"); err != nil {
		return err
	}
	if s.Notifier != nil {
		if err := s.Notifier.Notify(ctx, d.Person, "認証アプリの登録が管理者に解除されました",
			"認証アプリの登録とリカバリーコードを、管理者が解除しました。すべてのログインを終えました。心当たりがなければ、管理者に連絡してください。"); err != nil {
			return err
		}
	}
	return s.audit(ctx, pr, m, "identity.person.totp_reset", "person", d.Person.String(), "success", "",
		map[string]any{"verification": d.Verification, "note": d.Note, "dual_control": id.String()})
}

// checkVerification は本人確認の方法と理由を確かめる。「その他」は理由が要る。理由は長すぎないこと。
func checkVerification(verification, note string) error {
	if !domain.ValidVerification(verification) {
		return domain.ErrVerificationInvalid
	}
	n := len([]rune(note))
	if n > noteMax || (verification == domain.VerificationOther && n == 0) {
		return domain.ErrVerificationInvalid
	}
	return nil
}

// ListPendingDual は、決まっていない二者承認の申請（管理者）。
func (s *Service) ListPendingDual(ctx context.Context, pr *port.Principal) ([]DualRequest, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	list, err := s.Store.ListPendingDual(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].PersonName = s.personName(ctx, list[i].Person)
	}
	return list, nil
}

// ApproveDual は二者承認の申請を承認し、操作を行う。申請した人自身は承認できない（03-FR-65）。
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
	if d.RequestedBy == uuid.UUID(pr.PersonID) {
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
		case domain.ActionPersonTOTPReset:
			return s.performTOTPReset(ctx, pr, *d, id, m)
		default:
			p, ok := s.performers[d.Action]
			if !ok {
				return domain.ErrNotFound
			}
			return p.Perform(ctx, pr, *d, id, m)
		}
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
