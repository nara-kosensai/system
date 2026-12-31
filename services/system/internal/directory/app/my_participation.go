package app

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// NewMyParticipation は、学生が自分で団体と参加を作るときの入力（10-FR-79）。
type NewMyParticipation struct {
	Kind             domain.Kind
	OrganizationKind string
	OrganizationName string
	Name             string
}

// CreateMyParticipation は、学生が団体を作り、自分を代表者にして、その団体の参加を応募中で作る（10-FR-79）。
//   - 学校の Microsoft アカウントの学生だけ
//   - 区分（種類）ごとに、今の年度で一つまで（担当教員は数えない）。同じ区分の団体にすでに入っていれば拒む
//   - 応募の締切は参加を作るときと同じく確かめる（締切切れは domain.ErrDeadlinePassed）
//
// 作った参加の ID を返す。
func (s *Service) CreateMyParticipation(ctx context.Context, personID uuid.UUID, in NewMyParticipation) (uuid.UUID, error) {
	ok, err := s.Store.IsMicrosoftStudent(ctx, personID)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, domain.ErrForbidden
	}
	orgName := strings.TrimSpace(in.OrganizationName)
	name := strings.TrimSpace(in.Name)
	if !validMyName(orgName) || !validMyName(name) || !domain.ValidKind(string(in.Kind)) || !domain.ValidOrganizationKind(in.OrganizationKind) {
		return uuid.Nil, domain.ErrInvalidInput
	}
	year, err := s.Store.CurrentFiscalYearID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		// 同じ人の二重の押下で、二つ作らないように直列にする
		if err := s.Store.LockPersonParticipations(ctx, personID); err != nil {
			return err
		}
		ms, err := s.Store.PersonMemberships(ctx, personID, year)
		if err != nil {
			return err
		}
		for _, m := range ms {
			if m.Kind == in.Kind {
				return &domain.RuleViolation{Rule: "one-organization-per-kind", PersonID: [16]byte(personID)}
			}
		}
		orgID, err := s.CreateOrganization(ctx, orgName, in.OrganizationKind)
		if err != nil {
			return err
		}
		pid, err := s.createParticipation(ctx, Participation{OrganizationID: orgID, FiscalYearID: year, Kind: in.Kind, Name: name})
		if err != nil {
			return err
		}
		// 代表者の所属の INSERT は、まだ所属のない人には行レベルセキュリティの WITH CHECK で拒まれる。
		// 作ったのはこの人の団体で、認可（学生であること・区分の一つまで）は上で済ませたので、ここだけ迂回する
		err = tx.Bypass(ctx, func(ctx context.Context) error {
			_, err := s.RegisterMembership(ctx, pid, personID, domain.RoleRepresentative)
			return err
		})
		if err != nil {
			return err
		}
		id = pid
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// validMyName は、団体名・企画名が 1 文字以上 100 文字以下か（文字の数で数える）。
func validMyName(s string) bool {
	n := utf8.RuneCountInString(s)
	return n >= 1 && n <= 100
}

// DeleteMyParticipation は、代表者が自分の参加を消す（10-FR-79）。消すのは代表者だけ（管理者でも代表者でなければ不可）。
// 消せるのは、自分以外に退会していない構成員がいない・レジの店がない参加だけ（状態は見ない。不採択・停止などはシステムの外で管理する）。
// その団体に参加が一つも残らなければ、団体も消す（元の年度の参加があれば団体は残す）。
// 参加の関係者でない人には domain.ErrNotFound を返す。
func (s *Service) DeleteMyParticipation(ctx context.Context, personID, participationID uuid.UUID) error {
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		// 承認と同時に走っても、先に入った所属が見えるように、参加の行を鍵で止める
		if err := s.Store.LockParticipation(ctx, participationID); err != nil {
			return err
		}
		p, err := s.Store.Participation(ctx, participationID)
		if err != nil {
			return err
		}
		ms, err := s.Store.Memberships(ctx, participationID)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(ms, func(m Membership) bool { return m.PersonID == personID }) {
			return domain.ErrNotFound
		}
		if !slices.ContainsFunc(ms, func(m Membership) bool { return m.PersonID == personID && m.Role == domain.RoleRepresentative }) {
			return domain.ErrForbidden
		}
		if slices.ContainsFunc(ms, func(m Membership) bool { return m.PersonID != personID && !m.Withdrawn }) {
			return &domain.RuleViolation{Rule: "members-remain"}
		}
		// レジの店は外部キーがなく、売上が残るので、消さずに止める
		pos, err := s.Store.HasPosShop(ctx, participationID)
		if err != nil {
			return err
		}
		if pos {
			return &domain.RuleViolation{Rule: "pos-shop-exists"}
		}
		if err := s.Store.DeleteParticipation(ctx, participationID); err != nil {
			return err
		}
		// 提出・申請・コードなどは、参加と一緒に消える（CASCADE）
		left, err := s.Store.OrganizationHasParticipations(ctx, p.OrganizationID)
		if err != nil {
			return err
		}
		if left {
			return nil
		}
		return s.Store.DeleteOrganization(ctx, p.OrganizationID)
	})
}
