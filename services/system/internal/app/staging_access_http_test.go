package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
)

// fakeAccess は Cloudflare の Rule group の偽物。PUT は全体の置き換えとして扱う。
type fakeAccess struct {
	mu     sync.Mutex
	status int // 0 でなければ、この状態で断る
	puts   int
	group  map[string]any
}

func (f *fakeAccess) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Bearer test-token" || r.URL.Path != "/accounts/"+stagingAccount+"/access/groups/"+stagingGroup {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}],"result":null}`))
		return
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":1,"message":"x"}],"result":null}`))
		return
	}
	if r.Method == http.MethodPut {
		f.puts++
		f.group = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&f.group)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "result": f.group})
}

func (f *fakeAccess) set(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *fakeAccess) emails() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, i := range f.group["include"].([]any) {
		out = append(out, i.(map[string]any)["email"].(map[string]any)["email"].(string))
	}
	slices.Sort(out)
	return out
}

const (
	stagingAccount = "0123456789abcdef0123456789abcdef"
	stagingGroup   = "aa0a4aab-672b-4bdb-bc33-a59f1130a11f"
)

// TestStagingAccessHTTP は、ステージングに入れる人の変更が Cloudflare に写ることを、HTTP で通して確かめる（SPEC-26）。
func TestStagingAccessHTTP(t *testing.T) {
	cf := &fakeAccess{group: map[string]any{"name": "KOS staging", "include": []any{map[string]any{"email": map[string]any{"email": "old@example.test"}}},
		"exclude": []any{map[string]any{"geo": map[string]any{"country_code": "XX"}}}, "require": []any{}}}
	cfs := httptest.NewServer(cf)
	t.Cleanup(cfs.Close)
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app", "STAGING_ACCESS_GROUPS": "全ステージング=" + stagingGroup,
		"CLOUDFLARE_ACCOUNT_ID": stagingAccount, "CLOUDFLARE_ACCESS_TOKEN": "test-token", "CLOUDFLARE_API_URL": cfs.URL})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	for _, n := range []string{"a", "b"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $1, now() - interval '1 hour')`, n+"@example.test")
	}
	person := func(email string) string {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(t.Context(), `SELECT id FROM person WHERE email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id.String()
	}
	login := func(email string) *client {
		c := newClient(t, ts)
		if res, _ := c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email}); res.StatusCode != 200 {
			t.Fatalf("dev-login %s: %d", email, res.StatusCode)
		}
		return c
	}
	admin, member := login("admin@example.test"), login("a@example.test")
	a, b := person("a@example.test"), person("b@example.test")
	base := "/api/v1/staging-access/" + stagingGroup
	call := func(method, path string, want int) string {
		t.Helper()
		r := wsCall(t, admin, method, path, nil, nil)
		if r.status != want {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
		return string(r.body)
	}
	expect := func(want ...string) {
		t.Helper()
		if got := cf.emails(); !slices.Equal(got, want) {
			t.Fatalf("Cloudflare の一覧: %v（期待 %v）", got, want)
		}
	}
	// 定期の仕事（1分ごと）と同じことを、画面の「もう一度反映する」で行う
	sync := func() string { t.Helper(); return call("POST", base+"/sync", 200) }

	if r := wsCall(t, member, "PUT", base+"/members/"+a, nil, nil); r.status != 403 {
		t.Fatalf("管理者でない人が足せた: %d", r.status)
	}
	// 誰も足していないうちは、もとの一覧に触らない
	sync()
	expect("old@example.test")

	call("PUT", base+"/members/"+a, 200)
	call("PUT", base+"/members/"+b, 200)
	expect("a@example.test", "b@example.test")
	if cf.group["name"] != "KOS staging" || len(cf.group["exclude"].([]any)) != 1 {
		t.Fatalf("名前と exclude が変わった: %v", cf.group)
	}
	puts := cf.puts
	call("PUT", base+"/members/"+a, 200) // 変わらなければ送らない
	if cf.puts != puts {
		t.Fatal("変更がないのに送った")
	}
	call("PUT", base+"/members/"+uuid.NewString(), 404)
	call("PUT", "/api/v1/staging-access/"+uuid.NewString()+"/members/"+a, 404)

	// 停止した人は外れ、足すこともできない
	exec(`UPDATE person SET status = 'suspended' WHERE id = $1`, b)
	if body := sync(); !strings.Contains(body, `"active":false`) {
		t.Fatalf("停止中の印がない: %s", body)
	}
	expect("a@example.test")
	call("DELETE", base+"/members/"+b, 200)
	call("PUT", base+"/members/"+b, 409)

	// 失敗しても変更は残り、理由が出る。直れば反映される
	exec(`UPDATE person SET status = 'active' WHERE id = $1`, b)
	cf.set(http.StatusForbidden)
	if body := call("PUT", base+"/members/"+b, 200); !strings.Contains(body, `"syncError":"auth"`) || strings.Contains(body, "test-token") {
		t.Fatalf("失敗の理由: %s", body)
	}
	cf.set(0)
	if body := sync(); strings.Contains(body, "syncError") {
		t.Fatalf("直ったのに失敗のまま: %s", body)
	}
	expect("a@example.test", "b@example.test")

	// 人の統合: 両方が同じグループにいても、ぶつからない
	dup := uuid.New()
	exec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'dup@example.test', 'dup', 'student')`, dup)
	call("PUT", base+"/members/"+dup.String(), 200)
	run := tx.NewRunner(pool)
	if err := run.Run(tx.WithSystem(context.Background()), func(ctx context.Context) error {
		return (&idpg.Store{R: run}).MergePersons(ctx, uuid.MustParse(a), dup)
	}); err != nil {
		t.Fatal(err)
	}
	sync()
	expect("a@example.test", "b@example.test")

	// 全員を外すと、実在しない宛先だけになる（空にはしない）
	call("DELETE", base+"/members/"+a, 200)
	call("DELETE", base+"/members/"+b, 200)
	expect("nobody@kos.invalid")

	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE action LIKE 'staging_access.%'`).Scan(&n); err != nil || n != 7 {
		t.Fatalf("操作履歴: %d 件 %v", n, err)
	}
}
