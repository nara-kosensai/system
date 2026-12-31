package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/rp/auth/domain"
	port "github.com/fumikun/hr/libs/go/rp/principal"
)

const testClient = "hr-login"

// fakeOP は Kosensai ID の代わり（discovery・PAR・token・JWKS・end_session）。
type fakeOP struct {
	t    *testing.T
	srv  *httptest.Server
	key  *ecdsa.PrivateKey
	kid  string
	mu   sync.Mutex
	pars map[string]url.Values // request_uri → PAR の値
	// 次の ID トークンの中身（テストが変える）
	sub, sid, acr string
	amr           []string
	authTime      time.Time
	nonceOverride string
	// federations は ID トークンの kosensai:federations（nil ならクレームを入れない）
	federations []string
	// 登録のとき（email・profile のスコープ）の ID トークンの中身。signupOverride は招待の id を差し替える（不一致の試験）
	email, name    string
	signupOverride string
}

func newFakeOP(t *testing.T) *fakeOP {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeOP{t: t, key: key, kid: "op-1", pars: map[string]url.Values{}, sub: uuid.NewString(), sid: "sid-1", acr: "aal1", amr: []string{"otp"}, authTime: time.Now()}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/oauth2/authorize",
			"token_endpoint": f.srv.URL + "/oauth2/token", "jwks_uri": f.srv.URL + "/oauth2/jwks",
			"pushed_authorization_request_endpoint": f.srv.URL + "/oauth2/par",
			"end_session_endpoint":                  f.srv.URL + "/oauth2/end_session",
			"response_types_supported":              []string{"code"}, "subject_types_supported": []string{"public"},
			"id_token_signing_alg_values_supported": []string{"ES256"},
		})
	})
	mux.HandleFunc("/oauth2/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: f.kid, Algorithm: "ES256", Use: "sig"}}})
	})
	mux.HandleFunc("/oauth2/par", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		ru := "urn:ietf:params:oauth:request_uri:" + uuid.NewString()
		f.mu.Lock()
		f.pars[ru] = r.PostForm
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"request_uri": ru, "expires_in": 60})
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		// 認可コードは "code:<request_uri>" の形（テストだけ）。PKCE の検査
		parts := strings.SplitN(r.PostForm.Get("code"), ":", 2)
		f.mu.Lock()
		par, ok := f.pars[parts[len(parts)-1]]
		f.mu.Unlock()
		if !ok || len(parts) != 2 {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		if s256(r.PostForm.Get("code_verifier")) != par.Get("code_challenge") {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		nonce := par.Get("nonce")
		if f.nonceOverride != "" {
			nonce = f.nonceOverride
		}
		claims := map[string]any{
			"iss": f.srv.URL, "aud": testClient, "sub": f.sub, "sid": f.sid, "nonce": nonce,
			"acr": f.acr, "amr": f.amr, "auth_time": f.authTime.Unix(),
			"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(),
		}
		if f.federations != nil {
			claims["kosensai:federations"] = f.federations
		}
		// 登録チケットつきの要求（PAR の signup_ticket）は、招待の id を kosensai_signup に入れる（KOS との契約 5）。
		// テストの偽の OP は、チケットの中身を読むだけ（署名の検査は accounts の役目）
		if t := par.Get("signup_ticket"); t != "" {
			var c struct {
				Invite string `json:"invite"`
			}
			if tok, err := jwt.ParseSigned(t, []jose.SignatureAlgorithm{jose.ES256}); err == nil {
				_ = tok.UnsafeClaimsWithoutVerification(&c)
			}
			if f.signupOverride != "" {
				c.Invite = f.signupOverride
			}
			if c.Invite != "" {
				claims["kosensai_signup"] = c.Invite
			}
		}
		if strings.Contains(par.Get("scope"), "email") {
			claims["email"] = f.email
		}
		if strings.Contains(par.Get("scope"), "profile") {
			claims["name"] = f.name
		}
		idt := f.sign(claims, "")
		_ = json.NewEncoder(w).Encode(map[string]any{"id_token": idt, "token_type": "Bearer"})
	})
	mux.HandleFunc("/oauth2/end_session", func(w http.ResponseWriter, r *http.Request) {})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// sign は ES256 の JWT を作る。typ が空なら既定（ID トークン）。
