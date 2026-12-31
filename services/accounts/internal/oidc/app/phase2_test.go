package app_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/oidctest"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

const issuerURL = "https://hr.example.test"

// thirdParty は内部のアプリでない機密クライアント（sector は redirect のホスト）。offline_access を許す。
func thirdParty(id, redirect string) app.ClientInput {
	return app.ClientInput{ID: id, Name: "外のアプリ", Kind: domain.KindConfidential, FirstParty: false,
		RedirectURIs: []string{redirect}, AllowedScopes: []string{domain.ScopeOpenID, domain.ScopeProfile, domain.ScopeEmail, domain.ScopeOfflineAccess},
		AccessTokenTTL: 10 * time.Minute}
}

// rawClaims は JWT の中身を、検証しないで map にする（署名の検証は別の試験）。
func rawClaims(t *testing.T, tok string) map[string]any {
	t.Helper()
	return jwtClaims(t, tok)
}

// 同じ人でも、セクターが違えば sub が違う。同じセクターなら同じ（06-FR-11）。
func TestPairwiseSubDiffersBySectorAndIsStable(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(thirdParty("ext-a", "https://rp.example.test/cb"))
	f.CreateClient(thirdParty("ext-b", "https://other.example.test/cb"))
	a, _ := f.Svc.GetClient(ctx, "ext-a")
	b, _ := f.Svc.GetClient(ctx, "ext-b")

	subA1, err := f.Svc.Subject(ctx, a, f.Member)
	if err != nil {
		t.Fatal(err)
	}
	subA2, _ := f.Svc.Subject(ctx, a, f.Member)
	subB, _ := f.Svc.Subject(ctx, b, f.Member)
	if subA1 != subA2 {
		t.Fatalf("same sector gave different subs: %q %q", subA1, subB)
	}
	if subA1 == subB {
		t.Fatal("different sectors gave the same sub")
	}
	if strings.Contains(subA1, f.Member.String()) || subA1 == f.Member.String() {
		t.Fatalf("pairwise sub leaks the person id: %q", subA1)
	}
	// 人が違えば、同じセクターでも sub は違う
	other, _ := f.Svc.Subject(ctx, a, f.Admin)
	if other == subA1 {
		t.Fatal("different people got the same pairwise sub")
	}
	// 鍵は一度だけ作られ、以後は同じ（回さない。06-FR-11）
	k1, err := f.Svc.Store.PairwiseKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Subject(ctx, b, f.Admin)
	k2, _ := f.Svc.Store.PairwiseKey(ctx)
	if string(k1) != string(k2) {
		t.Fatal("pairwise key changed")
	}
	// UserInfo と ID トークンの sub は、同じ仮名になる（SetUserinfoFromScopes）
	ui := new(oidc.UserInfo)
	if err := (&app.Storage{S: f.Svc}).SetUserinfoFromScopes(ctx, ui, f.Member.String(), "ext-a", []string{domain.ScopeOpenID}); err != nil {
		t.Fatal(err)
	}
	if ui.Subject != subA1 {
		t.Fatalf("userinfo sub = %q, want %q", ui.Subject, subA1)
	}
}

// 内部のアプリ（first_party）は人の UUID を sub にする（06-FR-11）。
func TestFirstPartySubIsPersonID(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	c, _ := f.Svc.GetClient(context.Background(), "vote-app")
	sub, err := f.Svc.Subject(context.Background(), c, f.Member)
	if err != nil || sub != f.Member.String() {
		t.Fatalf("first-party sub = %q, %v", sub, err)
	}
}

// 外のアプリも認可の検査を通る（phase 1 の拒否は外した。仮名の sub で出す）。
func TestThirdPartyClientAuthorizesWithPairwiseSub(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(thirdParty("ext-a", rpRedirect))
	req := &oidc.AuthRequest{ClientID: "ext-a", RedirectURI: rpRedirect, ResponseType: oidc.ResponseTypeCode,
		Scopes: []string{"openid"}, CodeChallenge: challenge(verifier), CodeChallengeMethod: oidc.CodeChallengeMethodS256}
	if err := f.Svc.CheckAuthorize(context.Background(), req); err != nil {
		t.Fatalf("third-party refused: %v", err)
	}
}

