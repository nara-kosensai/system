package app_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/app"
)

// 代理操作（SPEC-09）を、行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる。
// 管理者が一般の人（団体の代表者）として操作し、見え方・監査・禁止の操作・終わり方を見る。
func TestImpersonationHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	str := func(sql string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin2@example.test', '別の管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('rep@example.test', '代表', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('plain@example.test', '一般', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('stopped@example.test', '停止中', now() - interval '1 hour')`)
	exec(`UPDATE person SET status = 'suspended' WHERE email = 'stopped@example.test'`)
	fy, org, p := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9304, '今年度', true)`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', 'A店')`, p, org, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, p)

	adminID := str(`SELECT id::text FROM person WHERE email = 'admin@example.test'`)
	admin2ID := str(`SELECT id::text FROM person WHERE email = 'admin2@example.test'`)
	repID := str(`SELECT id::text FROM person WHERE email = 'rep@example.test'`)
	plainID := str(`SELECT id::text FROM person WHERE email = 'plain@example.test'`)
	stoppedID := str(`SELECT id::text FROM person WHERE email = 'stopped@example.test'`)

	login := func(email string) *client {
		t.Helper()
		c := newClient(t, ts)
		if res, _ := c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email}); res.StatusCode != 200 {
			t.Fatalf("dev-login %s: %d", email, res.StatusCode)
		}
		return c
	}
	// 管理者が、代理操作のための提要（追加項目の定義）を用意する
	admin := login("admin@example.test")
	def := map[string]any{"schema": map[string]any{"type": "object", "properties": map[string]any{
		"cook": map[string]any{"type": "boolean", "title": "調理"}}}, "uiSchema": map[string]any{}}
	if r := wsCall(t, admin, "PUT", "/api/v1/fiscal-years/"+fy.String()+"/participation-extra-schemas/shop", nil, def); r.status != 204 {
		t.Fatalf("追加項目の定義: %d %s", r.status, r.body)
	}

	anon := newClient(t, ts)
	plain := login("plain@example.test")
	start := func(c *client, id string) int {
		t.Helper()
		return wsCall(t, c, "POST", "/api/v1/admin/people/"+id+"/impersonate", nil, nil).status
	}

	// ---- 開始できない人 ----
	if got := start(anon, repID); got != 401 {
		t.Errorf("未ログインの開始: %d（期待 401）", got)
	}
	if got := start(plain, repID); got != 403 {
		t.Errorf("一般の人の開始: %d（期待 403）", got)
	}
	if r := wsCall(t, admin, "POST", "/api/v1/admin/people/"+adminID+"/impersonate", nil, nil); r.status != 409 || !strings.Contains(string(r.body), "self") {
		t.Errorf("自分自身への開始: %d %s（期待 409 self）", r.status, r.body)
	}
	if got := start(admin, uuid.New().String()); got != 404 {
		t.Errorf("存在しない人への開始: %d（期待 404）", got)
	}
	if r := wsCall(t, admin, "POST", "/api/v1/admin/people/"+stoppedID+"/impersonate", nil, nil); r.status != 409 || !strings.Contains(string(r.body), "person-inactive") {
		t.Errorf("停止中の人への開始: %d %s（期待 409 person-inactive）", r.status, r.body)
	}

	// ---- 代表者として開始し、見え方を確かめる ----
	if got := start(admin, repID); got != 204 {
		t.Fatalf("代表者としての開始: %d（期待 204）", got)
	}
	me := wsCall(t, admin, "GET", "/api/v1/me", nil, nil)
	if !strings.Contains(string(me.body), `"id":"`+repID+`"`) || !strings.Contains(string(me.body), `"impersonator":{"id":"`+adminID+`"`) {
		t.Errorf("GET /me（代表者と元の管理者）: %s", me.body)
	}
	legacy := wsCall(t, admin, "GET", "/api/me", nil, nil)
	if legacy.status != 200 || !strings.Contains(string(legacy.body), `"impersonator":{"id":"`+adminID+`"`) || !strings.Contains(string(legacy.body), `"email":"rep@example.test"`) {
		t.Errorf("GET /api/me（代表者と元の管理者）: %d %s", legacy.status, legacy.body)
	}
	if r := wsCall(t, admin, "GET", "/api/v1/me/participations", nil, nil); r.status != 200 || !strings.Contains(string(r.body), "A店") {
		t.Errorf("代表者の団体の一覧: %d %s", r.status, r.body)
	}
	if r := wsCall(t, admin, "GET", "/api/v1/admin/dual-control", nil, nil); r.status != 403 || strings.Contains(string(r.body), "impersonation-forbidden") {
		t.Errorf("管理者だけの操作（代表者の立場）: %d %s（期待 403）", r.status, r.body)
	}

	// ---- 代表者として書き込む。個別の監査には元の管理者が残り、代理操作の記録も残る ----
	ext := wsCall(t, admin, "GET", "/api/v1/participations/"+p.String()+"/extra", nil, nil)
	if ext.status != 200 {
		t.Fatalf("追加項目の読み込み: %d %s", ext.status, ext.body)
	}
	var extView struct {
		Version float64 `json:"version"`
	}
	if err := json.Unmarshal(ext.body, &extView); err != nil {
		t.Fatal(err)
	}
	version := strconv.Itoa(int(extView.Version))
	put := wsCall(t, admin, "PUT", "/api/v1/participations/"+p.String()+"/extra", map[string]string{"If-Match": `"` + version + `"`},
		map[string]any{"data": map[string]any{"cook": true}})
	if put.status != 200 {
		t.Fatalf("代表者としての追加項目の保存: %d %s", put.status, put.body)
	}
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action = 'participation.extra.update' AND actor_person_id = $1 AND changes->>'impersonated_by' = $2`, repID, adminID); n != 1 {
		t.Errorf("個別の監査（代表者が行い、impersonated_by が管理者）: %d 件", n)
	}
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action = 'identity.impersonate.act' AND actor_person_id = $1 AND resource_id = $2 AND changes->>'operation' = 'saveParticipationExtra'`, adminID, repID); n != 1 {
		t.Errorf("代理操作の記録（管理者が行い、GET は記録しない）: %d 件", n)
	}
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action = 'identity.impersonate.act'`); n != 1 {
		t.Errorf("代理操作の記録の件数（GET と開始は含まない）: %d 件（期待 1）", n)
	}
	res, err := auditpg.NewVerifier(tx.NewRunner(pool)).Verify(ctx, time.Now().AddDate(1, 0, 0))
	if err != nil || !res.OK {
		t.Errorf("監査の連鎖の検証: %+v %v", res, err)
	}

	// ---- 終わると、管理者に戻る ----
	if r := wsCall(t, admin, "DELETE", "/api/v1/me/impersonation", nil, nil); r.status != 204 {
		t.Fatalf("代理操作の終了: %d %s", r.status, r.body)
	}
	me = wsCall(t, admin, "GET", "/api/v1/me", nil, nil)
	if !strings.Contains(string(me.body), `"id":"`+adminID+`"`) || strings.Contains(string(me.body), "impersonator") {
		t.Errorf("終了後の GET /me: %s", me.body)
	}
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action = 'identity.impersonate.stop' AND actor_person_id = $1 AND resource_id = $2`, adminID, repID); n != 1 {
		t.Errorf("終了の監査: %d 件", n)
	}

	// ---- 終了せずにログアウトすると、管理者のセッションも失効する ----
	logout := login("admin@example.test")
	if got := start(logout, repID); got != 204 {
		t.Fatalf("ログアウト前の開始: %d", got)
	}
	if r := wsCall(t, logout, "POST", "/api/v1/auth/logout", nil, nil); r.status >= 500 {
		t.Fatalf("代理操作の中のログアウト: %d %s", r.status, r.body)
	}
	if r := wsCall(t, logout, "GET", "/api/v1/me", nil, nil); r.status != 401 {
		t.Errorf("ログアウトのあとの GET /me: %d（期待 401）", r.status)
	}
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action = 'identity.logout' AND actor_person_id = $1`, adminID); n < 1 {
		t.Errorf("ログアウトの監査は管理者の操作として残る: %d 件", n)
	}

	// ---- 相手が停止されたら、管理者に戻る ----
	stopper := login("admin@example.test")
	if got := start(stopper, plainID); got != 204 {
		t.Fatalf("一般の人としての開始: %d", got)
	}
	exec(`UPDATE person SET status = 'suspended' WHERE id = $1`, plainID)
	if r := wsCall(t, stopper, "GET", "/api/v1/me", nil, nil); !strings.Contains(string(r.body), `"id":"`+adminID+`"`) || strings.Contains(string(r.body), "impersonator") {
		t.Errorf("相手の停止のあとの GET /me: %s", r.body)
	}
	// 停止が解けても、代理操作は勝手に再開しない
	exec(`UPDATE person SET status = 'active' WHERE id = $1`, plainID)
	var acting int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM session_acting WHERE person_id = $1`, plainID).Scan(&acting); err != nil || acting != 0 {
		t.Errorf("停止のあとに残った代理操作の行: %d %v", acting, err)
	}

	// ---- 元の管理者の権限が外れたら、相手として振る舞えない ----
	demoted := login("admin@example.test")
	if got := start(demoted, plainID); got != 204 {
		t.Fatalf("権限を外す前の開始: %d", got)
	}
	exec(`UPDATE person SET is_admin = false WHERE id = $1`, adminID)
	if r := wsCall(t, demoted, "GET", "/api/v1/me", nil, nil); r.status != 200 || !strings.Contains(string(r.body), `"id":"`+adminID+`"`) || strings.Contains(string(r.body), "impersonator") {
		t.Errorf("権限を外したあとの GET /me: %d %s", r.status, r.body)
	}
	exec(`UPDATE person SET is_admin = true WHERE id = $1`, adminID)

	// ---- 別の管理者として代理操作している間は、禁止の操作が 403 になる ----
	other := login("admin@example.test")
	if got := start(other, admin2ID); got != 204 {
		t.Fatalf("別の管理者としての開始: %d", got)
	}
	forbidden := []struct {
		name, method, path string
		body               any
	}{
		{"二者承認", "POST", "/api/v1/admin/dual-control/" + uuid.New().String() + "/approve", nil},
		{"操作履歴", "GET", "/api/v1/admin/audit-events", nil},
		{"代理操作の開始", "POST", "/api/v1/admin/people/" + repID + "/impersonate", nil},
		{"通知の購読", "POST", "/api/v1/inbox/push-subscriptions", map[string]any{"endpoint": "https://push.example.test/x", "p256dh": "p", "auth": "a"}},
		{"停止（step-up）", "POST", "/api/v1/admin/people/" + repID + "/suspend", nil},
	}
	for _, c := range forbidden {
		r := wsCall(t, other, c.method, c.path, nil, c.body)
		if r.status != 403 || !strings.Contains(string(r.body), "impersonation-forbidden") {
			t.Errorf("%s: %d %s（期待 403 impersonation-forbidden）", c.name, r.status, r.body)
		}
	}
	// 途中で代理操作を終えても、管理者の立場には戻れる
	if r := wsCall(t, other, "DELETE", "/api/v1/me/impersonation", nil, nil); r.status != 204 {
		t.Errorf("別の管理者の代理操作の終了: %d", r.status)
	}
}

// 禁止の操作は、すべて OpenAPI に実在する（綴り違いで素通りしないように）。
func TestImpersonationForbiddenOpsExist(t *testing.T) {
	rules, err := app.ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	ops := app.ImpersonationForbiddenOps()
	if len(ops) == 0 {
		t.Fatal("禁止の操作が一つもない")
	}
	for _, op := range ops {
		if _, ok := rules[op]; !ok {
			t.Errorf("禁止の操作 %s が OpenAPI にない", op)
		}
	}
	// 一覧の鍵は生成した名前（PascalCase）。代表の例が OpenAPI にあることも確かめる
	for _, op := range []string{"StartImpersonation", "ApproveDualControl", "ListAuditEvents", "SubscribeInboxPush", "ConfirmSubmission"} {
		if _, ok := rules[op]; !ok {
			t.Errorf("%s が OpenAPI にない", op)
		}
	}
}
