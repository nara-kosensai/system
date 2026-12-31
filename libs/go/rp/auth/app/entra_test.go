package app

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	port "github.com/fumikun/hr/libs/go/rp/principal"
)

const entraPersonOID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

// ここから下は、偽の Entra に対する検査と、ログインの経路の試験。

func TestEntraAuthorizeURLHasOnlyTheExpectedParameters(t *testing.T) {
	r := newEntraRig(t)
	s := r.begin("/x", nil)
	u, _ := url.Parse(s.authURL)
	q := u.Query()
	if !strings.HasPrefix(s.authURL, r.fe.srv.URL+"/"+testEntraTenant+"/oauth2/v2.0/authorize?") {
		t.Fatalf("authorize の URL の先: %s", s.authURL)
	}
	if q.Get("scope") != "openid profile email" || q.Get("code_challenge_method") != "S256" || q.Get("prompt") != "select_account" {
		t.Fatalf("scope・PKCE・prompt: %v", q)
	}
	if q.Get("request_uri") != "" || q.Get("max_age") != "" || q.Get("client_id") != testEntraClient {
		t.Fatalf("PAR を使わず、ふつうのログインは max_age なし: %v", q)
	}
	if q.Get("redirect_uri") != "https://system.example.test"+CallbackPath {
		t.Fatalf("redirect_uri: %s", q.Get("redirect_uri"))
	}
}

func TestEntraReauthAsksForLoginWithMaxAgeZero(t *testing.T) {
	r := newEntraRig(t)
	sid := uuid.New()
	s := r.begin("/x", &sid)
	q := mustParseQuery(t, s.authURL)
	if q.Get("prompt") != "login" || q.Get("max_age") != "0" {
		t.Fatalf("再認証は prompt=login と max_age=0: %v", q)
	}
}

func mustParseQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

func TestEntraLogoutURLHasNoIDTokenHint(t *testing.T) {
	r := newEntraRig(t)
	got, err := r.svc.Logout(context.Background(), &port.Principal{SessionID: uuid.New()}, port.Meta{})
	if err != nil {
		t.Fatal(err)
	}
	want := r.fe.srv.URL + "/" + testEntraTenant + "/oauth2/v2.0/logout?post_logout_redirect_uri=https%3A%2F%2Fsystem.example.test%2F"
	if got != want {
		t.Fatalf("logout の URL:\n got %s\nwant %s", got, want)
	}
	if strings.Contains(got, "id_token_hint") {
		t.Fatal("id_token_hint は送らない")
	}
}

func TestEntraLoginWithoutMFAIsAllowedAndRecordedAsAAL1(t *testing.T) {
	r := newEntraRig(t)
	oid := entraPersonOID
	p := r.linkPerson(testEntraTenant, oid, "active")
	s := r.begin("/home", nil)
	c := r.fe.baseClaims("")
	c["oid"] = oid
	c["tid"] = testEntraTenant
	res := r.finish(s, c)
	if res.Failure != "" || res.SessionToken == "" || res.Next != "/home" {
		t.Fatalf("MFA なしのログインは通る: %+v", res)
	}
	l := r.sess.lastLogin()
	if l.ACR != "aal1" || len(l.AMR) != 2 || l.AMR[0] != "entra" || l.AMR[1] != "pwd" {
		t.Fatalf("ACR と AMR（entra が先頭）: %+v", l)
	}
	if l.IDToken != "" || len(l.Federations) != 1 || l.Federations[0] != "microsoft" {
		t.Fatalf("ID トークンは保存せず、連携は microsoft: %+v", l)
	}
	if !strings.HasPrefix(l.SID, "sid-") && l.SID != "sid-entra-1" {
		t.Fatalf("sid: %q", l.SID)
	}
	if r.sess.lastAuthTime().Unix() != c["auth_time"].(int64) {
		t.Fatal("auth_time は ID トークンのもの")
	}
	_ = p
}

func TestEntraMFAClaimGivesAAL2(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	s := r.begin("/", nil)
	c := r.fe.baseClaims("")
	c["oid"] = entraPersonOID
	c["amr"] = []string{"pwd", "mfa"}
	if res := r.finish(s, c); res.Failure != "" {
		t.Fatalf("failure: %s", res.Failure)
	}
	if l := r.sess.lastLogin(); l.ACR != "aal2" {
		t.Fatalf("mfa があれば aal2: %+v", l)
	}
}

