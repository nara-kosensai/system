package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	port "github.com/fumikun/hr/libs/go/rp/principal"
)

// 偽の Microsoft Entra ID（試験用。httptest）。JWKS と token の応答だけを持つ。
// 鍵はテストの中で作る RS256。実際の Entra の代わりに、検査の経路を通す。

const (
	testEntraTenant   = "11111111-2222-3333-4444-555555555555"
	testEntraOtherTen = "99999999-8888-7777-6666-555555555555"
	testEntraClient   = "entra-client-id"
	testEntraSecret   = "entra-secret-value-XYZ"
	testEntraDomain   = "nara-k.ac.jp"
)

var (
	testRSAOnce  sync.Once
	testRSAKey   *rsa.PrivateKey
	testRSAOther *rsa.PrivateKey
)

// testRSA は試験用の RSA の鍵（署名の鍵と、別の鍵）。
func testRSA(t *testing.T) (*rsa.PrivateKey, *rsa.PrivateKey) {
	t.Helper()
	testRSAOnce.Do(func() {
		var err error
		testRSAKey, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		testRSAOther, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
	})
	return testRSAKey, testRSAOther
}

// fakeEntra は偽の Entra。JWKS（kid は k1）と token の応答を返す。
type fakeEntra struct {
	t        *testing.T
	srv      *httptest.Server
	key      *rsa.PrivateKey
	tenant   string
	clientID string

	mu          sync.Mutex
	idToken     string
	tokenStatus int // 0 なら 200。それ以外なら、その状態で error を返す
	forms       []url.Values
	// accessToken と grantedScope は token の応答に入れる（写真の試験で使う）
	accessToken  string
	grantedScope string
	// photoStatus は Graph の写真の応答（0 なら 200 と photo。photo が nil なら 404）
	photoStatus int
	photo       []byte
	photoAuth   []string // Graph に送った Authorization（試験の検査用）
	photoCalls  int
}

func newFakeEntra(t *testing.T) *fakeEntra {
	t.Helper()
	key, _ := testRSA(t)
	f := &fakeEntra{t: t, key: key, tenant: testEntraTenant, clientID: testEntraClient}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /"+testEntraTenant+"/discovery/v2.0/keys", func(w http.ResponseWriter, r *http.Request) {
		set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}}
		_ = json.NewEncoder(w).Encode(set)
	})
	mux.HandleFunc("POST /"+testEntraTenant+"/oauth2/v2.0/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.forms = append(f.forms, r.PostForm)
		status, tok := f.tokenStatus, f.idToken
		f.mu.Unlock()
		if status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"secret-echo ` + testEntraSecret + `"}`))
			return
		}
		f.mu.Lock()
		access, granted := f.accessToken, f.grantedScope
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"token_type": "Bearer", "id_token": tok,
			"access_token": access, "scope": granted})
	})
	mux.HandleFunc("GET /v1.0/me/photos/96x96/$value", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.photoCalls++
		f.photoAuth = append(f.photoAuth, r.Header.Get("Authorization"))
		status, body := f.photoStatus, f.photo
		f.mu.Unlock()
		switch {
		case status != 0:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":{"code":"x"}}`))
		case body == nil:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(body)
		}
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeEntra) issuer() string { return f.srv.URL + "/" + f.tenant + "/v2.0" }

func (f *fakeEntra) setToken(tok string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idToken = tok
}

func (f *fakeEntra) setTokenStatus(s int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokenStatus = s
}

func (f *fakeEntra) setPhoto(status int, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.photoStatus, f.photo = status, body
}

func (f *fakeEntra) setGrant(access, scope string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accessToken, f.grantedScope = access, scope
}

func (f *fakeEntra) photoCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.photoCalls
}

func (f *fakeEntra) lastForm() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.forms) == 0 {
		return nil
	}
	return f.forms[len(f.forms)-1]
}

// baseClaims は、検査を全部通る既定の ID トークンの値（nonce は呼ぶ側が入れる）。
func (f *fakeEntra) baseClaims(nonce string) map[string]any {
	now := time.Now().Unix()
	return map[string]any{
		"iss": f.issuer(), "aud": f.clientID, "exp": now + 3600, "iat": now, "nbf": now,
		"tid": f.tenant, "oid": uuid.NewString(), "sub": "sub-not-used",
		"email": "student@" + testEntraDomain, "name": "生徒 太郎", "nonce": nonce,
		"sid": "sid-entra-1", "amr": []string{"pwd"}, "auth_time": now,
	}
}

