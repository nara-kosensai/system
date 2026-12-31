package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	idpg "github.com/fumikun/hr/services/accounts/internal/identity/adapter/out/pg"
	"github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/app/webauthntest"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

const origin = "https://hr.example"

type env struct {
	svc   *app.Service
	pool  *pgxpool.Pool
	clk   *clock.Fake
	m     app.Meta
	ctx   context.Context
	entra *fakeEntra
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.NewWith(t, migrations.FS)
	r := tx.NewRunner(pool)
	clk := clock.NewFake(time.Now())
	wa, err := webauthn.New(&webauthn.Config{RPID: "hr.example", RPDisplayName: "test", RPOrigins: []string{origin}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &app.Service{
		Store: idpg.NewStore(r), Runner: r, Clock: clk, IDs: idgen.V7{}, Audit: auditpg.NewRecorder(r, clk, idgen.V7{}),
		Log: slog.New(slog.NewTextHandler(testLogOut, nil)), WebAuthn: wa, DevLogin: true,
	}
	return &env{svc: svc, pool: pool, clk: clk, m: app.Meta{IP: "192.0.2.10", UserAgent: "Mozilla/5.0 (Macintosh; Mac OS X) Chrome/130 Safari/537"}, ctx: context.Background()}
}

// user はテスト用の有効な人を作る。
func (e *env) user(t *testing.T, email string, admin bool, activated bool) {
	t.Helper()
	var at *time.Time
	if activated {
		v := e.clk.Now().Add(-time.Hour)
		at = &v
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO account (id, email, display_name, status, is_admin, activated_at) VALUES ($1, $2, $3, 'active', $4, $5)`, uuid.New(), email, "名前 "+email, admin, at); err != nil {
		t.Fatal(err)
	}
}

func (e *env) dev(t *testing.T, email string) *app.Login {
	t.Helper()
	l, err := e.svc.DevLoginAs(e.ctx, email, e.m)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func adminOf(t *testing.T, e *env, email string) *port.Principal {
	t.Helper()
	p, err := e.svc.Store.PersonByEmail(e.ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	return &port.Principal{PersonID: p.ID, IsAdmin: true, Email: email}
}

func preTok() string { t, _ := app.NewToken(); return t }

// register は pr のパスキーを登録し、認証器を返す。
func (e *env) register(t *testing.T, pr *port.Principal) *webauthntest.Authenticator {
	t.Helper()
	pre := preTok()
	opts, err := e.svc.BeginPasskeyRegistration(e.ctx, pr, pre)
	if err != nil {
		t.Fatal(err)
	}
	a := webauthntest.New(origin, "hr.example")
	a.BackupEligible = true
	cred, err := a.Create(webauthntest.ToMap(opts))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.FinishPasskeyRegistration(e.ctx, pr, pre, webauthntest.JSON(cred), "Mac", e.m); err != nil {
		t.Fatal(err)
	}
	return a
}

func (e *env) passkeyLogin(t *testing.T, a *webauthntest.Authenticator) (*app.Login, error) {
	t.Helper()
	pre := preTok()
	opts, err := e.svc.BeginPasskeyLogin(e.ctx, pre)
	if err != nil {
		t.Fatal(err)
	}
	cred, err := a.Get(webauthntest.ToMap(opts))
	if err != nil {
		t.Fatal(err)
	}
	return e.svc.FinishPasskeyLogin(e.ctx, pre, webauthntest.JSON(cred), e.m)
}

func TestPasskeyLifecycle(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, false)

	// 管理者は開発用ログインでも入れる（方針の対象外）。パスキーを登録する
	l := e.dev(t, "admin@example.test")
	a := e.register(t, l.Principal)

	// パスキーでログインすると aal2 で、方針を満たす
	l2, err := e.passkeyLogin(t, a)
	if err != nil {
		t.Fatal(err)
	}
	if l2.Principal.AAL != "aal2" || !l2.Principal.IsAdmin {
		t.Fatalf("passkey login: %+v", l2.Principal)
	}
	// Resolve で同じ人に戻る
	pr, err := e.svc.Resolve(e.ctx, l2.Token)
	if err != nil || pr == nil || pr.PersonID != l2.Principal.PersonID {
		t.Fatalf("resolve: %+v %v", pr, err)
	}

	// 同じチャレンジは2回使えない（pre-session から消える）
	pre := preTok()
	opts, _ := e.svc.BeginPasskeyLogin(e.ctx, pre)
	cred, _ := a.Get(webauthntest.ToMap(opts))
	if _, err := e.svc.FinishPasskeyLogin(e.ctx, pre, webauthntest.JSON(cred), e.m); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.FinishPasskeyLogin(e.ctx, pre, webauthntest.JSON(cred), e.m); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("replay: %v", err)
	}

	// 別のオリジンからの応答は拒否する（フィッシング対策）
	pre = preTok()
	opts, _ = e.svc.BeginPasskeyLogin(e.ctx, pre)
	ch := webauthntest.ToMap(opts)["publicKey"].(map[string]any)["challenge"].(string)
	a.SignCount++
	bad, _ := a.Assert(ch, "https://evil.example")
	if _, err := e.svc.FinishPasskeyLogin(e.ctx, pre, webauthntest.JSON(bad), e.m); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("other origin: %v", err)
	}

	// signCount が後退したら、要確認にしてログインを拒否し、以後も使えない
	a.SignCount = 1
	if _, err := e.passkeyLogin(t, a); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("clone: %v", err)
	}
	keys, _ := e.svc.Passkeys(e.ctx, l.Principal)
	if len(keys) != 1 || keys[0].FlaggedAt == nil {
		t.Fatalf("flag: %+v", keys)
	}
	a.SignCount = 1000
	if _, err := e.passkeyLogin(t, a); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("flagged key still works: %v", err)
	}

	// 最後のログイン手段（要確認でないもの）は消せない。2本目を作れば消せる
	b := e.register(t, l.Principal)
	if err := e.svc.DeletePasskey(e.ctx, l.Principal, keys[0].ID, e.m); err != nil {
		t.Fatal(err)
	}
	keys, _ = e.svc.Passkeys(e.ctx, l.Principal)
	if len(keys) != 1 {
		t.Fatalf("keys: %d", len(keys))
	}
	if err := e.svc.DeletePasskey(e.ctx, l.Principal, keys[0].ID, e.m); !errors.Is(err, domain.ErrLastCredential) {
		t.Fatalf("last credential: %v", err)
	}
	if _, err := e.passkeyLogin(t, b); err != nil {
		t.Fatal(err)
	}

	// 監査の連鎖が壊れていない
	if res, err := auditpg.NewVerifier(tx.NewRunner(e.pool)).Verify(e.ctx, time.Now().AddDate(1, 0, 0)); err != nil || !res.OK {
		t.Fatalf("audit chain: %+v %v", res, err)
	}
}

func TestActivationAndPolicy(t *testing.T) {
	e := newEnv(t)
	e.user(t, "inactive@example.test", false, false)
	e.user(t, "member@example.test", false, true)
	e.user(t, "admin@example.test", true, true)

	// アクティベートされていない人はログインできない（理由は返さない）
	if _, err := e.svc.DevLoginAs(e.ctx, "inactive@example.test", e.m); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("inactive: %v", err)
	}
	// 受け取り（招待の承諾）と同じく activated_at が入ると入れるようになる
	if _, err := e.pool.Exec(e.ctx, `UPDATE account SET activated_at = $1 WHERE email = 'inactive@example.test'`, e.clk.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DevLoginAs(e.ctx, "inactive@example.test", e.m); err != nil {
		t.Fatalf("activation: %v", err)
	}

	m := e.dev(t, "member@example.test")
	adm := e.dev(t, "admin@example.test")

	// 停止すると、既存のセッションが即時に無効になる
	if err := e.svc.Suspend(e.ctx, adm.Principal, m.Principal.PersonID, e.m); err != nil {
		t.Fatal(err)
	}
	if pr, _ := e.svc.Resolve(e.ctx, m.Token); pr != nil {
		t.Fatal("suspended session still resolves")
	}
	if err := e.svc.Suspend(e.ctx, adm.Principal, adm.Principal.PersonID, e.m); !errors.Is(err, domain.ErrSelf) {
		t.Fatalf("self suspend: %v", err)
	}

	// 無操作12時間でセッションが切れる
	e.clk.Advance(13 * time.Hour)
	if pr, _ := e.svc.Resolve(e.ctx, adm.Token); pr != nil {
		t.Fatal("idle session still resolves")
	}

	// 管理者を外されたら、既存のセッションでも管理者の権限は持たない（権限は毎回 DB から読む）
	adm = e.dev(t, "admin@example.test")
	if _, err := e.pool.Exec(e.ctx, `UPDATE account SET is_admin = false WHERE email = 'admin@example.test'`); err != nil {
		t.Fatal(err)
	}
	if pr, _ := e.svc.Resolve(e.ctx, adm.Token); pr != nil && pr.IsAdmin {
		t.Fatal("demoted admin session still has admin rights")
	}
}

func TestStepUp(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, false)
	l := e.dev(t, "admin@example.test")
	a := e.register(t, l.Principal)
	l2, err := e.passkeyLogin(t, a)
	if err != nil {
		t.Fatal(err)
	}
	pr := l2.Principal
	ok, _ := e.svc.StepUpSatisfied(e.ctx, pr, 15*time.Minute, []string{"passkey"}, false)
	if !ok {
		t.Fatal("fresh passkey login should satisfy step-up")
	}
	e.clk.Advance(20 * time.Minute)
	ok, _ = e.svc.StepUpSatisfied(e.ctx, pr, 15*time.Minute, []string{"passkey"}, false)
	if ok {
		t.Fatal("old login should not satisfy step-up")
	}
	pre := preTok()
	opts, err := e.svc.BeginStepUp(e.ctx, pr, pre)
	if err != nil {
		t.Fatal(err)
	}
	cred, _ := a.Get(webauthntest.ToMap(opts))
	tok, err := e.svc.FinishStepUp(e.ctx, pr, pre, webauthntest.JSON(cred), e.m)
	if err != nil {
		t.Fatal(err)
	}
	// トークンを作り直す。古いトークンは使えない
	if p, _ := e.svc.Resolve(e.ctx, l2.Token); p != nil {
		t.Fatal("old token still valid after step-up")
	}
	np, _ := e.svc.Resolve(e.ctx, tok)
	if np == nil || np.SessionID != pr.SessionID {
		t.Fatal("new token")
	}
	if ok, _ := e.svc.StepUpSatisfied(e.ctx, np, 15*time.Minute, []string{"passkey"}, false); !ok {
		t.Fatal("step-up not recorded")
	}
	// パスキーを持つ人には、パスキー以外の要素での再認証を認めない（passkey_absent_only）
	m := e.dev(t, "admin@example.test")
	if ok, _ := e.svc.StepUpSatisfied(e.ctx, m.Principal, 15*time.Minute, []string{"passkey", "dev"}, true); ok {
		t.Fatal("passkey_absent_only ignored")
	}
}

// fakeEntra は Microsoft Entra ID の代わりの OIDC サーバー。
type fakeEntra struct {
	srv       *httptest.Server
	key       *rsa.PrivateKey
	claims    map[string]any // 次に出す ID トークンの中身（nonce・aud・iss・exp は自動）
	challenge string
	tid       string
}

func newFakeEntra(t *testing.T) *fakeEntra {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &fakeEntra{key: k, tid: "11111111-2222-3333-4444-555555555555"}
	mux := http.NewServeMux()
	mux.HandleFunc("/common/discovery/v2.0/keys", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &k.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/{tenant}/oauth2/v2.0/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		// PKCE: code_verifier の S256 が、始めに送った code_challenge と一致すること
		h := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(h[:]) != f.challenge || r.Form.Get("code") != "good-code" {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: k}, (&jose.SignerOptions{}).WithHeader("kid", "k1").WithType("JWT"))
		c := map[string]any{"aud": "client", "iss": f.srv.URL + "/" + f.tid + "/v2.0", "tid": f.tid,
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix()}
		for k, v := range f.claims {
			c[k] = v
		}
		b, _ := json.Marshal(c)
		jws, _ := signer.Sign(b)
		raw, _ := jws.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": raw, "expires_in": 3600})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// login は認可の URL を受け取り、Entra でサインインしたことにしてコールバックを呼ぶ。
func (f *fakeEntra) login(t *testing.T, e *env, claims map[string]any, purpose string, pr *port.Principal) (*app.ProviderResult, error) {
	t.Helper()
	pre := preTok()
	u, err := e.svc.ProviderStart(e.ctx, "microsoft", pre, purpose, pr, "/shifts")
	if err != nil {
		t.Fatal(err)
	}
	pu, _ := url.Parse(u)
	q := pu.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("prompt") != "select_account" || !strings.HasPrefix(u, f.srv.URL+"/"+f.tid+"/oauth2/v2.0/authorize") {
		t.Fatalf("authorize url: %s", u)
	}
	f.challenge = q.Get("code_challenge")
	f.claims = map[string]any{"nonce": q.Get("nonce")}
	for k, v := range claims {
		f.claims[k] = v
	}
	return e.svc.ProviderCallback(e.ctx, "microsoft", pre, q.Get("state"), "good-code", e.m)
}

func TestMicrosoft(t *testing.T) {
	e := newEnv(t)
	f := newFakeEntra(t)
	en, err := app.NewEntra(e.ctx, app.Entra{Authority: f.srv.URL, ClientID: "client", ClientSecret: "s", RedirectURL: "https://hr.example/cb",
		AllowedTenants: []string{f.tid}, AllowedDomains: []string{"*.example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Entra = en
	e.user(t, "taro@st.example.test", false, true)
	e.user(t, "hanako@st.example.test", false, true)

	ok := map[string]any{"oid": "oid-taro", "sub": "s", "email": "taro@st.example.test", "name": "Taro"}
	res, err := f.login(t, e, ok, "login", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Login == nil || res.ReturnTo != "/shifts" || res.Login.Principal.Email != "taro@st.example.test" {
		t.Fatalf("login: %+v", res)
	}

	deny := func(name string, claims map[string]any) {
		t.Helper()
		if _, err := f.login(t, e, claims, "login", nil); !errors.Is(err, domain.ErrLoginFailed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	with := func(k string, v any) map[string]any {
		c := map[string]any{}
		for kk, vv := range ok {
			c[kk] = vv
		}
		c[k] = v
		return c
	}
	deny("許可していないドメイン", with("email", "taro@example.test"))
	deny("登録されていない人", map[string]any{"oid": "oid-jiro", "email": "jiro@st.example.test"})
	deny("別のテナント", with("tid", "99999999-2222-3333-4444-555555555555"))
	deny("発行者の不一致", with("iss", "https://login.microsoftonline.com/"+f.tid+"/v2.0"))
	deny("nonce の不一致", with("nonce", "x"))
	// メール属性を付け替えて、別の人（結び付け済みの太郎の oid）として入ろうとする: oid が太郎に結び付いているので、太郎として入る
	r2, err := f.login(t, e, with("email", "hanako@st.example.test"), "login", nil)
	if err != nil || r2.Login.Principal.Email != "taro@st.example.test" {
		t.Fatalf("relabel: %+v %v", r2, err)
	}
	// 花子のメールで、別の Microsoft アカウント（別の oid）が先に入ると花子に結び付く。そのあと別の oid では入れない
	if _, err := f.login(t, e, map[string]any{"oid": "oid-hanako", "email": "hanako@st.example.test"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	deny("結び付けと違う oid", map[string]any{"oid": "oid-attacker", "email": "hanako@st.example.test"})

	// oid がなければ、sub では代えない
	deny("oid がない", map[string]any{"sub": "s", "email": "taro@st.example.test"})
	// 前のテナントの連携がある人は、いまのテナントの (tid, oid) に置き換わる。別の人は作らない
	if _, err := e.pool.Exec(e.ctx, `UPDATE federated_identity SET tenant = '99999999-2222-3333-4444-555555555555' WHERE subject = 'oid-hanako'`); err != nil {
		t.Fatal(err)
	}
	r4, err := f.login(t, e, map[string]any{"oid": "oid-hanako-new", "email": "hanako@st.example.test"}, "login", nil)
	if err != nil || r4.Login.Principal.Email != "hanako@st.example.test" {
		t.Fatalf("テナントの変更: %+v %v", r4, err)
	}
	deny("置き換えたあとの前の oid", map[string]any{"oid": "oid-hanako", "email": "hanako@st.example.test"})
	// テナントかドメインの許可がなければ作れない
	for _, bad := range []app.Entra{{AllowedTenants: []string{f.tid}}, {AllowedDomains: []string{"nara.kosen-ac.jp"}}} {
		if _, err := app.NewEntra(e.ctx, bad); err == nil {
			t.Error("許可が空のまま作れた")
		}
	}

	// 戻り先は同じオリジンのパスに限る
	pre := preTok()
	u, _ := e.svc.ProviderStart(e.ctx, "microsoft", pre, "login", nil, "//evil.example/")
	pu, _ := url.Parse(u)
	f.challenge = pu.Query().Get("code_challenge")
	f.claims = map[string]any{"nonce": pu.Query().Get("nonce"), "oid": "oid-taro", "email": "taro@st.example.test"}
	r3, err := e.svc.ProviderCallback(e.ctx, "microsoft", pre, pu.Query().Get("state"), "good-code", e.m)
	if err != nil || r3.ReturnTo != "/" {
		t.Fatalf("return_to: %+v %v", r3, err)
	}
	// state が違えば拒否
	pre = preTok()
	_, _ = e.svc.ProviderStart(e.ctx, "microsoft", pre, "login", nil, "")
	if _, err := e.svc.ProviderCallback(e.ctx, "microsoft", pre, "wrong", "good-code", e.m); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("state: %v", err)
	}
	_ = uuid.Nil
}

var testLogOut io.Writer = os.Stderr

// fakeSecond は2つ目の要素の代わり（認証アプリの登録がある人の振る舞い）。
type fakeSecond struct {
	enrolled bool
	totp, rc string
}

func (f *fakeSecond) Enrolled(context.Context, uuid.UUID) (bool, error) { return f.enrolled, nil }
func (f *fakeSecond) VerifyTOTP(_ context.Context, _ uuid.UUID, code string) error {
	if code != f.totp {
		return domain.ErrLoginFailed
	}
	return nil
}
func (f *fakeSecond) UseRecoveryCode(_ context.Context, _ uuid.UUID, code string) error {
	if code != f.rc {
		return domain.ErrLoginFailed
	}
	f.rc = "" // 1回限り
	return nil
}

func TestSecondFactorLogin(t *testing.T) {
	e, f := microsoftEnv(t)
	e.user(t, "member@st.example.test", true, true)
	fs := &fakeSecond{enrolled: true, totp: "654321", rc: "aaaa-bbbb"}
	e.svc.SecondFactor = fs

	// 1つ目の要素（Microsoft）の後は、セッションを作らず2つ目を待つ（05-FR-10）
	pending := func() string {
		t.Helper()
		result, err := f.login(t, e, map[string]any{"oid": "oid-member", "email": "member@st.example.test"}, "login", nil)
		if err != nil {
			t.Fatal(err)
		}
		l := result.Login
		if !l.Pending || l.Principal != nil || l.Token == "" {
			t.Fatalf("2つ目を待っていない: %+v", l)
		}
		return l.Token
	}

	tok := pending()
	if _, err := e.svc.FinishSecondFactor(e.ctx, "", domain.FactorTOTP, "654321", e.m); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("pre-session がないのに通った: %v", err)
	}
	if _, err := e.svc.FinishSecondFactor(e.ctx, tok, domain.FactorTOTP, "000000", e.m); err == nil {
		t.Fatal("違うコードで通った")
	}
	// 間違えても待ち状態は残る。正しいコードで session ができ、amr は2つの要素（aal2）
	l, err := e.svc.FinishSecondFactor(e.ctx, tok, domain.FactorTOTP, "654321", e.m)
	if err != nil {
		t.Fatal(err)
	}
	if l.Pending || l.Principal == nil || l.Principal.AAL != "aal2" {
		t.Fatalf("aal2 にならない: %+v", l.Principal)
	}
	if !slices.Equal(l.Principal.AMR, []string{"microsoft", "totp"}) {
		t.Fatalf("amr: %v", l.Principal.AMR)
	}
	// 待ち状態は1回限り
	if _, err := e.svc.FinishSecondFactor(e.ctx, tok, domain.FactorTOTP, "654321", e.m); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("使い回せた: %v", err)
	}

	// リカバリーコードでも入れる。amr は recovery_code。コードは1回限り
	tok = pending()
	l, err = e.svc.FinishSecondFactor(e.ctx, tok, domain.FactorRecoveryCode, "aaaa-bbbb", e.m)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.Principal.AMR, []string{"microsoft", "recovery_code"}) {
		t.Fatalf("amr: %v", l.Principal.AMR)
	}
	tok = pending()
	if _, err := e.svc.FinishSecondFactor(e.ctx, tok, domain.FactorRecoveryCode, "aaaa-bbbb", e.m); err == nil {
		t.Fatal("使用済みのリカバリーコードで通った")
	}
}

// 10-FR-52: 学校の Microsoft アカウントの学生は、招待のメールと Microsoft のメールが一致すれば、
// 初回のログインで自動的に結び付く（03-FR-23）。一致しなければ入れない。
func TestMicrosoftStudentAutoLink(t *testing.T) {
	e := newEnv(t)
	f := newFakeEntra(t)
	en, err := app.NewEntra(e.ctx, app.Entra{Authority: f.srv.URL, ClientID: "client", ClientSecret: "s", RedirectURL: "https://hr.example/cb",
		AllowedTenants: []string{f.tid}, AllowedDomains: []string{"nara.kosen-ac.jp"}})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Entra = en
	// 招待で作られた学生（メールのドメインから所属が学生になる）
	e.user(t, "sato@nara.kosen-ac.jp", false, true)

	claims := map[string]any{"oid": "oid-sato", "sub": "s", "email": "sato@nara.kosen-ac.jp", "name": "佐藤"}
	res, err := f.login(t, e, claims, "login", nil)
	if err != nil {
		t.Fatalf("初回の自動結び付け: %v", err)
	}
	if res.Login == nil || res.Login.Principal.Email != "sato@nara.kosen-ac.jp" {
		t.Fatalf("login: %+v", res)
	}
	// 二度目以降は、同じ oid で入れる（結び付けは一度だけ）
	if _, err := f.login(t, e, claims, "login", nil); err != nil {
		t.Fatalf("二度目: %v", err)
	}
	// 別の Microsoft アカウント（別の oid）では、同じ人に結び付けられない
	if _, err := f.login(t, e, map[string]any{"oid": "oid-other", "email": "sato@nara.kosen-ac.jp"}, "login", nil); !errors.Is(err, domain.ErrLoginFailed) {
		t.Fatalf("別の oid: %v", err)
	}
}