func TestEntraLoginWithoutAuthTimeIsNotTreatedAsRecent(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	s := r.begin("/", nil)
	c := r.fe.baseClaims("")
	c["oid"] = entraPersonOID
	delete(c, "auth_time")
	if res := r.finish(s, c); res.Failure != "" {
		t.Fatalf("failure: %s", res.Failure)
	}
	if got := r.sess.lastAuthTime(); got.Unix() != 0 {
		t.Fatalf("auth_time がなければ時刻 0（今にしてはいけない）: %v", got)
	}
}

func TestEntraSIDIsMadeUpWhenMissing(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	s := r.begin("/", nil)
	c := r.fe.baseClaims("")
	c["oid"] = entraPersonOID
	delete(c, "sid")
	if res := r.finish(s, c); res.Failure != "" {
		t.Fatalf("failure: %s", res.Failure)
	}
	if sid := r.sess.lastLogin().SID; !strings.HasPrefix(sid, "entra-") || len(sid) < len("entra-")+30 {
		t.Fatalf("sid が空のときは entra- に UUID: %q", sid)
	}
}

func TestEntraRejectsBadTokens(t *testing.T) {
	// 対照: 何も壊さない ID トークンは通る（下の拒否が、経路の不具合でないことを確かめる）
	{
		r := newEntraRig(t)
		r.linkPerson(testEntraTenant, entraPersonOID, "active")
		s := r.begin("/", nil)
		c := r.fe.baseClaims(s.nonce)
		c["oid"] = entraPersonOID
		if res := r.finish(s, c); res.Failure != "" || res.SessionToken == "" {
			t.Fatalf("対照の正常な ID トークンが通らない: %+v", res)
		}
	}
	type tc struct {
		name   string
		modify func(c map[string]any, r *entraRig)
		raw    func(r *entraRig, c map[string]any) string
	}
	sign := func(r *entraRig, c map[string]any) string { return r.fe.signRS(c, nil) }
	cases := []tc{
		{name: "nonce違い", modify: func(c map[string]any, r *entraRig) { c["nonce"] = "other-nonce" }},
		{name: "nonce がない", modify: func(c map[string]any, r *entraRig) { delete(c, "nonce") }},
		{name: "aud違い", modify: func(c map[string]any, r *entraRig) { c["aud"] = "someone-else" }},
		{name: "iss違い（別のテナントの発行者）", modify: func(c map[string]any, r *entraRig) {
			c["iss"] = r.fe.srv.URL + "/" + testEntraOtherTen + "/v2.0"
		}},
		{name: "iss違い（末尾に余計な文字）", modify: func(c map[string]any, r *entraRig) { c["iss"] = r.fe.issuer() + "/" }},
		{name: "別のテナント（tid違い）", modify: func(c map[string]any, r *entraRig) { c["tid"] = testEntraOtherTen }},
		{name: "tid がない", modify: func(c map[string]any, r *entraRig) { delete(c, "tid") }},
		{name: "oid がない（sub で代用しない）", modify: func(c map[string]any, r *entraRig) { delete(c, "oid") }},
		{name: "oid が GUID でない", modify: func(c map[string]any, r *entraRig) { c["oid"] = "not-a-guid" }},
		{name: "ドメイン違い", modify: func(c map[string]any, r *entraRig) { c["email"] = "student@gmail.com" }},
		{name: "ドメインの部分一致（sub）", modify: func(c map[string]any, r *entraRig) { c["email"] = "student@sub.nara-k.ac.jp" }},
		{name: "ドメインの部分一致（evil）", modify: func(c map[string]any, r *entraRig) { c["email"] = "student@evilnara-k.ac.jp" }},
		{name: "メールがない", modify: func(c map[string]any, r *entraRig) { delete(c, "email") }},
		{name: "期限切れ", modify: func(c map[string]any, r *entraRig) { c["exp"] = time.Now().Add(-time.Minute).Unix() }},
		{name: "alg が HS256", modify: func(c map[string]any, r *entraRig) {}, raw: func(r *entraRig, c map[string]any) string {
			return r.fe.signHS(c)
		}},
		{name: "alg が none", modify: func(c map[string]any, r *entraRig) {}, raw: func(r *entraRig, c map[string]any) string {
			return signNone(c)
		}},
		{name: "署名が別の鍵", modify: func(c map[string]any, r *entraRig) {}, raw: func(r *entraRig, c map[string]any) string {
			_, other := testRSA(t)
			return r.fe.signRS(c, other)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newEntraRig(t)
			r.linkPerson(testEntraTenant, entraPersonOID, "active")
			s := r.begin("/", nil)
			c := r.fe.baseClaims(s.nonce)
			c["oid"] = entraPersonOID
			tc.modify(c, r)
			raw := sign
			if tc.raw != nil {
				r.fe.setToken(tc.raw(r, c))
			} else {
				r.fe.setToken(raw(r, c))
			}
			res, err := r.svc.Callback(context.Background(), s.pre, s.state, "code-1", port.Meta{})
			if err != nil {
				t.Fatalf("callback: %v", err)
			}
			if res.Failure != "sign-in" || res.SessionToken != "" {
				t.Fatalf("拒否（sign-in）であるべき: %+v", res)
			}
			if len(r.sess.logins) != 0 {
				t.Fatal("拒否したのにセッションを作った")
			}
		})
	}
}

