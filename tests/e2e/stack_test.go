// Package e2e は Kosensai ID（services/accounts）と KOS（services/system）を実際のプロセスとして動かし、
// ログイン・ログアウト・Back-Channel Logout・アカウントのイベントの流れを HTTP で確かめる。
// 両サービスの internal は使えない（モジュールが別のため）。使うのは、cmd の実行ファイルと HTTP と SQL だけ。
//
// TEST_DATABASE_URL が未設定なら、すべてのテストを Skip する。
package e2e

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// binDir は TestMain で作った実行ファイルの置き場（リポジトリの中には残さない）
var binDir string

const (
	sysClientID = "hr-system-e2e"
	svcClientID = "hr-service-e2e"
	posClientID = "pos-e2e"
	provScope   = "accounts:account.provision"
)

func TestMain(m *testing.M) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		os.Exit(m.Run()) // 各テストが Skip する
	}
	dir, err := os.MkdirTemp("", "kosensai-e2e-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := buildBinaries(dir); err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}
	binDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// buildBinaries は cmd/accounts・cmd/hr・cmd/pos を、各モジュールの中から GOWORK=off でビルドする（Docker と同じ形）
func buildBinaries(dir string) error {
	for _, b := range []struct{ bin, module string }{
		{"accounts", "../../services/accounts"},
		{"hr", "../../services/system"},
		{"pos", "../../services/pos"},
	} {
		mod, err := filepath.Abs(b.module)
		if err != nil {
			return err
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(dir, b.bin), "./cmd/"+b.bin)
		cmd.Dir = mod
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go build %s: %w\n%s", b.bin, err, out)
		}
	}
	return nil
}

// requireDB は TEST_DATABASE_URL を返す。なければテストを Skip する。
func requireDB(t *testing.T) string {
	t.Helper()
	v := os.Getenv("TEST_DATABASE_URL")
	if v == "" {
		t.Skip("TEST_DATABASE_URL が未設定のため、サービスどうしの試験は行わない")
	}
	return v
}

// stack は起動した3つのサービスと、その鍵・DB。
type stack struct {
	t       *testing.T
	accBase string // Kosensai ID の公開の URL（127.0.0.1。ID_PUBLIC_ORIGIN）
	hrBase  string // KOS の公開の URL（localhost。AUTH_URL）。127.0.0.1 と分けて、同じ名前の Cookie（hr_session）が混ざらないようにする
	posBase string // POS の公開の URL（localhost の別のポート。POS_PUBLIC_ORIGIN。SPEC-21 段6c）
	accDSN  string
	hrDSN   string
	sysKey  *ecdsa.PrivateKey
	svcKey  *ecdsa.PrivateKey
	sysKID  string
	svcKID  string
	sysPEM  string
	svcPEM  string
	jwksDir string
	acc     *proc // Kosensai ID のプロセス（失敗したときにログを出す）
	hr      *proc // KOS のプロセス
	pos     *proc // POS のプロセス（DB は KOS と共用）
}

