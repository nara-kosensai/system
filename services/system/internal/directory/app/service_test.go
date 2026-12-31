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

type memStore struct {
	parts     map[uuid.UUID]*Participation
	mems      []Membership
	orgs      map[uuid.UUID]bool
	years     map[uuid.UUID]bool
	terms     map[[2]uuid.UUID]domain.Term
	headcount map[[2]string][]domain.HeadcountRule
	people    []PersonHit
	exc       map[uuid.UUID][]string
	yearNo    map[uuid.UUID]int
	requests  map[[2]uuid.UUID]bool
	reqRows   []MembershipRequest
	msStudent map[uuid.UUID]bool
	jobs      []ImportJob
	deadlines map[uuid.UUID]*time.Time
	schemas   map[string]ExtraDefinition
	// currentYear は今の年度（nil UUID なら今の年度がない）
	currentYear uuid.UUID
	// posShops は参加にレジの店がある参加
	posShops map[uuid.UUID]bool
}

func newMem() *memStore {
	return &memStore{parts: map[uuid.UUID]*Participation{}, orgs: map[uuid.UUID]bool{}, years: map[uuid.UUID]bool{}}
}

func (m *memStore) CreateOrganization(_ context.Context, o Organization) error {
	m.orgs[o.ID] = true
	return nil
}
func (m *memStore) CreateParticipation(_ context.Context, p Participation) error {
	c := p
	m.parts[p.ID] = &c
	return nil
}
func (m *memStore) ParticipationExists(_ context.Context, orgID, yearID uuid.UUID, kind domain.Kind) (bool, error) {
	for _, p := range m.parts {
		if p.OrganizationID == orgID && p.FiscalYearID == yearID && p.Kind == kind {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) Participation(_ context.Context, id uuid.UUID) (*Participation, error) {
	p, ok := m.parts[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	c := *p
	return &c, nil
}
func (m *memStore) SaveStatus(_ context.Context, p *Participation, now time.Time) error {
	m.parts[p.ID].Status = p.Status
	m.parts[p.ID].StatusReason = p.StatusReason
	m.parts[p.ID].UpdatedAt = now
	return nil
}

// SaveParticipationAttrs は版が合うときだけ項目を書く（SQL の WHERE version と同じ）
func (m *memStore) SaveParticipationAttrs(_ context.Context, p *Participation, expectedVersion int, now time.Time) error {
	cur, ok := m.parts[p.ID]
	if !ok || cur.Version != expectedVersion {
		return domain.ErrConflict
	}
	cur.Name, cur.Location, cur.OwnerDepartmentID = p.Name, p.Location, p.OwnerDepartmentID
	cur.CustomerCode, cur.Extra, cur.Version, cur.UpdatedAt = p.CustomerCode, p.Extra, expectedVersion+1, now
	return nil
}
func (m *memStore) ExtraSchema(_ context.Context, y uuid.UUID, k domain.Kind) (ExtraDefinition, error) {
	s, ok := m.schemas[y.String()+string(k)]
	if !ok {
		return ExtraDefinition{}, domain.ErrNotFound
	}
	return s, nil
}
func (m *memStore) SaveExtraSchema(_ context.Context, y uuid.UUID, k domain.Kind, def ExtraDefinition, _ time.Time) error {
	if m.schemas == nil {
		m.schemas = map[string]ExtraDefinition{}
	}
	m.schemas[y.String()+string(k)] = def
	return nil
}
func (m *memStore) AddMembership(_ context.Context, x Membership) error {
	m.mems = append(m.mems, x)
	return nil
}
func (m *memStore) UpdateMembershipRole(_ context.Context, pid, mid uuid.UUID, role domain.Role) error {
	for i := range m.mems {
		if m.mems[i].ParticipationID == pid && m.mems[i].ID == mid {
			m.mems[i].Role = role
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memStore) DeleteMembership(_ context.Context, pid, mid uuid.UUID) error {
	for i, x := range m.mems {
		if x.ParticipationID == pid && x.ID == mid {
			m.mems = append(m.mems[:i], m.mems[i+1:]...)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memStore) Memberships(_ context.Context, pid uuid.UUID) ([]Membership, error) {
	var out []Membership
	for _, x := range m.mems {
		if x.ParticipationID == pid {
			out = append(out, x)
		}
	}
	return out, nil
}
func (m *memStore) PersonMemberships(_ context.Context, person, year uuid.UUID) ([]PersonMembership, error) {
	var out []PersonMembership
	for _, x := range m.mems {
		if x.PersonID != person {
			continue
		}
		p := m.parts[x.ParticipationID]
		if p.FiscalYearID != year {
			continue
		}
		out = append(out, PersonMembership{Membership: x, OrganizationID: p.OrganizationID, Kind: p.Kind})
	}
	return out, nil
}

func (m *memStore) OrganizationExists(_ context.Context, id uuid.UUID) (bool, error) {
	return m.orgs[id], nil
}
func (m *memStore) FiscalYearExists(_ context.Context, id uuid.UUID) (bool, error) {
	return m.years[id], nil
}

func ruleOf(t *testing.T, err error) string {
	t.Helper()
	var rv *domain.RuleViolation
	if !errors.As(err, &rv) {
		t.Fatalf("ルール違反ではない: %v", err)
	}
	return rv.Rule
}

func TestAddMembershipRules(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year := uuid.New()
	orgA, orgB := uuid.New(), uuid.New()
	shopA := uuid.New()
	shopB := uuid.New()
	exhibitA := uuid.New()
	st.orgs[orgA], st.orgs[orgB] = true, true
	for _, p := range []Participation{
		{ID: shopA, OrganizationID: orgA, FiscalYearID: year, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}},
		{ID: shopB, OrganizationID: orgB, FiscalYearID: year, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}},
		{ID: exhibitA, OrganizationID: orgB, FiscalYearID: year, Kind: domain.KindExhibit, Participation: domain.Participation{Status: domain.Applied}},
	} {
		_ = st.CreateParticipation(ctx, p)
	}
	person := uuid.New()

	// 10-FR-40: 同じ種類で、別の団体には入れない。別の種類なら可（10-FR-22）
	if err := svc.AddMembership(ctx, shopA, person, domain.RoleSeller); err != nil {
		t.Fatalf("最初の所属: %v", err)
	}
	if got := ruleOf(t, svc.AddMembership(ctx, shopB, person, domain.RoleSeller)); got != "one-organization-per-kind" {
		t.Fatalf("同じ種類の別の団体: %s", got)
	}
	if err := svc.AddMembership(ctx, exhibitA, person, domain.RoleMember); err != nil {
		t.Fatalf("別の種類は可: %v", err)
	}

	// 10-FR-41: 同じ参加で、調理と販売は兼任できない。同じ役割の二重も不可
	cook := uuid.New()
	st.orgs[orgA] = true
	_ = st.CreateParticipation(ctx, Participation{ID: cook, OrganizationID: orgA, FiscalYearID: year, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}})
	c1 := uuid.New()
	if err := svc.AddMembership(ctx, cook, c1, domain.RoleCook); err != nil {
		t.Fatal(err)
	}
	if got := ruleOf(t, svc.AddMembership(ctx, cook, c1, domain.RoleSeller)); got != "exclusive-role" {
		t.Fatalf("調理と販売の兼任: %s", got)
	}
	if got := ruleOf(t, svc.AddMembership(ctx, cook, c1, domain.RoleCook)); got != "duplicate-role" {
		t.Fatalf("同じ役割の二重: %s", got)
	}

	if got := ruleOf(t, svc.AddMembership(ctx, shopA, uuid.New(), domain.Role("owner"))); got != "invalid-role" {
		t.Fatalf("知らない役割: %s", got)
	}
}

func TestChangeStatusPersists(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	id := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: id, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}})

	if err := svc.ChangeStatus(ctx, id, domain.Confirmed, ""); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("審査を飛ばした: %v", err)
	}
	if err := svc.ChangeStatus(ctx, id, domain.Reviewing, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.ChangeStatus(ctx, id, domain.Rejected, ""); !errors.Is(err, domain.ErrReasonRequired) {
		t.Fatalf("理由なしの不採択: %v", err)
	}
	if err := svc.ChangeStatus(ctx, id, domain.Rejected, "定員超過"); err != nil {
		t.Fatal(err)
	}
	got := st.parts[id]
	if got.Status != domain.Rejected || got.StatusReason != "定員超過" || !got.UpdatedAt.Equal(now) {
		t.Fatalf("保存された状態: %+v", got)
	}
}

func TestCreateParticipationChecksReferences(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	if _, err := svc.CreateParticipation(ctx, uuid.New(), uuid.New(), domain.KindShop, "店"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("団体がないのに作れた: %v", err)
	}
	org, err := svc.CreateOrganization(ctx, "2年1組", "class")
	if err != nil || !st.orgs[org] {
		t.Fatalf("団体の作成: %v", err)
	}
	if _, err := svc.CreateParticipation(ctx, org, uuid.New(), domain.KindShop, "店"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("年度がないのに作れた: %v", err)
	}
	year := uuid.New()
	st.years[year] = true
	id, err := svc.CreateParticipation(ctx, org, year, domain.KindShop, "店")
	if err != nil || st.parts[id].Status != domain.Applied {
		t.Fatalf("参加の作成: %v", err)
	}
	if _, err := svc.CreateOrganization(ctx, "", "class"); err == nil {
		t.Fatal("名前のない団体")
	}
	if _, err := svc.CreateOrganization(ctx, "2年1組", "unknown"); err == nil {
		t.Fatal("知らない団体の種類")
	}
}

func TestRuleViolationNamesThePerson(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, orgA, orgB := uuid.New(), uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[orgA], st.orgs[orgB] = true, true
	shopA, shopB := uuid.New(), uuid.New()
	for _, p := range []Participation{
		{ID: shopA, OrganizationID: orgA, FiscalYearID: year, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}},
		{ID: shopB, OrganizationID: orgB, FiscalYearID: year, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}},
	} {
		_ = st.CreateParticipation(ctx, p)
	}
	person := uuid.New()
	if err := svc.AddMembership(ctx, shopA, person, domain.RoleSeller); err != nil {
		t.Fatal(err)
	}
	err := svc.AddMembership(ctx, shopB, person, domain.RoleSeller)
	rv, ok := RuleViolationOf(err)
	if !ok || rv.Rule != "one-organization-per-kind" || rv.PersonID != [16]byte(person) {
		t.Fatalf("違反の詳細: %+v %v", rv, err)
	}
}

