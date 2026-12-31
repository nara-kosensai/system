package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	dsig "github.com/russellhaering/goxmldsig"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	samlpg "github.com/fumikun/hr/services/accounts/internal/saml/adapter/out/pg"
	"github.com/fumikun/hr/services/accounts/internal/saml/app"
	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

const (
	origin = "https://hr.example.test"
	acsURL = "https://buddycom-dispatch.science-arts.com/samllogin/"
	spID   = "Buddycom"
)

// fakes は port の実装（本番は internal/app の glue）。

type fakeDirectory struct{ inactive map[uuid.UUID]bool }

func (f *fakeDirectory) PersonFacts(_ context.Context, id uuid.UUID) (port.Facts, error) {
	return port.Facts{Active: !f.inactive[id]}, nil
}

type fakeIdentities struct {
	mu           sync.Mutex
	by           map[uuid.UUID][]port.Identity
	unapproved   map[uuid.UUID]bool
	windowClosed bool // 配布期間が閉じている（使える ID は出ない）
}

func (f *fakeIdentities) UsableIdentities(_ context.Context, id uuid.UUID, _ time.Time) ([]port.Identity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.windowClosed {
		return nil, nil
	}
	return append([]port.Identity(nil), f.by[id]...), nil
}

// HasUnapproved は、テストでは unapproved に入れた人だけ真。
func (f *fakeIdentities) HasUnapproved(_ context.Context, id uuid.UUID, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unapproved[id], nil
}

// fakePeriods は配布期間。閉じていると、使える ID（ids）は出ず、Closed になる（本番の buddycom の判定と同じ）。
type fakePeriods struct {
	open bool
	ids  *fakeIdentities
}

func (f *fakePeriods) Closed(_ context.Context, id uuid.UUID, _ time.Time) (bool, error) {
	return !f.open && f.ids != nil && len(f.ids.by[id]) > 0, nil
}

type fakeSessions struct{ at time.Time }

func (f fakeSessions) SessionAuthTime(context.Context, uuid.UUID) (time.Time, error) {
	return f.at, nil
}

type fakeTenant struct{}

func (fakeTenant) TenantDomain(context.Context) (string, error) { return "nara-kosensai.com", nil }

// fakeDual は二者承認の申請の口（本番は identity の二者承認）。申請を覚えて、承認で ApplyDual に渡す。
type fakeDual struct {
	mu   sync.Mutex
	reqs map[uuid.UUID]app.DualAction
}

func (d *fakeDual) Request(_ context.Context, c port.Caller, action string, data []byte) (port.DualRequest, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := uuid.New()
	d.reqs[id] = app.DualAction{ID: id, Action: action, Data: data, RequestedBy: c.PersonID}
	return port.DualRequest{ID: id, Action: action, Status: "pending", RequestedBy: c.PersonID, RequestedAt: time.Now()}, nil
}

type fakeLogins struct {
	mu   sync.Mutex
	rows []port.LoginRecord
}

func (f *fakeLogins) RecordLogin(_ context.Context, in port.LoginRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = append(f.rows, in)
	return nil
}

func (f *fakeLogins) results() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.rows {
		out = append(out, r.Result+":"+r.Reason)
	}
	return out
}

// fx は1つのテスト用の環境。
type fx struct {
	t         *testing.T
	origin    string // IdP の公開の origin（entityID と SSO の URL の元）
	ctx       context.Context
	svc       *app.Service
	dir       *fakeDirectory
	ids       *fakeIdentities
	periods   *fakePeriods
	logins    *fakeLogins
	person    uuid.UUID
	other     uuid.UUID
	admin     port.Caller
	approver  port.Caller
	dual      *fakeDual
	spKey     *rsa.PrivateKey
	spCert    *x509.Certificate
	spCertPEM string
	sp        *saml.ServiceProvider
	spRecord  app.SP
	personal  uuid.UUID
	shared    uuid.UUID
}

const personalID = "11401"
const sharedID = "kosensai1"

func newFx(t *testing.T) *fx { return newFxAt(t, origin) }