// 登録の JWKS に秘密鍵が混じっていたら登録できない（06-FR-51）。
func TestJWKSWithPrivateKeyRejected(t *testing.T) {
	f := oidctest.New(t, false)
	priv := newES256(t)
	raw, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: priv, KeyID: "k1", Algorithm: "ES256"}}})
	in := thirdParty("jwt-app", rpRedirect)
	in.AuthMethod, in.JWKS = domain.AuthMethodJWT, raw
	if _, err := f.Svc.RequestCreateClient(context.Background(), port.Caller{PersonID: f.Admin}, in, ""); !errors.Is(err, domain.ErrInvalidClient) {
		t.Fatalf("private key in jwks accepted: %v", err)
	}
}

// ---- PAR（06-FR-03）----

// 機密は PAR を必須にし、公開は要らない。
func TestConfidentialClientRequiresPAR(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(confidential("vote-app"))
	in := confidential("spa-app")
	in.Kind = domain.KindPublic
	f.CreateClient(in)
	if err := f.Svc.CheckPushed(ctx, "vote-app", false); err == nil {
		t.Fatal("confidential client without PAR accepted")
	}
	if err := f.Svc.CheckPushed(ctx, "vote-app", true); err != nil {
		t.Fatalf("confidential client with PAR: %v", err)
	}
	if err := f.Svc.CheckPushed(ctx, "spa-app", false); err != nil {
		t.Fatalf("public client without PAR refused: %v", err)
	}
}

// request_uri は一度だけ使え、60秒で切れる（06-FR-03）。
func TestPushedRequestOneTimeAndExpires(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(confidential("vote-app"))
	q := url.Values{"response_type": {"code"}, "redirect_uri": {rpRedirect}, "scope": {"openid"},
		"code_challenge": {challenge(verifier)}, "code_challenge_method": {"S256"}}
	uri, exp, err := f.Svc.PushRequest(ctx, "vote-app", q.Encode())
	if err != nil || exp != 60 {
		t.Fatalf("push = %q %d %v", uri, exp, err)
	}
	got, err := f.Svc.UsePushed(ctx, uri, "vote-app")
	if err != nil || got.Get("redirect_uri") != rpRedirect || got.Get("client_id") != "vote-app" {
		t.Fatalf("use = %v %v", got, err)
	}
	if _, err := f.Svc.UsePushed(ctx, uri, "vote-app"); err == nil {
		t.Fatal("request_uri used twice")
	}

	// 期限切れ
	uri, _, _ = f.Svc.PushRequest(ctx, "vote-app", q.Encode())
	f.Clock.Advance(61 * time.Second)
	if _, err := f.Svc.UsePushed(ctx, uri, "vote-app"); err == nil {
		t.Fatal("expired request_uri accepted")
	}

	// 押し付けたクライアントと違う client_id は拒む
	uri, _, _ = f.Svc.PushRequest(ctx, "vote-app", q.Encode())
	if _, err := f.Svc.UsePushed(ctx, uri, "someone-else"); err == nil {
		t.Fatal("request_uri used with another client_id")
	}
}

// ---- private_key_jwt（06-FR-08）----

func newES256(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// jwtClient は private_key_jwt の機密クライアントを登録し、その JWKS（公開鍵）を返す。
func jwtClient(t *testing.T, f *oidctest.Fixture, id string, key *ecdsa.PrivateKey) {
	t.Helper()
	raw, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "ES256", Use: "sig"}}})
	in := thirdParty(id, rpRedirect)
	in.FirstParty = true
	in.AuthMethod, in.JWKS = domain.AuthMethodJWT, raw
	f.CreateClient(in)
}

