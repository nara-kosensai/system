package app_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"strings"
	"testing"
)

// 人のアイコンの写真は、本人・所属のある人・管理者だけが見られる（10-FR-78）。写真のない人は、まとめて引いても返さない。
func TestPersonPhotoVisibility(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	idOf := func(name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(t.Context(), `SELECT id::text FROM person WHERE email = $1`, name+"@example.test").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	for _, n := range []string{"target", "plain", "staff", "outsider"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, n+"@example.test", n)
	}
	exec(`INSERT INTO users (email, name, is_admin, activated_at, first_login_confirmed_at) VALUES ('boss@example.test', 'boss', true, now() - interval '1 hour', now() - interval '1 hour')`)
	exec(`INSERT INTO license_group_member (person_id, group_code, title) SELECT id, 'executive', '一般' FROM person WHERE email = 'staff@example.test'`)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"target", "outsider"} {
		exec(`INSERT INTO person_photo (person_id, image) VALUES ($1, $2)`, idOf(n), jpg.Bytes())
	}
	target, plain, outsider := idOf("target"), idOf("plain"), idOf("outsider")

	lookup := func(c *client, ids ...string) map[string]string {
		t.Helper()
		r := wsCall(t, c, "POST", "/api/v1/people/photos/lookup", nil, map[string]any{"personIds": ids})
		if r.status != 200 {
			t.Fatalf("lookup: %d %s", r.status, r.body)
		}
		var list []struct{ PersonID, URL string }
		if err := json.Unmarshal(r.body, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, x := range list {
			out[x.PersonID] = x.URL
		}
		return out
	}
	login := func(name string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": name + "@example.test"})
		return c
	}

	for _, name := range []string{"staff", "boss"} {
		c := login(name)
		got := lookup(c, target, plain)
		if len(got) != 1 || !strings.HasPrefix(got[target], "/api/v1/people/"+target+"/photo?v=") {
			t.Fatalf("%s: 写真のある人だけを返す: %v", name, got)
		}
		r := wsCall(t, c, "GET", got[target], nil, nil)
		if r.status != 200 || !bytes.Equal(r.body, jpg.Bytes()) || r.hdr.Get("Content-Type") != "image/jpeg" ||
			!strings.HasPrefix(r.hdr.Get("Cache-Control"), "private") || r.hdr.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: 写真: %d %v", name, r.status, r.hdr)
		}
		if r := wsCall(t, c, "GET", "/api/v1/people/"+plain+"/photo", nil, nil); r.status != 404 {
			t.Fatalf("%s: 写真のない人: %d", name, r.status)
		}
	}

	// 所属のない人は、自分の分だけ
	c := login("outsider")
	if got := lookup(c, target, outsider); len(got) != 1 || got[outsider] == "" {
		t.Fatalf("所属のない人には自分の分だけ: %v", got)
	}
	if r := wsCall(t, c, "GET", "/api/v1/people/"+target+"/photo", nil, nil); r.status != 404 {
		t.Fatalf("所属のない人が、ほかの人の写真を見られる: %d", r.status)
	}
	if r := wsCall(t, c, "GET", "/api/v1/people/"+outsider+"/photo", nil, nil); r.status != 200 {
		t.Fatalf("自分の写真: %d", r.status)
	}
	// 組織図と利用者の一覧は、写真を引くための人の ID を返す
	boss := login("boss")
	for _, p := range []string{"/api/v1/admin/users", "/api/v1/org-chart"} {
		if r := wsCall(t, boss, "GET", p, nil, nil); r.status != 200 || !strings.Contains(string(r.body), `"personId":"`+target+`"`) {
			t.Fatalf("%s: %d %s", p, r.status, r.body)
		}
	}
}
