package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/system/internal/org/domain"
)

// 旧 Hono の manager.test.ts のうち代表者・副代表者・直属の規則の写し（16-FR-02）

type memStore struct {
	depts   []domain.Department
	persons []domain.Person
	lead    domain.Leadership
	sets    int
}

func (m *memStore) Departments(context.Context) ([]domain.Department, error) { return m.depts, nil }
func (m *memStore) Units(context.Context) ([]domain.Unit, error)             { return nil, nil }
func (m *memStore) Persons(context.Context) ([]domain.Person, error)         { return m.persons, nil }
func (m *memStore) Leadership(context.Context) (domain.Leadership, error)    { return m.lead, nil }
func (m *memStore) SetLeadership(_ context.Context, l domain.Leadership) error {
	m.lead = l
	m.sets++
	return nil
}

type noTx struct{}

func (noTx) Run(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type memAudit struct{ events []auditport.Event }

func (a *memAudit) Record(_ context.Context, e auditport.Event) error {
	a.events = append(a.events, e)
	return nil
}

func newOrgFixture() (*Service, *memStore, *memAudit) {
	st := &memStore{}
	for i := 1; i <= 5; i++ {
		st.persons = append(st.persons, domain.Person{ID: i, Name: "人" + string(rune('A'+i-1))})
	}
	au := &memAudit{}
	return &Service{Store: st, Runner: noTx{}, Audit: au}, st, au
}

func ptr[T any](v T) *T { return &v }

func TestSetLeadershipRules(t *testing.T) {
	cases := []struct {
		name     string
		in       domain.Leadership
		wantCode string // "" は成功
		want     domain.Leadership
	}{
		{
			name: "代表者だけ設定、空にする（副代表者・直属も空）",
			in:   domain.Leadership{RepresentativeID: ptr(1)},
			want: domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{}},
		},
		{
			name:     "代表者がいないのに副代表者は置けない",
			in:       domain.Leadership{DeputyIDs: []int{2}},
			wantCode: "representative_required",
		},
		{
			name:     "代表者がいないのに直属は置けない",
			in:       domain.Leadership{DirectReports: []domain.DirectReport{{UserID: 2}}},
			wantCode: "representative_required",
		},
		{
			name:     "代表者を副代表者にはできない",
			in:       domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{1}},
			wantCode: "deputy_is_representative",
		},
		{
			name:     "代表者を直属にはできない",
			in:       domain.Leadership{RepresentativeID: ptr(1), DirectReports: []domain.DirectReport{{UserID: 1}}},
			wantCode: "direct_report_is_representative",
		},
		{
			name:     "副代表者を直属にはできない",
			in:       domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{2}, DirectReports: []domain.DirectReport{{UserID: 2}}},
			wantCode: "direct_report_is_deputy",
		},
		{
			name: "同じ副代表者が重なっていれば一人として数える",
			in:   domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{2, 2, 3}},
			want: domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{2, 3}},
		},
		{
			name: "同じ直属が重なっていれば最初のものだけ残す（役目も最初のもの）",
			in: domain.Leadership{RepresentativeID: ptr(1), DirectReports: []domain.DirectReport{
				{UserID: 4, Title: ptr("課長")}, {UserID: 4, Title: ptr("班長")},
			}},
			want: domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{},
				DirectReports: []domain.DirectReport{{UserID: 4, Title: ptr("課長")}}},
		},
		{
			name: "役目は前後の空白を落とし、空なら無し",
			in: domain.Leadership{RepresentativeID: ptr(1), DirectReports: []domain.DirectReport{
				{UserID: 4, Title: ptr("  課長  ")}, {UserID: 5, Title: ptr("   ")},
			}},
			want: domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{},
				DirectReports: []domain.DirectReport{{UserID: 4, Title: ptr("課長")}, {UserID: 5}}},
		},
		{
			name: "役目は 50 文字まで（50 は通る）",
			in: domain.Leadership{RepresentativeID: ptr(1), DirectReports: []domain.DirectReport{
				{UserID: 4, Title: ptr(strings.Repeat("長", 50))},
			}},
			want: domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{},
				DirectReports: []domain.DirectReport{{UserID: 4, Title: ptr(strings.Repeat("長", 50))}}},
		},
		{
			name:     "役目が 51 文字は形が合わない",
			in:       domain.Leadership{RepresentativeID: ptr(1), DirectReports: []domain.DirectReport{{UserID: 4, Title: ptr(strings.Repeat("長", 51))}}},
			wantCode: "invalid",
		},
		{
			name:     "いない人は unknown_user",
			in:       domain.Leadership{RepresentativeID: ptr(99)},
			wantCode: "unknown_user",
		},
		{
			name:     "0 以下の番号は形が合わない",
			in:       domain.Leadership{RepresentativeID: ptr(0)},
			wantCode: "invalid",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, st, au := newOrgFixture()
			got, err := svc.SetLeadership(context.Background(), Actor{}, c.in)
			if c.wantCode != "" {
				var le *LeadershipError
				if !errors.As(err, &le) || le.Code != c.wantCode {
					t.Fatalf("err = %v, want code %s", err, c.wantCode)
				}
				// 失敗したら何も保存しない
				if st.sets != 0 || len(au.events) != 0 {
					t.Errorf("失敗なのに保存・記録した（sets=%d events=%d）", st.sets, len(au.events))
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if !reflect.DeepEqual(got, c.want) || !reflect.DeepEqual(st.lead, c.want) {
				t.Errorf("got %+v / saved %+v, want %+v", got, st.lead, c.want)
			}
			if len(au.events) != 1 || au.events[0].Action != "settings.org_leadership" {
				t.Errorf("audit = %+v", au.events)
			}
		})
	}
}

