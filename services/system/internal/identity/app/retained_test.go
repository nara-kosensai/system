package app_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"
	"github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
)

// retPerson は人を作る（所属・状態・管理者を指定して）
func retPerson(t *testing.T, e *env, email, affiliation, status string, admin bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO person (id, email, display_name, affiliation, status, is_admin) VALUES ($1, $2, '人', $3, $4, $5)`,
		id, email, affiliation, status, admin); err != nil {
		t.Fatal(err)
	}
	return id
}

// retFixtures は、次の年度（作成中・番号 2）と今の年度（session・番号 1）を作る
type retFixtures struct {
	next, current uuid.UUID
}

func newRetFixtures(t *testing.T, e *env) retFixtures {
	t.Helper()
	f := retFixtures{next: uuid.New(), current: uuid.New()}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO fiscal_year (id, number, name, status) VALUES ($1, 2, '次', 'prep'), ($2, 1, '今', 'session')`, f.next, f.current); err != nil {
		t.Fatal(err)
	}
	return f
}

// membership は団体と参加（年度ごと）を作り、人を所属（membership）で入れる
func (f retFixtures) membership(t *testing.T, e *env, person uuid.UUID, fy uuid.UUID) {
	t.Helper()
	org, part := uuid.New(), uuid.New()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '企画')`, part, org, fy); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), part, person); err != nil {
		t.Fatal(err)
	}
}

// staff は次の年度のスタッフの所属を作る
func (f retFixtures) staff(t *testing.T, e *env, person uuid.UUID, fy uuid.UUID) {
	t.Helper()
	dep := uuid.New()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO department (id, name) VALUES ($1, '部')`, dep); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) VALUES ($1, $2, $3, $4, 'member')`,
		uuid.New(), person, fy, dep); err != nil {
		t.Fatal(err)
	}
}

// fakePusher は送られた一覧を覚える
type fakePusher struct {
	calls int
	at    time.Time
	ids   []uuid.UUID
}

func (p *fakePusher) PutRetained(_ context.Context, at time.Time, ids []uuid.UUID) error {
	p.calls++
	p.at, p.ids = at, ids
	return nil
}

func idSet(ids []uuid.UUID) map[uuid.UUID]bool {
	m := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// 「まだ使う」一覧（KOS が accounts へ送る）は、年度末の休眠の対象の補集合になる（03-FR-72 の旧い規則どおり）。
// 対象は、学生・外部で、次の年度のスタッフも参加の所属もなく、招待を待っていない、有効な人だけ。
func TestRetainedIsTheComplementOfDormancyTargets(t *testing.T) {
	e := newEnv(t)
	admin := adminOf(t, e, adminEmail(t, e))
	f := newRetFixtures(t, e)

	targetPeople := map[string]uuid.UUID{
		"plain-student@example.test":  retPerson(t, e, "plain-student@example.test", "student", "active", false),
		"plain-external@example.test": retPerson(t, e, "plain-external@example.test", "external", "active", false),
		"only-this-year@example.test": retPerson(t, e, "only-this-year@example.test", "student", "active", false),
	}
	f.membership(t, e, targetPeople["only-this-year@example.test"], f.current)

	retainedPeople := map[string]uuid.UUID{
		"staff-external@example.test": retPerson(t, e, "staff-external@example.test", "external", "active", false),
		"member-student@example.test": retPerson(t, e, "member-student@example.test", "student", "active", false),
		"teacher@example.test":        retPerson(t, e, "teacher@example.test", "teacher", "active", false),
		"admin-student@example.test":  retPerson(t, e, "admin-student@example.test", "student", "active", true),
		"suspended@example.test":      retPerson(t, e, "suspended@example.test", "student", "suspended", false),
		"dormant@example.test":        retPerson(t, e, "dormant@example.test", "student", "dormant", false),
	}
	retainedPeople["admin@example.test"] = admin.PersonID
	f.staff(t, e, retainedPeople["staff-external@example.test"], f.next)
	f.membership(t, e, retainedPeople["member-student@example.test"], f.next)

	targets, err := e.svc.Dormancy(e.ctx, admin, f.next, true, e.m)
	if err != nil {
		t.Fatal(err)
	}
	wantTargets := map[uuid.UUID]bool{}
	for _, id := range targetPeople {
		wantTargets[id] = true
	}
	gotTargets := map[uuid.UUID]bool{}
	for _, p := range targets.People {
		gotTargets[p.PersonID] = true
	}
	if len(gotTargets) != len(wantTargets) {
		t.Fatalf("休眠の対象: got %d want %d", len(gotTargets), len(wantTargets))
	}
	for id := range wantTargets {
		if !gotTargets[id] {
			t.Fatalf("対象のはずの人が外れた: %v", id)
		}
	}

	push := &fakePusher{}
	res, err := e.svc.PushRetained(e.ctx, push)
	if err != nil {
		t.Fatal(err)
	}
	if res.Number != 2 || res.FiscalYear != f.next || res.Count != len(retainedPeople) || push.calls != 1 {
		t.Fatalf("送った一覧: %+v calls=%d", res, push.calls)
	}
	got := idSet(push.ids)
	for _, id := range retainedPeople {
		if !got[id] {
			t.Fatalf("一覧にいるはずの人がいない: %v", id)
		}
	}
	for id := range wantTargets {
		if got[id] {
			t.Fatalf("休眠の対象が一覧に入った: %v", id)
		}
	}
	if len(got) != len(retainedPeople) {
		t.Fatalf("一覧の件数: %d", len(got))
	}
	if push.at.IsZero() {
		t.Fatal("生成時刻がない")
	}
}

// 次の年度が作成中（prep）でなければ、一覧は送らない。一覧が空でも送らない。
func TestPushRetainedRefusesWithoutNextYearOrPeople(t *testing.T) {
	e := newEnv(t)
	f := newRetFixtures(t, e)
	push := &fakePusher{}
	if _, err := e.pool.Exec(e.ctx, `UPDATE fiscal_year SET status = 'session' WHERE id = $1`, f.next); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.PushRetained(e.ctx, push); !errors.Is(err, domain.ErrNotFound) || push.calls != 0 {
		t.Fatalf("次の年度がないのに送った: %v calls=%d", err, push.calls)
	}

	e2 := newEnv(t)
	newRetFixtures(t, e2)
	retPerson(t, e2, "only-target@example.test", "student", "active", false)
	push2 := &fakePusher{}
	if _, err := e2.svc.PushRetained(e2.ctx, push2); !errors.Is(err, app.ErrRetainedEmpty) || push2.calls != 0 {
		t.Fatalf("空の一覧を送った: %v calls=%d", err, push2.calls)
	}
}

// 送る先は accounts の内部 API（PUT・account:provision の token）。実際の client で、偽の accounts に送って中身を確かめる。
func TestPushRetainedPostsListToAccounts(t *testing.T) {
	e := newEnv(t)
	adminOf(t, e, adminEmail(t, e))
	newRetFixtures(t, e)
	keep := retPerson(t, e, "keep@example.test", "teacher", "active", false)
	_ = retPerson(t, e, "go@example.test", "student", "active", false)

	var (
		mu     sync.Mutex
		auth   string
		body   map[string]any
		status = http.StatusNoContent
	)
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL, "token_endpoint": srv.URL + "/oauth2/token"})
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-" + r.PostForm.Get("scope"), "expires_in": 3600, "token_type": "Bearer"})
	})
	mux.HandleFunc("/api/v1/internal/accounts/retained", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		auth = r.Method + " " + r.Header.Get("Authorization")
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(status)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	acc := accountsclient.New(accountsclient.Config{Issuer: srv.URL, ClientID: "hr-svc", Key: key, KeyID: "k1", HTTP: srv.Client()})

	res, err := e.svc.PushRetained(e.ctx, acc)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if auth != "PUT Bearer tok-accounts:account.provision" {
		t.Fatalf("呼び方: %q", auth)
	}
	// 送った中身: 教員と管理者（休眠の対象ではない）。学生（対象）は入らない
	ids, _ := body["personIds"].([]any)
	if len(ids) != res.Count || res.Count != 2 {
		t.Fatalf("送った件数: %d（body の件数 %d）", res.Count, len(ids))
	}
	seen := map[string]bool{}
	for _, v := range ids {
		seen[v.(string)] = true
	}
	if !seen[keep.String()] {
		t.Fatalf("教員が一覧にない: %v", body)
	}
	if _, err := time.Parse(time.RFC3339, body["generatedAt"].(string)); err != nil {
		t.Fatalf("生成時刻: %v", err)
	}
}

// adminEmail は管理者（旧 users の行を作る）の宛先
func adminEmail(t *testing.T, e *env) string {
	t.Helper()
	e.user(t, "admin@example.test", true, true)
	return "admin@example.test"
}
