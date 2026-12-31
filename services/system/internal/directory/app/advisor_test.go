package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// memAdvisors は AdvisorStore の試験用の店（担当と、例外）
type memAdvisors struct {
	teachers   map[uuid.UUID]bool
	by         map[uuid.UUID][]uuid.UUID // 参加 → 担当
	year       map[uuid.UUID]uuid.UUID   // 参加 → 年度
	exceptions []PersonRuleException
}

func (m *memAdvisors) PersonIsTeacher(_ context.Context, id uuid.UUID) (bool, error) {
	t, ok := m.teachers[id]
	if !ok {
		return false, domain.ErrNotFound
	}
	return t, nil
}
func (m *memAdvisors) SetAdvisors(_ context.Context, pid, _ uuid.UUID, ids []uuid.UUID) error {
	m.by[pid] = append([]uuid.UUID(nil), ids...)
	return nil
}
func (m *memAdvisors) Advisors(_ context.Context, pid uuid.UUID) ([]uuid.UUID, error) {
	return m.by[pid], nil
}
func (m *memAdvisors) LockAdvisorYear(context.Context, uuid.UUID) error { return nil }
func (m *memAdvisors) AdvisesOther(_ context.Context, person, fy, pid uuid.UUID) (bool, error) {
	for other, list := range m.by {
		if other == pid || m.year[other] != fy {
			continue
		}
		for _, o := range list {
			if o == person {
				return true, nil
			}
		}
	}
	return false, nil
}
func (m *memAdvisors) ActivePersonException(_ context.Context, fy uuid.UUID, rule string, person uuid.UUID) (bool, error) {
	for _, e := range m.exceptions {
		if e.FiscalYearID == fy && e.Rule == rule && e.PersonID == person && e.RevokedAt == nil {
			return true, nil
		}
	}
	return false, nil
}
func (m *memAdvisors) GrantPersonException(_ context.Context, e PersonRuleException) error {
	ok, _ := m.ActivePersonException(context.Background(), e.FiscalYearID, e.Rule, e.PersonID)
	if ok {
		return ErrExceptionExists
	}
	m.exceptions = append(m.exceptions, e)
	return nil
}
func (m *memAdvisors) PersonExceptions(_ context.Context, fy uuid.UUID) ([]PersonRuleException, error) {
	var out []PersonRuleException
	for _, e := range m.exceptions {
		if e.FiscalYearID == fy {
			out = append(out, e)
		}
	}
	return out, nil
}
func (m *memAdvisors) RevokePersonException(_ context.Context, id uuid.UUID, at time.Time) (PersonRuleException, error) {
	for i := range m.exceptions {
		if m.exceptions[i].ID == id && m.exceptions[i].RevokedAt == nil {
			m.exceptions[i].RevokedAt = &at
			return m.exceptions[i], nil
		}
	}
	return PersonRuleException{}, domain.ErrNotFound
}

type advisorFixture struct {
	ctx          context.Context
	st           *memStore
	adv          *memAdvisors
	svc          *Service
	year         uuid.UUID
	p1, p2, p3   uuid.UUID
	teacher, stu uuid.UUID
	admin        uuid.UUID
}

func newAdvisorFixture(t *testing.T) *advisorFixture {
	t.Helper()
	f := &advisorFixture{ctx: context.Background(), st: newMem()}
	f.adv = &memAdvisors{teachers: map[uuid.UUID]bool{}, by: map[uuid.UUID][]uuid.UUID{}, year: map[uuid.UUID]uuid.UUID{}}
	f.svc = &Service{Store: f.st, Now: time.Now, Advisors: f.adv}
	f.year, f.admin = uuid.New(), uuid.New()
	f.st.years[f.year] = true
	org := uuid.New()
	f.st.orgs[org] = true
	f.p1, f.p2, f.p3 = uuid.New(), uuid.New(), uuid.New()
	for _, p := range []uuid.UUID{f.p1, f.p2, f.p3} {
		if err := f.st.CreateParticipation(f.ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: f.year, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}}); err != nil {
			t.Fatal(err)
		}
		f.adv.year[p] = f.year
	}
	f.teacher, f.stu = uuid.New(), uuid.New()
	f.adv.teachers[f.teacher], f.adv.teachers[f.stu] = true, false
	return f
}

