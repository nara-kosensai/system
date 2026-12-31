package e2e

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// posLogin は、POS の RP のログインを始める。ブラウザ（b）は、止めると決めた URL（POS の "/" や "/auth/error"）で止まる。
// 返すのは、最後の応答（止まった先へ送る POS の callback の 302）。
func (s *stack) posLogin(t *testing.T, b *browser, next string) *http.Response {
	t.Helper()
	resp, body := s.signIn(b, s.posBase+"/api/v1/auth/login?next="+url.QueryEscape(next))
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("POS のログイン: %d %s", resp.StatusCode, body)
	}
	return resp
}

// TestPOSSignIn は、POS の口（pos.nara-kosensai.com の役）の RP のログインを、実際のプロセスで確かめる（SPEC-21 21-FR-91）。
func TestPOSSignIn(t *testing.T) {
	s := setupStack(t)

	t.Run("ログインの入口は PAR を通して Kosensai ID の認可へ送り、POS の pre-login の Cookie だけを置く", func(t *testing.T) {
		resp := noRedirect(t, s.posBase+"/api/v1/auth/login?next=/shops/x")
		loc := resp.Header.Get("Location")
		if resp.StatusCode != http.StatusFound || !strings.HasPrefix(loc, s.accBase+"/oauth2/authorize?") || !strings.Contains(loc, "request_uri=") {
			t.Fatalf("POS のログインの入口（PAR が通らなかった）: %d %s", resp.StatusCode, loc)
		}
		cookies := strings.Join(resp.Header.Values("Set-Cookie"), "; ")
		if !strings.Contains(cookies, "pos_rp=") || strings.Contains(cookies, "hr_rp=") {
			t.Fatalf("pre-login の Cookie: %q", cookies)
		}
	})

	t.Run("ログインすると POS のセッションができ、KOS のセッションはできない", func(t *testing.T) {
		p := s.newPerson(t, "pos-login@e2e.test", "POS 太郎")
		b := newBrowser(t, s.posBase+"/")
		s.devLogin(t, b, p.email)
		resp := s.posLogin(t, b, "/")
		if loc := resp.Header.Get("Location"); loc != "/" && loc != s.posBase+"/" {
			t.Fatalf("POS の戻り先: %q", loc)
		}
		if code, body := b.do(http.MethodGet, s.posBase+"/api/v1/pos/shops", "", nil); code == nil || code.StatusCode != http.StatusOK {
			t.Fatalf("POS の API（ログイン後）: %v %s", code, body)
		}
		if realm := sqlString(t, s.hrDSN, `SELECT realm FROM session WHERE person_id = $1 ORDER BY created_at DESC LIMIT 1`, p.id); realm != "pos" {
			t.Fatalf("セッションの realm = %q（pos のはず）", realm)
		}
		// KOS の口では、この Cookie では入れない（別の realm）
		if code, _ := b.me(s.hrBase); code != http.StatusUnauthorized {
			t.Fatalf("POS のログインで KOS に入れた: %d", code)
		}
	})

	t.Run("KOS にログインしていても、POS は別のログインが要る（Cookie は混ざらない）", func(t *testing.T) {
		p := s.newPerson(t, "mixed@e2e.test", "混在 花子")
		b := s.loggedInHR(t, p.email)
		if code, body := b.do(http.MethodGet, s.posBase+"/api/v1/pos/shops", "", nil); code == nil || code.StatusCode != http.StatusUnauthorized {
			t.Fatalf("KOS のログインで POS に入れた: %v %s", code, body)
		}
	})

	t.Run("KOS の口には POS の API がない", func(t *testing.T) {
		resp, _ := newBrowser(t).do(http.MethodGet, s.hrBase+"/api/v1/pos/shops", "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("KOS の口の POS の API: %d", resp.StatusCode)
		}
	})

	t.Run("KOS の人でない人（Kosensai ID だけにいる人）は、POS に入れず理由の画面へ戻る", func(t *testing.T) {
		id := uuid.NewString()
		tok := s.serviceToken(t)
		body, _ := json.Marshal(map[string]string{"email": "outsider@e2e.test", "displayName": "外の人"})
		auth := map[string]string{"Authorization": "Bearer " + tok, "Content-Type": "application/json"}
		if resp, out := doRequest(t, http.MethodPut, s.accBase+"/api/v1/internal/accounts/"+id, auth, body, nil); resp.StatusCode/100 != 2 {
			t.Fatalf("Kosensai ID に人を作る: %d %s", resp.StatusCode, out)
		}
		sqlExec(t, s.accDSN, `UPDATE account SET activated_at = now() WHERE id = $1`, id)
		b := newBrowser(t, s.posBase+"/auth/error")
		s.devLogin(t, b, "outsider@e2e.test")
		resp := s.posLogin(t, b, "/")
		if loc := resp.Header.Get("Location"); loc != "/auth/error?error=not-invited" {
			t.Fatalf("KOS の人でない人の戻り先: %q", loc)
		}
		if n := sqlString(t, s.hrDSN, `SELECT count(*)::text FROM session WHERE person_id = $1`, id); n != "0" {
			t.Fatalf("KOS の人でない人にセッションができた: %s", n)
		}
	})

	t.Run("POS の画面は、ログインなしなら店舗側のログインの画面へ送り、来場者の画面とファイルは開ける", func(t *testing.T) {
		resp := noRedirect(t, s.posBase+"/shops/abc")
		if resp.StatusCode != http.StatusFound || !strings.HasPrefix(resp.Header.Get("Location"), "/login?next=") {
			t.Fatalf("ログインなしの画面: %d %s", resp.StatusCode, resp.Header.Get("Location"))
		}
		resp = noRedirect(t, s.posBase+"/m/abc")
		if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "worker-src 'self'") {
			t.Fatalf("来場者の画面: %d CSP=%q", resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
		}
		if resp := noRedirect(t, s.posBase+"/sw.js"); resp.StatusCode != http.StatusOK {
			t.Fatalf("POS のファイル: %d", resp.StatusCode)
		}
	})

	t.Run("Kosensai ID からログアウトすると、POS のセッションも Back-Channel Logout で終わる", func(t *testing.T) {
		p := s.newPerson(t, "pos-backchannel@e2e.test", "POS バック 次郎")
		b := newBrowser(t, s.posBase+"/")
		s.devLogin(t, b, p.email)
		s.posLogin(t, b, "/")
		if code, _ := b.do(http.MethodGet, s.posBase+"/api/v1/pos/shops", "", nil); code == nil || code.StatusCode != http.StatusOK {
			t.Fatalf("前提のログインが通らない: %v", code)
		}
		resp, body := b.do(http.MethodPost, s.accBase+"/api/v1/auth/logout", s.accBase, nil)
		if resp.StatusCode/100 != 2 && resp.StatusCode/100 != 3 {
			t.Fatalf("Kosensai ID のログアウト: %d %s", resp.StatusCode, body)
		}
		s.eventually("POS のセッションが Back-Channel Logout で終わる", func() bool {
			code, _ := b.do(http.MethodGet, s.posBase+"/api/v1/pos/shops", "", nil)
			return code != nil && code.StatusCode == http.StatusUnauthorized
		})
	})
}
