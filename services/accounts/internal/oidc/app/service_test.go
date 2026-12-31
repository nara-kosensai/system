package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/oidctest"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

const (
	rpRedirect = "https://rp.example.test/cb"
	verifier   = "test-verifier-0123456789-abcdefghijklmnopqrstuvwxyz"
)

// challenge は verifier の S256（RFC 7636）。
func challenge(v string) string {
	h := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func confidential(id string) app.ClientInput {
	return app.ClientInput{ID: id, Name: "投票", Kind: domain.KindConfidential, FirstParty: true, RedirectURIs: []string{rpRedirect},
		AllowedScopes: []string{domain.ScopeOpenID, domain.ScopeProfile, domain.ScopeEmail}, AccessTokenTTL: 10 * time.Minute}
}

// authRequest は認可要求を確かめて、保留の行にする（CheckAuthorize → CreateAuthRequest）。
func authRequest(t *testing.T, s *app.Service, clientID string, scopes []string) app.AuthRequestRow {
	t.Helper()
	req := &oidc.AuthRequest{ClientID: clientID, RedirectURI: rpRedirect, ResponseType: oidc.ResponseTypeCode,
		Scopes: scopes, State: "st", Nonce: "n-1", CodeChallenge: challenge(verifier), CodeChallengeMethod: oidc.CodeChallengeMethodS256}
	if err := s.CheckAuthorize(context.Background(), req); err != nil {
		t.Fatalf("check: %v", err)
	}
	row, err := s.CreateAuthRequest(context.Background(), req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return row
}

// jwtClaims は JWT の中身（検証はしない。署名の検証は HTTP の試験で行う）。
func jwtClaims(t *testing.T, tok string) map[string]any {
	t.Helper()
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %q", tok)
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// 機密クライアントの秘密は、承認されたあと申請した人だけが一度取り出せる。Argon2id で保存され、記録には残らない（06-FR-52）。
func TestClientSecretOnceAndOnlyForRequester(t *testing.T) {
	f := oidctest.New(t, false)
	dual := f.CreateClient(confidential("vote-app"))

	// 申請した人以外は取り出せない
	if _, _, err := f.Svc.TakeClientSecret(context.Background(), port.Caller{PersonID: f.Admin2}, dual); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("other admin took the secret: %v", err)
	}
	id, secret, err := f.Svc.TakeClientSecret(context.Background(), port.Caller{PersonID: f.Admin}, dual)
	if err != nil || id != "vote-app" || len(secret) < 32 {
		t.Fatalf("requester take = %q %q %v", id, secret, err)
	}
	// 二度目は出ない
	if _, _, err := f.Svc.TakeClientSecret(context.Background(), port.Caller{PersonID: f.Admin}, dual); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("second take: %v", err)
	}
	// 取り出した秘密で認証できる。違う秘密は拒否される
	st := &app.Storage{S: f.Svc}
	if err := st.AuthorizeClientIDSecret(context.Background(), "vote-app", secret); err != nil {
		t.Fatalf("authorize with secret: %v", err)
	}
	if err := st.AuthorizeClientIDSecret(context.Background(), "vote-app", secret+"x"); err == nil {
		t.Fatal("wrong secret accepted")
	}
	// 記録に秘密が入っていない
	for _, e := range f.Audit.Events {
		for _, v := range e.Changes {
			if s, ok := v.(string); ok && strings.Contains(s, secret) {
				t.Fatalf("secret leaked into audit: %+v", e)
			}
		}
		if strings.Contains(e.Reason, secret) || strings.Contains(e.ResourceID, secret) {
			t.Fatalf("secret leaked into audit: %+v", e)
		}
	}
	// 保存されているのは Argon2id の文字列
	hash, err := f.Svc.Store.ClientSecretHash(context.Background(), "vote-app")
	if err != nil || !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, secret) {
		t.Fatalf("stored hash = %q, %v", hash, err)
	}
}

// 公開クライアントには秘密がなく、認証は PKCE だけ（06-FR-08）。
func TestPublicClientHasNoSecret(t *testing.T) {
	f := oidctest.New(t, false)
	in := confidential("spa-app")
	in.Kind = domain.KindPublic
	dual := f.CreateClient(in)
	if _, _, err := f.Svc.TakeClientSecret(context.Background(), port.Caller{PersonID: f.Admin}, dual); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("public client has a secret: %v", err)
	}
	c, err := f.Svc.GetClient(context.Background(), "spa-app")
	if err != nil || c.HasSecret || c.AuthMethod != domain.AuthMethodNone {
		t.Fatalf("public client = %+v, %v", c, err)
	}
}