func (m *memStore) SavePersonTerm(_ context.Context, p, y uuid.UUID, t domain.Term, _ time.Time) error {
	if m.terms == nil {
		m.terms = map[[2]uuid.UUID]domain.Term{}
	}
	m.terms[[2]uuid.UUID{p, y}] = t
	return nil
}

func (m *memStore) HeadcountRules(_ context.Context, y uuid.UUID, k domain.Kind) ([]domain.HeadcountRule, error) {
	return m.headcount[[2]string{y.String(), string(k)}], nil
}

func (m *memStore) SaveHeadcountRules(_ context.Context, y uuid.UUID, k domain.Kind, rules []domain.HeadcountRule) error {
	if m.headcount == nil {
		m.headcount = map[[2]string][]domain.HeadcountRule{}
	}
	m.headcount[[2]string{y.String(), string(k)}] = rules
	return nil
}

func (m *memStore) GrantRuleException(_ context.Context, p uuid.UUID, rule, _ string, _ uuid.UUID, _ time.Time) error {
	if m.exc == nil {
		m.exc = map[uuid.UUID][]string{}
	}
	m.exc[p] = append(m.exc[p], rule)
	return nil
}

func (m *memStore) RuleExceptions(_ context.Context, p uuid.UUID) ([]string, error) {
	return m.exc[p], nil
}