// assertion は private_key_jwt の assertion を作る（iss = sub = client_id、aud、exp、jti）。
func assertion(t *testing.T, key *ecdsa.PrivateKey, client, aud, jti string, exp time.Time) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: client, Subject: client, Audience: jwt.Audience{aud},
		Expiry: jwt.NewNumericDate(exp), IssuedAt: jwt.NewNumericDate(exp.Add(-time.Minute)), ID: jti}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// private_key_jwt の確かめ: 正しいもの・リプレイ・aud の違い・別の鍵・期限切れ・長すぎる期限（06-FR-08）。
func TestPrivateKeyJWTChecks(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	key := newES256(t)
	jwtClient(t, f, "jwt-app", key)
	now := f.Clock.Now()
	aud := issuerURL + "/oauth2/token"
	creds := func(a string) app.ClientCredentials {
		return app.ClientCredentials{Assertion: a, AssertionType: "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"}
	}

	good := assertion(t, key, "jwt-app", aud, "j-1", now.Add(time.Minute))
	if cl, err := f.Svc.AuthenticateClient(ctx, creds(good), []string{issuerURL, aud}); err != nil || cl.ID != "jwt-app" {
		t.Fatalf("valid assertion: %v", err)
	}
	// 同じ jti の再使用は拒む（リプレイ）
	replay := assertion(t, key, "jwt-app", aud, "j-1", now.Add(time.Minute))
	if _, err := f.Svc.AuthenticateClient(ctx, creds(replay), []string{issuerURL, aud}); err == nil {
		t.Fatal("replayed jti accepted")
	}
	// aud が発行者でもトークンの口でもなければ拒む
	wrongAud := assertion(t, key, "jwt-app", "https://evil.test/token", "j-2", now.Add(time.Minute))
	if _, err := f.Svc.AuthenticateClient(ctx, creds(wrongAud), []string{issuerURL, aud}); err == nil {
		t.Fatal("wrong aud accepted")
	}
	// 登録の鍵と違う鍵で署名したものは拒む
	other := newES256(t)
	forged := assertion(t, other, "jwt-app", aud, "j-3", now.Add(time.Minute))
	if _, err := f.Svc.AuthenticateClient(ctx, creds(forged), []string{issuerURL, aud}); err == nil {
		t.Fatal("assertion signed by another key accepted")
	}
	// 期限を5分より先にしたものは拒む
	far := assertion(t, key, "jwt-app", aud, "j-4", now.Add(10*time.Minute))
	if _, err := f.Svc.AuthenticateClient(ctx, creds(far), []string{issuerURL, aud}); err == nil {
		t.Fatal("assertion valid for more than 5 minutes accepted")
	}
	// 期限切れ
	old := assertion(t, key, "jwt-app", aud, "j-5", now.Add(time.Minute))
	f.Clock.Advance(2 * time.Minute)
	if _, err := f.Svc.AuthenticateClient(ctx, creds(old), []string{issuerURL, aud}); err == nil {
		t.Fatal("expired assertion accepted")
	}
	// 秘密（client_secret_basic）では、private_key_jwt の登録のクライアントに入れない
	if _, err := f.Svc.AuthenticateClient(ctx, app.ClientCredentials{HasBasic: true, BasicID: "jwt-app", BasicSecret: "x"}, nil); err == nil {
		t.Fatal("basic auth accepted for a private_key_jwt client")
	}
}

// ---- リフレッシュトークン（06-FR-13）----

// issueWithScopes は認可コードの交換を行い、リフレッシュトークンを返す（offline_access のとき）。
func issueWithScopes(t *testing.T, f *oidctest.Fixture, client string, scopes string) (refresh string, access string, reqID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, client, strings.Fields(scopes))
	if _, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login); err != nil {
		t.Fatal(err)
	}
	a, _, r, err := f.Svc.IssueCodeTokens(ctx, row.ID, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return r, a, row.ID
}