func (f *fakeOP) sign(claims map[string]any, typ string) string {
	opts := (&jose.SignerOptions{}).WithHeader("kid", f.kid)
	if typ != "" {
		opts = opts.WithType(jose.ContentType(typ))
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: f.key}, opts)
	if err != nil {
		f.t.Fatal(err)
	}
	b, _ := json.Marshal(claims)
	obj, err := signer.Sign(b)
	if err != nil {
		f.t.Fatal(err)
	}
	s, err := obj.CompactSerialize()
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

// code は、PAR の要求を承認した後の認可コード（ブラウザの代わり）。
func (f *fakeOP) code(requestURI string) string { return "code:" + requestURI }

func (f *fakeOP) lastPAR(ru string) url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pars[ru]
}

// fakeSessions は identity の代わり。呼ばれた内容を覚える。
type fakeSessions struct {
	mu         sync.Mutex
	status     string
	present    bool
	started    []port.RPLogin
	reauthed   []port.RPLogin
	revSID     []string
	endAll     []uuid.UUID
	statusSet  []string
	profile    []string
	profileFed [][]string
}

func (s *fakeSessions) StartOIDCSession(_ context.Context, p uuid.UUID, l port.RPLogin, _ time.Time, _ port.Meta) (string, *port.Principal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started = append(s.started, l)
	return "session-token", &port.Principal{PersonID: p}, nil
}
func (s *fakeSessions) ReauthOIDCSession(_ context.Context, _, _ uuid.UUID, l port.RPLogin, _ time.Time, _ port.Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reauthed = append(s.reauthed, l)
	return nil
}
func (s *fakeSessions) RevokeOIDCSID(_ context.Context, sid string, _ port.Meta) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revSID = append(s.revSID, sid)
	return 1, nil
}
func (s *fakeSessions) EndAllSessions(_ context.Context, p uuid.UUID, _ port.Meta) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endAll = append(s.endAll, p)
	return 1, nil
}
func (s *fakeSessions) ApplyAccountStatus(_ context.Context, _ uuid.UUID, status, reason string, _ port.Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statusSet = append(s.statusSet, status+":"+reason)
	return nil
}
func (s *fakeSessions) ApplyAccountProfile(_ context.Context, _ uuid.UUID, email, name string, fed []string, _ port.Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profile = append(s.profile, email+"|"+name)
	s.profileFed = append(s.profileFed, fed)
	return nil
}
func (s *fakeSessions) PersonState(_ context.Context, _ uuid.UUID) (string, bool, error) {
	return s.status, s.present, nil
}
func (s *fakeSessions) SessionHint(context.Context, uuid.UUID) (string, error) { return "", nil }
func (s *fakeSessions) Logout(context.Context, *port.Principal, port.Meta) error {
	return nil
}

// memPre は pre_session の代わり。
type memPre struct {
	mu sync.Mutex
	m  map[string]map[string]json.RawMessage
}

func (p *memPre) PutPre(_ context.Context, h []byte, data map[string]json.RawMessage, _ time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]map[string]json.RawMessage{}
	}
	p.m[string(h)] = data
	return nil
}
func (p *memPre) GetPre(_ context.Context, h []byte, _ time.Time) (map[string]json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, ok := p.m[string(h)]
	if !ok {
		return nil, errNotFound
	}
	return d, nil
}

// memReplay は jti の記録の代わり。
type memReplay struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (r *memReplay) RecordJTI(_ context.Context, jti, _ string, _ time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	if r.seen[jti] {
		return false, nil
	}
	r.seen[jti] = true
	return true, nil
}

// directRunner は tx の代わり（そのまま呼ぶ）。
type directRunner struct{}