func TestEntraStateMismatchIsRefused(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	s := r.begin("/", nil)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	r.fe.setToken(r.fe.signRS(c, nil))
	res, err := r.svc.Callback(context.Background(), s.pre, "wrong-state", "code-1", port.Meta{})
	if err != nil || res.Failure != "state" {
		t.Fatalf("state の違い: %+v %v", res, err)
	}
}

func TestEntraPreLoginCannotBeReused(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	s := r.begin("/", nil)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	if res := r.finish(s, c); res.Failure != "" {
		t.Fatalf("1回目: %s", res.Failure)
	}
	res := r.finish(s, nil)
	if res.Failure != "expired" {
		t.Fatalf("pre-login の再利用は expired: %+v", res)
	}
}

func TestEntraTokenExchangeFailureIsUnavailableAndSecretFree(t *testing.T) {
	r := newEntraRig(t)
	r.fe.setTokenStatus(400)
	s := r.begin("/", nil)
	_, err := r.svc.Callback(context.Background(), s.pre, s.state, "code-1", port.Meta{})
	if !errors.Is(err, ErrOPUnavailable) {
		t.Fatalf("交換の失敗は ErrOPUnavailable: %v", err)
	}
	if strings.Contains(err.Error(), testEntraSecret) {
		t.Fatal("エラーに secret が出ている")
	}
	// secret は本文で送っている（ヘッダや URL に入れない）
	if f := r.fe.lastForm(); f.Get("client_secret") != testEntraSecret {
		t.Fatal("client_secret は POST の本文で送る")
	}
}

func TestEntraLinksByEmailTheFirstTime(t *testing.T) {
	r := newEntraRig(t)
	p := uuid.New()
	r.logins.byEmail["student@"+testEntraDomain] = p
	s := r.begin("/home", nil)
	c := r.fe.baseClaims(s.nonce)
	res := r.finish(s, c)
	if res.Failure != "" || res.SessionToken == "" {
		t.Fatalf("メールの一致で結び付けてログインする: %+v", res)
	}
	if got := r.logins.linkedList(); len(got) != 1 || got[0] != "email:"+p.String() {
		t.Fatalf("結び付けの記録: %v", got)
	}
}

func TestEntraRefusesSecondOIDForPersonAlreadyLinked(t *testing.T) {
	r := newEntraRig(t)
	p := r.linkPerson(testEntraTenant, "00000000-0000-0000-0000-000000000001", "active")
	r.logins.byEmail["student@"+testEntraDomain] = p
	s := r.begin("/", nil)
	res := r.finish(s, r.fe.baseClaims(s.nonce))
	if res.Failure != "sign-in" {
		t.Fatalf("別の oid が既にある人は拒否（sign-in）: %+v", res)
	}
}

func TestEntraSuspendedPersonIsRefused(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "suspended")
	s := r.begin("/", nil)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	if res := r.finish(s, c); res.Failure != "inactive" {
		t.Fatalf("停止中の人は inactive: %+v", res)
	}
}

func TestEntraEmailOfInactivePersonIsNotLinked(t *testing.T) {
	r := newEntraRig(t)
	p := uuid.New()
	r.logins.byEmail["student@"+testEntraDomain] = p
	r.logins.inactive[p] = true
	s := r.begin("/", nil)
	if res := r.finish(s, r.fe.baseClaims(s.nonce)); res.Failure != "inactive" {
		t.Fatalf("active でない人のメールでは結び付けない: %+v", res)
	}
	if len(r.logins.linkedList()) != 0 {
		t.Fatal("結び付けてはいけない")
	}
}

// 学校のアカウントなら、招待がなくても登録して、招待コードの入力の画面へ送る。
func TestEntraFirstLoginRegisters(t *testing.T) {
	r := newEntraRig(t)
	s := r.begin("/orgs", nil)
	res := r.finish(s, r.fe.baseClaims(s.nonce))
	if res.Failure != "" || res.SessionToken == "" || res.Next != InvitePage+"?welcome=1" {
		t.Fatalf("初回のログイン: %+v", res)
	}
	reg := r.joiner.registered
	if len(reg) != 1 || reg[0].email != "student@"+testEntraDomain || reg[0].person == uuid.Nil {
		t.Fatalf("登録: %+v", reg)
	}
	if got := r.logins.linkedList(); len(got) != 1 || got[0] != "invite:"+reg[0].person.String() {
		t.Fatalf("登録した人に結び付ける: %v", got)
	}
	if len(r.joiner.called()) != 0 {
		t.Fatal("招待のないログインで Join を呼んだ")
	}
}

