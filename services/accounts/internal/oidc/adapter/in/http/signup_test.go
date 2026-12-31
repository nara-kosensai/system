package http_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// signupRig は KOS の代役（first_party・機密・private_key_jwt）のクライアントを登録した rig を返す。
func signupRig(t *testing.T) (*rig, *ecdsa.PrivateKey) {
	t.Helper()
	r := newRig(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "hr1", Algorithm: "ES256", Use: "sig"}}})
	in := thirdPartyInput("hr-app")
	in.FirstParty = true
	in.AuthMethod, in.JWKS = domain.AuthMethodJWT, raw
	r.f.CreateClient(in)
	return r, key
}

// ticketOf は KOS が作る登録チケットを作る（署名は key。既定の値は正しいもの）。
type ticketOpts struct {
	iss, sub, invite, jti string
	aud                   []string
	exp                   time.Time
	key                   *ecdsa.PrivateKey
}

func makeTicket(t *testing.T, o ticketOpts) string {
	t.Helper()
	if o.iss == "" {
		o.iss = "hr-app"
	}
	if o.sub == "" {
		o.sub = "hr-app"
	}
	if o.aud == nil {
		o.aud = []string{issuer}
	}
	if o.exp.IsZero() {
		o.exp = time.Now().Add(5 * time.Minute)
	}
	if o.jti == "" {
		o.jti = "jti-" + time.Now().Format("150405.000000000")
	}
	if o.key == nil {
		t.Fatal("key")
	}
	signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: o.key}, (&jose.SignerOptions{}).WithHeader("kid", "hr1"))
	c := struct {
		jwt.Claims
		Invite string `json:"invite"`
	}{
		Claims: jwt.Claims{Issuer: o.iss, Subject: o.sub, Audience: jwt.Audience(o.aud), Expiry: jwt.NewNumericDate(o.exp), ID: o.jti},
		Invite: o.invite,
	}
	tok, err := jwt.Signed(signer).Claims(c).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// parWithTicket は KOS の PAR（client_assertion と signup_ticket）を送る。
func (r *rig) parWithTicket(t *testing.T, key *ecdsa.PrivateKey, ticket string) (int, map[string]any) {
	t.Helper()
	q := authQuery("hr-app", "openid", challenge(verifier), "S256")
	q.Set("signup_ticket", ticket)
	a := assertionFor(t, key, "hr-app", issuer, uuid.NewString())
	q.Set("client_assertion_type", clientAsType)
	q.Set("client_assertion", a)
	return r.postForm("/oauth2/par", q, "", "")
}

func assertionFor(t *testing.T, key *ecdsa.PrivateKey, client, aud, jti string) string {
	t.Helper()
	signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "hr1"))
	tok, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: client, Subject: client, Audience: jwt.Audience{aud},
		Expiry: jwt.NewNumericDate(time.Now().Add(time.Minute)), ID: jti}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// isSignupProblem は応答が登録チケットの problem（signup-ticket-invalid）か。
func isSignupProblem(status int, body map[string]any) bool {
	return status == http.StatusBadRequest && body["type"] == "signup-ticket-invalid"
}

// TestSignupTicketCarriedToIDToken は、正しい登録チケットの PAR から、ID トークンの kosensai_signup までを通す。
func TestSignupTicketCarriedToIDToken(t *testing.T) {
	r, key := signupRig(t)
	person := r.f.AddPerson("hanako@st.example.test", "花子", false)
	status, body := r.parWithTicket(t, key, makeTicket(t, ticketOpts{key: key, invite: "inv-100", jti: "t-ok"}))
	if status != http.StatusCreated {
		t.Fatalf("PAR with ticket = %d %v", status, body)
	}
	uri := body["request_uri"].(string)
	resp := r.authorizeDirect(url.Values{"client_id": {"hr-app"}, "request_uri": {uri}})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize = %d", resp.StatusCode)
	}
	// ログインは、招待つきの Microsoft のログイン（SignupInvite が一致する）
	l := r.f.Login(person)
	l.SignupInvite = "inv-100"
	r.f.Session.Set(l)
	code, _, _ := codeOf(t, r.followAgreed(resp))
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {rpRedirect},
		"code_verifier": {verifier}, "client_id": {"hr-app"}}
	form = assertionFormFor(form, assertionFor(t, key, "hr-app", tokenURL, "tok-1"))
	st, tb := r.postForm("/oauth2/token", form, "", "")
	if st != http.StatusOK {
		t.Fatalf("token = %d %v", st, tb)
	}
	_, claims := jwtParts(t, tb["id_token"].(string))
	if claims[app.SignupClaim] != "inv-100" {
		t.Fatalf("kosensai_signup = %v", claims[app.SignupClaim])
	}

	// 招待と違うログイン（既存のセッション）では、クレームを入れない
	st2, body2 := r.parWithTicket(t, key, makeTicket(t, ticketOpts{key: key, invite: "inv-200", jti: "t-ok-2"}))
	if st2 != http.StatusCreated {
		t.Fatalf("PAR 2 = %d %v", st2, body2)
	}
	resp2 := r.authorizeDirect(url.Values{"client_id": {"hr-app"}, "request_uri": {body2["request_uri"].(string)}})
	other := r.f.Login(person) // 招待のないログイン
	r.f.Session.Set(other)
	code2, _, _ := codeOf(t, r.followAgreed(resp2))
	form2 := url.Values{"grant_type": {"authorization_code"}, "code": {code2}, "redirect_uri": {rpRedirect},
		"code_verifier": {verifier}, "client_id": {"hr-app"}}
	form2 = assertionFormFor(form2, assertionFor(t, key, "hr-app", tokenURL, "tok-2"))
	_, tb2 := r.postForm("/oauth2/token", form2, "", "")
	_, claims2 := jwtParts(t, tb2["id_token"].(string))
	if _, ok := claims2[app.SignupClaim]; ok {
		t.Fatalf("招待のないログインに kosensai_signup: %v", claims2[app.SignupClaim])
	}
}

