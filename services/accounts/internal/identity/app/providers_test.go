package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

const (
	googleClientID = "google-client"
	githubClientID = "github-client"
)

// fakeGoogle は Google の OIDC の代わり（認可の後、コードを ID トークンに交換する）。
type fakeGoogle struct {
	srv       *httptest.Server
	key       *rsa.PrivateKey
	challenge string
	nonce     string
	claims    map[string]any // 次に出す ID トークンの中身（sub・email・email_verified など）
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &fakeGoogle{key: k}
	mux := http.NewServeMux()
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &k.PublicKey, KeyID: "g1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		h := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(h[:]) != f.challenge || r.Form.Get("code") != "good-code" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: k}, (&jose.SignerOptions{}).WithHeader("kid", "g1").WithType("JWT"))
		c := map[string]any{"aud": googleClientID, "iss": "https://accounts.google.com", "nonce": f.nonce,
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix()}
		for kk, v := range f.claims {
			c[kk] = v
		}
		b, _ := json.Marshal(c)
		jws, _ := signer.Sign(b)
		raw, _ := jws.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "g-access", "token_type": "Bearer", "id_token": raw, "expires_in": 3600})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGoogle) service(t *testing.T) *app.Google {
	t.Helper()
	g, err := app.NewGoogle(context.Background(), app.Google{ClientID: googleClientID, ClientSecret: "gs", RedirectURL: origin + "/api/v1/auth/google/callback",
		AuthURL: f.srv.URL + "/auth", TokenURL: f.srv.URL + "/token", JWKSURL: f.srv.URL + "/jwks"})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// login は Google で認証したことにして、コールバックを呼ぶ。
func (f *fakeGoogle) login(t *testing.T, e *env, claims map[string]any, purpose string, pr *port.Principal) (*app.ProviderResult, error) {
	t.Helper()
	pre := preTok()
	u, err := e.svc.ProviderStart(e.ctx, "google", pre, purpose, pr, "/shifts")
	if err != nil {
		t.Fatal(err)
	}
	pu, _ := url.Parse(u)
	q := pu.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" {
		t.Fatalf("google authorize url lacks PKCE or nonce: %s", u)
	}
	f.challenge, f.nonce = q.Get("code_challenge"), q.Get("nonce")
	f.claims = map[string]any{"sub": "g-sub", "email_verified": true}
	for k, v := range claims {
		f.claims[k] = v
	}
	return e.svc.ProviderCallback(e.ctx, "google", pre, q.Get("state"), "good-code", e.m)
}

