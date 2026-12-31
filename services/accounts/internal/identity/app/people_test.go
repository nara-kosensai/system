package app_test

import (
	"errors"
	"testing"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// 人を名前かメールで探す。管理者だけ。退会した人は出ない。2文字未満・100文字超は断る。
func TestSearchPeopleForAdminsOnly(t *testing.T) {
	e := newEnv(t)
	admin := insertPerson(t, e, "admin-search@example.test")
	mizuno := insertPerson(t, e, "mizuno@example.test")
	gone := insertPerson(t, e, "gone@example.test")
	if _, err := e.pool.Exec(e.ctx, `UPDATE account SET display_name = '水野 花子', status = 'active' WHERE id = $1`, mizuno); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE account SET display_name = '水野 退会', status = 'withdrawn' WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	pr := principal(admin)

	hits, err := e.svc.SearchPeople(e.ctx, pr, "水野")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != mizuno || hits[0].Name != "水野 花子" {
		t.Fatalf("name search: %+v", hits)
	}
	hits, err = e.svc.SearchPeople(e.ctx, pr, "MIZUNO@example")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != mizuno {
		t.Fatalf("email search (case-insensitive): %+v", hits)
	}
	// 退会した人は出ない
	if hits, _ := e.svc.SearchPeople(e.ctx, pr, "水野 退会"); len(hits) != 0 {
		t.Fatalf("withdrawn person found: %+v", hits)
	}
	// % と _ は、そのままの文字として探す（全件にはならない）
	if hits, _ := e.svc.SearchPeople(e.ctx, pr, "%%"); len(hits) != 0 {
		t.Fatalf("LIKE wildcard matched: %+v", hits)
	}

	if _, err := e.svc.SearchPeople(e.ctx, pr, "a"); !errors.Is(err, domain.ErrSearchQuery) {
		t.Fatalf("one character: %v", err)
	}
	long := make([]rune, 101)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := e.svc.SearchPeople(e.ctx, pr, string(long)); !errors.Is(err, domain.ErrSearchQuery) {
		t.Fatalf("too long: %v", err)
	}
	member := insertPerson(t, e, "member-search@example.test")
	if _, err := e.svc.SearchPeople(e.ctx, &port.Principal{PersonID: member}, "水野"); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("non-admin search: %v", err)
	}
	if _, err := e.svc.SearchPeople(e.ctx, nil, "水野"); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("no principal: %v", err)
	}
}
