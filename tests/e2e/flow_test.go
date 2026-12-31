package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// person は KOS と Kosensai ID の両方にいる人（id は両方で同じ。KOSENSAI_ID_PLAN.md §4）。
type person struct {
	id    string
	email string
}

// newPerson は KOS に人を置き（招待を受けた後の状態。active）、Kosensai ID に同じ id で作って、有効にする。
func (s *stack) newPerson(t *testing.T, email, name string) person {
	t.Helper()
	id := uuid.NewString()
	sqlExec(t, s.hrDSN, `INSERT INTO person (id, email, display_name, affiliation, status, activated_at)
VALUES ($1, $2, $3, 'student', 'active', now())`, id, email, name)
	tok := s.serviceToken(t)
	body, _ := json.Marshal(map[string]string{"email": email, "displayName": name})
	auth := map[string]string{"Authorization": "Bearer " + tok, "Content-Type": "application/json"}
	resp, out := doRequest(t, http.MethodPut, s.accBase+"/api/v1/internal/accounts/"+id, auth, body, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("Kosensai ID に人を作る: %d %s", resp.StatusCode, out)
	}
	// 登録（招待の受け入れ）の完了を、SQL で作る。実際の登録はメールのコードかパスキーが要り、この試験では作れない。
	// アクティベートの日時（activated_at）は、登録の完了で入る印。ここではそれだけを入れる。
	sqlExec(t, s.accDSN, `UPDATE account SET activated_at = now() WHERE id = $1`, id)
	return person{id: id, email: email}
}

// devLogin は Kosensai ID に開発用ログインする（この試験では、人の確認は開発用ログインで済ませる）。
func (s *stack) devLogin(t *testing.T, b *browser, email string) {
	t.Helper()
	resp, body := b.do(http.MethodPost, s.accBase+"/api/v1/auth/dev-login", s.accBase, map[string]string{"email": email})
	if resp.StatusCode != http.StatusOK {
		row := sqlString(t, s.accDSN, `SELECT row_to_json(a)::text FROM account a WHERE email = $1`, email)
		t.Fatalf("Kosensai ID の開発用ログイン: %d %s\n口座: %s\nKosensai ID のログ:\n%s", resp.StatusCode, body, row, s.acc.log.String())
	}
}

// hrLogin は KOS のログインを始め、Kosensai ID の authorize → KOS の callback を通す。
// 最後の応答は KOS の callback の 302（戻り先 "/"）。ここでリダイレクトを止める。
func (s *stack) hrLogin(t *testing.T, b *browser) {
	t.Helper()
	resp, body := s.signIn(b, s.hrBase+"/api/v1/auth/login?next=/")
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || (loc != "/" && loc != s.hrBase+"/") {
		t.Fatalf("KOS のログイン: %d Location=%q %s", resp.StatusCode, loc, body)
	}
}

// me は KOS（base が KOS のとき）か Kosensai ID の /api/v1/me の状態と本文を返す。
func (b *browser) me(base string) (int, []byte) {
	resp, body := b.do(http.MethodGet, base+"/api/v1/me", "", nil)
	return resp.StatusCode, body
}

func (s *stack) loggedInHR(t *testing.T, email string) *browser {
	t.Helper()
	b := newBrowser(t, s.hrBase+"/")
	s.devLogin(t, b, email)
	s.hrLogin(t, b)
	return b
}