func TestSetLeadershipClearingKeepsNoSavedChangesOnFailure(t *testing.T) {
	svc, st, _ := newOrgFixture()
	ctx := context.Background()
	if _, err := svc.SetLeadership(ctx, Actor{}, domain.Leadership{RepresentativeID: ptr(1), DeputyIDs: []int{2}}); err != nil {
		t.Fatal(err)
	}
	// 失敗した更新は、前に保存したものを消さない（旧 Hono の「保存されたものは残る」）
	if _, err := svc.SetLeadership(ctx, Actor{}, domain.Leadership{DeputyIDs: []int{3}}); err == nil {
		t.Fatal("代表者なしの副代表者は失敗するはず")
	}
	if st.lead.RepresentativeID == nil || *st.lead.RepresentativeID != 1 || !reflect.DeepEqual(st.lead.DeputyIDs, []int{2}) {
		t.Errorf("前の保存が消えた: %+v", st.lead)
	}
}

// 組織図の名前の並びは、旧 Hono と同じ日本語・数字の順（2番 は 10番 より前）
func TestChartNameOrderJapaneseNumeric(t *testing.T) {
	svc, st, _ := newOrgFixture()
	st.depts = []domain.Department{{ID: 1, Name: "総務部"}}
	st.persons = []domain.Person{
		{ID: 1, Name: "さとう", Roles: []domain.Role{{DepartmentID: 1, Kind: "general"}}},
		{ID: 2, Name: "あべ", Roles: []domain.Role{{DepartmentID: 1, Kind: "general"}}},
		{ID: 3, Name: "10番", Roles: []domain.Role{{DepartmentID: 1, Kind: "general"}}},
		{ID: 4, Name: "2番", Roles: []domain.Role{{DepartmentID: 1, Kind: "general"}}},
	}
	c, err := svc.Chart(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range c.Departments[0].Members {
		got = append(got, m.Name)
	}
	if !reflect.DeepEqual(got, []string{"2番", "10番", "あべ", "さとう"}) {
		t.Errorf("got %v", got)
	}
}