func (m *memStore) Roster(_ context.Context, org, year uuid.UUID) ([]RosterRow, error) {
	var out []RosterRow
	for _, x := range m.mems {
		p, ok := m.parts[x.ParticipationID]
		if !ok || p.OrganizationID != org || p.FiscalYearID != year {
			continue
		}
		row := RosterRow{ParticipationID: p.ID, ParticipationName: p.Name, Kind: p.Kind, PersonID: x.PersonID, Role: x.Role}
		for _, h := range m.people {
			if h.ID == x.PersonID {
				row.DisplayName, row.Email = h.DisplayName, h.Email
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func (m *memStore) CanViewRoster(_ context.Context, person, org, year uuid.UUID) (bool, error) {
	for _, x := range m.mems {
		p, ok := m.parts[x.ParticipationID]
		if ok && x.PersonID == person && p.OrganizationID == org && p.FiscalYearID == year &&
			x.Role == domain.RoleRepresentative {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) PriorRecords(_ context.Context, org, year uuid.UUID) ([]PriorRecord, error) {
	var out []PriorRecord
	for _, p := range m.parts {
		if p.OrganizationID != org || m.yearNo[p.FiscalYearID] != m.yearNo[year]-1 {
			continue
		}
		if p.Status == domain.Suspended || p.Status == domain.Rejected {
			out = append(out, PriorRecord{FiscalYearNumber: m.yearNo[p.FiscalYearID], Kind: p.Kind, Name: p.Name, Status: p.Status, Reason: p.StatusReason})
		}
	}
	return out, nil
}

func (m *memStore) LockRepresentatives(context.Context, uuid.UUID) error { return nil }

func (m *memStore) IsStudent(_ context.Context, person uuid.UUID) (bool, error) {
	return m.msStudent[person], nil
}

func (m *memStore) IsMicrosoftStudent(_ context.Context, person uuid.UUID) (bool, error) {
	return m.msStudent[person], nil
}

func (m *memStore) AddMembershipRequest(_ context.Context, pid, person uuid.UUID, _ time.Time) error {
	if m.requests == nil {
		m.requests = map[[2]uuid.UUID]bool{}
	}
	if m.requests[[2]uuid.UUID{pid, person}] {
		return nil
	}
	m.requests[[2]uuid.UUID{pid, person}] = true
	m.reqRows = append(m.reqRows, MembershipRequest{ID: uuid.New(), ParticipationID: pid, PersonID: person, DisplayName: "申請者"})
	return nil
}

func (m *memStore) MembershipRequests(_ context.Context, pid uuid.UUID) ([]MembershipRequest, error) {
	var out []MembershipRequest
	for _, r := range m.reqRows {
		if r.ParticipationID == pid {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memStore) TakeMembershipRequest(_ context.Context, pid, id uuid.UUID) (MembershipRequest, error) {
	for i, r := range m.reqRows {
		if r.ID == id && r.ParticipationID == pid {
			delete(m.requests, [2]uuid.UUID{r.ParticipationID, r.PersonID})
			m.reqRows = append(m.reqRows[:i], m.reqRows[i+1:]...)
			return r, nil
		}
	}
	return MembershipRequest{}, domain.ErrNotFound
}

// InTx の試験用の実装は、変更を戻さない（トランザクションの戻りは pg の試験で確かめる）。
func (m *memStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (m *memStore) SearchPeople(_ context.Context, q string, limit int) ([]PersonHit, error) {
	var out []PersonHit
	for _, p := range m.people {
		if strings.Contains(p.DisplayName, q) || strings.Contains(p.Email, q) {
			out = append(out, p)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memStore) PersonTerm(_ context.Context, p, y uuid.UUID) (domain.Term, error) {
	t, ok := m.terms[[2]uuid.UUID{p, y}]
	if !ok {
		return domain.Term{}, domain.ErrNotFound
	}
	return t, nil
}

func TestPersonTermValidationAndYears(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year := uuid.New()
	person := uuid.New()
	if err := svc.SetPersonTerm(ctx, person, year, domain.Term{Grade: 2}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("年度がないのに書けた: %v", err)
	}
	st.years[year] = true
	if err := svc.SetPersonTerm(ctx, person, year, domain.Term{Grade: 6}); !errors.Is(err, domain.ErrTermInvalid) {
		t.Fatalf("学年 6: %v", err)
	}
	if err := svc.SetPersonTerm(ctx, person, year, domain.Term{Grade: 3, ClassName: "A"}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.PersonTermOf(ctx, person, year)
	if err != nil || got.Grade != 3 || got.ClassName != "A" {
		t.Fatalf("読み出し: %+v %v", got, err)
	}
}

func TestGradeRuleOnRegistration(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	shop := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: shop, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop,
		Participation: domain.Participation{Status: domain.Applied}})
	young, senior := uuid.New(), uuid.New()
	_ = svc.SetPersonTerm(ctx, young, year, domain.Term{Grade: 2})
	_ = svc.SetPersonTerm(ctx, senior, year, domain.Term{Grade: 3})

	// 1・2年生の模擬店は止めない（登録は運営側で管理。ユーザーの判断）
	if err := svc.AddMembership(ctx, shop, young, domain.RoleSeller); err != nil {
		t.Fatalf("2年生の模擬店は止めない: %v", err)
	}
	if got := ruleOf(t, svc.AddMembership(ctx, shop, young, domain.RoleRepresentative)); got != "shop-representative-grade" {
		t.Fatalf("2年生の模擬店の代表者: %s", got)
	}
	if err := svc.AddMembership(ctx, shop, senior, domain.RoleRepresentative); err != nil {
		t.Fatalf("3年生の模擬店の代表者: %v", err)
	}
}

func TestReadyNeedsHeadcount(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	shop := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: shop, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop,
		Participation: domain.Participation{Status: domain.Applied}})
	for _, to := range []domain.Status{domain.Reviewing, domain.Confirmed, domain.Preparing} {
		if err := svc.ChangeStatus(ctx, shop, to, ""); err != nil {
			t.Fatal(err)
		}
	}
	add := func(role domain.Role, n int) {
		for i := 0; i < n; i++ {
			if err := svc.AddMembership(ctx, shop, uuid.New(), role); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(domain.RoleSeller, 2)
	add(domain.RoleCook, 4)
	if got := ruleOf(t, svc.ChangeStatus(ctx, shop, domain.Ready, "")); got != "headcount-seller-min" {
		t.Fatalf("販売が足りないのに出展可: %s", got)
	}
	if st.parts[shop].Status != domain.Preparing {
		t.Fatalf("失敗した遷移で状態が変わった: %s", st.parts[shop].Status)
	}
	// 人数が揃うと、人が出展可にできる（自動では変わらない。10-FR-31）
	add(domain.RoleSeller, 1)
	if err := svc.ChangeStatus(ctx, shop, domain.Ready, ""); err != nil {
		t.Fatalf("人数が揃ったのに出展可にできない: %v", err)
	}
}

func TestHeadcountRulesPerYear(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	shop := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: shop, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop,
		Participation: domain.Participation{Status: domain.Applied}})
	for _, to := range []domain.Status{domain.Reviewing, domain.Confirmed, domain.Preparing} {
		if err := svc.ChangeStatus(ctx, shop, to, ""); err != nil {
			t.Fatal(err)
		}
	}
	add := func(role domain.Role, n int) {
		for i := 0; i < n; i++ {
			if err := svc.AddMembership(ctx, shop, uuid.New(), role); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(domain.RoleSeller, 2)
	add(domain.RoleCook, 2)
	// 年度の設定で販売1名・調理2名に変えると、2名ずつでも出展可にできる（既定の3・4名より緩い）
	rules := []domain.HeadcountRule{{Role: domain.RoleSeller, Min: 1}, {Role: domain.RoleCook, Min: 2}}
	if err := svc.SetHeadcountRules(ctx, year, domain.KindShop, rules); err != nil {
		t.Fatal(err)
	}
	if err := svc.ChangeStatus(ctx, shop, domain.Ready, ""); err != nil {
		t.Fatalf("年度の設定の人数で出展可にならない: %v", err)
	}
	// 不正な規則（最少が最多より大きい）は保存しない
	bad := []domain.HeadcountRule{{Role: domain.RoleSeller, Min: 3, Max: 1}}
	if err := svc.SetHeadcountRules(ctx, year, domain.KindShop, bad); !errors.Is(err, domain.ErrHeadcountInvalid) {
		t.Fatalf("不正な規則が通った: %v", err)
	}
	// 空にすると既定に戻る
	if err := svc.SetHeadcountRules(ctx, year, domain.KindShop, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.headcountRules(ctx, year, domain.KindShop); len(got) != 2 || got[0].Min != 3 {
		t.Fatalf("既定に戻らない: %+v", got)
	}
}

func TestCopyParticipationToNextYear(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	y1, y2, org := uuid.New(), uuid.New(), uuid.New()
	st.years[y1], st.years[y2], st.orgs[org] = true, true, true
	src, err := svc.CreateParticipation(ctx, org, y1, domain.KindShop, "たこ焼き")
	if err != nil {
		t.Fatal(err)
	}
	// 前年の状態に関係なく、応募中として複製される
	st.parts[src].Status = domain.Rejected
	dst, err := svc.CopyParticipation(ctx, src, y2)
	if err != nil {
		t.Fatal(err)
	}
	got := st.parts[dst]
	if got.Name != "たこ焼き" || got.Kind != domain.KindShop || got.OrganizationID != org || got.FiscalYearID != y2 || got.Status != domain.Applied {
		t.Fatalf("複製の中身: %+v", got)
	}
	// 同じ年度・種類の参加は二つ作れない（10-FR-21）
	_, err = svc.CopyParticipation(ctx, src, y1)
	if got := ruleOf(t, err); got != "duplicate-participation" {
		t.Fatalf("同じ年度に二つ: %s", got)
	}
}

func TestSearchPeople(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	st.people = []PersonHit{{ID: uuid.New(), DisplayName: "山田 太郎", Email: "yamada@example.test", Affiliation: "student"},
		{ID: uuid.New(), DisplayName: "佐藤 花子", Email: "sato@example.test", Affiliation: "teacher"}}
	hits, err := svc.SearchPeople(ctx, "山田", 10, false)
	if err != nil || len(hits) != 1 || hits[0].DisplayName != "山田 太郎" {
		t.Fatalf("名前で探す: %+v %v", hits, err)
	}
	if hits, _ := svc.SearchPeople(ctx, "example.test", 1, false); len(hits) != 1 {
		t.Fatalf("上限: %+v", hits)
	}
	if _, err := svc.SearchPeople(ctx, "", 10, false); ruleOf(t, err) != "invalid-search" {
		t.Fatalf("空の検索語: %v", err)
	}
}

func TestRuleExceptionForHeadcount(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, admin := uuid.New(), uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	shop := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: shop, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop,
		Participation: domain.Participation{Status: domain.Applied}})
	for _, to := range []domain.Status{domain.Reviewing, domain.Confirmed, domain.Preparing} {
		if err := svc.ChangeStatus(ctx, shop, to, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.AddMembership(ctx, shop, uuid.New(), domain.RoleCook); err != nil {
		t.Fatal(err)
	}
	// 理由がないと例外にできない
	if err := svc.GrantRuleException(ctx, admin, shop, "headcount-seller-min", " "); !errors.Is(err, domain.ErrReasonRequired) {
		t.Fatalf("理由なし: %v", err)
	}
	// 人数のルール以外は例外にできない
	if err := svc.GrantRuleException(ctx, admin, shop, "exclusive-role", "理由"); ruleOf(t, err) != "invalid-exception" {
		t.Fatalf("対象外のルール: %v", err)
	}
	// 例外がないと、販売・調理の不足で出展可にならない
	if got := ruleOf(t, svc.ChangeStatus(ctx, shop, domain.Ready, "")); got != "headcount-seller-min" {
		t.Fatalf("例外の前: %s", got)
	}
	if err := svc.GrantRuleException(ctx, admin, shop, "headcount-seller-min", "初日だけ販売を2名で回す"); err != nil {
		t.Fatal(err)
	}
	// 販売の例外のあとは、次に足りない調理で止まる
	if got := ruleOf(t, svc.ChangeStatus(ctx, shop, domain.Ready, "")); got != "headcount-cook-min" {
		t.Fatalf("販売の例外のあと: %s", got)
	}
}

func TestRemoveMembershipKeepsARepresentative(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	p := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop,
		Participation: domain.Participation{Status: domain.Applied}})
	rep, sel := uuid.New(), uuid.New()
	_ = st.AddMembership(ctx, Membership{ID: rep, ParticipationID: p, PersonID: uuid.New(), Role: domain.RoleRepresentative})
	_ = st.AddMembership(ctx, Membership{ID: sel, ParticipationID: p, PersonID: uuid.New(), Role: domain.RoleSeller})
	// 退会した代表者は、後任に数えない
	_ = st.AddMembership(ctx, Membership{ID: uuid.New(), ParticipationID: p, PersonID: uuid.New(), Role: domain.RoleRepresentative, Withdrawn: true})
	// 最後の代表者は外せない
	if got := ruleOf(t, svc.RemoveMembership(ctx, true, p, rep)); got != "representative-required" {
		t.Fatalf("最後の代表者: %s", got)
	}
	// 販売は外せる
	if err := svc.RemoveMembership(ctx, true, p, sel); err != nil {
		t.Fatal(err)
	}
	// 別の参加の所属は外せない
	if err := svc.RemoveMembership(ctx, true, uuid.New(), rep); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("別の参加: %v", err)
	}
	// 代表者が二人いれば一人は外せる
	rep2 := uuid.New()
	_ = st.AddMembership(ctx, Membership{ID: rep2, ParticipationID: p, PersonID: uuid.New(), Role: domain.RoleRepresentative})
	if err := svc.RemoveMembership(ctx, true, p, rep); err != nil {
		t.Fatalf("代表者が二人いるのに外せない: %v", err)
	}
}

func TestChangeMembershipRole(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	p, person := uuid.New(), uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop,
		Participation: domain.Participation{Status: domain.Applied}})
	seller, cook := uuid.New(), uuid.New()
	_ = st.AddMembership(ctx, Membership{ID: seller, ParticipationID: p, PersonID: person, Role: domain.RoleSeller})
	_ = st.AddMembership(ctx, Membership{ID: cook, ParticipationID: p, PersonID: person, Role: domain.RoleCook})
	// 同じ人が調理もしているので、販売から調理への変更は兼任になる（10-FR-41）
	if got := ruleOf(t, svc.ChangeMembershipRole(ctx, true, p, seller, domain.RoleCook)); got != "duplicate-role" {
		t.Fatalf("調理への変更: %s", got)
	}
	// 学年による資格（10-FR-43）: 模擬店の代表者は3年生以上
	if err := st.SavePersonTerm(ctx, person, year, domain.Term{Grade: 2}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := ruleOf(t, svc.ChangeMembershipRole(ctx, true, p, seller, domain.RoleRepresentative)); got != "shop-representative-grade" {
		t.Fatalf("学年の資格: %s", got)
	}
	// 学年が合えば、問題のない役割への変更は通る（1・2年の本科の出店は別の規則で止まる）
	if err := st.SavePersonTerm(ctx, person, year, domain.Term{Grade: 4}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := svc.ChangeMembershipRole(ctx, true, p, seller, domain.RoleMember); err != nil {
		t.Fatal(err)
	}
	// 最後の代表者は降格できない
	rep := uuid.New()
	_ = st.AddMembership(ctx, Membership{ID: rep, ParticipationID: p, PersonID: uuid.New(), Role: domain.RoleRepresentative})
	if got := ruleOf(t, svc.ChangeMembershipRole(ctx, true, p, rep, domain.RoleMember)); got != "representative-required" {
		t.Fatalf("最後の代表者の降格: %s", got)
	}
}

func TestRosterAcrossParticipations(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	y1, y2, org, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st.years[y1], st.years[y2], st.orgs[org], st.orgs[other] = true, true, true, true
	exhibit, shop, otherShop := uuid.New(), uuid.New(), uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: exhibit, OrganizationID: org, FiscalYearID: y1, Kind: domain.KindExhibit, Name: "展示", Participation: domain.Participation{Status: domain.Applied}})
	_ = st.CreateParticipation(ctx, Participation{ID: shop, OrganizationID: org, FiscalYearID: y1, Kind: domain.KindShop, Name: "店", Participation: domain.Participation{Status: domain.Applied}})
	_ = st.CreateParticipation(ctx, Participation{ID: otherShop, OrganizationID: other, FiscalYearID: y1, Kind: domain.KindShop, Name: "他", Participation: domain.Participation{Status: domain.Applied}})
	person := uuid.New()
	st.people = []PersonHit{{ID: person, DisplayName: "山田 太郎", Email: "y@example.test"}}
	_ = st.AddMembership(ctx, Membership{ID: uuid.New(), ParticipationID: exhibit, PersonID: person, Role: domain.RoleMember})
	_ = st.AddMembership(ctx, Membership{ID: uuid.New(), ParticipationID: shop, PersonID: person, Role: domain.RoleSeller})
	_ = st.AddMembership(ctx, Membership{ID: uuid.New(), ParticipationID: otherShop, PersonID: uuid.New(), Role: domain.RoleSeller})
	rows, err := svc.Roster(ctx, org, y1)
	if err != nil || len(rows) != 2 {
		t.Fatalf("名簿の行数: %d %v", len(rows), err)
	}
	for _, r := range rows {
		if r.DisplayName != "山田 太郎" {
			t.Fatalf("名前が入らない: %+v", r)
		}
	}
	if rows, _ := svc.Roster(ctx, org, y2); len(rows) != 0 {
		t.Fatalf("別の年度が混ざった: %+v", rows)
	}
	if _, err := svc.Roster(ctx, uuid.New(), y1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない団体: %v", err)
	}
}

func TestRosterVisibility(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	shop := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: shop, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Name: "店",
		Participation: domain.Participation{Status: domain.Applied}})
	rep, sel := uuid.New(), uuid.New()
	_ = st.AddMembership(ctx, Membership{ID: uuid.New(), ParticipationID: shop, PersonID: rep, Role: domain.RoleRepresentative})
	_ = st.AddMembership(ctx, Membership{ID: uuid.New(), ParticipationID: shop, PersonID: sel, Role: domain.RoleSeller})
	if _, err := svc.RosterFor(ctx, rep, false, org, year); err != nil {
		t.Fatalf("代表者が見られない: %v", err)
	}
	if _, err := svc.RosterFor(ctx, sel, false, org, year); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("販売の人が見られた: %v", err)
	}
	if _, err := svc.RosterFor(ctx, uuid.New(), true, org, year); err != nil {
		t.Fatalf("管理者が見られない: %v", err)
	}
}

func TestPriorRecordsShowLastYearsStops(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	y1, y2, org := uuid.New(), uuid.New(), uuid.New()
	st.years[y1], st.years[y2], st.orgs[org] = true, true, true
	st.yearNo = map[uuid.UUID]int{y1: 1, y2: 2}
	old := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: old, OrganizationID: org, FiscalYearID: y1, Kind: domain.KindShop, Name: "店",
		Participation: domain.Participation{Status: domain.Suspended, StatusReason: "衛生の指摘"}})
	now := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: now, OrganizationID: org, FiscalYearID: y2, Kind: domain.KindShop, Name: "店",
		Participation: domain.Participation{Status: domain.Applied}})
	recs, err := svc.PriorRecords(ctx, now)
	if err != nil || len(recs) != 1 || recs[0].Reason != "衛生の指摘" || recs[0].FiscalYearNumber != 1 {
		t.Fatalf("前年の停止: %+v %v", recs, err)
	}
}

