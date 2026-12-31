package pg

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/sessions"
)

// 試験の DB は services/system の移行（person と person_microsoft）を使う（TEST_DATABASE_URL が要る）。

type recAudit struct {
	mu     sync.Mutex
	events []auditport.Event
}

func (r *recAudit) Record(_ context.Context, e auditport.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
	return nil
}

func (r *recAudit) all() []auditport.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]auditport.Event(nil), r.events...)
}

const (
	tenantA = "11111111-2222-3333-4444-555555555555"
	tenantB = "22222222-2222-3333-4444-555555555555"
	oidA    = "aaaaaaaa-0000-0000-0000-000000000001"
	oidB    = "aaaaaaaa-0000-0000-0000-000000000002"
)

func newLogins(t *testing.T) (*sessions.Logins, *recAudit, func(email, status string) uuid.UUID, struct{}) {
	t.Helper()
	pool := testdb.NewWith(t, testdb.Migrations(t))
	r := tx.NewRunner(pool)
	rec := &recAudit{}
	st := NewStore(r)
	l := &sessions.Logins{Store: st, Runner: r, Clock: clock.System{}, Audit: rec}
	person := func(email, status string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		if _, err := pool.Exec(context.Background(),
			`INSERT INTO person (id, email, display_name, affiliation, status, is_admin) VALUES ($1, $2, $3, 'student', $4, false)`,
			id, email, "名前", status); err != nil {
			t.Fatal(err)
		}
		return id
	}
	return l, rec, person, struct{}{}
}

func TestEmailLinkTheFirstTimeIsRecordedWithoutEmailOrOID(t *testing.T) {
	l, rec, person, _ := newLogins(t)
	p := person("student@nara-k.ac.jp", "active")
	res, got, err := l.LinkByEmail(context.Background(), "student@nara-k.ac.jp", tenantA, oidA, principal.Meta{RequestID: "r1"})
	if err != nil || res != principal.LinkDone || got != p {
		t.Fatalf("初回の結び付け: %v %v %v", res, got, err)
	}
	found, ok, err := l.PersonByMicrosoft(context.Background(), tenantA, oidA)
	if err != nil || !ok || found != p {
		t.Fatalf("結び付いた人を読める: %v %v %v", found, ok, err)
	}
	evs := rec.all()
	if len(evs) != 1 || evs[0].Action != "identity.microsoft.link" || evs[0].ResourceID != p.String() {
		t.Fatalf("操作履歴: %+v", evs)
	}
	dump := evs[0].ResourceID + " " + evs[0].Reason
	for k, v := range evs[0].Changes {
		dump += " " + k + "=" + toS(v)
	}
	if strings.Contains(dump, oidA) || strings.Contains(strings.ToLower(dump), "student@") {
		t.Fatalf("操作履歴に oid かメールがある: %s", dump)
	}
	if !strings.Contains(dump, tenantA) {
		t.Fatalf("操作履歴には tid を残す: %s", dump)
	}
}