// fakeGitHub は GitHub の OAuth の代わり（トークン・/user・/user/emails）。
type fakeGitHub struct {
	srv    *httptest.Server
	emails []map[string]any
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{}
	mux := http.NewServeMux()
	mux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("code") != "good-code" || r.Form.Get("code_verifier") == "" {
			http.Error(w, `{"error":"bad_verification_code"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "gh-token", "token_type": "bearer", "scope": "read:user,user:email"})
	})
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer gh-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 4242, "login": "taro-gh", "name": "Taro GH"})
	})
	mux.HandleFunc("/user/emails", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(f.emails)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGitHub) service() *app.GitHub {
	return app.NewGitHub(app.GitHub{ClientID: githubClientID, ClientSecret: "gh", RedirectURL: origin + "/api/v1/auth/github/callback",
		AuthURL: f.srv.URL + "/login/oauth/authorize", TokenURL: f.srv.URL + "/login/oauth/access_token", APIURL: f.srv.URL})
}

func (f *fakeGitHub) login(t *testing.T, e *env, purpose string, pr *port.Principal) (*app.ProviderResult, error) {
	t.Helper()
	pre := preTok()
	u, err := e.svc.ProviderStart(e.ctx, "github", pre, purpose, pr, "/shifts")
	if err != nil {
		t.Fatal(err)
	}
	pu, _ := url.Parse(u)
	return e.svc.ProviderCallback(e.ctx, "github", pre, pu.Query().Get("state"), "good-code", e.m)
}

// TestGoogleAndGitHub は Google と GitHub の連携（検証済みのメールで自動に結び付く。決定 2026-12-20）。
func TestGoogleAndGitHub(t *testing.T) {
	e, entra := microsoftEnv(t)
	g := newFakeGoogle(t)
	e.svc.Google = g.service(t)
	gh := newFakeGitHub(t)
	e.svc.GitHub = gh.service()

	// 最初のログインは Microsoft。Microsoft の連携がない人は Google・GitHub では入れない（microsoft_first）
	e.user(t, "hanako@st.example.test", false, true)
	if _, err := g.login(t, e, map[string]any{"email": "hanako@st.example.test"}, "login", nil); !errors.Is(err, domain.ErrMicrosoftFirst) {
		t.Fatalf("Microsoft の前の Google: %v", err)
	}
	gh.emails = []map[string]any{{"email": "hanako@st.example.test", "verified": true}}
	if _, err := gh.login(t, e, "login", nil); !errors.Is(err, domain.ErrMicrosoftFirst) {
		t.Fatalf("Microsoft の前の GitHub: %v", err)
	}

	// Microsoft で最初のログインをすると、Google・GitHub が使える
	if _, err := entra.login(t, e, map[string]any{"oid": "oid-hanako", "email": "hanako@st.example.test", "name": "花子"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	res, err := g.login(t, e, map[string]any{"email": "hanako@st.example.test"}, "login", nil)
	if err != nil || res.Login == nil || res.Login.Principal.Email != "hanako@st.example.test" {
		t.Fatalf("Google の自動の結び付け: %+v %v", res, err)
	}
	if f, err := e.svc.Store.FederatedOf(e.ctx, res.Login.Principal.PersonID, "google"); err != nil || f == nil {
		t.Fatalf("google の連携がない: %v", err)
	}
	// GitHub は検証済みのメールだけで結び付く（未検証しかなければ入れない）
	gh.emails = []map[string]any{{"email": "hanako@st.example.test", "verified": false}}
	if _, err := gh.login(t, e, "login", nil); !errors.Is(err, domain.ErrEmailUnverified) {
		t.Fatalf("GitHub の未検証のメール: %v", err)
	}
	gh.emails = []map[string]any{{"email": "other@example.test", "verified": true}, {"email": "hanako@st.example.test", "verified": true}}
	res, err = gh.login(t, e, "login", nil)
	if err != nil || res.Login == nil || res.Login.Principal.Email != "hanako@st.example.test" {
		t.Fatalf("GitHub の自動の結び付け: %+v %v", res, err)
	}
	// 二度目以降は、連携の人としてそのまま入れる
	if res, err := gh.login(t, e, "login", nil); err != nil || res.Login.Principal.Email != "hanako@st.example.test" {
		t.Fatalf("GitHub の二度目: %v", err)
	}
}

// TestGoogleUnverifiedEmailNoLink は、Google の未検証のメールでは結び付けないこと（email_verified = false）。
func TestGoogleUnverifiedEmailNoLink(t *testing.T) {
	e, entra := microsoftEnv(t)
	g := newFakeGoogle(t)
	e.svc.Google = g.service(t)
	e.user(t, "jiro@st.example.test", false, true)
	if _, err := entra.login(t, e, map[string]any{"oid": "oid-jiro", "email": "jiro@st.example.test"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := g.login(t, e, map[string]any{"email": "jiro@st.example.test", "email_verified": false}, "login", nil); !errors.Is(err, domain.ErrEmailUnverified) {
		t.Fatalf("未検証のメール: %v", err)
	}
	// 検証のないメールでは、連携の画面からも結び付けない
	p, _ := e.svc.Store.PersonByEmail(e.ctx, "jiro@st.example.test")
	pr := &port.Principal{PersonID: p.ID, Email: "jiro@st.example.test"}
	if _, err := g.login(t, e, map[string]any{"email": "jiro@st.example.test", "email_verified": false, "sub": "g-jiro"}, "link", pr); !errors.Is(err, domain.ErrEmailUnverified) {
		t.Fatalf("連携の未検証: %v", err)
	}
	if f, _ := e.svc.Store.FederatedOf(e.ctx, p.ID, "google"); f != nil {
		t.Fatal("未検証のメールで google が結び付いた")
	}
}

// TestGoogleConflict は、人が既に別の Google の ID を持つとき・提供元の ID が別の人に結び付いているときに拒否すること。
func TestGoogleConflict(t *testing.T) {
	e, entra := microsoftEnv(t)
	g := newFakeGoogle(t)
	e.svc.Google = g.service(t)
	e.user(t, "saburo@st.example.test", false, true)
	if _, err := entra.login(t, e, map[string]any{"oid": "oid-saburo", "email": "saburo@st.example.test"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	// 三郎は Google の ID g-saburo を連携する
	if _, err := g.login(t, e, map[string]any{"sub": "g-saburo", "email": "saburo@st.example.test"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	// 同じ人に、別の Google の ID は結び付けない（identity_mismatch）
	if _, err := g.login(t, e, map[string]any{"sub": "g-other", "email": "saburo@st.example.test"}, "login", nil); !errors.Is(err, domain.ErrLinkConflict) {
		t.Fatalf("同じ人に別の Google の ID: %v", err)
	}
	// 連携の画面で、別の人の Google の ID（g-saburo）は結び付けない（bound_to_other）
	e.user(t, "shiro@st.example.test", false, true)
	if _, err := entra.login(t, e, map[string]any{"oid": "oid-shiro", "email": "shiro@st.example.test"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	p, _ := e.svc.Store.PersonByEmail(e.ctx, "shiro@st.example.test")
	pr := &port.Principal{PersonID: p.ID, Email: "shiro@st.example.test"}
	if _, err := g.login(t, e, map[string]any{"sub": "g-saburo", "email": "shiro@st.example.test"}, "link", pr); !errors.Is(err, domain.ErrLinkConflict) {
		t.Fatalf("別の人の Google の ID: %v", err)
	}
	// 出す Google の issuer が Google でなければ拒む
	if _, err := g.login(t, e, map[string]any{"iss": "https://example.test", "email": "shiro@st.example.test"}, "login", nil); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("issuer: %v", err)
	}
}

// TestSignupTicketCreatesAccount は、登録チケット（KOS の招待）つきの Microsoft のログインで、一致する人がいなければ人を作ること。
// チケットがなければ作らない（unknown_person）。作った人のセッションには招待の id が入る（ID トークンの kosensai_signup）。
func TestSignupTicketCreatesAccount(t *testing.T) {
	e, entra := microsoftEnv(t)
	claims := map[string]any{"oid": "oid-new", "email": "new@st.example.test", "name": "新入生"}

	// チケットがなければ、知らない人は入れない（作らない）
	if _, err := entra.login(t, e, claims, "login", nil); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("チケットなし: %v", err)
	}
	e.svc.SignupOf = func(context.Context, string) (string, error) { return "inv-42", nil }
	res, err := entra.login(t, e, claims, "login", nil)
	if err != nil || res.Login == nil {
		t.Fatalf("チケットつき: %+v %v", res, err)
	}
	pr := res.Login.Principal
	if pr.Email != "new@st.example.test" || pr.SignupInvite != "inv-42" {
		t.Fatalf("principal = %+v", pr)
	}
	p, err := e.svc.Store.PersonByEmail(e.ctx, "new@st.example.test")
	if err != nil || p.Status != domain.StatusActive {
		t.Fatalf("作られた人: %+v %v", p, err)
	}
	if f, err := e.svc.Store.FederatedOf(e.ctx, p.ID, "microsoft"); err != nil || f == nil {
		t.Fatalf("Microsoft の連携がない: %v", err)
	}
	// 二度目は、作られた人として入る（招待は一致する人の登録にだけ効く。新しい人は作らない）
	res2, err := entra.login(t, e, claims, "login", nil)
	if err != nil || res2.Login.Principal.PersonID != pr.PersonID {
		t.Fatalf("二度目: %v", err)
	}
}
