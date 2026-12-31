package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestParticipationRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()

	year, org, person := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, year); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateOrganization(ctx, app.Organization{ID: org, Name: "2年1組", Kind: "class"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'p@example.test', '人', 'student')`, person); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if err := s.CreateParticipation(ctx, app.Participation{ID: id, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop, Name: "焼きそば",
		Participation: domain.Participation{Status: domain.Applied}}); err != nil {
		t.Fatal(err)
	}

	p, err := s.Participation(ctx, id)
	if err != nil || p.Status != domain.Applied || p.Name != "焼きそば" || p.Kind != domain.KindShop {
		t.Fatalf("読み出し: %+v %v", p, err)
	}
	if err := p.Transition(domain.Reviewing, ""); err != nil {
		t.Fatal(err)
	}
	if err := p.Transition(domain.Suspended, ""); err == nil {
		t.Fatal("審査中から停止は、理由なしでも通ってはいけない")
	}
	if err := s.SaveStatus(ctx, p, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Participation(ctx, id)
	if got.Status != domain.Reviewing {
		t.Fatalf("保存後の状態 %s", got.Status)
	}

	if err := s.AddMembership(ctx, app.Membership{ID: uuid.New(), ParticipationID: id, PersonID: person, Role: domain.RoleSeller}); err != nil {
		t.Fatal(err)
	}
	ms, err := s.PersonMemberships(ctx, person, year)
	if err != nil || len(ms) != 1 || ms[0].OrganizationID != org || ms[0].Kind != domain.KindShop {
		t.Fatalf("人の所属: %+v %v", ms, err)
	}
	if _, err := s.Participation(ctx, uuid.New()); err != domain.ErrNotFound {
		t.Fatalf("見つからない: %v", err)
	}
}