func TestMembershipRequestApproveAndReject(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	p := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Name: "店",
		Participation: domain.Participation{Status: domain.Applied}})
	rep, stranger, a, b := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st.mems = append(st.mems, Membership{ID: uuid.New(), ParticipationID: p, PersonID: rep, Role: domain.RoleRepresentative})
	st.msStudent = map[uuid.UUID]bool{a: true, b: true}
	_ = st.AddMembershipRequest(ctx, p, a, now)
	_ = st.AddMembershipRequest(ctx, p, b, now.Add(time.Minute))

	// 代表者でない人は、一覧も承認もできない
	if _, err := svc.ListMembershipRequests(ctx, stranger, false, p); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("代表者でない人が一覧を見た: %v", err)
	}
	reqs, err := svc.ListMembershipRequests(ctx, rep, false, p)
	if err != nil || len(reqs) != 2 {
		t.Fatalf("一覧: %+v %v", reqs, err)
	}
	// 承認すると所属になり、申請は消える
	if _, err := svc.ApproveMembershipRequest(ctx, stranger, false, p, reqs[0].ID, domain.RoleMember); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("代表者でない人が承認した: %v", err)
	}
	if _, err := svc.ApproveMembershipRequest(ctx, rep, false, p, reqs[0].ID, domain.RoleMember); err != nil {
		t.Fatalf("承認: %v", err)
	}
	if reqs, _ := svc.ListMembershipRequests(ctx, rep, false, p); len(reqs) != 1 {
		t.Fatalf("承認後の申請: %+v", reqs)
	}
	// 承認済みの申請は、もう承認できない
	if _, err := svc.ApproveMembershipRequest(ctx, rep, false, p, reqs[0].ID, domain.RoleMember); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("消えた申請を承認できた: %v", err)
	}
	// 断ると、申請は消えるが所属は増えない
	left, _ := svc.ListMembershipRequests(ctx, rep, false, p)
	if err := svc.RejectMembershipRequest(ctx, rep, false, p, left[0].ID); err != nil {
		t.Fatalf("断る: %v", err)
	}
	if reqs, _ := svc.ListMembershipRequests(ctx, rep, false, p); len(reqs) != 0 {
		t.Fatalf("断った後の申請: %+v", reqs)
	}
}