func refreshClient(t *testing.T, f *oidctest.Fixture, id string) domain.Client {
	t.Helper()
	f.CreateClient(thirdParty(id, rpRedirect))
	c, err := f.Svc.GetClient(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// 回転: 使うたびに新しいものが出る。使用済みのものが来たら、系列の全部を失効させる（06-FR-13）。
func TestRefreshRotationAndReuseRevokesFamily(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	cl := refreshClient(t, f, "ext-r")
	t1, _, _ := issueWithScopes(t, f, "ext-r", "openid offline_access")
	t2, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, t1, nil, nil, "")
	if err != nil || t2 == "" || t2 == t1 {
		t.Fatalf("rotate: %v", err)
	}
	// 使用済みの t1 が来た: 再利用。t2 も含めて系列が失効する
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, t1, nil, nil, ""); err == nil {
		t.Fatal("reused refresh token accepted")
	}
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, t2, nil, nil, ""); err == nil {
		t.Fatal("sibling of a reused token still works")
	}
	found := false
	for _, e := range f.Audit.Events {
		if e.Action == "oidc.refresh.reuse" && e.Result == "denied" {
			found = true
		}
	}
	if !found {
		t.Fatal("no audit record for refresh reuse")
	}
}

// offline_access がなければ、リフレッシュトークンは出さない（06-FR-13）。
func TestNoRefreshWithoutOfflineAccess(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(thirdParty("ext-r0", rpRedirect))
	ctx := context.Background()
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "ext-r0", []string{"openid"})
	if _, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login); err != nil {
		t.Fatal(err)
	}
	_, _, refresh, err := f.Svc.IssueCodeTokens(ctx, row.ID, nil, "")
	if err != nil || refresh != "" {
		t.Fatalf("refresh without offline_access: %q %v", refresh, err)
	}
}

// 無操作14日で切れる（06-FR-13）。
func TestRefreshIdleExpiry(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	cl := refreshClient(t, f, "ext-r")
	t1, _, _ := issueWithScopes(t, f, "ext-r", "openid offline_access")
	f.Clock.Advance(app.RefreshIdleTTL + time.Second)
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, t1, nil, nil, ""); err == nil {
		t.Fatal("idle refresh token accepted after 14 days")
	}
}

// 使い続けても、系列は30日で切れる（最長。06-FR-13）。
func TestRefreshFamilyMaximum(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	cl := refreshClient(t, f, "ext-r")
	tok, _, _ := issueWithScopes(t, f, "ext-r", "openid offline_access")
	f.Clock.Advance(13 * 24 * time.Hour)
	tok, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, tok, nil, nil, "")
	if err != nil {
		t.Fatalf("day 13: %v", err)
	}
	f.Clock.Advance(13 * 24 * time.Hour)
	tok, _, _, _, err = f.Svc.RotateRefresh(ctx, cl, tok, nil, nil, "")
	if err != nil {
		t.Fatalf("day 26: %v", err)
	}
	f.Clock.Advance(5 * 24 * time.Hour) // 31日目（無操作は5日だけ）
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, tok, nil, nil, ""); err == nil {
		t.Fatal("family older than 30 days still refreshes")
	}
}

// ---- resource indicators（06-FR-12・RFC 8707）----