// 登録の受け口がない口（POS）は、KOS に登録のない人を入れない。
func TestEntraWithoutRegistrarRefusesUnknownPerson(t *testing.T) {
	r := newEntraRig(t)
	r.svc.Registrar = nil
	s := r.begin("/", nil)
	res := r.finish(s, r.fe.baseClaims(s.nonce))
	if res.Failure != "not-invited" || res.SessionToken != "" || len(r.logins.linkedList()) != 0 {
		t.Fatalf("未登録の人は入れない: %+v", res)
	}
}

func TestEntraSignupRegistersThenAppliesInvite(t *testing.T) {
	r := newEntraRig(t)
	s := r.beginSignup("invite-1")
	if strings.Contains(s.authURL, "request_uri") || strings.Contains(s.authURL, "signup_ticket") {
		t.Fatal("Entra には PAR も登録チケットも使わない")
	}
	res := r.finish(s, r.fe.baseClaims(s.nonce))
	if res.Failure != "" || res.Next != SignupDone+"?status=created" {
		t.Fatalf("招待の登録: %+v", res)
	}
	calls := r.joiner.called()
	if len(calls) != 1 || calls[0].invite != "invite-1" || len(r.joiner.registered) != 1 || calls[0].person != r.joiner.registered[0].person {
		t.Fatalf("Join の呼び出し: %+v", calls)
	}
}

// 招待が使えない・決まりに合わないときも、ログインは済ませ、入力の画面で理由を出す。
func TestEntraSignupInviteProblemsStillSignIn(t *testing.T) {
	for want, err := range map[string]error{
		InvitePage + "?error=unusable":                 ErrSignupUnusable,
		InvitePage + "?rule=one-organization-per-kind": &JoinRuleError{Rule: "one-organization-per-kind"},
	} {
		r := newEntraRig(t)
		r.joiner.err = err
		s := r.beginSignup("invite-1")
		res := r.finish(s, r.fe.baseClaims(s.nonce))
		if res.Failure != "" || res.SessionToken == "" || res.Next != want {
			t.Errorf("%v: %+v（期待 %s）", err, res, want)
		}
	}
}

func TestEntraRegisterConflictsAreSignInFailures(t *testing.T) {
	for name, set := range map[string]func(*entraRig){
		"結び付けの衝突":  func(r *entraRig) { r.logins.linkFail = port.ErrLinkConflict },
		"メールが先にある": func(r *entraRig) { r.joiner.registerErr = ErrSignupUnusable },
	} {
		r := newEntraRig(t)
		set(r)
		s := r.begin("/", nil)
		if res := r.finish(s, r.fe.baseClaims(s.nonce)); res.Failure != "sign-in" || res.SessionToken != "" {
			t.Errorf("%s は sign-in: %+v", name, res)
		}
	}
}

// 既にいる人が招待コードから入ったら、その人にコードの所属を付ける。停止中の人には付けない。
func TestEntraSignupExistingPersonGetsInvite(t *testing.T) {
	for status, joins := range map[string]int{"active": 1, "suspended": 0} {
		r := newEntraRig(t)
		r.linkPerson(testEntraTenant, entraPersonOID, status)
		s := r.beginSignup("invite-1")
		c := r.fe.baseClaims(s.nonce)
		c["oid"] = entraPersonOID
		res := r.finish(s, c)
		if len(r.joiner.called()) != joins || len(r.joiner.registered) != 0 {
			t.Fatalf("%s: Join=%v 登録=%v", status, r.joiner.called(), r.joiner.registered)
		}
		if joins == 1 && res.Next != SignupDone+"?status=existing" {
			t.Fatalf("既にいる人: %+v", res)
		}
	}
}

func TestEntraReauthSucceedsWithFreshAuthTime(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	sid := uuid.New()
	s := r.begin("/next", &sid)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	res := r.finish(s, c)
	if res.Failure != "" || !res.Reauthed || res.Next != "/next" {
		t.Fatalf("再認証は成功: %+v", res)
	}
	if len(r.sess.sessionIDs) != 1 || r.sess.sessionIDs[0] != sid {
		t.Fatalf("再認証した セッションの id: %v", r.sess.sessionIDs)
	}
}