func TestMembershipRequestAdminCanManage(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, p, a := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	_ = st.CreateParticipation(ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Name: "店",
		Participation: domain.Participation{Status: domain.Applied}})
	st.msStudent = map[uuid.UUID]bool{a: true}
	_ = st.AddMembershipRequest(ctx, p, a, time.Now())
	reqs, err := svc.ListMembershipRequests(ctx, uuid.New(), true, p)
	if err != nil || len(reqs) != 1 {
		t.Fatalf("管理者が一覧を見られない: %+v %v", reqs, err)
	}
	if _, err := svc.ApproveMembershipRequest(ctx, uuid.New(), true, p, reqs[0].ID, domain.RoleMember); err != nil {
		t.Fatalf("管理者が承認できない: %v", err)
	}
}

type recordingEvents struct{ topics []string }

func (r *recordingEvents) Publish(_ context.Context, topic string, _ uuid.UUID, _ any) error {
	r.topics = append(r.topics, topic)
	return nil
}

// 10-FR-32: 不採択・停止は代表者への通知の元を残す。ほかの変更は残さない。
func TestStopAndRejectRecordNotice(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	ev := &recordingEvents{}
	svc := &Service{Store: st, Now: time.Now, Events: ev}
	id := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: id, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}})
	if err := svc.ChangeStatus(ctx, id, domain.Reviewing, ""); err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 0 {
		t.Fatalf("審査への変更で通知: %v", ev.topics)
	}
	if err := svc.ChangeStatus(ctx, id, domain.Rejected, "書類の不備"); err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 1 || ev.topics[0] != TopicParticipationStopped {
		t.Fatalf("不採択の通知: %v", ev.topics)
	}
}