// 承認された変更で、作成時の sector_id と subject_type は変わらない（変わると仮名の sub が全部変わる。06-FR-11）。
func TestClientUpdateKeepsSector(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	before, _ := f.Svc.GetClient(context.Background(), "vote-app")

	in := confidential("vote-app")
	in.RedirectURIs = []string{"https://other.example.test/cb"}
	dr, err := f.Svc.RequestUpdateClient(context.Background(), port.Caller{PersonID: f.Admin}, "vote-app", in, "変更")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Approve(dr.ID, f.Admin2); err != nil {
		t.Fatal(err)
	}
	after, _ := f.Svc.GetClient(context.Background(), "vote-app")
	if after.SectorID != before.SectorID || after.SubjectType != before.SubjectType || after.AuthMethod != before.AuthMethod {
		t.Fatalf("sector changed: before %+v after %+v", before, after)
	}
	if after.RedirectURIs[0] != "https://other.example.test/cb" {
		t.Fatalf("update not applied: %v", after.RedirectURIs)
	}
}

// 認可コードは1回限り。2回目の使用で、最初のコードから出したトークンをすべて失効させる（06-FR-06）。
func TestCodeReuseRevokesTokens(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	ctx := context.Background()
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "vote-app", []string{"openid", "profile"})
	code, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login)
	if err != nil {
		t.Fatal(err)
	}
	st := &app.Storage{S: f.Svc}
	if _, err := st.AuthRequestByCode(ctx, code); err != nil {
		t.Fatalf("first use: %v", err)
	}
	access, _, err := f.Svc.IssueAccessToken(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	jti := jwtClaims(t, access)["jti"].(string)
	ui := new(oidc.UserInfo)
	if err := st.SetUserinfoFromToken(ctx, ui, jti, "", ""); err != nil {
		t.Fatalf("token before reuse: %v", err)
	}

	// 2回目
	if _, err := st.AuthRequestByCode(ctx, code); err == nil {
		t.Fatal("code reuse accepted")
	}
	ui = new(oidc.UserInfo)
	if err := st.SetUserinfoFromToken(ctx, ui, jti, "", ""); err == nil {
		t.Fatal("token still valid after code reuse")
	}
	// 再利用の記録が残る
	found := false
	for _, e := range f.Audit.Events {
		if e.Action == "oidc.code.reuse" && e.Result == "denied" {
			found = true
		}
	}
	if !found {
		t.Fatal("no audit record for code reuse")
	}
}

// 認可コードは60秒で切れる（06-FR-06）。
func TestExpiredCodeRefused(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	ctx := context.Background()
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "vote-app", []string{"openid"})
	code, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login)
	if err != nil {
		t.Fatal(err)
	}
	f.Clock.Advance(61 * time.Second)
	if _, err := (&app.Storage{S: f.Svc}).AuthRequestByCode(ctx, code); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired code: %v", err)
	}
}

// 認可要求は10分で切れる。切れたあとの回答は受け付けない。
func TestAuthRequestExpires(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "vote-app", []string{"openid"})
	f.Clock.Advance(11 * time.Minute)
	if _, _, err := f.Svc.IssueCode(context.Background(), row.ID, *f.Session.Login); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("answer after expiry: %v", err)
	}
}

// 認可の検査: PKCE は S256 だけ、redirect_uri は完全一致、response_type は code だけ、登録にないスコープは落とす（06-FR-01・02・04・20）。
func TestCheckAuthorizeRules(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	ctx := context.Background()
	base := func() *oidc.AuthRequest {
		return &oidc.AuthRequest{ClientID: "vote-app", RedirectURI: rpRedirect, ResponseType: oidc.ResponseTypeCode,
			Scopes: []string{"openid", "email", "kosensai:roles"}, CodeChallenge: challenge(verifier), CodeChallengeMethod: oidc.CodeChallengeMethodS256}
	}
	// 通るとき、登録にないスコープは落ちる
	req := base()
	if err := f.Svc.CheckAuthorize(ctx, req); err != nil {
		t.Fatalf("valid: %v", err)
	}
	if strings.Join(req.Scopes, " ") != "openid email" {
		t.Fatalf("scopes = %v", req.Scopes)
	}
	// plain は拒否
	req = base()
	req.CodeChallengeMethod = oidc.CodeChallengeMethodPlain
	if err := f.Svc.CheckAuthorize(ctx, req); err == nil {
		t.Fatal("plain PKCE accepted")
	}
	// PKCE なし
	req = base()
	req.CodeChallenge = ""
	if err := f.Svc.CheckAuthorize(ctx, req); err == nil {
		t.Fatal("request without PKCE accepted")
	}
	// redirect_uri の不一致（部分一致も不可）
	for _, uri := range []string{"https://rp.example.test/cb/evil", "https://rp.example.test/c", "https://evil.test/cb"} {
		req = base()
		req.RedirectURI = uri
		if err := f.Svc.CheckAuthorize(ctx, req); err == nil {
			t.Fatalf("redirect_uri %s accepted", uri)
		}
	}
	// token 型の応答は拒否
	req = base()
	req.ResponseType = oidc.ResponseType("token")
	if err := f.Svc.CheckAuthorize(ctx, req); err == nil {
		t.Fatal("implicit response type accepted")
	}
	// openid のないスコープは拒否
	req = base()
	req.Scopes = []string{"email"}
	if err := f.Svc.CheckAuthorize(ctx, req); err == nil {
		t.Fatal("request without openid accepted")
	}
}