// 10-FR-21・45: 担当教員は教員だけ。同じ年度に、一人の教員は一つの参加の担当だけ（兼任不可）。一件でも違反すれば変えない。
func TestSetAdvisors(t *testing.T) {
	f := newAdvisorFixture(t)
	if err := f.svc.SetAdvisors(f.ctx, f.p1, []uuid.UUID{f.stu}); err == nil {
		t.Fatal("学生を担当にできた")
	}
	if err := f.svc.SetAdvisors(f.ctx, f.p1, []uuid.UUID{f.teacher, f.teacher}); err == nil {
		t.Fatal("同じ人を二度入れられた")
	}
	if err := f.svc.SetAdvisors(f.ctx, f.p1, []uuid.UUID{f.teacher}); err != nil {
		t.Fatalf("担当の設定: %v", err)
	}
	// 同じ年度の別の参加に兼任はできない
	if err := f.svc.SetAdvisors(f.ctx, f.p2, []uuid.UUID{f.teacher}); ruleOf(t, err) != "advisor-already-assigned" {
		t.Fatalf("兼任: %v", err)
	}
	list, err := f.svc.AdvisorsOf(f.ctx, f.p1)
	if err != nil || len(list) != 1 || list[0] != f.teacher {
		t.Fatalf("担当: %v %v", list, err)
	}
}

// 例外があれば兼任を認める。取り消すと、また認めない（10-FR-45・49）。
func TestAdvisorExceptionAllowsAndRevokes(t *testing.T) {
	f := newAdvisorFixture(t)
	if err := f.svc.SetAdvisors(f.ctx, f.p1, []uuid.UUID{f.teacher}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetAdvisors(f.ctx, f.p2, []uuid.UUID{f.teacher}); ruleOf(t, err) != "advisor-already-assigned" {
		t.Fatalf("例外の前: %v", err)
	}
	e, err := f.svc.GrantPersonRuleException(f.ctx, f.admin, f.year, f.teacher, RuleAdvisorUnique, "二つの団体の顧問を兼ねる")
	if err != nil {
		t.Fatalf("例外を認める: %v", err)
	}
	if err := f.svc.SetAdvisors(f.ctx, f.p2, []uuid.UUID{f.teacher}); err != nil {
		t.Fatalf("例外のあとは兼任できる: %v", err)
	}
	if _, err := f.svc.RevokePersonRuleException(f.ctx, e.ID); err != nil {
		t.Fatalf("取り消す: %v", err)
	}
	if err := f.svc.SetAdvisors(f.ctx, f.p3, []uuid.UUID{f.teacher}); ruleOf(t, err) != "advisor-already-assigned" {
		t.Fatalf("取り消しのあと: %v", err)
	}
	// 取り消した例外は一覧に残る
	list, err := f.svc.PersonRuleExceptionsOf(f.ctx, f.year)
	if err != nil || len(list) != 1 || list[0].RevokedAt == nil {
		t.Fatalf("一覧: %+v %v", list, err)
	}
	if _, err := f.svc.RevokePersonRuleException(f.ctx, e.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("取り消し済みをもう一度取り消せた: %v", err)
	}
}

// 例外の入力: 理由は必須、ルールは advisor-unique だけ、対象は教員だけ、有効な例外は一つだけ。
func TestRuleExceptionValidation(t *testing.T) {
	f := newAdvisorFixture(t)
	if _, err := f.svc.GrantPersonRuleException(f.ctx, f.admin, f.year, f.teacher, RuleAdvisorUnique, " "); !errors.Is(err, domain.ErrReasonRequired) {
		t.Fatalf("理由のない例外: %v", err)
	}
	if _, err := f.svc.GrantPersonRuleException(f.ctx, f.admin, f.year, f.teacher, "headcount-seller-min", "理由"); ruleOf(t, err) != "invalid-exception" {
		t.Fatalf("別のルールの例外: %v", err)
	}
	if _, err := f.svc.GrantPersonRuleException(f.ctx, f.admin, f.year, f.stu, RuleAdvisorUnique, "理由"); ruleOf(t, err) != "advisor-not-teacher" {
		t.Fatalf("学生への例外: %v", err)
	}
	if _, err := f.svc.GrantPersonRuleException(f.ctx, f.admin, uuid.New(), f.teacher, RuleAdvisorUnique, "理由"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("年度がない: %v", err)
	}
	if _, err := f.svc.GrantPersonRuleException(f.ctx, f.admin, f.year, f.teacher, RuleAdvisorUnique, "理由"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GrantPersonRuleException(f.ctx, f.admin, f.year, f.teacher, RuleAdvisorUnique, "二度目"); ruleOf(t, err) != "exception-exists" {
		t.Fatalf("有効な例外の二重: %v", err)
	}
}