// resource で aud が決まる。登録にないリソースは invalid_target。何もなければ aud は自分の client_id。
func TestResourceSelectsAudience(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	in := thirdParty("ext-res", rpRedirect)
	in.AllowedResources = []string{"https://api.example.test"}
	f.CreateClient(in)

	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "ext-res", []string{"openid"})
	if _, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login); err != nil {
		t.Fatal(err)
	}
	tok, _, err := f.Svc.IssueAccessTokenFor(ctx, row.ID, []string{"https://api.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if aud := rawClaims(t, tok)["aud"]; aud != "https://api.example.test" && !containsAny(aud, "https://api.example.test") {
		t.Fatalf("aud = %v", aud)
	}
	if _, _, err := f.Svc.IssueAccessTokenFor(ctx, row.ID, []string{"https://other.example.test"}); err == nil {
		t.Fatal("unregistered resource accepted")
	}
	def, _, err := f.Svc.IssueAccessToken(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if aud := rawClaims(t, def)["aud"]; !containsAny(aud, "ext-res") {
		t.Fatalf("default aud = %v", aud)
	}
}

func containsAny(v any, want string) bool {
	switch x := v.(type) {
	case string:
		return x == want
	case []any:
		for _, e := range x {
			if e == want {
				return true
			}
		}
	}
	return false
}

// ---- 同意（06-FR-30・31）----

// 公式アプリも外のアプリも、初回と、スコープが増えたときに聞く。
func TestConsentFirstUseAndScopeGrowth(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(confidential("vote-app"))
	f.CreateClient(thirdParty("ext-c", rpRedirect))
	f.LoginAAL2(f.Member)

	row := authRequest(t, f.Svc, "vote-app", []string{"openid", "profile"})
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionConsent {
		t.Fatalf("first-party first use decision = %v, want consent", dec)
	}
	if _, err := f.Svc.AnswerConsent(ctx, row.ID, f.Session.Login, true); err != nil {
		t.Fatal(err)
	}
	row = authRequest(t, f.Svc, "vote-app", []string{"openid", "profile"})
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionIssue {
		t.Fatalf("first-party second login decision = %v, want issue", dec)
	}

	row = authRequest(t, f.Svc, "ext-c", []string{"openid", "profile"})
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionConsent {
		t.Fatalf("first use decision = %v, want consent", dec)
	}
	if _, err := f.Svc.AnswerConsent(ctx, row.ID, f.Session.Login, true); err != nil {
		t.Fatal(err)
	}
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionIssue {
		t.Fatalf("after consent decision = %v, want issue", dec)
	}
	// 同じスコープなら、次は聞かない
	row = authRequest(t, f.Svc, "ext-c", []string{"openid", "profile"})
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionIssue {
		t.Fatalf("same scopes decision = %v, want issue", dec)
	}
	// スコープが増えたら、もう一度聞く
	row = authRequest(t, f.Svc, "ext-c", []string{"openid", "profile", "email"})
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionConsent {
		t.Fatalf("scope growth decision = %v, want consent", dec)
	}
	// prompt=none で同意が要るなら consent_required
	req := &oidc.AuthRequest{ClientID: "ext-c", RedirectURI: rpRedirect, ResponseType: oidc.ResponseTypeCode,
		Scopes: []string{"openid", "profile", "email"}, Prompt: []string{"none"}, CodeChallenge: challenge(verifier),
		CodeChallengeMethod: oidc.CodeChallengeMethodS256}
	if err := f.Svc.CheckAuthorize(ctx, req); err != nil {
		t.Fatal(err)
	}
	pr, err := f.Svc.CreateAuthRequest(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, dec, _ := f.Svc.Decide(ctx, pr.ID, f.Session.Login); dec != app.DecisionConsentRequired {
		t.Fatalf("prompt=none decision = %v, want consent_required", dec)
	}
}

// 拒んだ要求はコードを出さず、access_denied を返す。
func TestConsentDenyReturnsAccessDenied(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(thirdParty("ext-d", rpRedirect))
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "ext-d", []string{"openid"})
	loc, err := f.Svc.FinishConsent(ctx, row.ID, f.Session.Login, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loc, "error=access_denied") || !strings.Contains(loc, "iss=") {
		t.Fatalf("deny redirect = %q", loc)
	}
	if _, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("code issued after deny: %v", err)
	}
}

