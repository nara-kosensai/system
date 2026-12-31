package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// 旧 Hono の server/src/map/routes.test.ts を写す。旧 URL で Go が応答し、権限・検査・応答の形・通知が旧と同じことを確かめる。

const mapMarker = `{"kind":"aid","label":"救護","lng":135.7587,"lat":34.648,"buildingId":null,"level":null,"color":"#ff0000","postId":null}`

func mapJSON(s string) any {
	var v any
	_ = json.Unmarshal([]byte(s), &v)
	return v
}

// mapSetup は使い捨ての DB と、ワーカー（変更の通知の LISTEN）を動かしたサーバーを用意する。
func mapSetup(t *testing.T) (*client, *client, *client, *pgxpool.Pool, func(sql string, args ...any)) {
	t.Helper()
	ts, exec, pool := goAuthServerOpts(t, true)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('user@example.test', '一般', now() - interval '1 hour')`)
	// 運営データは所属のある人だけが見られる
	exec(`INSERT INTO license_group_member (person_id, group_code, title) SELECT id, 'executive', '一般' FROM person WHERE email = 'user@example.test'`)
	anon := newClient(t, ts)
	user := newClient(t, ts)
	user.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "user@example.test"})
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	return anon, user, admin, pool, exec
}

func TestMapOpsAccess(t *testing.T) {
	anon, user, _, _, _ := mapSetup(t)
	if res, _ := anon.do("GET", "/api/app/map/ops", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon ops = %d, want 401", res.StatusCode)
	}
	res, body := user.do("GET", "/api/app/map/ops", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("user ops = %d", res.StatusCode)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("ops cache-control = %q, want no-store", res.Header.Get("Cache-Control"))
	}
	if _, ok := body["layers"]; !ok {
		t.Errorf("ops has no layers: %v", body)
	}
}

func TestMapMarkersAdminAndUser(t *testing.T) {
	_, user, admin, pool, _ := mapSetup(t)
	created, cv := admin.doRaw("POST", "/api/admin/map/markers", mapMarker)
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %v", created.StatusCode, cv)
	}
	id := int(cv["id"].(float64))

	moved, mv := admin.doRaw("PUT", "/api/admin/map/markers/"+itoa(id),
		`{"kind":"aid","label":"救護","lng":135.76,"lat":34.648,"buildingId":"honkan","level":2,"color":"#ff0000","postId":null}`)
	if moved.StatusCode != http.StatusOK {
		t.Fatalf("update = %d %v", moved.StatusCode, mv)
	}

	res, list := user.doList("GET", "/api/app/map/markers")
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("list = %d cache=%q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	if len(list) != 1 || list[0]["id"].(float64) != float64(id) || list[0]["lng"].(float64) != 135.76 ||
		list[0]["level"].(float64) != 2 || list[0]["buildingId"] != "honkan" {
		t.Fatalf("list = %v", list)
	}

	if res, _ := admin.do("DELETE", "/api/admin/map/markers/"+itoa(id), nil); res.StatusCode != http.StatusOK {
		t.Fatalf("delete = %d", res.StatusCode)
	}
	if res, _ := admin.do("DELETE", "/api/admin/map/markers/"+itoa(id), nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("delete again = %d, want 404", res.StatusCode)
	}
	if res, _ := admin.doRaw("PUT", "/api/admin/map/markers/"+itoa(id), mapMarker); res.StatusCode != http.StatusNotFound {
		t.Fatalf("update missing = %d, want 404", res.StatusCode)
	}
	if res, _ := admin.do("DELETE", "/api/admin/map/markers/abc", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("non-numeric id = %d, want 404", res.StatusCode)
	}

	// 操作履歴は旧 Hono と同じ操作名で残る
	rows, err := pool.Query(context.Background(), `SELECT action FROM audit_event WHERE action LIKE 'map.marker.%' ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		actions = append(actions, a)
	}
	rows.Close()
	want := []string{"map.marker.create", "map.marker.update", "map.marker.delete"}
	if !reflect.DeepEqual(actions, want) {
		t.Errorf("audit = %v, want %v", actions, want)
	}
}

func TestMapWritesAreForAdminsOnly(t *testing.T) {
	anon, user, _, _, _ := mapSetup(t)
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/admin/map/markers", mapMarker},
		{"PUT", "/api/admin/map/markers/1", mapMarker},
		{"DELETE", "/api/admin/map/markers/1", ""},
	} {
		if res, _ := user.doRaw(c.method, c.path, c.body); res.StatusCode != http.StatusForbidden {
			t.Errorf("user %s %s = %d, want 403", c.method, c.path, res.StatusCode)
		}
		if res, _ := anon.doRaw(c.method, c.path, c.body); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("anon %s %s = %d, want 401", c.method, c.path, res.StatusCode)
		}
	}
	if res, _ := anon.do("GET", "/api/app/map/markers", nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anon list = %d, want 401", res.StatusCode)
	}
	if res, _ := anon.do("GET", "/api/app/map/events", nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anon events = %d, want 401", res.StatusCode)
	}
}