// 10-FR-32: 出展可も代表者への通知の元を残す。
func TestReadyRecordsNotice(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	ev := &recordingEvents{}
	svc := &Service{Store: st, Now: time.Now, Events: ev}
	id := uuid.New()
	_ = st.CreateParticipation(ctx, Participation{ID: id, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Preparing}})
	if err := svc.ReadyDespiteShortage(ctx, id); err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 1 || ev.topics[0] != TopicParticipationReady {
		t.Fatalf("出展可の通知: %v", ev.topics)
	}
}

func (m *memStore) PersonIDByEmail(_ context.Context, email string) (uuid.UUID, error) {
	for _, p := range m.people {
		if p.Email == email {
			return p.ID, nil
		}
	}
	return uuid.Nil, domain.ErrNotFound
}

func (m *memStore) ParticipationRefsOf(_ context.Context, orgID, yearID uuid.UUID) ([]ParticipationRef, error) {
	var out []ParticipationRef
	for _, p := range m.parts {
		if p.OrganizationID == orgID && p.FiscalYearID == yearID {
			out = append(out, ParticipationRef{ID: p.ID, Kind: p.Kind, Name: p.Name})
		}
	}
	return out, nil
}

func (m *memStore) SearchActiveUsers(context.Context, uuid.UUID, string, int) ([]MemberHit, error) {
	return nil, nil
}

func TestPreviewImportClassifiesRows(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, p := uuid.New(), uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	_ = st.CreateParticipation(ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Name: "店A",
		Participation: domain.Participation{Status: domain.Applied}})
	rep, ok, lead := uuid.New(), uuid.New(), uuid.New()
	st.mems = append(st.mems, Membership{ID: uuid.New(), ParticipationID: p, PersonID: rep, Role: domain.RoleRepresentative})
	st.people = []PersonHit{
		{ID: rep, Email: "rep@example.test"}, {ID: ok, Email: "ok@example.test"}, {ID: lead, Email: "lead@example.test"},
	}
	st.terms = map[[2]uuid.UUID]domain.Term{{lead, year}: {Grade: 0}}

	rows := []ImportRow{
		{Line: 2, Participation: "店A", Role: "member", Email: "ok@example.test"},
		{Line: 3, Participation: "店A", Role: "member", Email: "nobody@example.test"},
		{Line: 4, Participation: "存在しない店", Role: "member", Email: "ok@example.test"},
		{Line: 5, Participation: "店A", Role: "representative", Email: "lead@example.test"},
		{Line: 6, Participation: "店A", Role: "member", Email: "rep@example.test"},
		{Line: 7, Participation: "店A", Role: "member", Email: "ok@example.test"},
		{Line: 8, Participation: "店A", Role: "wizard", Email: "ok@example.test"},
	}
	got, err := svc.PreviewImport(ctx, true, org, year, rows)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"add", "unknown-person", "conflict", "rule-violation", "conflict", "conflict", "conflict"}
	for i, w := range want {
		if got[i].Action != w {
			t.Fatalf("行%d: %s（理由 %s）、want %s", got[i].Line, got[i].Action, got[i].Reason, w)
		}
	}
	// 管理者でなければ、代表者でも取り込めない
	if _, err := svc.PreviewImport(ctx, false, org, year, rows); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない人が取込を見た: %v", err)
	}
}

// 取込の書き込み: 全部が追加・変わらないなら書く。一行でも衝突なら何も書かない（10-FR-60）。
func TestApplyImportWritesOnlyWhenAllClear(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, p := uuid.New(), uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	_ = st.CreateParticipation(ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Name: "店A",
		Participation: domain.Participation{Status: domain.Applied}})
	rep, a, b := uuid.New(), uuid.New(), uuid.New()
	st.mems = append(st.mems, Membership{ID: uuid.New(), ParticipationID: p, PersonID: rep, Role: domain.RoleRepresentative})
	st.people = []PersonHit{{ID: rep, Email: "rep@example.test"}, {ID: a, Email: "a@example.test"}, {ID: b, Email: "b@example.test"}}

	// 一行が不明な人なので、何も書かない
	bad := []ImportRow{
		{Line: 2, Participation: "店A", Role: "member", Email: "a@example.test"},
		{Line: 3, Participation: "店A", Role: "member", Email: "nobody@example.test"},
	}
	if _, applied, err := svc.ApplyImport(ctx, true, org, year, bad); err != nil || applied {
		t.Fatalf("衝突があるのに書いた: applied=%v %v", applied, err)
	}
	if n := len(st.mems); n != 1 {
		t.Fatalf("衝突の取込で所属が増えた: %d", n)
	}
	// 全部が追加できるなら、書く
	good := []ImportRow{
		{Line: 2, Participation: "店A", Role: "member", Email: "a@example.test"},
		{Line: 3, Participation: "店A", Role: "member", Email: "b@example.test"},
	}
	if _, applied, err := svc.ApplyImport(ctx, true, org, year, good); err != nil || !applied {
		t.Fatalf("書けない: applied=%v %v", applied, err)
	}
	if n := len(st.mems); n != 3 {
		t.Fatalf("取込後の所属の数: %d", n)
	}
}