func (directRunner) Run(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type rig struct {
	op   *fakeOP
	sess *fakeSessions
	pre  *memPre
	rep  *memReplay
	svc  *Service
}

func newRig(t *testing.T) *rig {
	t.Helper()
	op := newFakeOP(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{op: op, sess: &fakeSessions{present: true, status: "active"}, pre: &memPre{}, rep: &memReplay{}}
	r.svc = &Service{
		OP:       NewOP(OPConfig{Issuer: op.srv.URL, ClientID: testClient, Key: key, KeyID: "hr-1"}),
		Sessions: r.sess, Pre: r.pre, Replay: r.rep, Runner: directRunner{},
		SiteURL: "https://system.example.test", Issuer: op.srv.URL, ClientID: testClient,
	}
	return r
}

// login は Begin → 承認 → Callback を通す（成功の経路）。戻り値は Callback の結果と、Cookie の値。
func (r *rig) login(t *testing.T, next string, reauth *uuid.UUID, aal2 bool) (CallbackResult, string) {
	t.Helper()
	authURL, pre, err := r.svc.Begin(context.Background(), next, reauth, aal2)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	u, _ := url.Parse(authURL)
	ru := u.Query().Get("request_uri")
	state := r.op.lastPAR(ru).Get("state")
	res, err := r.svc.Callback(context.Background(), pre, state, r.op.code(ru), port.Meta{})
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	return res, pre
}

func TestLoginRoundTripChecksPKCEStateAndNonce(t *testing.T) {
	r := newRig(t)
	res, _ := r.login(t, "/vote?x=1", nil, false)
	if res.Failure != "" || res.SessionToken == "" || res.Next != "/vote?x=1" {
		t.Fatalf("result = %+v", res)
	}
	if len(r.sess.started) != 1 || r.sess.started[0].SID != "sid-1" || r.sess.started[0].ACR != "aal1" {
		t.Fatalf("started = %+v", r.sess.started)
	}
}

func TestBeginSendsPARWithMaxAgeZeroForReauth(t *testing.T) {
	r := newRig(t)
	sid := uuid.New()
	authURL, _, err := r.svc.Begin(context.Background(), "/x", &sid, true)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(authURL)
	par := r.op.lastPAR(u.Query().Get("request_uri"))
	if par.Get("max_age") != "0" || par.Get("acr_values") != "aal2" {
		t.Fatalf("PAR params = %v", par)
	}
	if par.Get("code_challenge_method") != "S256" || par.Get("redirect_uri") != "https://system.example.test/api/v1/auth/callback" {
		t.Fatalf("PAR params = %v", par)
	}
}

func TestCallbackRejectsStateAndNonceMismatch(t *testing.T) {
	r := newRig(t)
	_, pre, err := r.svc.Begin(context.Background(), "/", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.svc.Callback(context.Background(), pre, "wrong-state", "code:x", port.Meta{})
	if err != nil || res.Failure != "state" {
		t.Fatalf("state mismatch: %+v %v", res, err)
	}

	// nonce が違う ID トークン
	r2 := newRig(t)
	r2.op.nonceOverride = "not-the-nonce"
	authURL, pre2, _ := r2.svc.Begin(context.Background(), "/", nil, false)
	u, _ := url.Parse(authURL)
	ru := u.Query().Get("request_uri")
	res, _ = r2.svc.Callback(context.Background(), pre2, r2.op.lastPAR(ru).Get("state"), r2.op.code(ru), port.Meta{})
	if res.Failure != "sign-in" || len(r2.sess.started) != 0 {
		t.Fatalf("nonce mismatch: %+v started=%d", res, len(r2.sess.started))
	}
}

func TestCallbackRejectsReusedPreState(t *testing.T) {
	r := newRig(t)
	authURL, pre, _ := r.svc.Begin(context.Background(), "/", nil, false)
	u, _ := url.Parse(authURL)
	ru := u.Query().Get("request_uri")
	state := r.op.lastPAR(ru).Get("state")
	if res, _ := r.svc.Callback(context.Background(), pre, state, r.op.code(ru), port.Meta{}); res.Failure != "" {
		t.Fatalf("first: %+v", res)
	}
	if res, _ := r.svc.Callback(context.Background(), pre, state, r.op.code(ru), port.Meta{}); res.Failure != "expired" {
		t.Fatalf("second use must fail: %+v", res)
	}
}

func TestCallbackNotInvitedAndInactive(t *testing.T) {
	r := newRig(t)
	r.sess.present = false
	if res, _ := r.login(t, "/", nil, false); res.Failure != "not-invited" {
		t.Fatalf("not invited: %+v", res)
	}
	r.sess.present, r.sess.status = true, "suspended"
	if res, _ := r.login(t, "/", nil, false); res.Failure != "inactive" {
		t.Fatalf("suspended: %+v", res)
	}
}

func TestReauthUpdatesSessionInsteadOfStarting(t *testing.T) {
	r := newRig(t)
	sid := uuid.New()
	r.op.acr = "aal2"
	r.op.amr = []string{"hwk"}
	res, _ := r.login(t, "/admin", &sid, true)
	if !res.Reauthed || res.Next != "/admin" || len(r.sess.reauthed) != 1 || len(r.sess.started) != 0 {
		t.Fatalf("reauth: %+v reauthed=%d started=%d", res, len(r.sess.reauthed), len(r.sess.started))
	}
	if r.sess.reauthed[0].ACR != "aal2" || r.sess.reauthed[0].AMR[0] != "hwk" {
		t.Fatalf("reauth values = %+v", r.sess.reauthed[0])
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "/",
		"/vote":             "/vote",
		"/vote?a=1#x":       "/vote?a=1#x",
		"//evil.example":    "/",
		"https://evil":      "/",
		"/\\evil.example":   "/",
		"javascript:alert1": "/",
		"vote":              "/",
		"/a\r\nSet-Cookie:": "/",
	} {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---- Back-Channel Logout と、アカウントのイベント ----

func (f *fakeOP) logoutToken(overrides map[string]any, typ string) string {
	now := time.Now()
	c := map[string]any{
		"iss": f.srv.URL, "aud": testClient, "iat": now.Unix(), "exp": now.Add(2 * time.Minute).Unix(),
		"jti": uuid.NewString(), "sub": f.sub, "sid": f.sid,
		"events": map[string]any{domain.BackchannelEvent: map[string]any{}},
	}
	for k, v := range overrides {
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
	}
	if typ == "" {
		typ = domain.TypLogout
	}
	return f.sign(c, typ)
}

func (f *fakeOP) eventToken(name string, sub uuid.UUID, typ string, extra map[string]any) string {
	now := time.Now()
	c := map[string]any{
		"iss": f.srv.URL, "aud": testClient, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"jti": uuid.NewString(), "sub": sub.String(),
		"events": map[string]any{domain.EventPrefix + name: map[string]any{}},
	}
	for k, v := range extra {
		c[k] = v
	}
	if typ == "" {
		typ = domain.TypEvent
	}
	return f.sign(c, typ)
}

func TestBackchannelLogoutEndsSessionBySID(t *testing.T) {
	r := newRig(t)
	if err := r.svc.BackchannelLogout(context.Background(), r.op.logoutToken(nil, ""), port.Meta{}); err != nil {
		t.Fatal(err)
	}
	if len(r.sess.revSID) != 1 || r.sess.revSID[0] != "sid-1" {
		t.Fatalf("revoked = %v", r.sess.revSID)
	}
}

func TestBackchannelLogoutBySubWhenNoSID(t *testing.T) {
	r := newRig(t)
	tok := r.op.logoutToken(map[string]any{"sid": nil}, "")
	if err := r.svc.BackchannelLogout(context.Background(), tok, port.Meta{}); err != nil {
		t.Fatal(err)
	}
	if len(r.sess.endAll) != 1 {
		t.Fatalf("end-all = %v", r.sess.endAll)
	}
}

func TestBackchannelLogoutRejections(t *testing.T) {
	cases := map[string]struct {
		token func(f *fakeOP) string
	}{
		"wrong signature": {func(f *fakeOP) string {
			other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			g := &fakeOP{t: f.t, srv: f.srv, key: other, kid: f.kid, sub: f.sub, sid: f.sid}
			return g.logoutToken(nil, "")
		}},
		"wrong audience": {func(f *fakeOP) string { return f.logoutToken(map[string]any{"aud": "someone-else"}, "") }},
		"expired": {func(f *fakeOP) string {
			return f.logoutToken(map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}, "")
		}},
		"wrong typ":         {func(f *fakeOP) string { return f.logoutToken(nil, domain.TypEvent) }},
		"nonce present":     {func(f *fakeOP) string { return f.logoutToken(map[string]any{"nonce": "n"}, "") }},
		"no events":         {func(f *fakeOP) string { return f.logoutToken(map[string]any{"events": nil}, "") }},
		"no sub and no sid": {func(f *fakeOP) string { return f.logoutToken(map[string]any{"sub": nil, "sid": nil}, "") }},
		"wrong issuer":      {func(f *fakeOP) string { return f.logoutToken(map[string]any{"iss": "https://evil.example"}, "") }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			err := r.svc.BackchannelLogout(context.Background(), c.token(r.op), port.Meta{})
			if !errors.Is(err, domain.ErrInvalidToken) {
				t.Fatalf("err = %v, want invalid", err)
			}
			if len(r.sess.revSID) != 0 || len(r.sess.endAll) != 0 {
				t.Fatal("a rejected token must not end sessions")
			}
		})
	}
}

func TestBackchannelLogoutReplayIsRejected(t *testing.T) {
	r := newRig(t)
	tok := r.op.logoutToken(nil, "")
	if err := r.svc.BackchannelLogout(context.Background(), tok, port.Meta{}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.BackchannelLogout(context.Background(), tok, port.Meta{}); !errors.Is(err, ErrReplay) {
		t.Fatalf("replay err = %v", err)
	}
	if len(r.sess.revSID) != 1 {
		t.Fatalf("the replay must not end sessions again: %v", r.sess.revSID)
	}
}

func TestAccountEventAppliesAndDedupes(t *testing.T) {
	r := newRig(t)
	person := uuid.New()
	tok := r.op.eventToken("account.suspended", person, "", nil)
	name, applied, err := r.svc.AccountEvent(context.Background(), tok, port.Meta{})
	if err != nil || !applied || name != "account.suspended" {
		t.Fatalf("first: name=%s applied=%v err=%v", name, applied, err)
	}
	if len(r.sess.statusSet) != 1 || r.sess.statusSet[0] != "suspended:account.suspended" {
		t.Fatalf("status = %v", r.sess.statusSet)
	}
	// 同じ jti の再送は、もう一度反映しない（200 相当で、applied は false）
	_, applied, err = r.svc.AccountEvent(context.Background(), tok, port.Meta{})
	if err != nil || applied || len(r.sess.statusSet) != 1 {
		t.Fatalf("replay: applied=%v err=%v statuses=%v", applied, err, r.sess.statusSet)
	}
}

func TestAccountEventUpdatedCarriesProfile(t *testing.T) {
	r := newRig(t)
	person := uuid.New()
	tok := r.op.eventToken("account.updated", person, "", map[string]any{
		"account": map[string]any{"email": "a@example.test", "displayName": "A", "status": "active"},
	})
	if _, applied, err := r.svc.AccountEvent(context.Background(), tok, port.Meta{}); err != nil || !applied {
		t.Fatalf("updated: %v %v", applied, err)
	}
	if len(r.sess.profile) != 1 || r.sess.profile[0] != "a@example.test|A" {
		t.Fatalf("profile = %v", r.sess.profile)
	}
	// 写しがないのは不正
	bad := r.op.eventToken("account.updated", uuid.New(), "", nil)
	if _, _, err := r.svc.AccountEvent(context.Background(), bad, port.Meta{}); !errors.Is(err, domain.ErrInvalidToken) {
		t.Fatalf("updated without account: %v", err)
	}
}

func TestAccountEventRejections(t *testing.T) {
	r := newRig(t)
	cases := map[string]string{
		"unknown event name": r.op.eventToken("account.deleted", uuid.New(), "", nil),
		"logout typ":         r.op.eventToken("account.suspended", uuid.New(), domain.TypLogout, nil),
		"not a uuid sub":     r.op.sign(map[string]any{"iss": r.op.srv.URL, "aud": testClient, "sub": "x", "jti": "j", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "events": map[string]any{domain.EventPrefix + "account.suspended": map[string]any{}}}, domain.TypEvent),
	}
	for name, tok := range cases {
		if _, _, err := r.svc.AccountEvent(context.Background(), tok, port.Meta{}); !errors.Is(err, domain.ErrInvalidToken) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(r.sess.statusSet) != 0 {
		t.Fatalf("rejected events must not change anything: %v", r.sess.statusSet)
	}
}

var errNotFound = errors.New("not found")

// TestCallbackStoresFederations は、ログインの ID トークンの提供元（kosensai:federations）を、セッションの入り口に渡すことを確かめる。
// スコープは PAR で要求する。クレームがなければ空（学生の確認は閉じる。10-FR-73）。
func TestCallbackStoresFederations(t *testing.T) {
	r := newRig(t)
	r.op.federations = []string{"microsoft"}
	r.login(t, "/shifts", nil, false)
	if len(r.sess.started) != 1 {
		t.Fatalf("started = %d", len(r.sess.started))
	}
	if got := r.sess.started[0].Federations; len(got) != 1 || got[0] != "microsoft" {
		t.Fatalf("federations at login = %v", got)
	}
	authURL, _, err := r.svc.Begin(context.Background(), "/x", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(authURL)
	if scope := r.op.lastPAR(u.Query().Get("request_uri")).Get("scope"); scope != "openid kosensai:federations" {
		t.Fatalf("scope in PAR = %q", scope)
	}

	r2 := newRig(t)
	r2.op.federations = nil
	r2.login(t, "/shifts", nil, false)
	if got := r2.sess.started[0].Federations; len(got) != 0 {
		t.Fatalf("no claim must mean no federation, got %v", got)
	}
}

// TestAccountEventCarriesFederations は、account.updated の提供元が KOS の写しに渡ることを確かめる（連携の変化を写す）。
func TestAccountEventCarriesFederations(t *testing.T) {
	r := newRig(t)
	person := uuid.New()
	tok := r.op.eventToken("account.updated", person, "", map[string]any{
		"account": map[string]any{"email": "a@example.test", "displayName": "A", "status": "active", "federations": []string{"microsoft"}},
	})
	if _, applied, err := r.svc.AccountEvent(context.Background(), tok, port.Meta{}); err != nil || !applied {
		t.Fatalf("updated: %v %v", applied, err)
	}
	if len(r.sess.profileFed) != 1 || len(r.sess.profileFed[0]) != 1 || r.sess.profileFed[0][0] != "microsoft" {
		t.Fatalf("federations = %v", r.sess.profileFed)
	}
}

// fakeJoiner は登録の人の作成（invite が満たす）の代わり。呼ばれた内容を覚え、結果を返す。
type fakeJoiner struct {
	mu      sync.Mutex
	calls   []joinCall
	created bool
	err     error
	// 招待なしの登録（Register）の記録と、返すエラー
	registered  []joinCall
	registerErr error
}

type joinCall struct {
	invite, email, name string
	person              uuid.UUID
}

func (j *fakeJoiner) Join(_ context.Context, inv string, p uuid.UUID, email, name string, _ port.Meta) (bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.calls = append(j.calls, joinCall{invite: inv, email: email, name: name, person: p})
	return j.created, j.err
}

// Register は招待なしの登録（Registrar）。invite は空で覚える。
func (j *fakeJoiner) Register(_ context.Context, p uuid.UUID, email, name string, _ port.Meta) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.registered = append(j.registered, joinCall{person: p, email: email, name: name})
	return j.registerErr
}

func (j *fakeJoiner) called() []joinCall {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]joinCall(nil), j.calls...)
}

// ticketFor は、招待の id を入れた登録チケット（JWT。署名の鍵はテストのもの）を作る。
func ticketFor(t *testing.T, invite string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(map[string]any{"iss": testClient, "sub": testClient, "invite": invite, "jti": uuid.NewString(), "exp": time.Now().Add(5 * time.Minute).Unix()}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// signupLogin は、登録チケットつきの要求（BeginSignup）から、承認と Callback までを通す。
func (r *rig) signupLogin(t *testing.T, invite, ticket string) (CallbackResult, string) {
	t.Helper()
	authURL, pre, err := r.svc.BeginSignup(context.Background(), invite, ticket)
	if err != nil {
		t.Fatalf("begin signup: %v", err)
	}
	u, _ := url.Parse(authURL)
	ru := u.Query().Get("request_uri")
	par := r.op.lastPAR(ru)
	res, err := r.svc.Callback(context.Background(), pre, par.Get("state"), r.op.code(ru), port.Meta{})
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	return res, ru
}

// 登録チケットは PAR の要求に入り、登録のログインは名前とメールを求める（KOS の人の作成に使う）。
func TestBeginSignupSendsTicketAndProfileScopesInPAR(t *testing.T) {
	r := newRig(t)
	r.svc.Joiner = &fakeJoiner{created: true}
	r.op.email, r.op.name = "new@example.test", "新しい人"
	_, ru := r.signupLogin(t, "inv-1", "ticket-jwt")
	par := r.op.lastPAR(ru)
	if par.Get("signup_ticket") != "ticket-jwt" {
		t.Fatalf("PAR の signup_ticket = %q", par.Get("signup_ticket"))
	}
	for _, sc := range []string{"profile", "email", domain.ScopeFederations} {
		if !strings.Contains(par.Get("scope"), sc) {
			t.Fatalf("scope に %s がない: %s", sc, par.Get("scope"))
		}
	}
}

// 新しい人: 招待の属性で人を作り（同じ id・メールは小文字）、ログインさせて、登録の完了の画面へ戻す。
func TestSignupCreatesPersonThenLogsIn(t *testing.T) {
	r := newRig(t)
	j := &fakeJoiner{created: true}
	r.svc.Joiner = j
	r.op.email, r.op.name = "New@Example.test", "新しい人"
	r.sess.present = false
	res, _ := r.signupLogin(t, "inv-1", ticketFor(t, "inv-1"))
	if res.Failure != "" || res.SessionToken == "" || res.Next != SignupDone+"?status=created" {
		t.Fatalf("result = %+v", res)
	}
	calls := j.called()
	if len(calls) != 1 || calls[0].invite != "inv-1" || calls[0].person.String() != r.op.sub || calls[0].name != "新しい人" {
		t.Fatalf("join calls = %+v", calls)
	}
	if len(r.sess.started) != 1 {
		t.Fatalf("セッションが作られていない: %+v", r.sess.started)
	}
}

// 既にいる人: 属性は変えず（Join を呼ばない）、そのままログインさせ、「既に登録されています」の画面へ戻す。
func TestSignupExistingPersonOnlyLogsIn(t *testing.T) {
	r := newRig(t)
	j := &fakeJoiner{}
	r.svc.Joiner = j
	res, _ := r.signupLogin(t, "inv-1", ticketFor(t, "inv-1"))
	if res.Failure != "" || res.SessionToken == "" || res.Next != SignupDone+"?status=existing" {
		t.Fatalf("result = %+v", res)
	}
	if got := j.called(); len(got) != 0 {
		t.Fatalf("既にいる人に Join を呼んだ: %+v", got)
	}
}

// 使えない招待（期限切れ・取り消し・上限・メールの重なり）: 人は作らず、ログインもさせず、join-invalid にする。
func TestSignupUnusableInviteCreatesNothing(t *testing.T) {
	r := newRig(t)
	r.svc.Joiner = &fakeJoiner{err: ErrSignupUnusable}
	r.sess.present = false
	res, _ := r.signupLogin(t, "inv-1", ticketFor(t, "inv-1"))
	if res.Failure != "join-invalid" || res.SessionToken != "" || len(r.sess.started) != 0 {
		t.Fatalf("result = %+v started=%d", res, len(r.sess.started))
	}
}

// ID トークンの招待が、このログインの招待と違えば、登録は受けない（別の招待で人を作らせない）。
func TestSignupMismatchedInviteClaimIsRefused(t *testing.T) {
	r := newRig(t)
	j := &fakeJoiner{created: true}
	r.svc.Joiner = j
	r.sess.present = false
	r.op.signupOverride = "other-invite"
	res, _ := r.signupLogin(t, "inv-1", ticketFor(t, "inv-1"))
	if res.Failure != "join-invalid" || len(j.called()) != 0 {
		t.Fatalf("result = %+v joins=%d", res, len(j.called()))
	}
}

// 登録の受け口がない（Joiner が nil）ときは、登録のログインは join-invalid（人は作られない）。
func TestSignupWithoutJoinerRefused(t *testing.T) {
	r := newRig(t)
	r.sess.present = false
	if res, _ := r.signupLogin(t, "inv-1", "ticket-jwt"); res.Failure != "join-invalid" {
		t.Fatalf("result = %+v", res)
	}
}

// FedCM のログイン（07-FR-10）: 要求は PAR で送り、FedCM の params には request_uri だけを入れる。完了は Callback と同じ検証で行う。
func TestFedCMRoundTripUsesPARAndSameVerification(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	req, pre, err := r.svc.BeginFedCM(ctx, "/vote?x=1")
	if err != nil {
		t.Fatalf("begin fedcm: %v", err)
	}
	ru := req.Params["request_uri"]
	if req.ClientID != testClient || req.ConfigURL != r.op.srv.URL+"/fedcm/config.json" || ru == "" || len(req.Params) != 1 {
		t.Fatalf("request = %+v", req)
	}
	par := r.op.lastPAR(ru)
	if par.Get("code_challenge_method") != "S256" || par.Get("nonce") != req.Nonce || par.Get("redirect_uri") != "https://system.example.test/api/v1/auth/callback" {
		t.Fatalf("PAR = %v", par)
	}
	res, err := r.svc.CompleteFedCM(ctx, pre, r.op.code(ru), port.Meta{})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if res.Failure != "" || res.SessionToken == "" || res.Next != "/vote?x=1" || len(r.sess.started) != 1 {
		t.Fatalf("result = %+v started = %+v", res, r.sess.started)
	}
	// 同じ pre-login の状態は一度だけ使える
	if res, _ := r.svc.CompleteFedCM(ctx, pre, r.op.code(ru), port.Meta{}); res.Failure != "expired" {
		t.Fatalf("reused pre-login = %+v", res)
	}
}

func TestFedCMRejectsNonceMismatch(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	req, pre, err := r.svc.BeginFedCM(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	r.op.nonceOverride = "attacker-nonce"
	res, err := r.svc.CompleteFedCM(ctx, pre, r.op.code(req.Params["request_uri"]), port.Meta{})
	if err != nil || res.Failure != "sign-in" || res.SessionToken != "" || len(r.sess.started) != 0 {
		t.Fatalf("nonce mismatch = %+v err=%v started=%d", res, err, len(r.sess.started))
	}
}

// FedCM の状態はリダイレクトの戻りに使えず、リダイレクトの状態は FedCM の完了に使えない（取り違えの防止）。
func TestFedCMAndRedirectStatesAreNotInterchangeable(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	req, fedPre, err := r.svc.BeginFedCM(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := r.svc.Callback(ctx, fedPre, "", r.op.code(req.Params["request_uri"]), port.Meta{}); res.Failure != "state" {
		t.Fatalf("redirect callback with a FedCM state = %+v", res)
	}
	authURL, redirPre, err := r.svc.Begin(ctx, "/", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	ru := mustQuery(t, authURL, "request_uri")
	if res, _ := r.svc.CompleteFedCM(ctx, redirPre, r.op.code(ru), port.Meta{}); res.Failure != "expired" {
		t.Fatalf("FedCM completion with a redirect state = %+v", res)
	}
	if res, _ := r.svc.CompleteFedCM(ctx, "", r.op.code(ru), port.Meta{}); res.Failure != "expired" {
		t.Fatalf("FedCM completion without a state = %+v", res)
	}
}

// mustQuery は URL の問い合わせの値を返す（テスト用）。
func mustQuery(t *testing.T, raw, key string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get(key)
}