func TestMapRejectsBadInput(t *testing.T) {
	_, _, admin, pool, _ := mapSetup(t)
	post := func(body string) int {
		res, _ := admin.doRaw("POST", "/api/admin/map/markers", body)
		return res.StatusCode
	}
	for _, body := range []string{
		`{"kind":"bomb","label":"x","lng":1,"lat":1,"buildingId":null,"level":null,"color":null,"postId":null}`,
		`{"kind":"aid","label":"","lng":1,"lat":1,"buildingId":null,"level":null,"color":null,"postId":null}`,
		`{"kind":"aid","label":"x","lng":1,"lat":91,"buildingId":null,"level":null,"color":null,"postId":null}`,
		`{"kind":"aid","label":"x","lng":1,"lat":1,"buildingId":null,"level":null,"color":"red","postId":null}`,
		`{"kind":"aid","label":"x","lng":1,"lat":1,"buildingId":null,"level":null,"color":null,"postId":null`,
	} {
		if code := post(body); code != http.StatusBadRequest {
			t.Errorf("body %s = %d, want 400", body, code)
		}
	}
	if code := post(`{"kind":"aid","label":"x","lng":1,"lat":1,"buildingId":null,"level":null,"color":null,"postId":999}`); code != http.StatusBadRequest {
		t.Errorf("unknown post = %d, want 400", code)
	}
	// 存在する持ち場は通る
	_, err := pool.Exec(context.Background(), `INSERT INTO departments (name) VALUES ('本部')`)
	if err != nil {
		t.Fatal(err)
	}
	var postID int
	if err := pool.QueryRow(context.Background(), `INSERT INTO posts (department_id, name) SELECT id, '救護' FROM departments WHERE name = '本部' RETURNING id`).Scan(&postID); err != nil {
		t.Fatal(err)
	}
	if code := post(`{"kind":"aid","label":"x","lng":1,"lat":1,"buildingId":null,"level":null,"color":null,"postId":` + itoa(postID) + `}`); code != http.StatusCreated {
		t.Errorf("known post = %d, want 201", code)
	}
}

func TestMapEventsDeliverChanges(t *testing.T) {
	_, user, admin, _, _ := mapSetup(t)
	res := openEvents(user, "/api/app/map/events")
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events = %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	defer res.Body.Close()
	sse := readMapSSE(res)
	sse.expect(t, "event: ready")
	// LISTEN がつながるまで、書き込みを繰り返す（つながる前の通知は届かないため）
	deadline := time.Now().Add(10 * time.Second)
	for {
		admin.doRaw("POST", "/api/admin/map/markers", mapMarker)
		if sse.seen("event: markers") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("markers event not delivered")
		}
	}
}

func TestMapEventsConnectionLimit(t *testing.T) {
	_, user, admin, _, _ := mapSetup(t)
	var open []*http.Response
	for i := 0; i < 3; i++ {
		res := openEvents(user, "/api/app/map/events")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("stream %d = %d, want 200", i, res.StatusCode)
		}
		open = append(open, res)
	}
	over, body := user.do("GET", "/api/app/map/events", nil)
	if over.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("4th stream = %d, want 429", over.StatusCode)
	}
	if body["error"] != "too_many_connections" {
		t.Errorf("429 body = %v", body)
	}
	// ほかの人には影響しない
	other := openEvents(admin, "/api/app/map/events")
	if other.StatusCode != http.StatusOK {
		t.Errorf("other person = %d, want 200", other.StatusCode)
	}
	other.Body.Close()
	// 1本閉じると、また開ける
	open[0].Body.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		again := openEvents(user, "/api/app/map/events")
		if again.StatusCode == http.StatusOK {
			again.Body.Close()
			break
		}
		again.Body.Close()
		if time.Now().After(deadline) {
			t.Fatalf("reopen after close = %d", again.StatusCode)
		}
		time.Sleep(20 * time.Millisecond)
	}
	open[1].Body.Close()
	open[2].Body.Close()
}

func TestMapEventsRejectOtherSites(t *testing.T) {
	anon, user, _, _, _ := mapSetup(t)
	_ = anon
	for _, h := range []map[string]string{
		{"Origin": "https://evil.example"},
		{"Sec-Fetch-Site": "cross-site"},
	} {
		req, _ := http.NewRequest("GET", user.ts.URL+"/api/app/map/events", nil)
		for k, v := range h {
			req.Header.Set(k, v)
		}
		res, err := user.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("headers %v = %d, want 403", h, res.StatusCode)
		}
	}
	req, _ := http.NewRequest("GET", user.ts.URL+"/api/app/map/events", nil)
	req.Header.Set("Origin", "http://localhost:3001")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := user.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("own origin = %d, want 200", res.StatusCode)
	}
}

// ---- テスト用の補助 ----

func itoa(n int) string { return strconv.Itoa(n) }

// doRaw は本文を生の JSON のまま送る（検査の形を試す）。
func (c *client) doRaw(method, path, body string) (*http.Response, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, c.ts.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://localhost:3001")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return res, m
}

// doList は一覧（配列）を読む。
func (c *client) doList(method, path string) (*http.Response, []map[string]any) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.ts.URL+path, nil)
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var list []map[string]any
	_ = json.NewDecoder(res.Body).Decode(&list)
	return res, list
}

// openEvents は通知の接続を開く（本文は読まずに返す。閉じるのは呼び出し側）。
func openEvents(c *client, path string) *http.Response {
	c.t.Helper()
	req, _ := http.NewRequest("GET", c.ts.URL+path, nil)
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	return res
}

// mapSSE は SSE の行を読み続け、受けた行を溜める。
type mapSSE struct {
	lines chan string
	got   []string
}

func readMapSSE(res *http.Response) *mapSSE {
	s := &mapSSE{lines: make(chan string, 64)}
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
		close(s.lines)
	}()
	return s
}

// seen は溜めた行に text があるかを、少しの間待って確かめる。
func (s *mapSSE) seen(text string) bool {
	for _, g := range s.got {
		if g == text {
			return true
		}
	}
	deadline := time.After(200 * time.Millisecond)
	for {
		select {
		case l, ok := <-s.lines:
			if !ok {
				return false
			}
			s.got = append(s.got, l)
			if l == text {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

func (s *mapSSE) expect(t *testing.T, text string) {
	t.Helper()
	if !s.seen(text) {
		t.Fatalf("stream did not send %q (got %v)", text, s.got)
	}
}