// newFxAt は IdP の公開の origin を指定して組む（ID_PUBLIC_ORIGIN と AUTH_URL の違いを再現する）。
func newFxAt(t *testing.T, idOrigin string) *fx {
	t.Helper()
	pool := testdb.NewWith(t, migrations.FS)
	r := tx.NewRunner(pool)
	ctx := context.Background()
	f := &fx{t: t, origin: idOrigin, ctx: ctx, dir: &fakeDirectory{inactive: map[uuid.UUID]bool{}}, ids: &fakeIdentities{by: map[uuid.UUID][]port.Identity{}, unapproved: map[uuid.UUID]bool{}},
		periods: &fakePeriods{open: true}, logins: &fakeLogins{}}
	f.periods.ids = f.ids
	f.person = insertPerson(t, pool, "student@example.test", "山田 太郎")
	f.other = insertPerson(t, pool, "other@example.test", "佐藤 花子")
	adminID := insertPerson(t, pool, "admin@example.test", "管理者")
	f.admin = port.Caller{PersonID: adminID, SessionID: uuid.New(), AAL: "aal2", AMR: []string{"hwk"}, RequestID: "test"}
	// 承認するのは別の管理者（08-FR-42）
	f.approver = port.Caller{PersonID: insertPerson(t, pool, "approver@example.test", "承認者"), SessionID: uuid.New(), AAL: "aal2", RequestID: "test"}
	f.dual = &fakeDual{reqs: map[uuid.UUID]app.DualAction{}}
	f.personal, f.shared = uuid.New(), uuid.New()
	f.ids.by[f.person] = []port.Identity{
		{ID: f.personal, LoginID: personalID, Kind: "personal", DisplayName: "山田 太郎"},
		{ID: f.shared, LoginID: sharedID, Kind: "shared", DisplayName: "共用機1", Department: "情報部"},
	}

	kr, err := crypto.ParseKeyring(map[string]string{"saml": "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))})
	if err != nil {
		t.Fatal(err)
	}
	c := clock.NewFake(time.Now())
	f.svc = &app.Service{
		Store: samlpg.NewStore(r), Runner: r, Audit: auditpg.NewRecorder(r, c, idgen.V7{}), Env: kr,
		Directory: f.dir, Identities: f.ids, Periods: f.periods, Sessions: fakeSessions{at: time.Now().Add(-time.Minute)},
		Tenant: fakeTenant{}, Logins: f.logins, Origin: idOrigin, IDs: idgen.V7{}, Dual: f.dual,
	}
	f.spKey, f.spCert, f.spCertPEM = newSPCert(t)
	dr, err := f.svc.RequestCreateSP(ctx, f.admin, app.SPInput{
		Name: "Buddycom", EntityID: spID, ACSURL: acsURL, NameIDFormat: domain.NameIDEmailFormat,
		SignResponse: true, SignAssertion: true, SPCertPEM: f.spCertPEM,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.approve(t, dr)
	sp, err := f.svc.Store.SPByEntityID(ctx, spID)
	if err != nil || sp == nil {
		t.Fatalf("SP after approval: %v", err)
	}
	f.spRecord = *sp
	md, err := f.svc.Metadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	idpMD := parseMetadata(t, md)
	acs, _ := url.Parse(acsURL)
	f.sp = &saml.ServiceProvider{
		EntityID: spID, Key: f.spKey, Certificate: f.spCert, AcsURL: *acs,
		MetadataURL: url.URL{Scheme: "https", Host: "buddycom-dispatch.science-arts.com", Path: "/metadata"},
		IDPMetadata: idpMD,
	}
	return f
}

// newSPCert は SP（テスト用の Buddycom）の鍵と自己署名の証明書を作る。
func newSPCert(t *testing.T) (*rsa.PrivateKey, *x509.Certificate, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(42), Subject: pkix.Name{CommonName: "test SP"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return key, cert, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func insertPerson(t *testing.T, pool *pgxpool.Pool, email, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO account (id, email, display_name, status)
VALUES ($1, $2, $3, 'active')`, id, email, name); err != nil {
		t.Fatal(err)
	}
	return id
}

// approve は申請を、別の管理者として承認する（identity の二者承認が行う操作を、テストでは直接呼ぶ）。
func (f *fx) approve(t *testing.T, dr port.DualRequest) {
	t.Helper()
	f.dual.mu.Lock()
	d, ok := f.dual.reqs[dr.ID]
	f.dual.mu.Unlock()
	if !ok {
		t.Fatalf("no request %s", dr.ID)
	}
	if err := f.svc.ApplyDual(f.ctx, f.approver, d); err != nil {
		t.Fatal(err)
	}
}

func (f *fx) caller(aal string) port.Caller {
	return port.Caller{PersonID: f.person, SessionID: uuid.New(), AAL: aal, AMR: []string{"hwk"}, RequestID: "test"}
}

// authnRequest は SP のテスト用の AuthnRequest（POST 用の XML）を作る。
func (f *fx) authnRequest(t *testing.T) *saml.AuthnRequest {
	t.Helper()
	ar, err := f.sp.MakeAuthenticationRequest(f.origin+"/saml/sso", saml.HTTPPostBinding, saml.HTTPPostBinding)
	if err != nil {
		t.Fatal(err)
	}
	return ar
}

func (f *fx) postRequest(t *testing.T, xmlBytes []byte, relay string) *http.Request {
	t.Helper()
	form := url.Values{"SAMLRequest": {base64.StdEncoding.EncodeToString(xmlBytes)}, "RelayState": {relay}}
	r := httptest.NewRequest(http.MethodPost, f.origin+"/saml/sso", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := xml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// finish は応答を SP（crewjam）で検証する（署名・宛先・受取人・対象・InResponseTo）。
func (f *fx) finish(t *testing.T, resp app.Response, requestID string) *saml.Assertion {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(resp.SAMLResponse)
	if err != nil {
		t.Fatal(err)
	}
	acs, _ := url.Parse(acsURL)
	a, err := f.sp.ParseXMLResponse(b, []string{requestID}, *acs)
	if err != nil {
		t.Fatalf("SP rejected the response: %v", err)
	}
	return a
}

// ---- 正しい流れ ----

func TestRoundTripPOSTAndSignedRedirect(t *testing.T) {
	runRoundTrip(t, newFx(t))
}

// TestRoundTripSplitOrigin は、IdP の origin（accounts.）を分けても、メタデータと往復が同じに通ることを確かめる。
func TestRoundTripSplitOrigin(t *testing.T) {
	const idOrigin = "https://accounts.example.test"
	f := newFxAt(t, idOrigin)
	md, err := f.svc.Metadata(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	ed := parseMetadata(t, md)
	if ed.EntityID != idOrigin+"/saml/metadata" {
		t.Fatalf("entityID = %q, want the IdP origin", ed.EntityID)
	}
	for _, sso := range ed.IDPSSODescriptors[0].SingleSignOnServices {
		if sso.Location != idOrigin+"/saml/sso" {
			t.Fatalf("SSO location = %q, want the IdP origin", sso.Location)
		}
	}
	runRoundTrip(t, f)
}

// runRoundTrip は、AuthnRequest の受付から応答の検証までの往復を確かめる。
func runRoundTrip(t *testing.T, f *fx) {
	t.Helper()
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), "relay-1"))
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	view, err := f.svc.Pending(f.ctx, f.caller("aal1"), pid)
	if err != nil || view.Reason != "" {
		t.Fatalf("Pending: %+v %v", view, err)
	}
	if view.SPName != "Buddycom" || len(view.Identities) != 2 {
		t.Fatalf("view: %+v", view)
	}
	// 共用の ID は aal1 では step-up が要る（08-FR-24）
	for _, id := range view.Identities {
		if id.Kind == "shared" && !id.NeedsStepUp {
			t.Fatal("shared identity should need step-up at aal1")
		}
		if id.Kind == "personal" && (id.NeedsStepUp || id.Address != "11401@nara-kosensai.com") {
			t.Fatalf("personal identity: %+v", id)
		}
	}
	resp, err := f.svc.Respond(f.ctx, f.caller("aal1"), pid, f.personal)
	if err != nil {
		t.Fatalf("Respond: %v", err)
	}
	if resp.ACSURL != acsURL || resp.RelayState != "relay-1" {
		t.Fatalf("response envelope: %+v", resp)
	}
	a := f.finish(t, resp, ar.ID)
	if a.Subject == nil || a.Subject.NameID == nil || a.Subject.NameID.Value != "11401@nara-kosensai.com" {
		t.Fatalf("NameID: %+v", a.Subject)
	}
	if got := a.Conditions.AudienceRestrictions[0].Audience.Value; got != spID {
		t.Fatalf("audience = %q", got)
	}
	if got := a.AuthnStatements[0].AuthnContext.AuthnContextClassRef.Value; got != domain.ACHardwareKey {
		t.Fatalf("AuthnContextClassRef = %q", got)
	}
	if !strings.Contains(string(mustDecode(t, resp.SAMLResponse)), `displayName`) {
		t.Fatal("displayName attribute is missing")
	}
	if got := f.logins.results(); len(got) != 1 || got[0] != "issued:" {
		t.Fatalf("login log = %v", got)
	}
	// 同じ要求には二度応答しない（08-FR-09）
	if _, err := f.svc.Respond(f.ctx, f.caller("aal1"), pid, f.personal); !errors.Is(err, app.ErrAlreadyAnswered) {
		t.Fatalf("second respond: %v", err)
	}

	// 署名つきの HTTP-Redirect（クエリの署名は SP の証明書で検証される）
	f.sp.SignatureMethod = dsig.RSASHA256SignatureMethod
	u, err := f.sp.MakeRedirectAuthenticationRequest("relay-2")
	if err != nil {
		t.Fatal(err)
	}
	pid2, err := f.svc.Accept(f.ctx, httptest.NewRequest(http.MethodGet, u.String(), nil))
	if err != nil {
		t.Fatalf("signed redirect Accept: %v", err)
	}
	if _, err := f.svc.Pending(f.ctx, f.caller("aal1"), pid2); err != nil {
		t.Fatal(err)
	}
}

func mustDecode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSharedIdentityNeedsAAL2(t *testing.T) {
	f := newFx(t)
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Respond(f.ctx, f.caller("aal1"), pid, f.shared); !errors.Is(err, app.ErrStepUpRequired) {
		t.Fatalf("aal1 on shared: %v", err)
	}
	// step-up の失敗では応答は使われない
	resp, err := f.svc.Respond(f.ctx, f.caller("aal2"), pid, f.shared)
	if err != nil {
		t.Fatalf("aal2 on shared: %v", err)
	}
	f.finish(t, resp, ar.ID)
}

func TestSignResponseFlagHonoured(t *testing.T) {
	f := newFx(t)
	dr, err := f.svc.RequestUpdateSP(f.ctx, f.admin, f.spRecord.ID, app.SPInput{Name: "Buddycom", EntityID: spID, ACSURL: acsURL,
		NameIDFormat: domain.NameIDEmailFormat, SignResponse: false, SignAssertion: true, SPCertPEM: f.spCertPEM})
	if err != nil {
		t.Fatal(err)
	}
	f.approve(t, dr)
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := f.svc.Respond(f.ctx, f.caller("aal1"), pid, f.personal)
	if err != nil {
		t.Fatal(err)
	}
	// 署名は一つ（アサーションだけ）
	if n := strings.Count(string(mustDecode(t, resp.SAMLResponse)), "SignatureValue>") / 2; n != 1 {
		t.Fatalf("signatures = %d, want 1 (assertion only)", n)
	}
	f.finish(t, resp, ar.ID)
}

func TestMetadataDescribesTheIdP(t *testing.T) {
	f := newFx(t)
	md, err := f.svc.Metadata(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	ed := parseMetadata(t, md)
	if ed.EntityID != origin+"/saml/metadata" {
		t.Fatalf("entityID = %q", ed.EntityID)
	}
	idp := ed.IDPSSODescriptors[0]
	if idp.WantAuthnRequestsSigned == nil || *idp.WantAuthnRequestsSigned {
		t.Fatal("WantAuthnRequestsSigned must be false")
	}
	if len(idp.SingleSignOnServices) != 2 || idp.NameIDFormats[0] != saml.NameIDFormat(domain.NameIDEmailFormat) {
		t.Fatalf("SSO services / NameIDFormat: %+v %+v", idp.SingleSignOnServices, idp.NameIDFormats)
	}
	if len(idp.KeyDescriptors) != 1 || idp.KeyDescriptors[0].Use != "signing" {
		t.Fatalf("key descriptors: %+v", idp.KeyDescriptors)
	}
}

// ---- 拒否される流れ（08-FR-04〜06・21） ----

func TestRejectsBadRequests(t *testing.T) {
	cases := map[string]func(t *testing.T, f *fx) *http.Request{
		"unknown issuer": func(t *testing.T, f *fx) *http.Request {
			ar := f.authnRequest(t)
			ar.Issuer.Value = "Unknown"
			return f.postRequest(t, marshal(t, ar), "")
		},
		"ACS mismatch": func(t *testing.T, f *fx) *http.Request {
			ar := f.authnRequest(t)
			ar.AssertionConsumerServiceURL = acsURL + "x"
			return f.postRequest(t, marshal(t, ar), "")
		},
		"stale IssueInstant": func(t *testing.T, f *fx) *http.Request {
			ar := f.authnRequest(t)
			ar.IssueInstant = time.Now().Add(-10 * time.Minute)
			return f.postRequest(t, marshal(t, ar), "")
		},
		"DOCTYPE": func(t *testing.T, f *fx) *http.Request {
			ar := f.authnRequest(t)
			body := "<!DOCTYPE AuthnRequest [<!ENTITY x \"y\">]>" + string(marshal(t, ar))
			return f.postRequest(t, []byte(body), "")
		},
		"RelayState too long": func(t *testing.T, f *fx) *http.Request {
			ar := f.authnRequest(t)
			return f.postRequest(t, marshal(t, ar), strings.Repeat("r", 600))
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFx(t)
			_, err := f.svc.Accept(f.ctx, mk(t, f))
			if !errors.Is(err, app.ErrBadRequest) {
				t.Fatalf("Accept: %v, want bad request", err)
			}
		})
	}
}

func TestRejectsReplayedRequestID(t *testing.T) {
	f := newFx(t)
	ar := f.authnRequest(t)
	body := marshal(t, ar)
	if _, err := f.svc.Accept(f.ctx, f.postRequest(t, body, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Accept(f.ctx, f.postRequest(t, body, "")); !errors.Is(err, app.ErrBadRequest) {
		t.Fatalf("replay: %v", err)
	}
}

func TestDisabledSPIsRefused(t *testing.T) {
	f := newFx(t)
	in := app.SPInput{Name: "Buddycom", EntityID: spID, ACSURL: acsURL, NameIDFormat: domain.NameIDEmailFormat,
		SignResponse: true, SignAssertion: true, SPCertPEM: f.spCertPEM, Disabled: true}
	dr, err := f.svc.RequestUpdateSP(f.ctx, f.admin, f.spRecord.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	f.approve(t, dr)
	if _, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, f.authnRequest(t)), "")); !errors.Is(err, app.ErrBadRequest) {
		t.Fatalf("disabled SP: %v", err)
	}
}

// 割り当てはあるが KOS が許可していない人には、理由 not-approved を出し、応答は返さない（08-FR-26）。
func TestUnapprovedGivesNotApprovedReason(t *testing.T) {
	f := newFx(t)
	f.ids.by[f.other] = nil
	f.ids.unapproved[f.other] = true
	f.person = f.other
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.svc.Pending(f.ctx, f.caller("aal1"), pid)
	if err != nil || view.Reason != domain.ReasonNotApproved || len(view.Identities) != 0 {
		t.Fatalf("view = %+v, %v", view, err)
	}
	_, err = f.svc.Respond(f.ctx, f.caller("aal1"), pid, f.personal)
	var denied *app.DeniedError
	if !errors.As(err, &denied) || denied.Reason != domain.ReasonNotApproved {
		t.Fatalf("respond: %v", err)
	}
	if got := f.logins.results(); len(got) == 0 || got[len(got)-1] != "denied:not-approved" {
		t.Fatalf("login log = %v", got)
	}
}

func TestNoIdentityGivesReasonAndNoResponse(t *testing.T) {
	f := newFx(t)
	// 最初に開いた本人に結び付き、ほかの人には存在しない
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, f.authnRequest(t)), ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Pending(f.ctx, f.caller("aal1"), pid); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Pending(f.ctx, port.Caller{PersonID: f.other, SessionID: uuid.New(), AAL: "aal1", RequestID: "t"}, pid); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("other person sees the request: %v", err)
	}
	// 割り当てのない人には理由を出す
	f.ids.by[f.other] = nil
	f.person = f.other
	pid2, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, f.authnRequest(t)), ""))
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.svc.Pending(f.ctx, f.caller("aal1"), pid2)
	if err != nil || view.Reason != domain.ReasonNoIdentity || len(view.Identities) != 0 {
		t.Fatalf("view = %+v, %v", view, err)
	}
	_, err = f.svc.Respond(f.ctx, f.caller("aal1"), pid2, f.personal)
	var denied *app.DeniedError
	if !errors.As(err, &denied) || denied.Reason != domain.ReasonNoIdentity {
		t.Fatalf("respond: %v", err)
	}
	if got := f.logins.results(); len(got) == 0 || got[len(got)-1] != "denied:no-identity" {
		t.Fatalf("login log = %v", got)
	}
}

func TestPeriodClosedAndDisabledAccountAreDenied(t *testing.T) {
	f := newFx(t)
	f.periods.open, f.ids.windowClosed = false, true
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, f.authnRequest(t)), ""))
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.svc.Pending(f.ctx, f.caller("aal1"), pid)
	if err != nil || view.Reason != domain.ReasonPeriodClosed {
		t.Fatalf("period closed: %+v %v", view, err)
	}
	f.periods.open, f.ids.windowClosed = true, false
	f.dir.inactive[f.person] = true
	view, err = f.svc.Pending(f.ctx, f.caller("aal1"), pid)
	if err != nil || view.Reason != domain.ReasonAccountDisabled {
		t.Fatalf("after disable: %+v %v", view, err)
	}
	if _, err := f.svc.Respond(f.ctx, f.caller("aal1"), pid, f.personal); err == nil {
		t.Fatal("respond after denial should fail")
	}
}

func TestMissingKeyEnvelopeGives503(t *testing.T) {
	f := newFx(t)
	f.svc.Env = nil
	if _, err := f.svc.Metadata(f.ctx); !errors.Is(err, app.ErrUnavailable) {
		t.Fatalf("metadata: %v", err)
	}
	if _, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, f.authnRequest(t)), "")); !errors.Is(err, app.ErrUnavailable) {
		t.Fatalf("accept: %v", err)
	}
}

func TestSPValidation(t *testing.T) {
	f := newFx(t)
	bad := []app.SPInput{
		{Name: "", EntityID: "x", ACSURL: acsURL, NameIDFormat: domain.NameIDEmailFormat},
		{Name: "x", EntityID: "x", ACSURL: "http://insecure.example/acs", NameIDFormat: domain.NameIDEmailFormat},
		{Name: "x", EntityID: "x", ACSURL: acsURL, NameIDFormat: "urn:other"},
		{Name: "x", EntityID: "x", ACSURL: acsURL, NameIDFormat: domain.NameIDEmailFormat, SPCertPEM: "not a cert"},
	}
	for _, in := range bad {
		if _, err := f.svc.RequestCreateSP(f.ctx, f.admin, in); !errors.Is(err, domain.ErrInvalidSP) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	dup := app.SPInput{Name: "dup", EntityID: spID, ACSURL: acsURL, NameIDFormat: domain.NameIDEmailFormat}
	if _, err := f.svc.RequestCreateSP(f.ctx, f.admin, dup); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("duplicate entityID: %v", err)
	}
}

// parseMetadata は IdP のメタデータを読む（crewjam の EntityDescriptor の型で）。
func parseMetadata(t *testing.T, b []byte) *saml.EntityDescriptor {
	t.Helper()
	var ed saml.EntityDescriptor
	if err := xml.Unmarshal(b, &ed); err != nil {
		t.Fatal(err)
	}
	return &ed
}

// TestSPRejectsTamperedResponse は、応答の NameID を書き換えたものを SP（crewjam）が拒むことを確かめる（署名の検証）。
func TestSPRejectsTamperedResponse(t *testing.T) {
	f := newFx(t)
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := f.svc.Respond(f.ctx, f.caller("aal1"), pid, f.personal)
	if err != nil {
		t.Fatal(err)
	}
	s := string(mustDecode(t, resp.SAMLResponse))
	if !strings.Contains(s, "11401@nara-kosensai.com") {
		t.Fatal("NameID not found in the response")
	}
	tampered := strings.Replace(s, "11401@nara-kosensai.com", "11402@nara-kosensai.com", 1)
	acs, _ := url.Parse(acsURL)
	if _, err := f.sp.ParseXMLResponse([]byte(tampered), []string{ar.ID}, *acs); err == nil {
		t.Fatal("SP accepted a tampered response")
	}
}

// TestRejectsRequestSignedWithAnotherKey は、登録の証明書と違う鍵で署名した AuthnRequest を拒むことを確かめる（08-FR-05）。
func TestRejectsRequestSignedWithAnotherKey(t *testing.T) {
	f := newFx(t)
	otherKey, _, _ := newSPCert(t)
	f.sp.Key = otherKey
	f.sp.SignatureMethod = dsig.RSASHA256SignatureMethod
	u, err := f.sp.MakeRedirectAuthenticationRequest("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Accept(f.ctx, httptest.NewRequest(http.MethodGet, u.String(), nil)); !errors.Is(err, app.ErrBadRequest) {
		t.Fatalf("request signed with another key: %v", err)
	}
}

// ---- 2つ目の確認は任意（決定 2026-12-22）。個人の ID は一つ目の要素だけで応答が返る。共用の ID は aal2 が要る（08-FR-24）----

// adminFx は管理者に、個人の ID と共用の ID を1つずつ割り当てた環境。
func adminFx(t *testing.T) (*fx, port.Caller, uuid.UUID, uuid.UUID) {
	t.Helper()
	f := newFx(t)
	adminPersonal, adminShared := uuid.New(), uuid.New()
	f.ids.by[f.admin.PersonID] = []port.Identity{
		{ID: adminPersonal, LoginID: "99001", Kind: "personal", DisplayName: "管理者"},
		{ID: adminShared, LoginID: "99002", Kind: "shared", DisplayName: "管理者の共用機", Department: "情報部"},
	}
	return f, f.admin, adminPersonal, adminShared
}

// adminCaller は管理者の要求の人（2つ目の確認を登録していない人の一つ目の要素だけの状態）。
func adminCaller(f *fx, aal string) port.Caller {
	return port.Caller{PersonID: f.admin.PersonID, SessionID: uuid.New(), AAL: aal, AMR: []string{"hwk"}, RequestID: "test"}
}

// TestAdminWithoutSecondFactorGetsPersonalAssertion は、管理者が2つ目の確認を登録していなくても（aal1）、
// 個人の ID の応答は返り、方針の案内は出ないことを確かめる。
func TestAdminWithoutSecondFactorGetsPersonalAssertion(t *testing.T) {
	f, _, personal, _ := adminFx(t)
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	c := adminCaller(f, "aal1")
	view, err := f.svc.Pending(f.ctx, c, pid)
	if err != nil || view.Reason != "" || len(view.Identities) != 2 {
		t.Fatalf("admin aal1: %+v %v, want the identities and no reason", view, err)
	}
	resp, err := f.svc.Respond(f.ctx, c, pid, personal)
	if err != nil {
		t.Fatalf("admin aal1 on personal: %v", err)
	}
	f.finish(t, resp, ar.ID)
}

// TestAdminAAL1NeedsAAL2ForSharedIdentity は、管理者でも共用の ID は aal2 がないと応答が返らず、aal2 なら返ることを確かめる。
func TestAdminAAL1NeedsAAL2ForSharedIdentity(t *testing.T) {
	f, _, _, shared := adminFx(t)
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Respond(f.ctx, adminCaller(f, "aal1"), pid, shared); !errors.Is(err, app.ErrStepUpRequired) {
		t.Fatalf("admin aal1 on shared: %v, want ErrStepUpRequired", err)
	}
	resp, err := f.svc.Respond(f.ctx, adminCaller(f, "aal2"), pid, shared)
	if err != nil {
		t.Fatalf("admin aal2 on shared: %v", err)
	}
	f.finish(t, resp, ar.ID)
}

// TestMemberAAL1PersonalButNotShared は、一般の人は aal1 のまま個人の ID の応答が返り、共用は aal2 が要ることを確かめる。
func TestMemberAAL1PersonalButNotShared(t *testing.T) {
	f := newFx(t)
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(f.ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	c := f.caller("aal1")
	view, err := f.svc.Pending(f.ctx, c, pid)
	if err != nil || view.Reason != "" || len(view.Identities) != 2 {
		t.Fatalf("member aal1: %+v %v, want both identities", view, err)
	}
	if _, err := f.svc.Respond(f.ctx, c, pid, f.shared); !errors.Is(err, app.ErrStepUpRequired) {
		t.Fatalf("member aal1 on shared: %v, want ErrStepUpRequired", err)
	}
	resp, err := f.svc.Respond(f.ctx, c, pid, f.personal)
	if err != nil {
		t.Fatalf("member aal1 on personal: %v", err)
	}
	f.finish(t, resp, ar.ID)
}
