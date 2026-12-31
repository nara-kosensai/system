package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 自分で団体を作る・消す（10-FR-79）の試験。今の年度と学生の状態を入れた memStore で行う。
func myEnv(t *testing.T) (*Service, *memStore, uuid.UUID, uuid.UUID, time.Time) {
	t.Helper()
	st := newMem()
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	year := uuid.New()
	st.years[year] = true
	st.currentYear = year
	person := uuid.New()
	st.msStudent = map[uuid.UUID]bool{person: true}
	// 模擬店の代表者には学年が要る（10-FR-43）
	st.terms = map[[2]uuid.UUID]domain.Term{{person, year}: {Grade: 3}}
	return svc, st, year, person, now
}

func myIn(kind domain.Kind, orgKind string) NewMyParticipation {
	return NewMyParticipation{Kind: kind, OrganizationKind: orgKind, OrganizationName: "団体", Name: "店"}
}

func TestCreateMyParticipationMakesTheCreatorRepresentative(t *testing.T) {
	ctx := context.Background()
	svc, st, year, person, _ := myEnv(t)
	id, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.Participation(ctx, id)
	if err != nil || p.Kind != domain.KindShop || p.FiscalYearID != year || p.Status != domain.Applied {
		t.Fatalf("参加: %+v %v", p, err)
	}
	ms, _ := st.Memberships(ctx, id)
	if len(ms) != 1 || ms[0].PersonID != person || ms[0].Role != domain.RoleRepresentative {
		t.Fatalf("代表者になっていない: %+v", ms)
	}
	if ok, _ := st.OrganizationExists(ctx, p.OrganizationID); !ok {
		t.Fatal("団体が作られていない")
	}
}

func TestCreateMyParticipationOnePerKind(t *testing.T) {
	ctx := context.Background()
	svc, _, _, person, _ := myEnv(t)
	if _, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club")); err != nil {
		t.Fatal(err)
	}
	// 同じ区分の二つ目は拒む（団体の種類が違っても）
	_, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "circle"))
	if ruleOf(t, err) != "one-organization-per-kind" {
		t.Fatalf("同じ区分の二つ目: %v", err)
	}
	// 別の区分は作れる
	if _, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindExhibit, "club")); err != nil {
		t.Fatalf("別の区分: %v", err)
	}
}

func TestCreateMyParticipationRefusesNonStudentAndBadInput(t *testing.T) {
	ctx := context.Background()
	svc, st, _, person, _ := myEnv(t)
	st.msStudent = map[uuid.UUID]bool{}
	if _, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club")); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("学生でない人が作れた: %v", err)
	}
	st.msStudent[person] = true
	bad := []NewMyParticipation{
		{Kind: domain.KindShop, OrganizationKind: "club", OrganizationName: "  ", Name: "店"},
		{Kind: domain.KindShop, OrganizationKind: "club", OrganizationName: "団体", Name: strings.Repeat("あ", 101)},
		{Kind: "bogus", OrganizationKind: "club", OrganizationName: "団体", Name: "店"},
		{Kind: domain.KindShop, OrganizationKind: "bogus", OrganizationName: "団体", Name: "店"},
	}
	for _, in := range bad {
		if _, err := svc.CreateMyParticipation(ctx, person, in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("入力が通った %+v: %v", in, err)
		}
	}
	// 100 文字（文字の数）は通る
	ok := NewMyParticipation{Kind: domain.KindShop, OrganizationKind: "club", OrganizationName: "団体", Name: strings.Repeat("あ", 100)}
	if _, err := svc.CreateMyParticipation(ctx, person, ok); err != nil {
		t.Fatalf("100文字が通らない: %v", err)
	}
}

func TestCreateMyParticipationNeedsACurrentYearAndAnOpenDeadline(t *testing.T) {
	ctx := context.Background()
	svc, st, year, person, now := myEnv(t)
	st.currentYear = uuid.Nil
	if _, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("今の年度がないのに作れた: %v", err)
	}
	st.currentYear = year
	past := now.Add(-time.Hour)
	st.deadlines = map[uuid.UUID]*time.Time{year: &past}
	if _, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club")); !errors.Is(err, domain.ErrDeadlinePassed) {
		t.Fatalf("締切を過ぎたのに作れた: %v", err)
	}
}