func toS(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func TestPersonWithAnotherOIDIsConflict(t *testing.T) {
	l, _, person, _ := newLogins(t)
	person("a@nara-k.ac.jp", "active")
	if res, _, err := l.LinkByEmail(context.Background(), "a@nara-k.ac.jp", tenantA, oidA, principal.Meta{}); err != nil || res != principal.LinkDone {
		t.Fatalf("1回目: %v %v", res, err)
	}
	res, _, err := l.LinkByEmail(context.Background(), "a@nara-k.ac.jp", tenantA, oidB, principal.Meta{})
	if err != nil || res != principal.LinkConflict {
		t.Fatalf("別の oid は衝突: %v %v", res, err)
	}
}

// テナントを替えると oid も変わる。前のテナントの結び付きがある人も、同じ人として結び付け直す。
func TestPersonLinkedInOldTenantIsRelinkedInNewTenant(t *testing.T) {
	ctx := context.Background()
	l, _, person, _ := newLogins(t)
	p := person("move@nara.kosen-ac.jp", "active")
	if err := l.Link(ctx, p, tenantA, oidA, principal.Meta{}); err != nil {
		t.Fatal(err)
	}
	res, got, err := l.LinkByEmail(ctx, "move@nara.kosen-ac.jp", tenantB, oidB, principal.Meta{})
	if err != nil || res != principal.LinkDone || got != p {
		t.Fatalf("新しいテナントで結び付け直す: %v %v %v", res, got, err)
	}
	if found, ok, err := l.PersonByMicrosoft(ctx, tenantB, oidB); err != nil || !ok || found != p {
		t.Fatalf("新しい tid + oid で引ける: %v %v %v", found, ok, err)
	}
	// 新しいテナントの中では、別の oid を結び付けない
	if res, _, err := l.LinkByEmail(ctx, "move@nara.kosen-ac.jp", tenantB, oidA, principal.Meta{}); err != nil || res != principal.LinkConflict {
		t.Fatalf("同じテナントの別の oid は衝突: %v %v", res, err)
	}
}

func TestInactivePersonIsNotLinkedByEmail(t *testing.T) {
	l, rec, person, _ := newLogins(t)
	person("s@nara-k.ac.jp", "suspended")
	res, _, err := l.LinkByEmail(context.Background(), "s@nara-k.ac.jp", tenantA, oidA, principal.Meta{})
	if err != nil || res != principal.LinkInactive {
		t.Fatalf("停止中の人は結び付けない: %v %v", res, err)
	}
	if _, ok, _ := l.PersonByMicrosoft(context.Background(), tenantA, oidA); ok {
		t.Fatal("結び付いてはいけない")
	}
	if len(rec.all()) != 0 {
		t.Fatal("結び付けなければ操作履歴も残さない")
	}
}

func TestNoMatchingEmailIsNone(t *testing.T) {
	l, _, _, _ := newLogins(t)
	res, _, err := l.LinkByEmail(context.Background(), "nobody@nara-k.ac.jp", tenantA, oidA, principal.Meta{})
	if err != nil || res != principal.LinkNone {
		t.Fatalf("一致しない: %v %v", res, err)
	}
}

// 同時の初回ログインで、同じ人に二つの oid が結び付かないこと（人の行の FOR UPDATE）。
func TestConcurrentFirstLoginsLinkOnlyOne(t *testing.T) {
	l, _, person, _ := newLogins(t)
	person("c@nara-k.ac.jp", "active")
	var wg sync.WaitGroup
	results := make([]principal.LinkResult, 2)
	errs := make([]error, 2)
	for i, oid := range []string{oidA, oidB} {
		wg.Add(1)
		go func(i int, oid string) {
			defer wg.Done()
			results[i], _, errs[i] = l.LinkByEmail(context.Background(), "c@nara-k.ac.jp", tenantA, oid, principal.Meta{})
		}(i, oid)
	}
	wg.Wait()
	done, conflict := 0, 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("エラー: %v", errs[i])
		}
		switch results[i] {
		case principal.LinkDone:
			done++
		case principal.LinkConflict:
			conflict++
		}
	}
	if done != 1 || conflict != 1 {
		t.Fatalf("結び付きは一つだけ（done=%d conflict=%d）", done, conflict)
	}
}

func TestLinkRefusesOIDAlreadyUsedByAnotherPerson(t *testing.T) {
	l, _, person, _ := newLogins(t)
	a := person("x@nara-k.ac.jp", "active")
	b := person("y@nara-k.ac.jp", "active")
	if err := l.Link(context.Background(), a, tenantA, oidA, principal.Meta{}); err != nil {
		t.Fatal(err)
	}
	if err := l.Link(context.Background(), b, tenantA, oidA, principal.Meta{}); err != principal.ErrLinkConflict {
		t.Fatalf("同じ oid を別の人に結び付けない: %v", err)
	}
}

// 役割 hr_app（RLS の役割）でも、ログインの前の結び付けが動くこと。
func TestLinkWorksAsAppRole(t *testing.T) {
	pool := testdb.NewWith(t, testdb.Migrations(t))
	id := uuid.New()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO person (id, email, display_name, affiliation, status, is_admin) VALUES ($1, 'app@nara-k.ac.jp', 'x', 'student', 'active', false)`, id); err != nil {
		t.Fatal(err)
	}
	app := testdb.NewAppRole(t, pool)
	r := tx.NewRunner(app)
	l := &sessions.Logins{Store: NewStore(r), Runner: r, Clock: clock.System{}, Audit: &recAudit{}}
	res, got, err := l.LinkByEmail(context.Background(), "app@nara-k.ac.jp", tenantA, oidA, principal.Meta{})
	if err != nil || res != principal.LinkDone || got != id {
		t.Fatalf("hr_app で結び付ける: %v %v %v", res, got, err)
	}
}