// prompt=consent は、答えるたびに一度だけ聞く（その要求で答えた後は聞かない）。
func TestPromptConsentAsksOncePerRequest(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(thirdParty("ext-p", rpRedirect))
	f.LoginAAL2(f.Member)
	if _, err := f.Svc.AnswerConsent(ctx, uuid.Nil, f.Session.Login, true); err == nil {
		t.Fatal("answer for unknown request accepted")
	}
	req := &oidc.AuthRequest{ClientID: "ext-p", RedirectURI: rpRedirect, ResponseType: oidc.ResponseTypeCode,
		Scopes: []string{"openid"}, Prompt: []string{"consent"}, CodeChallenge: challenge(verifier),
		CodeChallengeMethod: oidc.CodeChallengeMethodS256}
	if err := f.Svc.CheckAuthorize(ctx, req); err != nil {
		t.Fatal(err)
	}
	row, _ := f.Svc.CreateAuthRequest(ctx, req)
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionConsent {
		t.Fatalf("prompt=consent first = %v", dec)
	}
	if _, err := f.Svc.AnswerConsent(ctx, row.ID, f.Session.Login, true); err != nil {
		t.Fatal(err)
	}
	if _, dec, _ := f.Svc.Decide(ctx, row.ID, f.Session.Login); dec != app.DecisionIssue {
		t.Fatalf("prompt=consent after answer = %v", dec)
	}
}

// 連携を取り消すと、そのアプリのリフレッシュトークンとアクセストークンが失効する（06-FR-31）。
func TestRevokeConsentKillsRefreshAndAccessTokens(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(thirdParty("ext-v", rpRedirect))
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "ext-v", []string{"openid", "offline_access"})
	if _, err := f.Svc.AnswerConsent(ctx, row.ID, f.Session.Login, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login); err != nil {
		t.Fatal(err)
	}
	access, _, refresh, err := f.Svc.IssueCodeTokens(ctx, row.ID, nil, "")
	if err != nil || refresh == "" {
		t.Fatalf("tokens: %v %q", err, refresh)
	}
	cl, _ := f.Svc.GetClient(ctx, "ext-v")

	list, err := f.Svc.ListConsents(ctx, f.Member)
	if err != nil || len(list) != 1 || list[0].ClientID != "ext-v" {
		t.Fatalf("list before revoke = %v %v", list, err)
	}
	jti := rawClaims(t, access)["jti"].(string)

	if err := f.Svc.RevokeConsent(ctx, port.Caller{PersonID: f.Member, RequestID: "t"}, "ext-v"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, refresh, nil, nil, ""); err == nil {
		t.Fatal("refresh token still works after revoking consent")
	}
	ui := new(oidc.UserInfo)
	if err := (&app.Storage{S: f.Svc}).SetUserinfoFromToken(ctx, ui, jti, "", ""); err == nil {
		t.Fatal("access token still works after revoking consent")
	}
	if list, _ := f.Svc.ListConsents(ctx, f.Member); len(list) != 0 {
		t.Fatalf("consent still listed: %v", list)
	}
	if err := f.Svc.RevokeConsent(ctx, port.Caller{PersonID: f.Member, RequestID: "t"}, "ext-v"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("second revoke: %v", err)
	}
}

// FedCM の許可オリジンの変更（CLI の運用）は、一覧だけを置き換え、ほかの項目と PAR の要否は変えない。
func TestSetFedCMOriginsReplacesOnlyTheList(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(confidential("vote-app"))
	if err := f.Svc.SetFedCMOrigins(ctx, "vote-app", []string{"https://vote.example.test"}); err != nil {
		t.Fatalf("set: %v", err)
	}
	c, err := f.Svc.GetClient(ctx, "vote-app")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.FedCMOrigins) != 1 || c.FedCMOrigins[0] != "https://vote.example.test" {
		t.Fatalf("origins = %v", c.FedCMOrigins)
	}
	if len(c.RedirectURIs) != 1 || c.RedirectURIs[0] != rpRedirect || !c.RequirePAR || !c.FirstParty {
		t.Fatalf("other fields changed: %+v", c)
	}
	if err := f.Svc.SetFedCMOrigins(ctx, "vote-app", []string{"https://vote.example.test/path"}); err == nil {
		t.Fatal("origin with a path accepted")
	}
	if err := f.Svc.SetFedCMOrigins(ctx, "nope", []string{"https://vote.example.test"}); err == nil {
		t.Fatal("unknown client accepted")
	}
}