// 署名鍵の状態機械の実行（06-FR-53）: 初回は作られ、90日で次の鍵、7日で切り替え、切り替えから30日で旧い鍵が消える。
func TestSigningKeyRotationOverTime(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	if _, err := f.Svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	k1, err := f.Svc.SigningKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := f.Svc.PublishedKeys(ctx)
	if len(pub) != 1 {
		t.Fatalf("published at start = %d", len(pub))
	}

	f.Clock.Advance(90 * 24 * time.Hour)
	if _, err := f.Svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	pub, _ = f.Svc.PublishedKeys(ctx)
	if len(pub) != 2 {
		t.Fatalf("published during pre-publication = %d, want 2", len(pub))
	}
	if k, _ := f.Svc.SigningKey(ctx); k.ID() != k1.ID() {
		t.Fatal("signing key switched before the 7-day pre-publication")
	}

	f.Clock.Advance(7 * 24 * time.Hour)
	if _, err := f.Svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	k2, _ := f.Svc.SigningKey(ctx)
	if k2.ID() == k1.ID() {
		t.Fatal("signing key not switched after 7 days")
	}
	pub, _ = f.Svc.PublishedKeys(ctx)
	if len(pub) != 2 {
		t.Fatalf("old key must stay published for 30 days: %d", len(pub))
	}

	f.Clock.Advance(30 * 24 * time.Hour)
	if _, err := f.Svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	pub, _ = f.Svc.PublishedKeys(ctx)
	if len(pub) != 1 {
		t.Fatalf("old key still published after 30 days: %d", len(pub))
	}
}

// 緊急の更新は、現役の鍵を即時に外して新しい鍵にする。外した鍵では JWKS に出ない（06-FR-54）。
func TestEmergencyRotationReplacesActiveKey(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	if _, err := f.Svc.RotateKeys(ctx); err != nil {
		t.Fatal(err)
	}
	old, _ := f.Svc.SigningKey(ctx)
	dr, err := f.Svc.RequestEmergencyRotation(ctx, port.Caller{PersonID: f.Admin}, "漏えいの疑い")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Approve(dr.ID, f.Admin2); err != nil {
		t.Fatal(err)
	}
	cur, _ := f.Svc.SigningKey(ctx)
	if cur.ID() == old.ID() {
		t.Fatal("active key not replaced")
	}
	pub, _ := f.Svc.PublishedKeys(ctx)
	for _, k := range pub {
		if k.ID() == old.ID() {
			t.Fatal("the removed key is still published")
		}
	}
}

// 認可要求の回答の状態: 何もない要求の答えは一度だけ（二重の回答は競合）。
func TestAnswerOnlyOnce(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "vote-app", []string{"openid"})
	if _, _, err := f.Svc.IssueCode(context.Background(), row.ID, *f.Session.Login); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.Svc.IssueCode(context.Background(), row.ID, *f.Session.Login); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("second answer: %v", err)
	}
}

// 停止された人には、コードを出さない（06-FR-15 の入口）。
func TestSuspendedPersonGetsNoCode(t *testing.T) {
	f := oidctest.New(t, false)
	f.CreateClient(confidential("vote-app"))
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, "vote-app", []string{"openid"})
	f.Dir.People[f.Member] = port.Person{ID: f.Member, Active: false}
	if _, _, err := f.Svc.IssueCode(context.Background(), row.ID, *f.Session.Login); !errors.Is(err, app.ErrNotAllowed) {
		t.Fatalf("suspended person: %v", err)
	}
}