// signRS は claims を RS256 で署名する（kid は k1。key は省略で署名の鍵）。
func (f *fakeEntra) signRS(claims map[string]any, key *rsa.PrivateKey) string {
	f.t.Helper()
	if key == nil {
		key = f.key
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: &jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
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

// signHS は HS256 で署名する（alg の検査の試験。鍵は適当）。
func (f *fakeEntra) signHS(claims map[string]any) string {
	f.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256, Key: &jose.JSONWebKey{Key: []byte("0123456789abcdef0123456789abcdef"), KeyID: "k1"}}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	b, _ := json.Marshal(claims)
	obj, err := signer.Sign(b)
	if err != nil {
		f.t.Fatal(err)
	}
	s, _ := obj.CompactSerialize()
	return s
}

// signNone は alg が none の、署名のない JWT（検査で必ず拒否される）。
func signNone(claims map[string]any) string {
	h, _ := json.Marshal(map[string]any{"alg": "none", "kid": "k1"})
	b, _ := json.Marshal(claims)
	return base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b) + "."
}

// newTestEntra は偽の Entra に向けた Entra（検査の設定はテストと同じ）を作る。
func newTestEntra(t *testing.T, f *fakeEntra) *Entra {
	t.Helper()
	e, err := NewEntra(EntraConfig{Authority: f.srv.URL, ClientID: testEntraClient, ClientSecret: testEntraSecret,
		TenantID: testEntraTenant, EmailDomains: []string{testEntraDomain}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// fakeEntraLogins は人と Entra のアカウントの対応の代わり（ルールは sessions.Logins に合わせる）。
type fakeEntraLogins struct {
	mu        sync.Mutex
	people    map[string]uuid.UUID // "tid|oid" → 人
	byEmail   map[string]uuid.UUID // メール → 人（結び付けの候補）
	inactive  map[uuid.UUID]bool   // active でない人（結び付けない）
	linkCount map[uuid.UUID]int
	linkFail  error    // Link が返す誤り（試験用）
	linked    []string // 記録（"email:" か "invite:" と人の id）
}

func newFakeEntraLogins() *fakeEntraLogins {
	return &fakeEntraLogins{people: map[string]uuid.UUID{}, byEmail: map[string]uuid.UUID{}, inactive: map[uuid.UUID]bool{}, linkCount: map[uuid.UUID]int{}}
}

func (l *fakeEntraLogins) PersonByMicrosoft(_ context.Context, tid, oid string) (uuid.UUID, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.people[tid+"|"+oid]
	return p, ok, nil
}

func (l *fakeEntraLogins) LinkByEmail(_ context.Context, email, tid, oid string, _ port.Meta) (port.LinkResult, uuid.UUID, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.byEmail[email]
	if !ok {
		return port.LinkNone, uuid.Nil, nil
	}
	if l.inactive[p] {
		return port.LinkInactive, uuid.Nil, nil
	}
	if l.linkCount[p] > 0 {
		return port.LinkConflict, uuid.Nil, nil
	}
	l.people[tid+"|"+oid] = p
	l.linkCount[p]++
	l.linked = append(l.linked, "email:"+p.String())
	return port.LinkDone, p, nil
}

func (l *fakeEntraLogins) Link(_ context.Context, p uuid.UUID, tid, oid string, _ port.Meta) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.linkFail != nil {
		return l.linkFail
	}
	if _, ok := l.people[tid+"|"+oid]; ok {
		return port.ErrLinkConflict
	}
	l.people[tid+"|"+oid] = p
	l.linkCount[p]++
	l.linked = append(l.linked, "invite:"+p.String())
	return nil
}

func (l *fakeEntraLogins) linkedList() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.linked...)
}

// recSessions は fakeSessions に、auth_time と再認証の呼び出しを覚える。
type recSessions struct {
	*fakeSessions
	rmu        sync.Mutex
	authTimes  []time.Time
	logins     []port.RPLogin
	reauthed   []uuid.UUID
	reauthErr  error
	sessionIDs []uuid.UUID
}