// 自分の参加を消す。代表者だけが、構成員がいなくて記録もない参加を消せる。
func TestDeleteMyParticipationRules(t *testing.T) {
	ctx := context.Background()
	svc, st, _, person, _ := myEnv(t)
	id, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := st.Participation(ctx, id)
	other := uuid.New()
	st.mems = append(st.mems, Membership{ID: uuid.New(), ParticipationID: id, PersonID: other, Role: domain.RoleMember})

	// 代表者でない人（構成員）は消せない
	if err := svc.DeleteMyParticipation(ctx, other, id); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("構成員が消せた: %v", err)
	}
	// 参加の関係者でない人には、ないのと同じ
	if err := svc.DeleteMyParticipation(ctx, uuid.New(), id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("関係のない人: %v", err)
	}
	// 構成員が残っていれば消せない（退会した人は数えない）
	if ruleOf(t, svc.DeleteMyParticipation(ctx, person, id)) != "members-remain" {
		t.Fatal("構成員がいるのに消せた")
	}
	st.mems[len(st.mems)-1].Withdrawn = true
	if err := svc.DeleteMyParticipation(ctx, person, id); err != nil {
		t.Fatalf("退会した人だけなら消せるはず: %v", err)
	}
	// 消したあとは、参加も団体も残らない。同じ区分を作り直せる
	if _, err := st.Participation(ctx, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("参加が残っている")
	}
	if ok, _ := st.OrganizationExists(ctx, p.OrganizationID); ok {
		t.Fatal("参加のない団体が残っている")
	}
	if _, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club")); err != nil {
		t.Fatalf("作り直し: %v", err)
	}
}

// 状態は消す判断に使わない（不採択・停止などはシステムの外で管理する）。レジの店があるときだけ止める。
func TestDeleteMyParticipationIgnoresStatusButKeepsPosShops(t *testing.T) {
	ctx := context.Background()
	svc, st, _, person, _ := myEnv(t)
	id, _ := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club"))
	// どの状態でも、構成員がいなければ消せる
	for _, s := range []domain.Status{domain.Rejected, domain.Suspended, domain.Ended, domain.Settled} {
		st.parts[id].Status = s
		if s == domain.Settled {
			// 最後の状態で、レジの店があれば消せない（売上が残る）
			st.posShops = map[uuid.UUID]bool{id: true}
			if ruleOf(t, svc.DeleteMyParticipation(ctx, person, id)) != "pos-shop-exists" {
				t.Fatal("レジの店があるのに消せた")
			}
			st.posShops = nil
		}
	}
	if err := svc.DeleteMyParticipation(ctx, person, id); err != nil {
		t.Fatalf("状態によらず、構成員がいなければ消せるはず: %v", err)
	}
}

// 別の年度の参加が残っていれば、団体は残す（10-FR-79）。
func TestDeleteMyParticipationKeepsOrganizationWithOtherYears(t *testing.T) {
	ctx := context.Background()
	svc, st, _, person, _ := myEnv(t)
	id, _ := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club"))
	org := st.parts[id].OrganizationID
	// 去年の参加（同じ団体）を足す
	old := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: old, OrganizationID: org, FiscalYearID: uuid.New(), Kind: domain.KindExhibit, Name: "去年",
		Participation: domain.Participation{Status: domain.Applied}})
	if err := svc.DeleteMyParticipation(ctx, person, id); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.OrganizationExists(ctx, org); !ok {
		t.Fatal("別の年度の参加があるのに、団体が消えた")
	}
}

// 学年の自己登録（10-FR-80）と、模擬店の代表者の条件（10-FR-43）。
func TestShopRepresentativeNeedsRegisteredGrade(t *testing.T) {
	ctx := context.Background()
	svc, st, year, person, _ := myEnv(t)
	st.terms = map[[2]uuid.UUID]domain.Term{{person, year}: {ClassName: "A組"}}
	shop := func() error {
		_, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindShop, "club"))
		return err
	}
	if r := ruleOf(t, shop()); r != "grade-required" {
		t.Fatalf("学年が未登録: %s", r)
	}
	if err := svc.SetMyGrade(ctx, person, 2); err != nil {
		t.Fatal(err)
	}
	if r := ruleOf(t, shop()); r != "shop-representative-grade" {
		t.Fatalf("2年生: %s", r)
	}
	// 展示は学年を問わない
	if _, err := svc.CreateMyParticipation(ctx, person, myIn(domain.KindExhibit, "club")); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetMyGrade(ctx, person, 3); err != nil {
		t.Fatal(err)
	}
	if err := shop(); err != nil {
		t.Fatal(err)
	}
	if got := st.terms[[2]uuid.UUID{person, year}]; got.Grade != 3 || got.ClassName != "A組" {
		t.Fatalf("学年の登録でクラスが変わった: %+v", got)
	}
	if err := svc.SetMyGrade(ctx, person, 6); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("6年: %v", err)
	}
	if err := svc.SetMyGrade(ctx, uuid.New(), 3); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("学生でない人: %v", err)
	}
}