func (m *memStore) CreateImportJob(_ context.Context, j ImportJob) error {
	m.jobs = append(m.jobs, j)
	return nil
}

func (m *memStore) ClaimImportJob(_ context.Context) (ImportJob, error) {
	for i := range m.jobs {
		if m.jobs[i].Status == JobQueued {
			m.jobs[i].Status = JobRunning
			return m.jobs[i], nil
		}
	}
	return ImportJob{}, domain.ErrNotFound
}

func (m *memStore) FinishImportJob(_ context.Context, id uuid.UUID, status string, result []ImportPreviewRow, errMsg string) error {
	for i := range m.jobs {
		if m.jobs[i].ID == id {
			m.jobs[i].Status, m.jobs[i].Result, m.jobs[i].Error, m.jobs[i].CSV = status, result, errMsg, ""
		}
	}
	return nil
}

func (m *memStore) ImportJobByID(_ context.Context, id uuid.UUID) (ImportJob, error) {
	for _, j := range m.jobs {
		if j.ID == id {
			return j, nil
		}
	}
	return ImportJob{}, domain.ErrNotFound
}

// 取込ジョブ: 依頼 → ワーカーが書く → 終わったら CSV は消え、依頼した人だけが結果を見られる（10-FR-61）。
func TestImportJobRunsOnceAndHidesCSV(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, p := uuid.New(), uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	_ = st.CreateParticipation(ctx, Participation{ID: p, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Name: "店A",
		Participation: domain.Participation{Status: domain.Applied}})
	rep, a, other := uuid.New(), uuid.New(), uuid.New()
	st.mems = append(st.mems, Membership{ID: uuid.New(), ParticipationID: p, PersonID: rep, Role: domain.RoleRepresentative})
	st.people = []PersonHit{{ID: a, Email: "a@example.test"}}
	csv := "参加,種類,氏名,メール,役割\n店A,shop,山田,a@example.test,member\n"

	id, err := svc.EnqueueImport(ctx, rep, true, org, year, csv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ImportJobFor(ctx, other, false, id); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("依頼していない人が見た: %v", err)
	}
	if did, err := svc.WorkImportQueue(ctx); err != nil || !did {
		t.Fatalf("ワーカーが取らない: %v %v", did, err)
	}
	if did, _ := svc.WorkImportQueue(ctx); did {
		t.Fatal("同じ取込を二度処理した")
	}
	j, err := svc.ImportJobFor(ctx, rep, false, id)
	if err != nil || j.Status != JobApplied || j.CSV != "" || len(j.Result) != 1 {
		t.Fatalf("終わった取込: %+v %v", j, err)
	}
	if n := len(st.mems); n != 2 {
		t.Fatalf("取込で所属が増えていない: %d", n)
	}
}

func (m *memStore) FiscalYearDeadline(_ context.Context, id uuid.UUID) (*time.Time, error) {
	if !m.years[id] {
		return nil, domain.ErrNotFound
	}
	return m.deadlines[id], nil
}

func (m *memStore) SetFiscalYearDeadline(_ context.Context, id uuid.UUID, d *time.Time) error {
	if m.deadlines == nil {
		m.deadlines = map[uuid.UUID]*time.Time{}
	}
	m.deadlines[id] = d
	return nil
}

// 応募の締切（10-FR-33）: 締切の後は応募も複製もできない。締切がなければできる。
func TestApplicationDeadlineBlocksLateApplications(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	year, org := uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true

	if _, err := svc.CreateParticipation(ctx, org, year, domain.KindShop, "店"); err != nil {
		t.Fatalf("締切がないのに応募できない: %v", err)
	}
	past := now.Add(-time.Hour)
	if err := svc.SetApplicationDeadline(ctx, year, &past); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateParticipation(ctx, org, year, domain.KindStage, "舞台"); !errors.Is(err, domain.ErrDeadlinePassed) {
		t.Fatalf("締切の後に応募できた: %v", err)
	}
	future := now.Add(time.Hour)
	if err := svc.SetApplicationDeadline(ctx, year, &future); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateParticipation(ctx, org, year, domain.KindStage, "舞台"); err != nil {
		t.Fatalf("締切の前に応募できない: %v", err)
	}
	if err := svc.SetApplicationDeadline(ctx, uuid.New(), nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない年度に締切: %v", err)
	}
}

// 参加への招待を受けた人は、その参加の役割の所属になる。二度目は何もしない（10-FR-50）。
func TestGrantFromInvitation(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, pid := uuid.New(), uuid.New(), uuid.New()
	st.orgs[org] = true
	_ = st.CreateParticipation(ctx, Participation{ID: pid, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Participation: domain.Participation{Status: domain.Applied}})
	person := uuid.New()

	if got := ruleOf(t, svc.GrantFromInvitation(ctx, pid, person, "owner")); got != "invalid-role" {
		t.Fatalf("知らない役割: %s", got)
	}
	if err := svc.GrantFromInvitation(ctx, pid, person, "cook"); err != nil {
		t.Fatal(err)
	}
	if err := svc.GrantFromInvitation(ctx, pid, person, "cook"); err != nil {
		t.Fatalf("二度目は冪等であるべき: %v", err)
	}
	ms, err := st.Memberships(ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].Role != domain.RoleCook {
		t.Fatalf("所属: %+v", ms)
	}

	// 10-FR-50・51: 代表者と管理者だけが招待を出せる
	other := uuid.New()
	if ok, _ := svc.CanInviteTo(ctx, other, false, pid); ok {
		t.Fatal("所属のない人が招待を出せた")
	}
	if ok, _ := svc.CanInviteTo(ctx, other, true, pid); !ok {
		t.Fatal("管理者が招待を出せない")
	}
}

