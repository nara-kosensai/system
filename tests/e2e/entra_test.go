package e2e

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Microsoft Entra ID に直接つなぐ（AUTH_PROVIDER=entra。ENTRA_PLAN.md）ときの、KOS と POS の流れ。
// Kosensai ID は起動しない。Entra は偽物（このプロセスの中の HTTP サーバー）を使う。

const (
	entraTenant = "11111111-2222-4333-8444-555555555555"
	entraClient = "entra-e2e"
	entraSecret = "entra-e2e-secret"
)

// fakeEntra は Entra の代わり。authorize は、いま user に入っている人で、すぐに認可コードを返す。
type fakeEntra struct {
	t   *testing.T
	srv *httptest.Server
	key *rsa.PrivateKey

	mu         sync.Mutex
	user       map[string]any        // 次にログインする人の要求（oid・email・name）
	noAuthTime bool                  // auth_time を返さない（アプリの登録に任意の要求がない）
	authAt     time.Time             // SSO で前に認証した時刻
	codes      map[string]url.Values // 認可コード → authorize の要求
	prompts    []string
	photoAsks  int // 写真の許可（User.Read）を求められた回数
}

func newFakeEntra(t *testing.T) *fakeEntra {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeEntra{t: t, key: k, codes: map[string]url.Values{}, authAt: time.Now().Add(-time.Hour)}
	mux := http.NewServeMux()
	base := "/" + entraTenant
	mux.HandleFunc("GET "+base+"/oauth2/v2.0/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		code := randomHex(16)
		f.mu.Lock()
		f.codes[code] = q
		if strings.Contains(q.Get("scope"), "User.Read") {
			f.photoAsks++
		} else {
			f.prompts = append(f.prompts, q.Get("prompt"))
		}
		if q.Get("prompt") == "login" {
			f.authAt = time.Now()
		}
		f.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST "+base+"/oauth2/v2.0/token", f.token)
	mux.HandleFunc("GET "+base+"/discovery/v2.0/keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "use": "sig", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(k.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.E)).Bytes())}}})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeEntra) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.codes[r.PostForm.Get("code")]
	delete(f.codes, r.PostForm.Get("code"))
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !ok || r.PostForm.Get("client_secret") != entraSecret || r.PostForm.Get("client_id") != entraClient ||
		r.PostForm.Get("redirect_uri") != q.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(sum[:]) != q.Get("code_challenge") {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	now := time.Now()
	claims := map[string]any{"iss": f.srv.URL + "/" + entraTenant + "/v2.0", "aud": entraClient, "tid": entraTenant,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "nonce": q.Get("nonce"), "sub": "pairwise"}
	if !f.noAuthTime {
		claims["auth_time"] = f.authAt.Unix()
	}
	for k, v := range f.user {
		claims[k] = v
	}
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	p, _ := json.Marshal(claims)
	in := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	d := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, d[:])
	if err != nil {
		f.t.Error(err)
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"id_token": in + "." + base64.RawURLEncoding.EncodeToString(sig)})
}

func (f *fakeEntra) as(oid, email string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.user = map[string]any{"oid": oid, "email": email, "name": "試験 太郎"}
}

func TestEntraDirect(t *testing.T) {
	base := requireDB(t)
	f := newFakeEntra(t)
	s := &stack{t: t}
	name, dsn := createDB(t, base, "e2e_entra")
	t.Cleanup(func() { dropDB(base, name) })
	s.hrDSN = dsn
	hrAddr, hrBase := freeLoopback(t, "localhost")
	posAddr, posBase := freeLoopback(t, "localhost")
	static := t.TempDir()
	if err := os.WriteFile(filepath.Join(static, "index.html"), []byte("<!doctype html><title>POS</title>"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"APP_ENV=development", "ADDR=" + hrAddr, "DATABASE_URL=" + dsn, "AUTH_URL=" + hrBase, "AUTH_MODE=go",
		"AUTH_PROVIDER=entra", "AUTH_MICROSOFT_ENTRA_ID_ID=" + entraClient, "AUTH_MICROSOFT_ENTRA_ID_SECRET=" + entraSecret,
		"AUTH_MICROSOFT_ENTRA_ID_AUTHORITY=" + f.srv.URL, "ALLOWED_TENANT_IDS=" + entraTenant,
		"ALLOWED_EMAIL_DOMAINS=nara-k.ac.jp,nara.kosen-ac.jp", "POS_PUBLIC_ORIGIN=" + posBase, "POS_ADDR=" + posAddr, "POS_STATIC_DIR=" + static}
	s.run("hr", env, "migrate", "up")
	// 本番と同じく、行レベルセキュリティの効く役割で動かす
	env = append(env, "DB_APP_ROLE=hr_app")
	s.hr = s.start("hr", env, "serve")
	s.waitReady(s.hr, hrBase)
	s.pos = s.start("pos", env, "serve")
	s.waitReady(s.pos, posBase)

	addPerson := func(email, status string) string {
		id := uuid.NewString()
		sqlExec(t, dsn, `INSERT INTO person (id, email, display_name, affiliation, status, activated_at) VALUES ($1, $2, '人', 'student', $3, now())`, id, email, status)
		return id
	}
	// login は base の口にログインし、戻りの Location を返す
	login := func(b *browser, at, path string) string {
		t.Helper()
		resp, body := b.do(http.MethodGet, at+path, "", nil)
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("%s: %d %s\n%s", path, resp.StatusCode, body, s.hr.log.String())
		}
		return resp.Header.Get("Location")
	}
	browse := func() *browser {
		return newBrowser(t, hrBase+"/", hrBase+"/login", hrBase+"/join/done", hrBase+"/join/code", posBase+"/", posBase+"/auth/error")
	}
	// Go の http.Client は、止めた URL の1つ手前の応答（302）を返す
	const start = "/api/v1/auth/login?next=/"

	student, oid := addPerson("i10001@nara.kosen-ac.jp", "active"), uuid.NewString()

	t.Run("初回はメールで結び付き、二回目からは oid で引く", func(t *testing.T) {
		f.as(oid, "I10001@nara.kosen-ac.jp")
		b := browse()
		if loc := login(b, hrBase, start); loc != "/" {
			t.Fatalf("Location=%q\n%s", loc, s.hr.log.String())
		}
		st, body := b.me(hrBase)
		if st != http.StatusOK || !strings.Contains(string(body), student) {
			t.Fatalf("me: %d %s", st, body)
		}
		// メールが変わっても、同じ人
		f.as(oid, "changed@nara.kosen-ac.jp")
		b = browse()
		login(b, hrBase, start)
		if st, body := b.me(hrBase); st != http.StatusOK || !strings.Contains(string(body), student) {
			t.Fatalf("me: %d %s", st, body)
		}
		// 写真の許可は、初回のログインに続けて一度だけ求める（ここの Entra は写真を渡さないが、ログインはできる）
		f.mu.Lock()
		asks := f.photoAsks
		f.mu.Unlock()
		if asks != 1 {
			t.Fatalf("写真の許可を求めた回数: %d", asks)
		}
		// 同じメールの別の oid は入れない
		f.as(uuid.NewString(), "i10001@nara.kosen-ac.jp")
		if loc := login(browse(), hrBase, start); !strings.Contains(loc, "error=sign-in") {
			t.Fatalf("Location=%q", loc)
		}
	})

	t.Run("前のテナントに結び付いた人は、同じ人としてログインできる", func(t *testing.T) {
		moved := addPerson("moved@nara.kosen-ac.jp", "active")
		sqlExec(t, dsn, `INSERT INTO person_microsoft (tenant, oid, person_id) VALUES ($1, $2, $3)`, uuid.NewString(), uuid.NewString(), moved)
		f.as(uuid.NewString(), "moved@nara.kosen-ac.jp")
		b := browse()
		if loc := login(b, hrBase, start); loc != "/" {
			t.Fatalf("Location=%q", loc)
		}
		if st, body := b.me(hrBase); st != http.StatusOK || !strings.Contains(string(body), moved) {
			t.Fatalf("me: %d %s", st, body)
		}
	})

	t.Run("2つのドメインのどちらでも入れる。@ の前が同じでも、ドメインが違えば結び付けない", func(t *testing.T) {
		whoami := func(oid, email, want string) string {
			t.Helper()
			f.as(oid, email)
			b := browse()
			if loc := login(b, hrBase, start); loc != want {
				t.Fatalf("%s: Location=%q", email, loc)
			}
			return sqlString(t, dsn, `SELECT person_id::text FROM person_microsoft WHERE oid = $1`, oid)
		}
		teacher := addPerson("teacher@nara-k.ac.jp", "active")
		if got := whoami(uuid.NewString(), "teacher@nara-k.ac.jp", "/"); got != teacher {
			t.Fatalf("nara-k.ac.jp: %s", got)
		}
		both := addPerson("both@nara.kosen-ac.jp", "active")
		// 別のドメインのメールは、別の人として登録する（取り違えない）
		if got := whoami(uuid.NewString(), "both@nara-k.ac.jp", "/join/code?welcome=1"); got == both {
			t.Fatal("ドメインの違うメールで結び付いた")
		}
		// 一度結び付けば、メールのドメインが変わっても tid + oid で同じ人
		oid := uuid.NewString()
		for _, email := range []string{"both@nara.kosen-ac.jp", "both@nara-k.ac.jp"} {
			if got := whoami(oid, email, "/"); got != both {
				t.Fatalf("%s: %s", email, got)
			}
		}
	})

	t.Run("入れない人", func(t *testing.T) {
		addPerson("stopped@nara.kosen-ac.jp", "suspended")
		addPerson("outside@example.com", "active")
		addPerson("teacher@mech.nara-k.ac.jp", "active")
		for email, want := range map[string]string{"stopped@nara.kosen-ac.jp": "inactive", "outside@example.com": "sign-in", "teacher@mech.nara-k.ac.jp": "sign-in"} {
			f.as(uuid.NewString(), email)
			if loc := login(browse(), hrBase, start); !strings.HasSuffix(loc, "error="+want) {
				t.Errorf("%s: Location=%q want %s", email, loc, want)
			}
		}
	})

	t.Run("学校のアカウントなら誰でも登録でき、招待コードの入力へ進む。POS からは登録しない", func(t *testing.T) {
		f.as(uuid.NewString(), "walkin@nara.kosen-ac.jp")
		if loc := login(browse(), posBase, start); !strings.Contains(loc, "error=not-invited") {
			t.Fatalf("POS: Location=%q", loc)
		}
		b := browse()
		if loc := login(b, hrBase, start); loc != "/join/code?welcome=1" {
			t.Fatalf("Location=%q\n%s", loc, s.hr.log.String())
		}
		admin := addPerson("codeadmin@nara-k.ac.jp", "active")
		tok := strings.ToUpper(randomHex(4))
		h := sha256.Sum256([]byte(tok))
		link := uuid.NewString()
		sqlExec(t, dsn, `INSERT INTO invite_link (id, token_hash, affiliation, created_by, expires_at, max_uses) VALUES ($1, $2, 'student', $3, now() + interval '1 day', 1)`, link, h[:], admin)
		if resp, body := b.do(http.MethodPost, hrBase+"/api/v1/me/invite-code", hrBase, map[string]string{"code": strings.ToLower(tok)}); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("コード: %d %s", resp.StatusCode, body)
		}
		if n := sqlString(t, dsn, `SELECT count(*)::text FROM invite_link_use u JOIN person p ON p.id = u.person_id WHERE u.link_id = $1 AND p.email = 'walkin@nara.kosen-ac.jp'`, link); n != "1" {
			t.Fatalf("使用の記録: %s", n)
		}
		// 団体も自分で作れる（学校の Microsoft アカウントの学生とみなす。10-FR-79）
		if n := sqlString(t, dsn, `SELECT (microsoft_linked AND affiliation = 'student')::text FROM person WHERE email = 'walkin@nara.kosen-ac.jp'`); n != "true" {
			t.Fatal("登録した人が、学校の Microsoft アカウントの学生になっていない")
		}
		// 二回目からは、ふつうに入る
		if loc := login(browse(), hrBase, start); loc != "/" {
			t.Fatalf("二回目: Location=%q", loc)
		}
	})

	t.Run("再認証は auth_time が新しいときだけ", func(t *testing.T) {
		f.as(oid, "i10001@nara.kosen-ac.jp")
		b := browse()
		login(b, hrBase, start)
		authTime := `SELECT (auth_time > now() - interval '1 minute')::text FROM session WHERE person_id = $1 AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1`
		if got := sqlString(t, dsn, authTime, student); got != "false" {
			t.Fatal("SSO のログインが、直前の認証として扱われた")
		}
		f.mu.Lock()
		f.noAuthTime = true
		f.mu.Unlock()
		if loc := login(b, hrBase, "/api/v1/auth/reauth?acr=aal2&next=/"); !strings.HasSuffix(loc, "error=reauth") {
			t.Fatalf("auth_time なし: Location=%q", loc)
		}
		f.mu.Lock()
		f.noAuthTime = false
		f.mu.Unlock()
		if loc := login(b, hrBase, "/api/v1/auth/reauth?acr=aal2&next=/"); loc != "/" {
			t.Fatalf("Location=%q", loc)
		}
		if got := sqlString(t, dsn, authTime, student); got != "true" {
			t.Fatal("再認証が写っていない")
		}
	})

	t.Run("招待で人を作る。使えなくなった招待は何も残さない", func(t *testing.T) {
		admin := addPerson("admin@nara-k.ac.jp", "active")
		tok := strings.ToUpper(randomHex(4))
		h := sha256.Sum256([]byte(tok))
		link := uuid.NewString()
		sqlExec(t, dsn, `INSERT INTO invite_link (id, token_hash, affiliation, created_by, expires_at, max_uses) VALUES ($1, $2, 'student', $3, now() + interval '1 day', 1)`, link, h[:], admin)
		f.as(uuid.NewString(), "new1@nara.kosen-ac.jp")
		b := browse()
		if loc := login(b, hrBase, "/api/v1/join/"+tok+"/login"); loc != "/join/done?status=created" {
			t.Fatalf("Location=%q\n%s", loc, s.hr.log.String())
		}
		if st, body := b.me(hrBase); st != http.StatusOK || !strings.Contains(string(body), "new1@nara.kosen-ac.jp") {
			t.Fatalf("me: %d %s", st, body)
		}
		// 表示名のない人も、招待で入れる（メールの @ の前が仮の名前になる）
		tok = strings.ToUpper(randomHex(4))
		h = sha256.Sum256([]byte(tok))
		sqlExec(t, dsn, `INSERT INTO invite_link (id, token_hash, affiliation, created_by, expires_at, max_uses) VALUES ($1, $2, 'student', $3, now() + interval '1 day', 1)`, uuid.NewString(), h[:], admin)
		f.as(uuid.NewString(), "noname@nara.kosen-ac.jp")
		f.mu.Lock()
		delete(f.user, "name")
		f.mu.Unlock()
		if loc := login(browse(), hrBase, "/api/v1/join/"+tok+"/login"); loc != "/join/done?status=created" {
			t.Fatalf("表示名なし: Location=%q", loc)
		}
		if n := sqlString(t, dsn, `SELECT display_name FROM person WHERE email = 'noname@nara.kosen-ac.jp'`); n != "noname" {
			t.Fatalf("仮の名前: %q", n)
		}
		// 二つ目の招待: 新しい人を作ったあとの結び付けが失敗したら、人も使用の数も残らない
		tok = strings.ToUpper(randomHex(4))
		h = sha256.Sum256([]byte(tok))
		link = uuid.NewString()
		sqlExec(t, dsn, `INSERT INTO invite_link (id, token_hash, affiliation, created_by, expires_at, max_uses) VALUES ($1, $2, 'student', $3, now() + interval '1 day', 1)`, link, h[:], admin)
		sqlExec(t, dsn, `CREATE FUNCTION e2e_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'e2e'; END $$`)
		sqlExec(t, dsn, `CREATE TRIGGER e2e_fail BEFORE INSERT ON person_microsoft FOR EACH ROW EXECUTE FUNCTION e2e_fail()`)
		f.as(uuid.NewString(), "new2@nara.kosen-ac.jp")
		resp, _ := browse().do(http.MethodGet, hrBase+"/api/v1/join/"+tok+"/login", "", nil)
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("status=%d", resp.StatusCode)
		}
		sqlExec(t, dsn, `DROP TRIGGER e2e_fail ON person_microsoft`)
		if n := sqlString(t, dsn, `SELECT count(*)::text FROM person WHERE email = 'new2@nara.kosen-ac.jp'`); n != "0" {
			t.Fatalf("人が残った: %s", n)
		}
		if n := sqlString(t, dsn, `SELECT count(*)::text FROM invite_link_use WHERE link_id = $1`, link); n != "0" {
			t.Fatalf("使用の記録が残った: %s", n)
		}
	})

	t.Run("POS も同じ結び付きで入る。口ごとのセッション", func(t *testing.T) {
		f.as(oid, "i10001@nara.kosen-ac.jp")
		b := browse()
		if loc := login(b, posBase, start); loc != "/" {
			t.Fatalf("Location=%q\n%s", loc, s.pos.log.String())
		}
		if resp, body := b.do(http.MethodGet, posBase+"/api/v1/pos/me", "", nil); resp.StatusCode != http.StatusOK || !strings.Contains(string(body), student) {
			t.Fatalf("pos me: %d %s", resp.StatusCode, body)
		}
		if st, _ := b.me(hrBase); st != http.StatusUnauthorized {
			t.Fatalf("POS のセッションで KOS に入れた: %d", st)
		}
	})

	t.Run("ログアウトと、使わない経路", func(t *testing.T) {
		f.as(oid, "i10001@nara.kosen-ac.jp")
		b := browse()
		login(b, hrBase, start)
		b.stop[f.srv.URL+"/"+entraTenant+"/oauth2/v2.0/logout"] = true
		resp, _ := b.do(http.MethodPost, hrBase+"/api/v1/auth/logout", hrBase, nil)
		want := f.srv.URL + "/" + entraTenant + "/oauth2/v2.0/logout?post_logout_redirect_uri=" + url.QueryEscape(hrBase+"/")
		if loc := resp.Header.Get("Location"); loc != want {
			t.Fatalf("Location=%q want %q", loc, want)
		}
		if st, _ := b.me(hrBase); st != http.StatusUnauthorized {
			t.Fatalf("ログアウトのあとの me: %d", st)
		}
		for _, p := range []string{"/backchannel-logout", "/internal/account-events", "/api/v1/auth/fedcm/start"} {
			if resp, _ := b.do(http.MethodPost, hrBase+p, hrBase, nil); resp.StatusCode < 400 || resp.StatusCode >= 500 {
				t.Errorf("%s: %d", p, resp.StatusCode)
			}
		}
	})
	if strings.Contains(s.hr.log.String()+s.pos.log.String(), entraSecret) {
		t.Fatal("ログに client secret が出た")
	}
}