// setupStack は2つの DB を作り、マイグレーション・クライアントの登録をして、3つのサービスを起動する。
func setupStack(t *testing.T) *stack {
	t.Helper()
	base := requireDB(t)
	s := &stack{t: t}
	s.jwksDir = t.TempDir()

	accName, accDSN := createDB(t, base, "e2e_acc")
	hrName, hrDSN := createDB(t, base, "e2e_hr")
	s.accDSN, s.hrDSN = accDSN, hrDSN
	// DB は、起動したプロセスを止めたあとで消す（t.Cleanup は後に登録したものから順に走る）
	t.Cleanup(func() { dropDB(base, accName); dropDB(base, hrName) })

	accAddr, accBase := freeLoopback(t, "127.0.0.1")
	hrAddr, hrBase := freeLoopback(t, "localhost")
	posAddr, posBase := freeLoopback(t, "localhost")
	s.accBase, s.hrBase, s.posBase = accBase, hrBase, posBase
	s.sysKey, s.sysPEM, s.sysKID = newES256(t)
	s.svcKey, s.svcPEM, s.svcKID = newES256(t)
	posKey, posPEM, posKID := newES256(t)
	// POS の SPA の代わり（index.html と、ログインなしで開くファイル）
	posStatic := t.TempDir()
	if err := os.WriteFile(filepath.Join(posStatic, "index.html"), []byte("<!doctype html><title>POS</title>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(posStatic, "sw.js"), []byte("self.skipWaiting()"), 0o600); err != nil {
		t.Fatal(err)
	}
	encKey := "e2e1:" + base64.StdEncoding.EncodeToString(randomBytes(32))

	accEnv := []string{
		"APP_ENV=development",
		"ADDR=" + accAddr,
		"ACCOUNTS_DATABASE_URL=" + accDSN,
		"ID_PUBLIC_ORIGIN=" + accBase,
		"AUTH_SECRET=" + base64.RawURLEncoding.EncodeToString(randomBytes(32)),
		"ACCOUNTS_DEV_LOGIN=true",
		"ENC_KEYS_OIDC=" + encKey,
		"ENC_KEYS_SAML=" + encKey,
		"ENC_KEYS_TOTP=" + encKey,
		"ACCOUNTS_RETURN_ORIGINS=" + hrBase,
		"SYSTEM_EVENTS_URL=" + hrBase + "/internal/account-events",
		"SYSTEM_OIDC_CLIENT_ID=" + sysClientID,
	}
	hrEnv := []string{
		"APP_ENV=development",
		"ADDR=" + hrAddr,
		"DATABASE_URL=" + hrDSN,
		"AUTH_URL=" + hrBase,
		"AUTH_MODE=go",
		"ACCOUNTS_ISSUER=" + accBase,
		"ACCOUNTS_INTERNAL_URL=" + accBase + "/api/v1",
		"SYSTEM_OIDC_CLIENT_ID=" + sysClientID,
		"SYSTEM_OIDC_KEY=" + s.sysPEM,
		"SYSTEM_SERVICE_CLIENT_ID=" + svcClientID,
		"SYSTEM_SERVICE_KEY=" + s.svcPEM,
		// KOS は POS へのリンクにだけ使う
		"POS_PUBLIC_ORIGIN=" + posBase,
	}
	// POS（別のプロセス。DB は KOS と共用で、移行は KOS が当てる。RP は pos クライアント）
	posEnv := []string{
		"APP_ENV=development",
		"DATABASE_URL=" + hrDSN,
		"AUTH_URL=" + hrBase,
		"ACCOUNTS_ISSUER=" + accBase,
		"POS_PUBLIC_ORIGIN=" + posBase,
		"POS_ADDR=" + posAddr,
		"POS_OIDC_CLIENT_ID=" + posClientID,
		"POS_OIDC_KEY=" + posPEM,
		"POS_STATIC_DIR=" + posStatic,
	}

	// 1. マイグレーション（serve は未適用のマイグレーションがあれば起動しない）
	s.run("accounts", accEnv, "migrate", "up")
	s.run("hr", hrEnv, "migrate", "up")
	// 2. 最初の管理者（CLI）。管理者の作成がこの CLI で通ることも確かめる
	s.run("accounts", accEnv, "admin", "grant", "admin@e2e.test")
	// 3. KOS の RP と、KOS の内部 API を呼ぶ service クライアントの登録（CLI）
	sysJWKS := s.writeJWKS("sys.jwks.json", s.sysKey, s.sysKID)
	svcJWKS := s.writeJWKS("svc.jwks.json", s.svcKey, s.svcKID)
	posJWKS := s.writeJWKS("pos.jwks.json", posKey, posKID)
	s.run("accounts", accEnv, "oidc", "client", "add",
		"--id", posClientID, "--name", "POS（e2e）",
		"--redirect", posBase+"/api/v1/auth/callback",
		"--post-logout", posBase+"/",
		"--backchannel", posBase+"/backchannel-logout",
		"--jwks", posJWKS, "--first-party", "--scope", "openid", "--scope", "profile", "--scope", "email")
	s.run("accounts", accEnv, "oidc", "client", "add",
		"--id", sysClientID, "--name", "KOS（e2e）",
		"--redirect", hrBase+"/api/v1/auth/callback",
		"--post-logout", hrBase+"/",
		"--backchannel", hrBase+"/backchannel-logout",
		"--jwks", sysJWKS, "--first-party", "--scope", "openid", "--scope", "profile", "--scope", "email")
	s.run("accounts", accEnv, "oidc", "client", "add",
		"--id", svcClientID, "--name", "KOS の内部 API（e2e）", "--jwks", svcJWKS, "--service",
		// 注: 今の domain は service にも redirect_uri を要求する（client_credentials では使わない。要確認）
		"--redirect", hrBase+"/api/v1/auth/callback",
		"--scope", provScope, "--scope", "accounts:buddycom.sync", "--scope", "accounts:buddycom.read")

	// 4. 3つのサービスを起動する
	s.acc = s.start("accounts", accEnv, "serve")
	s.waitReady(s.acc, accBase)
	s.hr = s.start("hr", hrEnv, "serve")
	s.waitReady(s.hr, hrBase)
	s.pos = s.start("pos", posEnv, "serve")
	s.waitReady(s.pos, posBase)
	return s
}

// run は CLI を1回走らせ、失敗したらテストを失敗させる。
func (s *stack) run(bin string, env []string, args ...string) string {
	s.t.Helper()
	cmd := exec.Command(filepath.Join(binDir, bin), args...)
	cmd.Env = minimalEnv(env)
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("%s %s: %v\n%s", bin, strings.Join(args, " "), err, out)
	}
	return string(out)
}