func assertionFormFor(form url.Values, a string) url.Values {
	form.Set("client_assertion_type", clientAsType)
	form.Set("client_assertion", a)
	return form
}

// TestSignupTicketRefused は、登録チケットが使えないとき（使用済み・期限切れ・宛先・署名・期限が長い・第一者でない）に、problem で拒むこと。
func TestSignupTicketRefused(t *testing.T) {
	r, key := signupRig(t)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	ok := makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "once"})
	if st, body := r.parWithTicket(t, key, ok); st != http.StatusCreated {
		t.Fatalf("first use = %d %v", st, body)
	}
	cases := []struct {
		name   string
		ticket string
	}{
		{"使用済み（リプレイ）", ok},
		{"期限切れ", makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "old", exp: time.Now().Add(-time.Minute)})},
		{"宛先（aud）が違う", makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "aud", aud: []string{"https://evil.test"}})},
		{"署名の鍵が違う", makeTicket(t, ticketOpts{key: other, invite: "inv-1", jti: "sig"})},
		{"期限が15分より先", makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "long", exp: time.Now().Add(20 * time.Minute)})},
		{"発行者（iss）が違う", makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "iss", iss: "someone-else", sub: "someone-else"})},
		{"招待がない", makeTicket(t, ticketOpts{key: key, invite: "", jti: "noinv"})},
	}
	for _, c := range cases {
		st, body := r.parWithTicket(t, key, c.ticket)
		if !isSignupProblem(st, body) {
			t.Errorf("%s: PAR = %d %v（signup-ticket-invalid のはず）", c.name, st, body)
		}
	}
	// 認証は PAR の機密クライアントの鍵で（第一者でない機密クライアントは拒む）
	r.f.CreateClient(func() app.ClientInput {
		in := thirdPartyInput("outsider")
		in.AuthMethod = domain.AuthMethodJWT
		raw, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "hr1", Algorithm: "ES256", Use: "sig"}}})
		in.JWKS = raw
		return in
	}())
	q := authQuery("outsider", "openid", challenge(verifier), "S256")
	q.Set("signup_ticket", makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "outsider-1", iss: "outsider", sub: "outsider"}))
	q.Set("client_assertion_type", clientAsType)
	q.Set("client_assertion", assertionFor(t, key, "outsider", issuer, "outsider-par"))
	if st, body := r.postForm("/oauth2/par", q, "", ""); !isSignupProblem(st, body) {
		t.Fatalf("第一者でないクライアント: %d %v", st, body)
	}
}

// TestSignupTicketOnlyInPAR は、ブラウザの遷移（PAR を通さない認可）で登録チケットを受けないこと。
func TestSignupTicketOnlyInPAR(t *testing.T) {
	r, key := signupRig(t)
	q := authQuery("hr-app", "openid", challenge(verifier), "S256")
	q.Set("signup_ticket", makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "direct"}))
	resp := r.authorizeDirect(q)
	if resp.StatusCode == http.StatusFound {
		t.Fatalf("PAR でない認可が登録チケットを受けた: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	// チケットは使われていない（PAR で使えるまま）
	if st, body := r.parWithTicket(t, key, makeTicket(t, ticketOpts{key: key, invite: "inv-1", jti: "direct"})); st != http.StatusCreated {
		t.Fatalf("チケットが使われていた: %d %v", st, body)
	}
}

// TestSignupInviteOfContinue は、認可の続きの URL から登録チケットの招待が読めること（Microsoft の開始で使う）。
func TestSignupInviteOfContinue(t *testing.T) {
	r, _ := signupRig(t)
	ctx := app.WithSignupInvite(context.Background(), "inv-9")
	row, err := r.f.Svc.CreateAuthRequest(ctx, &oidc.AuthRequest{ClientID: "hr-app", RedirectURI: rpRedirect, ResponseType: oidc.ResponseTypeCode,
		Scopes: []string{"openid"}, CodeChallenge: challenge(verifier), CodeChallengeMethod: oidc.CodeChallengeMethodS256})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.f.Svc.SignupInviteOf(context.Background(), app.ContinuePath+"?id="+row.ID.String())
	if err != nil || got != "inv-9" {
		t.Fatalf("続きの招待 = %q %v", got, err)
	}
	if got, _ := r.f.Svc.SignupInviteOf(context.Background(), "//evil.test/"+app.ContinuePath+"?id="+row.ID.String()); got != "" {
		t.Fatalf("別のパスの続きで招待が読めた: %q", got)
	}
	if got, _ := r.f.Svc.SignupInviteOf(context.Background(), "/shifts"); got != "" {
		t.Fatalf("続きでない戻り先: %q", got)
	}
}
