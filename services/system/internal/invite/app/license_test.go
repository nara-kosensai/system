package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/invite/domain"
)

// fakeRoster は組の名簿の口のテスト用の実装（名簿に足した記録）。
type fakeRoster struct {
	added []string // 組:人:役職
}

func (r *fakeRoster) AddFromInvite(_ context.Context, group string, person uuid.UUID, title string, _ time.Time) error {
	r.added = append(r.added, group+":"+person.String()+":"+title)
	return nil
}

// 組（執行部・放送部）のリンクも、作る・見る・取り消すのは管理者だけ（2026-12-28 の決定）。
func TestGroupLinksAreAdminOnly(t *testing.T) {
	f := newFixture(t)
	f.svc.Licenses = &fakeRoster{}
	member := &port.Principal{PersonID: f.person("member@example.test", false)}
	ctx := context.Background()

	exec := domain.NewLink{Affiliation: "student", ExpiresAt: f.clk.Now().Add(time.Hour), LicenseGroup: "executive",
		LicenseTitle: "副会長"}
	link, err := f.svc.Create(ctx, f.admin, exec, f.m)
	if err != nil {
		t.Fatalf("admin creates executive link: %v", err)
	}
	if _, err := f.svc.Create(ctx, member, exec, f.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("member creates = %v, want not allowed", err)
	}
	if _, err := f.svc.List(ctx, member); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("member lists = %v, want not allowed", err)
	}
	if err := f.svc.Revoke(ctx, member, link.ID, f.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("member revokes = %v, want not allowed", err)
	}
	// 高実は招待の属性にならない（検査で止まる）
	cm := exec
	cm.LicenseGroup = "committee"
	if _, err := f.svc.Create(ctx, f.admin, cm, f.m); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("committee link = %v, want invalid", err)
	}
}

// 同じ人（すでにいる人）が組のリンクで登録すると、名簿の行が増えるだけで、人は増えない（二重の人を作らない）。
func TestExistingPersonJoiningGroupLinkAddsRosterRow(t *testing.T) {
	f := newFixture(t)
	ros := &fakeRoster{}
	f.svc.Licenses = ros
	ctx := context.Background()
	link, err := f.svc.Create(ctx, f.admin, domain.NewLink{Affiliation: "student", ExpiresAt: f.clk.Now().Add(time.Hour),
		LicenseGroup: "executive", LicenseTitle: "書記"}, f.m)
	if err != nil {
		t.Fatal(err)
	}
	existing := f.person("existing@example.test", false)
	created, err := f.svc.Join(ctx, link.ID.String(), existing, "existing@example.test", "既存", f.m)
	if err != nil {
		t.Fatalf("existing person joins: %v", err)
	}
	if created {
		t.Fatal("existing person reported as newly created")
	}
	if len(ros.added) != 1 {
		t.Fatalf("roster adds = %v, want one", ros.added)
	}
	if n := f.count(`SELECT count(*) FROM person WHERE id = $1`, existing); n != 1 {
		t.Fatalf("person rows = %d", n)
	}
}

// 参加のリンクは、もうその役割で入っている人の所属を変えない。組の名簿には入らない。
func TestExistingPersonParticipationLinkKeepsRole(t *testing.T) {
	f := newFixture(t)
	ros := &fakeRoster{}
	f.svc.Licenses = ros
	ctx := context.Background()
	link := f.newLink(func(n *domain.NewLink) { n.ParticipationID, n.Role = strp(f.part), "member" })
	created, err := f.svc.Join(ctx, link.ID.String(), f.rep.PersonID, "rep@example.test", "代表", f.m)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if created || len(ros.added) != 0 {
		t.Fatalf("participation link changed existing person: created=%v roster=%v", created, ros.added)
	}
}

func (f *fixture) count(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.pool.QueryRow(f.ctx, q, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}