// proc は起動したサービス。終了を待つ goroutine と、ログを持つ。
type proc struct {
	name   string
	log    *syncBuf
	exited chan struct{}
	cmd    *exec.Cmd
}

// stop はサービスを SIGTERM で止め、終わるまで待つ（もう終わっていれば何もしない）。
func (p *proc) stop() {
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.exited:
	case <-time.After(15 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
}

func (s *stack) start(bin string, env []string, args ...string) *proc {
	s.t.Helper()
	cmd := exec.Command(filepath.Join(binDir, bin), args...)
	cmd.Env = minimalEnv(env)
	p := &proc{name: bin, log: &syncBuf{}, exited: make(chan struct{}), cmd: cmd}
	cmd.Stdout = p.log
	cmd.Stderr = p.log
	if err := cmd.Start(); err != nil {
		s.t.Fatalf("%s の起動: %v", bin, err)
	}
	go func() {
		_ = cmd.Wait()
		close(p.exited)
	}()
	s.t.Cleanup(p.stop)
	return p
}

// waitReady は /readyz が 200 になるまで待つ。途中で終わったら、ログを出して失敗させる。
func (s *stack) waitReady(p *proc, base string) {
	s.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	c := &http.Client{Timeout: 3 * time.Second}
	for time.Now().Before(deadline) {
		select {
		case <-p.exited:
			s.t.Fatalf("%s が起動せずに終わった:\n%s", p.name, p.log.String())
		default:
		}
		if resp, err := c.Get(base + "/readyz"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.t.Fatalf("%s が /readyz で応答しない:\n%s", p.name, p.log.String())
}

// syncBuf は並行に書かれるログを、後で読めるようにする。
type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.buf.String()
	if len(s) > 8000 {
		s = s[len(s)-8000:]
	}
	return s
}

func minimalEnv(extra []string) []string {
	return append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}, extra...)
}

