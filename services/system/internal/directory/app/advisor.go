package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// RuleAdvisorUnique は、同じ年度に一人の教員は一つの参加の担当だけ、というルールの名前（10-FR-45）。例外にできる。
const RuleAdvisorUnique = "advisor-unique"

// ErrExceptionExists は、同じ年度・ルール・人の有効な例外が既にあるとき
var ErrExceptionExists = errors.New("directory: rule exception already granted")

// PersonRuleException は、年度の、人のルールの例外（10-FR-45・49）。取り消したものは RevokedAt が入る。
type PersonRuleException struct {
	ID           uuid.UUID
	FiscalYearID uuid.UUID
	Rule         string
	PersonID     uuid.UUID
	// DisplayName は担当教員の表示名（一覧で誰の例外かを出すため。付与・取り消しの結果では空）
	DisplayName string
	Reason      string
	GrantedBy   uuid.UUID
	GrantedAt   time.Time
	RevokedAt   *time.Time
}

// AdvisorStore は担当教員と、担当の例外の永続化（adapter/out/pg が実装）
type AdvisorStore interface {
	// PersonIsTeacher は人が教員か（担当教員は教員だけ）。人がいなければ domain.ErrNotFound
	PersonIsTeacher(ctx context.Context, personID uuid.UUID) (bool, error)
	// SetAdvisors は参加の担当教員を、この一覧に置き換える（確かめは呼び出し側）
	SetAdvisors(ctx context.Context, participationID, fiscalYearID uuid.UUID, personIDs []uuid.UUID) error
	Advisors(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error)
	// LockAdvisorYear は年度の担当の書き込みを、トランザクションの終わりまで直列にする（一人一参加の確かめの競合を防ぐ）
	LockAdvisorYear(ctx context.Context, fiscalYearID uuid.UUID) error
	// AdvisesOther は、人が同じ年度の、この参加以外の参加の担当かを返す
	AdvisesOther(ctx context.Context, personID, fiscalYearID, participationID uuid.UUID) (bool, error)
	// ActivePersonException は、年度・ルール・人に有効な例外があるかを返す
	ActivePersonException(ctx context.Context, fiscalYearID uuid.UUID, rule string, personID uuid.UUID) (bool, error)
	// GrantPersonException は例外を書く。有効なものが既にあれば ErrExceptionExists
	GrantPersonException(ctx context.Context, e PersonRuleException) error
	// PersonExceptions は年度の例外の一覧（取り消したものを含む）
	PersonExceptions(ctx context.Context, fiscalYearID uuid.UUID) ([]PersonRuleException, error)
	// RevokePersonException は例外を取り消す。なければ、取り消し済みのときも domain.ErrNotFound
	RevokePersonException(ctx context.Context, id uuid.UUID, at time.Time) (PersonRuleException, error)
}

// SetAdvisors は参加の担当教員を置き換える（管理者・所管部門。認可は呼び出し側の authz で確かめる。10-FR-21・45）。
// 担当教員は教員だけ。同じ年度に、一人の教員は一つの参加の担当だけ（兼任は不可。例外があれば認める）。一件でも違反すれば、全部を変えない。
func (s *Service) SetAdvisors(ctx context.Context, participationID uuid.UUID, personIDs []uuid.UUID) error {
	p, err := s.Store.Participation(ctx, participationID)
	if err != nil {
		return err
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range personIDs {
		if seen[id] {
			return &domain.RuleViolation{Rule: "duplicate-advisor", PersonID: [16]byte(id)}
		}
		seen[id] = true
		teacher, err := s.Advisors.PersonIsTeacher(ctx, id)
		if err != nil {
			return err
		}
		if !teacher {
			return &domain.RuleViolation{Rule: "advisor-not-teacher", PersonID: [16]byte(id)}
		}
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Advisors.LockAdvisorYear(ctx, p.FiscalYearID); err != nil {
			return err
		}
		for _, id := range personIDs {
			if err := s.checkAdvisorUnique(ctx, p, id); err != nil {
				return err
			}
		}
		return s.Advisors.SetAdvisors(ctx, participationID, p.FiscalYearID, personIDs)
	})
}

// checkAdvisorUnique は、人を参加の担当にしてよいかを確かめる（10-FR-45）。
// 同じ年度の別の参加の担当で、有効な例外がなければ拒む。
func (s *Service) checkAdvisorUnique(ctx context.Context, p *Participation, personID uuid.UUID) error {
	other, err := s.Advisors.AdvisesOther(ctx, personID, p.FiscalYearID, p.ID)
	if err != nil {
		return err
	}
	if !other {
		return nil
	}
	ok, err := s.Advisors.ActivePersonException(ctx, p.FiscalYearID, RuleAdvisorUnique, personID)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	return &domain.RuleViolation{Rule: "advisor-already-assigned", PersonID: [16]byte(personID)}
}

// AdvisorsOf は参加の担当教員の人の ID（認可は呼び出し側の authz で確かめる）
func (s *Service) AdvisorsOf(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error) {
	return s.Advisors.Advisors(ctx, participationID)
}

// GrantPersonRuleException は管理者が、年度の教員の担当の兼任を理由つきで認める（10-FR-45・49）。
// 例外にできるのは advisor-unique だけ。理由は必須。対象は教員だけ。
func (s *Service) GrantPersonRuleException(ctx context.Context, by, fiscalYearID, personID uuid.UUID, rule, reason string) (PersonRuleException, error) {
	if rule != RuleAdvisorUnique {
		return PersonRuleException{}, &domain.RuleViolation{Rule: "invalid-exception"}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return PersonRuleException{}, domain.ErrReasonRequired
	}
	if err := s.checkYear(ctx, fiscalYearID); err != nil {
		return PersonRuleException{}, err
	}
	teacher, err := s.Advisors.PersonIsTeacher(ctx, personID)
	if err != nil {
		return PersonRuleException{}, err
	}
	if !teacher {
		return PersonRuleException{}, &domain.RuleViolation{Rule: "advisor-not-teacher", PersonID: [16]byte(personID)}
	}
	e := PersonRuleException{ID: uuid.New(), FiscalYearID: fiscalYearID, Rule: rule, PersonID: personID,
		Reason: reason, GrantedBy: by, GrantedAt: s.Now()}
	err = s.Advisors.GrantPersonException(ctx, e)
	if errors.Is(err, ErrExceptionExists) {
		return PersonRuleException{}, &domain.RuleViolation{Rule: "exception-exists", PersonID: [16]byte(personID)}
	}
	return e, err
}

// PersonRuleExceptionsOf は年度の人のルールの例外の一覧（取り消したものを含む）
func (s *Service) PersonRuleExceptionsOf(ctx context.Context, fiscalYearID uuid.UUID) ([]PersonRuleException, error) {
	if err := s.checkYear(ctx, fiscalYearID); err != nil {
		return nil, err
	}
	return s.Advisors.PersonExceptions(ctx, fiscalYearID)
}

// checkYear は年度がなければ domain.ErrNotFound を返す。
func (s *Service) checkYear(ctx context.Context, fiscalYearID uuid.UUID) error {
	ok, err := s.Store.FiscalYearExists(ctx, fiscalYearID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}

// RevokePersonRuleException は例外を取り消す（10-FR-49）。取り消した例外を返す。
func (s *Service) RevokePersonRuleException(ctx context.Context, id uuid.UUID) (PersonRuleException, error) {
	return s.Advisors.RevokePersonException(ctx, id, s.Now())
}
