package http

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/rp/auth/app"
)

const fedcmOwn = "https://system.example.test"

// fedcmMux は FedCM の経路を、本番と同じ CSRF の検査（sameOrigin）つきで登録した mux。
func fedcmMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	h.Register(mux, httpx.SameOrigin(fedcmOwn))
	return mux
}

func serve(mux http.Handler, method, path, body string, hdr map[string]string) *http.Response {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	res := rec.Result()
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res
}

// 別のサイトからの FedCM の開始・完了は、CSRF の検査で断る（Cookie を置く前に 403）。
func TestFedCMRefusesCrossSitePOST(t *testing.T) {
	h := &Handler{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := fedcmMux(h)
	for _, path := range []string{FedCMStartPath, FedCMCompletePath} {
		res := serve(mux, http.MethodPost, path, `{"code":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example.test"})
		if res.StatusCode != http.StatusForbidden || len(res.Cookies()) != 0 {
			t.Fatalf("%s cross-site = %d cookies=%v, want 403 and no cookie", path, res.StatusCode, res.Cookies())
		}
	}
}

// Kosensai ID に届かないときは 503（Cookie を置かない。画面は再試行の案内を出す）。
func TestFedCMStartUnavailableWhenIdentityProviderIsDown(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	svc := &app.Service{OP: app.NewOP(app.OPConfig{Issuer: down.URL, ClientID: "hr-system"}), SiteURL: fedcmOwn,
		Issuer: down.URL, ClientID: "hr-system"}
	h := &Handler{Svc: svc, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	res := serve(fedcmMux(h), http.MethodPost, FedCMStartPath+"?next=/vote", "", map[string]string{"Sec-Fetch-Site": "same-origin"})
	if res.StatusCode != http.StatusServiceUnavailable || len(res.Cookies()) != 0 {
		t.Fatalf("start with the IdP down = %d cookies=%v, want 503", res.StatusCode, res.Cookies())
	}
	if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}
}

// 完了の本文が認可コードでなければ 400（トークン交換には進まない）。
func TestFedCMCompleteRejectsBadBody(t *testing.T) {
	h := &Handler{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := fedcmMux(h)
	for name, body := range map[string]string{"empty code": `{"code":""}`, "not json": "code=1", "no code": `{}`} {
		res := serve(mux, http.MethodPost, FedCMCompletePath, body, map[string]string{"Sec-Fetch-Site": "same-origin"})
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, res.StatusCode)
		}
	}
}

// POS の口（RegisterSignIn）にも FedCM の入口がある（KOS と同じ CSRF の検査）。KOS だけの経路（招待・アカウントのイベント）は載せない。
func TestSignInMuxHasFedCMButNoHROnlyRoutes(t *testing.T) {
	const posOwn = "https://pos.example.test"
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	svc := &app.Service{OP: app.NewOP(app.OPConfig{Issuer: down.URL, ClientID: "pos"}), SiteURL: posOwn,
		Issuer: down.URL, ClientID: "pos"}
	h := &Handler{Svc: svc, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := http.NewServeMux()
	h.RegisterSignIn(mux, httpx.SameOrigin(posOwn))

	// 別のサイトからの開始・完了は、Cookie を置く前に 403
	for _, path := range []string{FedCMStartPath, FedCMCompletePath} {
		res := serve(mux, http.MethodPost, path, `{"code":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example.test"})
		if res.StatusCode != http.StatusForbidden || len(res.Cookies()) != 0 {
			t.Fatalf("POS %s cross-site = %d cookies=%v, want 403 and no cookie", path, res.StatusCode, res.Cookies())
		}
	}
	// 同じ口からの開始は POS の口に届く（Kosensai ID に届かないので 503。経路が無い 404 ではない）
	res := serve(mux, http.MethodPost, FedCMStartPath+"?next=/shops", "", map[string]string{"Sec-Fetch-Site": "same-origin"})
	if res.StatusCode != http.StatusServiceUnavailable || len(res.Cookies()) != 0 {
		t.Fatalf("POS start with the IdP down = %d cookies=%v, want 503", res.StatusCode, res.Cookies())
	}
	// 完了の本文が認可コードでなければ 400
	res = serve(mux, http.MethodPost, FedCMCompletePath, `{}`, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("POS complete without code = %d, want 400", res.StatusCode)
	}
	// KOS だけの経路は POS の口にない
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, EventsPath},
		{http.MethodGet, "/api/v1/join/tok-1/login"},
	} {
		if res := serve(mux, c.method, c.path, "", map[string]string{"Sec-Fetch-Site": "same-origin"}); res.StatusCode != http.StatusNotFound {
			t.Errorf("POS %s %s = %d, want 404（KOS だけの経路）", c.method, c.path, res.StatusCode)
		}
	}
}