// createDB は TEST_DATABASE_URL の接続先に、ランダムな名前の DB を作る。
func createDB(t *testing.T, base, prefix string) (name, dsn string) {
	t.Helper()
	name = prefix + "_" + randomHex(4)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("DB に接続: %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("DB の作成 %s: %v", name, err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return name, u.String()
}

func dropDB(base, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		return
	}
	defer conn.Close(ctx)
	_, _ = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
}

// sqlExec は DSN の DB に SQL を1つ実行する（試験の下準備と確認だけに使う）。
func sqlExec(t *testing.T, dsn, sql string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("DB に接続: %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("SQL %q: %v", sql, err)
	}
}

// sqlString は1つの値を読む。
func sqlString(t *testing.T, dsn, sql string, args ...any) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("DB に接続: %v", err)
	}
	defer conn.Close(ctx)
	var v string
	if err := conn.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
		t.Fatalf("SQL %q: %v", sql, err)
	}
	return v
}

// usedPorts は freeLoopback が渡したポート。閉じたあとに同じ番号がまた選ばれて、二つの口が重なるのを防ぐ。
var usedPorts sync.Map

// freeLoopback は空いているポートを1つ選び、「host:port」と「http://…」の URL を返す。
// URL の host は、Cookie を分けるために使う名前（127.0.0.1 と localhost は別のホストとして扱われる）。
func freeLoopback(t *testing.T, host string) (addr, base string) {
	t.Helper()
	var port int
	for {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port = l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		if _, used := usedPorts.LoadOrStore(port, true); !used {
			break
		}
	}
	addr = fmt.Sprintf("127.0.0.1:%d", port)
	return addr, fmt.Sprintf("http://%s:%d", host, port)
}

// newES256 は P-256 の鍵を作り、PKCS#8 の PEM と kid を返す（kid は KOS の keyID と同じ作り方）。
func newES256(t *testing.T) (*ecdsa.PrivateKey, string, string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	pemStr := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	pub, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pub)
	return k, pemStr, fmt.Sprintf("hr-%x", sum[:6])
}

// writeJWKS は公開の鍵の JWK Set をファイルに書き、そのパスを返す（秘密鍵は渡さない）。
func (s *stack) writeJWKS(name string, k *ecdsa.PrivateKey, kid string) string {
	s.t.Helper()
	jwk := map[string]string{
		"kty": "EC", "crv": "P-256", "alg": "ES256", "use": "sig", "kid": kid,
		"x": base64.RawURLEncoding.EncodeToString(padTo32(k.X)),
		"y": base64.RawURLEncoding.EncodeToString(padTo32(k.Y)),
	}
	b, err := json.Marshal(map[string]any{"keys": []any{jwk}})
	if err != nil {
		s.t.Fatal(err)
	}
	p := filepath.Join(s.jwksDir, name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		s.t.Fatal(err)
	}
	return p
}

// signJWT は ES256 の JWT を作る（KOS の RP と service が使うのと同じ形。kid つき）。
func signJWT(k *ecdsa.PrivateKey, kid string, claims map[string]any) string {
	hdr, _ := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT", "kid": kid})
	pl, _ := json.Marshal(claims)
	signing := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pl)
	digest := sha256.Sum256([]byte(signing))
	r, sv, err := ecdsa.Sign(rand.Reader, k, digest[:])
	if err != nil {
		panic(err)
	}
	sig := append(padTo32(r), padTo32(sv)...)
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func padTo32(n *big.Int) []byte {
	b := make([]byte, 32)
	n.FillBytes(b)
	return b
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func randomHex(n int) string { return fmt.Sprintf("%x", randomBytes(n)) }

// serviceToken は KOS の service として、Kosensai ID の内部 API の token を取る（client_credentials + private_key_jwt）。
func (s *stack) serviceToken(t *testing.T) string {
	t.Helper()
	now := time.Now()
	a := signJWT(s.svcKey, s.svcKID, map[string]any{
		"iss": svcClientID, "sub": svcClientID, "aud": s.accBase,
		"iat": now.Unix(), "exp": now.Add(2 * time.Minute).Unix(), "jti": uuid.NewString(),
	})
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {provScope}, "client_id": {svcClientID},
		"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"}, "client_assertion": {a}}
	resp, body := doRequest(t, http.MethodPost, s.accBase+"/oauth2/token", map[string]string{
		"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("service の token: %d %s", resp.StatusCode, body)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		t.Fatalf("service の token の応答: %v %s", err, body)
	}
	return out.AccessToken
}