func (s *recSessions) StartOIDCSession(ctx context.Context, p uuid.UUID, l port.RPLogin, at time.Time, m port.Meta) (string, *port.Principal, error) {
	s.rmu.Lock()
	s.authTimes = append(s.authTimes, at)
	s.logins = append(s.logins, l)
	s.rmu.Unlock()
	return s.fakeSessions.StartOIDCSession(ctx, p, l, at, m)
}

func (s *recSessions) ReauthOIDCSession(_ context.Context, sid, p uuid.UUID, l port.RPLogin, at time.Time, _ port.Meta) error {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	if s.reauthErr != nil {
		return s.reauthErr
	}
	s.reauthed = append(s.reauthed, p)
	s.sessionIDs = append(s.sessionIDs, sid)
	s.authTimes = append(s.authTimes, at)
	s.logins = append(s.logins, l)
	return nil
}

func (s *recSessions) lastLogin() port.RPLogin {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	return s.logins[len(s.logins)-1]
}

func (s *recSessions) lastAuthTime() time.Time {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	return s.authTimes[len(s.authTimes)-1]
}

// entraRig は Entra の経路の試験の一式（偽の Entra・人・セッション・pre-login）。
type entraRig struct {
	t      *testing.T
	fe     *fakeEntra
	svc    *Service
	sess   *recSessions
	logins *fakeEntraLogins
	joiner *fakeJoiner
	pre    *memPre
}

func newEntraRig(t *testing.T) *entraRig {
	t.Helper()
	fe := newFakeEntra(t)
	r := &entraRig{t: t, fe: fe, sess: &recSessions{fakeSessions: &fakeSessions{present: true, status: "active"}},
		logins: newFakeEntraLogins(), joiner: &fakeJoiner{created: true}, pre: &memPre{}}
	r.svc = &Service{
		Entra: newTestEntra(t, fe), Logins: r.logins, Joiner: r.joiner, Registrar: r.joiner,
		Sessions: r.sess, Pre: r.pre, Replay: &memReplay{}, Runner: directRunner{},
		SiteURL: "https://system.example.test",
	}
	return r
}

// entraStart は、ログイン（または招待・再認証）を始めた結果。
type entraStart struct {
	authURL string
	pre     string
	state   string
	nonce   string
}

func (r *entraRig) begin(next string, reauth *uuid.UUID) entraStart {
	r.t.Helper()
	authURL, pre, err := r.svc.Begin(context.Background(), next, reauth, false)
	if err != nil {
		r.t.Fatalf("begin: %v", err)
	}
	return r.parse(authURL, pre)
}

func (r *entraRig) beginSignup(invite string) entraStart {
	r.t.Helper()
	authURL, pre, err := r.svc.BeginSignup(context.Background(), invite, "")
	if err != nil {
		r.t.Fatalf("begin signup: %v", err)
	}
	return r.parse(authURL, pre)
}

func (r *entraRig) parse(authURL, pre string) entraStart {
	u, err := url.Parse(authURL)
	if err != nil {
		r.t.Fatal(err)
	}
	q := u.Query()
	return entraStart{authURL: authURL, pre: pre, state: q.Get("state"), nonce: q.Get("nonce")}
}

// finish は、ID トークン（claims）を Entra が返したものとして、Callback を通す。
func (r *entraRig) finish(s entraStart, claims map[string]any) CallbackResult {
	r.t.Helper()
	if claims != nil {
		if v, _ := claims["nonce"].(string); v == "" {
			claims["nonce"] = s.nonce
		}
		r.fe.setToken(r.fe.signRS(claims, nil))
	}
	res, err := r.svc.Callback(context.Background(), s.pre, s.state, "code-1", port.Meta{})
	if err != nil {
		r.t.Fatalf("callback: %v", err)
	}
	return res
}

// 試験で使う人（有効な人を一人、Entra の対応つき）
func (r *entraRig) linkPerson(tid, oid string, status string) uuid.UUID {
	p := uuid.New()
	r.logins.people[tid+"|"+oid] = p
	r.logins.linkCount[p]++
	if status != "active" {
		r.sess.status = status
	}
	return p
}
