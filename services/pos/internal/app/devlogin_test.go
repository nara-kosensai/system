package app_test

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

const stagingOrigin = "https://pos-staging.example.test"

// devForm は開発用ログインの画面から、フォームを送る（リダイレクトは追わない）。
func devForm(t *testing.T, base, path, origin string, cookies []*http.Cookie, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	return devDo(t, req, cookies)
}

func devGet(t *testing.T, url string, cookies []*http.Cookie) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res := devDo(t, req, cookies)
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func devDo(t *testing.T, req *http.Request, cookies []*http.Cookie) *http.Response {
	t.Helper()
	for _, c := range cookies {
		req.AddCookie(c)
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestStagingDevLogin(t *testing.T) {
	e := posAuthServerWith(t, map[string]string{"APP_ENV": "staging", "AUTH_DEV_LOGIN": "true",
		"POS_PUBLIC_ORIGIN": stagingOrigin, "ACCOUNTS_ISSUER": "", "DB_APP_ROLE": "hr_app"})
	e.exec(t, `INSERT INTO person (id, email, display_name, affiliation, status, activated_at) VALUES
		(gen_random_uuid(), 'ok@example.test', '<b>有効な人</b>', 'student', 'active', now() - interval '1 hour'),
		(gen_random_uuid(), 'off@example.test', '無効な人', 'student', 'active', NULL),
		(gen_random_uuid(), 'stop@example.test', '停止した人', 'student', 'suspended', now() - interval '1 hour')`)
	base := e.pos.URL

	// 画面: 有効な人だけが並び、名前は HTML として解釈されない
	res, body := devGet(t, base+"/login?next=%2Fshops%2Fx", nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "ok@example.test") || !strings.Contains(body, `value="/shops/x"`) {
		t.Fatalf("login page = %d %s", res.StatusCode, body)
	}
	if strings.Contains(body, "off@example.test") || strings.Contains(body, "stop@example.test") || strings.Contains(body, "<b>有効") {
		t.Fatalf("無効な人か、逃がしていない名前が出ている: %s", body)
	}
	// ふだんのログイン・再認証の入口は、選ぶ画面へ送る。外のサイトへは戻さない
	for path, want := range map[string]string{
		"/api/v1/auth/login?next=%2Fshops%2Fx":            "/login?next=%2Fshops%2Fx",
		"/api/v1/auth/reauth?acr=aal2&next=%2Fshops%2Fx":  "/login?next=%2Fshops%2Fx",
		"/api/v1/auth/login?next=https%3A%2F%2Fevil.test": "/login?next=%2F",
	} {
		if res, _ := devGet(t, base+path, nil); res.StatusCode != http.StatusFound || res.Header.Get("Location") != want {
			t.Errorf("%s = %d %s, want %s", path, res.StatusCode, res.Header.Get("Location"), want)
		}
	}

	// 別のサイトからの送信・無効な人・いない人は入れない
	if res := devForm(t, base, "/login", "https://evil.example.test", nil, url.Values{"email": {"ok@example.test"}}); res.StatusCode != http.StatusForbidden || len(res.Cookies()) != 0 {
		t.Fatalf("cross-site = %d", res.StatusCode)
	}
	for _, email := range []string{"off@example.test", "stop@example.test", "none@example.test", ""} {
		if res := devForm(t, base, "/login", stagingOrigin, nil, url.Values{"email": {email}}); res.StatusCode != http.StatusForbidden || len(res.Cookies()) != 0 {
			t.Errorf("%q = %d cookies=%v, want 403", email, res.StatusCode, res.Cookies())
		}
	}

	// 選ぶとログインし、API が使える
	res = devForm(t, base, "/login", stagingOrigin, nil, url.Values{"email": {"ok@example.test"}, "next": {"/shops/x"}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/shops/x" || len(res.Cookies()) != 1 {
		t.Fatalf("login = %d %s %v", res.StatusCode, res.Header.Get("Location"), res.Cookies())
	}
	first := res.Cookies()
	if !first[0].Secure || !first[0].HttpOnly || first[0].Name != "__Host-pos_session" {
		t.Fatalf("cookie = %+v", first[0])
	}
	if res, body := devGet(t, base+"/api/v1/pos/me", first); res.StatusCode != http.StatusOK {
		t.Fatalf("me = %d %s", res.StatusCode, body)
	}

	// 選び直すと前のセッションは終わる。ログアウトで今のセッションも終わる
	res = devForm(t, base, "/login", stagingOrigin, first, url.Values{"email": {"ok@example.test"}, "next": {"//evil.test"}})
	if res.Header.Get("Location") != "/" {
		t.Fatalf("外のサイトへ戻そうとした: %s", res.Header.Get("Location"))
	}
	second := res.Cookies()
	if res, _ := devGet(t, base+"/api/v1/pos/me", first); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("前のセッション = %d, want 401", res.StatusCode)
	}
	if res := devForm(t, base, "/api/v1/auth/logout", stagingOrigin, second, nil); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Errorf("logout = %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := devGet(t, base+"/api/v1/pos/me", second); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("ログアウトのあと = %d, want 401", res.StatusCode)
	}
}

// ステージング以外では、開発用ログインの経路はない（/login は SPA、POST は受けない）。
func TestDevLoginIsAbsentOutsideStaging(t *testing.T) {
	e := posAuthServerWith(t, map[string]string{"AUTH_DEV_LOGIN": "true"})
	e.exec(t, `INSERT INTO person (id, email, display_name, affiliation, status, activated_at)
		VALUES (gen_random_uuid(), 'ok@example.test', '人', 'student', 'active', now() - interval '1 hour')`)
	if _, body := devGet(t, e.pos.URL+"/login", nil); strings.Contains(body, "ok@example.test") {
		t.Fatal("テストアカウントの画面が出ている")
	}
	if res := devForm(t, e.pos.URL, "/login", posTestOrigin, nil, url.Values{"email": {"ok@example.test"}}); len(res.Cookies()) != 0 {
		t.Fatalf("ログインできてしまう: %d %v", res.StatusCode, res.Cookies())
	}
}