// doRequest は Cookie を使わない1回の要求（内部 API の呼び出しなど）。
func doRequest(t *testing.T, method, u string, headers map[string]string, body []byte, jar http.CookieJar) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, u, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c := &http.Client{Timeout: 30 * time.Second, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, u, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

// browser は Cookie を持つ利用者（ブラウザの代わり）。リダイレクトは stop の URL で止める。
type browser struct {
	t    *testing.T
	c    *http.Client
	stop map[string]bool
}

// newBrowser は、stop の URL（スキーム・ホスト・パス）に着いたら、そこでリダイレクトを止める。
// KOS の "/"（SPA。この試験では Hono に届かない）と、Kosensai ID の画面の代わりに使う。
func newBrowser(t *testing.T, stop ...string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{t: t, stop: map[string]bool{}}
	for _, s := range stop {
		b.stop[s] = true
	}
	b.c = &http.Client{Jar: jar, Timeout: 60 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 15 {
			return errors.New("リダイレクトが多すぎる")
		}
		if b.stop[req.URL.Scheme+"://"+req.URL.Host+req.URL.Path] {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	return b
}

// do は要求を送り、最後の応答と本文を返す。origin は POST の Origin（SameOrigin の検査に要る）。
func (b *browser) do(method, u, origin string, body any) (*http.Response, []byte) {
	b.t.Helper()
	var raw []byte
	headers := map[string]string{}
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			b.t.Fatal(err)
		}
		headers["Content-Type"] = "application/json"
	}
	if origin != "" {
		headers["Origin"] = origin
	}
	req, err := http.NewRequest(method, u, bytes.NewReader(raw))
	if err != nil {
		b.t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, u, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp, out
}

// signIn は RP のログインの URL を開く。同意の画面（初回）に着いたら、SPA の代わりに許して、結果の URL へ進む。
func (s *stack) signIn(b *browser, loginURL string) (*http.Response, []byte) {
	b.t.Helper()
	resp, body := b.do(http.MethodGet, loginURL, "", nil)
	at := resp.Request.URL
	if at.Path != "/consent" {
		return resp, body
	}
	id := at.Query().Get("id")
	resp, body = b.do(http.MethodGet, s.accBase+"/api/v1/oauth2/consent?id="+id, "", nil)
	var ask struct {
		Client struct {
			Official bool `json:"official"`
		} `json:"client"`
	}
	if err := json.Unmarshal(body, &ask); err != nil || !ask.Client.Official {
		b.t.Fatalf("同意の内容（公式アプリのはず）: %d %s", resp.StatusCode, body)
	}
	resp, body = b.do(http.MethodPost, s.accBase+"/api/v1/oauth2/consent", s.accBase, map[string]any{"requestId": id, "allow": true})
	var out struct {
		RedirectURL string `json:"redirectUrl"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.RedirectURL == "" {
		b.t.Fatalf("同意の答え: %d %s", resp.StatusCode, body)
	}
	return b.do(http.MethodGet, out.RedirectURL, "", nil)
}

// eventually は、f が真になるまで待つ（非同期の配信: outbox・Back-Channel Logout・イベント）。
// 時間内に真にならなければ、両方のサービスのログを出して失敗させる。
func (s *stack) eventually(what string, f func() bool) {
	s.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	s.t.Fatalf("時間内に起きなかった: %s\nKosensai ID のログ:\n%s\nHR のログ:\n%s", what, s.acc.log.String(), s.hr.log.String())
}
