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

// 自分のアイコンの写真（GET・DELETE）と、/me の photoUrl。写真は Microsoft アカウントの同意つきの取り込みで入るので、
// ここでは保存された行を直接置く（取り込みの検査は identity/app の試験と、rp の試験で確かめる）。
func TestMePhotoHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	if _, err := pool.Exec(t.Context(), `INSERT INTO users (email, name, activated_at) VALUES ('me@example.test', '本人', now() - interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	me := newClient(t, ts)
	me.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "me@example.test"})

	// 写真がなければ 404。/me には photoUrl を出さない
	if r := wsCall(t, me, "GET", "/api/v1/me/photo", nil, nil); r.status != 404 {
		t.Fatalf("写真がないとき: %d %s", r.status, r.body)
	}
	var m map[string]any
	r := wsCall(t, me, "GET", "/api/v1/me", nil, nil)
	_ = json.Unmarshal(r.body, &m)
	if _, ok := m["photoUrl"]; ok {
		t.Fatalf("写真がないときは photoUrl を出さない: %v", m)
	}

	// 写真を置く（JPEG）
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO person_photo (person_id, image) SELECT id, $1 FROM person WHERE email = 'me@example.test'`, jpg.Bytes()); err != nil {
		t.Fatal(err)
	}
	r = wsCall(t, me, "GET", "/api/v1/me/photo", nil, nil)
	if r.status != 200 || !bytes.Equal(r.body, jpg.Bytes()) {
		t.Fatalf("写真の取得: %d", r.status)
	}
	if ct := r.hdr.Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("Content-Type: %q", ct)
	}
	if cc := r.hdr.Get("Cache-Control"); cc != "private, max-age=86400" {
		t.Fatalf("Cache-Control: %q", cc)
	}
	if n := r.hdr.Get("X-Content-Type-Options"); n != "nosniff" {
		t.Fatalf("X-Content-Type-Options: %q", n)
	}
	r = wsCall(t, me, "GET", "/api/v1/me", nil, nil)
	_ = json.Unmarshal(r.body, &m)
	if u, _ := m["photoUrl"].(string); !strings.HasPrefix(u, "/api/v1/me/photo?v=") {
		t.Fatalf("photoUrl: %v", m["photoUrl"])
	}

	// 消す（204）。消したあとは 404。もう一度消しても 204
	if r := wsCall(t, me, "DELETE", "/api/v1/me/photo", nil, nil); r.status != 204 {
		t.Fatalf("DELETE: %d %s", r.status, r.body)
	}
	if r := wsCall(t, me, "GET", "/api/v1/me/photo", nil, nil); r.status != 404 {
		t.Fatalf("消したあとの取得: %d", r.status)
	}
	if r := wsCall(t, me, "DELETE", "/api/v1/me/photo", nil, nil); r.status != 204 {
		t.Fatalf("二度目の DELETE: %d", r.status)
	}
	r = wsCall(t, me, "GET", "/api/v1/me", nil, nil)
	m = nil
	_ = json.Unmarshal(r.body, &m)
	if _, ok := m["photoUrl"]; ok {
		t.Fatalf("消したあとは photoUrl を出さない: %v", m)
	}
	// 消したことを覚える（画像は残さず、ログインで自動で取り込まない）
	var gone bool
	if err := pool.QueryRow(t.Context(), `SELECT image IS NULL AND NOT auto FROM person_photo`).Scan(&gone); err != nil || !gone {
		t.Fatalf("消したあとの行: %v %v", gone, err)
	}
}

// 写真の口は本人だけ（ログインしていなければ 401）
func TestMePhotoNeedsLogin(t *testing.T) {
	srv, _ := goAuthServerSrv(t, false, nil)
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	anon := newClient(t, ts)
	if r := wsCall(t, anon, "GET", "/api/v1/me/photo", nil, nil); r.status != 401 {
		t.Fatalf("未ログインの取得: %d", r.status)
	}
	if r := wsCall(t, anon, "DELETE", "/api/v1/me/photo", nil, nil); r.status != 401 {
		t.Fatalf("未ログインの削除: %d", r.status)
	}
}