// 代表者に関わる変更（なる・変える・外す・抜ける・申請の承認・一括・取込）は管理者だけ。後任がいても同じ（10-FR-53）。
func TestRepresentativeChangesAreAdminOnly(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, pid := uuid.New(), uuid.New(), uuid.New()
	st.orgs[org] = true
	_ = st.CreateParticipation(ctx, Participation{ID: pid, OrganizationID: org, FiscalYearID: year, Kind: domain.KindStage, Participation: domain.Participation{Status: domain.Applied}})
	add := func(role domain.Role) (person, membership uuid.UUID) {
		t.Helper()
		person = uuid.New()
		membership, err := svc.AddMembershipBy(ctx, true, pid, person, role)
		if err != nil {
			t.Fatal(err)
		}
		return person, membership
	}
	rep, repM := add(domain.RoleRepresentative)
	_, rep2M := add(domain.RoleRepresentative)
	_, memM := add(domain.RoleMember)
	const want = "representative-admin-only"
	_, addErr := svc.AddMembershipBy(ctx, false, pid, uuid.New(), domain.RoleRepresentative)
	if err := st.AddMembershipRequest(ctx, pid, uuid.New(), time.Now()); err != nil {
		t.Fatal(err)
	}
	reqs, err := svc.ListMembershipRequests(ctx, rep, false, pid)
	if err != nil || len(reqs) != 1 {
		t.Fatalf("申請: %v %v", reqs, err)
	}
	_, approveErr := svc.ApproveMembershipRequest(ctx, rep, false, pid, reqs[0].ID, domain.RoleRepresentative)
	for name, err := range map[string]error{
		"自分で抜ける":     svc.LeaveMembership(ctx, false, rep, pid, repM),
		"ほかの代表者を外す":  svc.RemoveMembership(ctx, false, pid, rep2M),
		"代表者をやめる":    svc.ChangeMembershipRole(ctx, false, pid, repM, domain.RoleMember),
		"構成員を代表者にする": svc.ChangeMembershipRole(ctx, false, pid, memM, domain.RoleRepresentative),
		"代表者を登録する":   addErr,
		"代表者として承認する": approveErr,
	} {
		if got := ruleOf(t, err); got != want {
			t.Errorf("%s: %s（期待 %s）", name, got, want)
		}
	}
	if ms, _ := st.Memberships(ctx, pid); len(ms) != 3 {
		t.Fatalf("所属が変わった: %+v", ms)
	}
	if reqs, _ := svc.ListMembershipRequests(ctx, rep, false, pid); len(reqs) != 1 {
		t.Fatal("断った承認で、申請が消えた")
	}
	// 代表者以外の変更は、これまでどおり代表者ができる
	if err := svc.ChangeMembershipRole(ctx, false, pid, memM, domain.RolePerformer); err != nil {
		t.Fatalf("構成員の役割: %v", err)
	}
	// 管理者は代表者を代えられる
	if err := svc.RemoveMembership(ctx, true, pid, repM); err != nil {
		t.Fatalf("管理者が代表者を外す: %v", err)
	}
}

// 構成員は自分の所属から抜けられる。ほかの人の所属は抜けられない。代表者は抜けられない（10-FR-53）。
func TestLeaveMembership(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	year, org, pid := uuid.New(), uuid.New(), uuid.New()
	st.orgs[org] = true
	_ = st.CreateParticipation(ctx, Participation{ID: pid, OrganizationID: org, FiscalYearID: year, Kind: domain.KindExhibit, Participation: domain.Participation{Status: domain.Applied}})
	rep, mem := uuid.New(), uuid.New()
	repM, err := svc.RegisterMembership(ctx, pid, rep, domain.RoleRepresentative)
	if err != nil {
		t.Fatal(err)
	}
	memM, err := svc.RegisterMembership(ctx, pid, mem, domain.RoleMember)
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.LeaveMembership(ctx, false, rep, pid, memM); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ほかの人の所属を抜けた: %v", err)
	}
	if got := ruleOf(t, svc.LeaveMembership(ctx, true, rep, pid, repM)); got != "representative-required" {
		t.Fatalf("最後の代表者: %s", got)
	}
	if err := svc.LeaveMembership(ctx, false, mem, pid, memM); err != nil {
		t.Fatalf("構成員が自分を抜ける: %v", err)
	}
	ms, _ := st.Memberships(ctx, pid)
	if len(ms) != 1 || ms[0].PersonID != rep {
		t.Fatalf("所属: %+v", ms)
	}
}

// 10-FR-12: 学籍番号は管理者にだけ返す。
func TestSearchPeopleHidesStudentNoFromNonAdmins(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	st.people = []PersonHit{{ID: uuid.New(), DisplayName: "山田 太郎", Email: "yamada@example.test", Affiliation: "student", StudentNo: "2401"}}
	hits, err := svc.SearchPeople(ctx, "山田", 10, false)
	if err != nil || len(hits) != 1 || hits[0].StudentNo != "" {
		t.Fatalf("管理者でない人には見せない: %+v %v", hits, err)
	}
	hits, err = svc.SearchPeople(ctx, "山田", 10, true)
	if err != nil || len(hits) != 1 || hits[0].StudentNo != "2401" {
		t.Fatalf("管理者には見せる: %+v %v", hits, err)
	}
}

// MyParticipations と ParticipationMembers は、テストの fake では使わない（pg の結果を HTTP のテストで確かめる）。
func (m *memStore) MyParticipations(_ context.Context, _ uuid.UUID) ([]MyParticipation, error) {
	return nil, nil
}

func (m *memStore) ParticipationMembers(_ context.Context, _ uuid.UUID) ([]ParticipationMember, error) {
	return nil, nil
}

func (m *memStore) CurrentFiscalYearID(_ context.Context) (uuid.UUID, error) {
	if m.currentYear == uuid.Nil {
		return uuid.Nil, domain.ErrNotFound
	}
	return m.currentYear, nil
}

func (m *memStore) LockPersonParticipations(context.Context, uuid.UUID) error { return nil }

func (m *memStore) LockParticipation(_ context.Context, id uuid.UUID) error {
	if _, ok := m.parts[id]; !ok {
		return domain.ErrNotFound
	}
	return nil
}

func (m *memStore) HasPosShop(_ context.Context, id uuid.UUID) (bool, error) {
	return m.posShops[id], nil
}

// DeleteParticipation は参加と、そのCASCADE（所属・申請）を消す
func (m *memStore) DeleteParticipation(_ context.Context, id uuid.UUID) error {
	if _, ok := m.parts[id]; !ok {
		return domain.ErrNotFound
	}
	delete(m.parts, id)
	kept := m.mems[:0]
	for _, x := range m.mems {
		if x.ParticipationID != id {
			kept = append(kept, x)
		}
	}
	m.mems = kept
	return nil
}

func (m *memStore) OrganizationHasParticipations(_ context.Context, orgID uuid.UUID) (bool, error) {
	for _, p := range m.parts {
		if p.OrganizationID == orgID {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) DeleteOrganization(_ context.Context, id uuid.UUID) error {
	if !m.orgs[id] {
		return domain.ErrNotFound
	}
	delete(m.orgs, id)
	return nil
}