func TestEntraReauthNeedsAuthTime(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	sid := uuid.New()
	s := r.begin("/", &sid)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	delete(c, "auth_time")
	if res := r.finish(s, c); res.Failure != "reauth" || res.Reauthed {
		t.Fatalf("auth_time がない再認証は reauth: %+v", res)
	}
}

func TestEntraReauthRejectsOldAuthTime(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	sid := uuid.New()
	s := r.begin("/", &sid)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	c["auth_time"] = time.Now().Add(-10 * time.Minute).Unix()
	if res := r.finish(s, c); res.Failure != "reauth" {
		t.Fatalf("古い auth_time は reauth: %+v", res)
	}
}

func TestEntraReauthAllowsSmallClockSkew(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	sid := uuid.New()
	s := r.begin("/", &sid)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	c["auth_time"] = time.Now().Add(-30 * time.Second).Unix()
	if res := r.finish(s, c); res.Failure != "" {
		t.Fatalf("60 秒の時計のずれは許す: %+v", res)
	}
}

func TestEntraReauthOfAnotherPersonIsRefused(t *testing.T) {
	r := newEntraRig(t)
	r.linkPerson(testEntraTenant, entraPersonOID, "active")
	r.sess.reauthErr = errNotFoundPort
	sid := uuid.New()
	s := r.begin("/", &sid)
	c := r.fe.baseClaims(s.nonce)
	c["oid"] = entraPersonOID
	if res := r.finish(s, c); res.Failure != "reauth" {
		t.Fatalf("別の人の再認証は拒否（reauth）: %+v", res)
	}
}

var errNotFoundPort = port.ErrNotFound

func TestEntraAuthorizeURLHonorsTenantPath(t *testing.T) {
	r := newEntraRig(t)
	if !strings.Contains(r.svc.Entra.AuthorizeURL(url.Values{"redirect_uri": {"x"}, "state": {"s"}, "nonce": {"n"}, "code_challenge": {"c"}}), "/"+testEntraTenant+"/oauth2/v2.0/authorize") {
		t.Fatal("テナントの下の authorize")
	}
}

func TestEntraNewRejectsIncompleteConfig(t *testing.T) {
	if _, err := NewEntra(EntraConfig{Authority: "https://login.microsoftonline.com", ClientID: "c", TenantID: testEntraTenant}); err == nil {
		t.Fatal("secret がないと作れない")
	}
}

func TestEntraCallbackWithUnreachableEntraIsUnavailable(t *testing.T) {
	r := newEntraRig(t)
	r.svc.Entra.cfg.Authority = "http://127.0.0.1:1" // 閉じているポート
	s := r.begin("/", nil)
	_, err := r.svc.Callback(context.Background(), s.pre, s.state, "code-1", port.Meta{})
	if !errors.Is(err, ErrOPUnavailable) {
		t.Fatalf("通信の失敗は ErrOPUnavailable: %v", err)
	}
	if strings.Contains(err.Error(), testEntraSecret) {
		t.Fatal("secret がエラーに出ている")
	}
}

func TestEntraNonceCompareIsExact(t *testing.T) {
	r := newEntraRig(t)
	claims := r.fe.baseClaims("n")
	raw := r.fe.signRS(claims, nil)
	if _, err := r.svc.Entra.Verify(context.Background(), raw, "", time.Now()); err == nil {
		t.Fatal("nonce が空の要求は受けない")
	}
}

// 試験の補助: base64 は使わないが、none の検査の試験で使う。
var _ = base64.RawURLEncoding

// Entra のとき、Kosensai ID の経路（FedCM・Back-Channel Logout・アカウントのイベント）は使えない。
func TestEntraRefusesKosensaiIDFlows(t *testing.T) {
	r := newEntraRig(t)
	ctx := context.Background()
	if _, _, err := r.svc.BeginFedCM(ctx, "/"); !errors.Is(err, ErrNotForEntra) {
		t.Fatalf("BeginFedCM: %v", err)
	}
	if _, err := r.svc.CompleteFedCM(ctx, "pre", "code", port.Meta{}); !errors.Is(err, ErrNotForEntra) {
		t.Fatalf("CompleteFedCM: %v", err)
	}
	if err := r.svc.BackchannelLogout(ctx, "x", port.Meta{}); !errors.Is(err, ErrNotForEntra) {
		t.Fatalf("BackchannelLogout: %v", err)
	}
	if _, _, err := r.svc.AccountEvent(ctx, "x", port.Meta{}); !errors.Is(err, ErrNotForEntra) {
		t.Fatalf("AccountEvent: %v", err)
	}
}