// TestKosensaiIDAndHR は、2つのサービスを実際に動かして、次の流れを確かめる。
// 1. ログイン（Kosensai ID → KOS の RP → KOS の /me） 2. KOS からのログアウト（両方のセッションが終わる）
// 3. Kosensai ID からのログアウト（KOS は Back-Channel Logout で終わる） 4. 停止（イベントで KOS のセッションが終わる）
// 5. KOS の招待の受け入れ（Kosensai ID の登録の URL が返る）
func TestKosensaiIDAndHR(t *testing.T) {
	s := setupStack(t)

	t.Run("CLI の管理者の作成が通る", func(t *testing.T) {
		if v := sqlString(t, s.accDSN, `SELECT is_admin::text FROM account WHERE email = $1`, "admin@e2e.test"); v != "true" {
			t.Fatalf("admin grant の結果: is_admin = %s", v)
		}
	})

	t.Run("ログインする", func(t *testing.T) {
		p := s.newPerson(t, "login@e2e.test", "ログイン 太郎")
		b := s.loggedInHR(t, p.email)
		code, body := b.me(s.hrBase)
		if code != http.StatusOK {
			t.Fatalf("KOS の /me: %d %s", code, body)
		}
		var me struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		}
		if err := json.Unmarshal(body, &me); err != nil {
			t.Fatal(err)
		}
		if me.ID != p.id || me.Email != p.email {
			t.Fatalf("KOS の /me が別の人: %+v（want %s %s）", me, p.id, p.email)
		}
	})

	t.Run("KOS からログアウトすると、KOS と Kosensai ID のセッションが終わる", func(t *testing.T) {
		p := s.newPerson(t, "logout@e2e.test", "ログアウト 花子")
		b := s.loggedInHR(t, p.email)
		// KOS は Kosensai ID の end_session へ送る（id_token_hint つき）。そこから KOS の / へ戻る
		resp, body := b.do(http.MethodPost, s.hrBase+"/api/v1/auth/logout", s.hrBase, nil)
		if loc := resp.Header.Get("Location"); resp.StatusCode/100 != 3 || !strings.HasPrefix(loc, s.hrBase+"/") {
			t.Fatalf("ログアウトの戻り: %d Location=%q %s", resp.StatusCode, loc, body)
		}
		if code, _ := b.me(s.hrBase); code != http.StatusUnauthorized {
			t.Fatalf("KOS のセッションが残っている: /me = %d", code)
		}
		if code, _ := b.me(s.accBase); code != http.StatusUnauthorized {
			t.Fatalf("Kosensai ID のセッションが残っている: /me = %d", code)
		}
	})

	t.Run("Kosensai ID からログアウトすると、KOS のセッションが Back-Channel Logout で終わる", func(t *testing.T) {
		p := s.newPerson(t, "backchannel@e2e.test", "バック 次郎")
		b := s.loggedInHR(t, p.email)
		if code, _ := b.me(s.hrBase); code != http.StatusOK {
			t.Fatalf("前提のログインが通らない: %d", code)
		}
		resp, body := b.do(http.MethodPost, s.accBase+"/api/v1/auth/logout", s.accBase, nil)
		if resp.StatusCode/100 != 2 && resp.StatusCode/100 != 3 {
			t.Fatalf("Kosensai ID のログアウト: %d %s", resp.StatusCode, body)
		}
		if code, _ := b.me(s.accBase); code != http.StatusUnauthorized {
			t.Fatalf("Kosensai ID のセッションが残っている: /me = %d", code)
		}
		s.eventually("KOS のセッションが Back-Channel Logout で終わる", func() bool {
			code, _ := b.me(s.hrBase)
			return code == http.StatusUnauthorized
		})
	})

	t.Run("停止すると、KOS のセッションがイベントで終わり、再ログインもできない", func(t *testing.T) {
		p := s.newPerson(t, "suspend@e2e.test", "停止 三郎")
		b := s.loggedInHR(t, p.email)
		// 注: ID の管理者の停止は AAL2（パスキーか2つの要素）が要り、この試験では作れない。
		// そのため、KOS の内部 API と同じ service の口（account:provision）で停止する。配信の経路は同じ。
		tok := s.serviceToken(t)
		resp, body := doRequest(t, http.MethodPost, s.accBase+"/api/v1/internal/accounts/"+p.id+"/suspend",
			map[string]string{"Authorization": "Bearer " + tok}, nil, nil)
		if resp.StatusCode/100 != 2 {
			t.Fatalf("停止: %d %s", resp.StatusCode, body)
		}
		s.eventually("KOS のセッションが終わる", func() bool {
			code, _ := b.me(s.hrBase)
			return code == http.StatusUnauthorized
		})
		s.eventually("KOS の写しが suspended になる", func() bool {
			return sqlString(t, s.hrDSN, `SELECT status FROM person WHERE id = $1`, p.id) == "suspended"
		})
		again := newBrowser(t)
		resp, _ = again.do(http.MethodPost, s.accBase+"/api/v1/auth/dev-login", s.accBase, map[string]string{"email": p.email})
		if resp.StatusCode == http.StatusOK {
			t.Fatal("停止した人が Kosensai ID にログインできた")
		}
	})

	t.Run("招待コードを入れると、登録の要求（登録チケットつき）が Kosensai ID へ送られ、使えないコードは KOS の画面へ戻る", func(t *testing.T) {
		inviterID := uuid.NewString()
		sqlExec(t, s.hrDSN, `INSERT INTO person (id, email, display_name, affiliation, status, is_admin, admin_since, activated_at)
VALUES ($1, 'inviter@e2e.test', '招待者', 'teacher', 'active', true, now(), now())`, inviterID)
		// 招待コードは管理画面（POST /api/v1/invite-links）で作るのと同じ行を入れる（コードはハッシュだけ保存）
		newLink := func(revoked bool) string {
			tok := strings.ToUpper(hex.EncodeToString(randomBytes(4)))
			h := sha256.Sum256([]byte(tok))
			sqlExec(t, s.hrDSN, `INSERT INTO invite_link (id, token_hash, label, affiliation, created_by, created_at, expires_at, revoked_at)
VALUES ($1, $2, 'e2e', 'student', $3, now(), now() + interval '14 days', CASE WHEN $4::boolean THEN now() ELSE NULL END)`,
				uuid.NewString(), h[:], inviterID, revoked)
			return tok
		}

		// 使えるコードは、公開の画面に所属を出す。小文字で入れても同じコードになる
		live := newLink(false)
		resp, body := newBrowser(t).do(http.MethodGet, s.hrBase+"/api/v1/join/"+strings.ToLower(live), "", nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"affiliation":"student"`) {
			t.Fatalf("コードの確認: %d %s", resp.StatusCode, body)
		}

		// 登録の入口: KOS は登録チケットを PAR に入れて、Kosensai ID の認可の画面へ送る（PAR が通ったことは、
		// 認可の画面の URL に request_uri が付くことで分かる。ここでは止める）
		resp = noRedirect(t, s.hrBase+"/api/v1/join/"+live+"/login")
		loc := resp.Header.Get("Location")
		if resp.StatusCode != http.StatusFound || !strings.HasPrefix(loc, s.accBase+"/oauth2/authorize?") || !strings.Contains(loc, "request_uri=") {
			t.Fatalf("登録の入口（PAR が通らなかった）: %d %s", resp.StatusCode, loc)
		}

		// 取り消したコードは、登録に進まず、コードの入力の画面へ戻る（理由は画面が出す）
		dead := newLink(true)
		resp = noRedirect(t, s.hrBase+"/api/v1/join/"+dead+"/login")
		if got := resp.Header.Get("Location"); got != "/join?error=unusable" {
			t.Fatalf("取り消したコードの戻り先: %q", got)
		}
	})
}

// noRedirect は、転送を追わずに、最初の応答を返す（登録の入口が、どこへ送るかを見る）。
func noRedirect(t *testing.T, u string) *http.Response {
	t.Helper()
	c := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := c.Get(u)
	if err != nil {
		t.Fatalf("GET %s: %v", u, err)
	}
	_ = resp.Body.Close()
	return resp
}
