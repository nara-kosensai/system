package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	port "github.com/fumikun/hr/libs/go/rp/principal"
)

// 写真の試験（偽の Entra と偽の Graph）。写真の要求はセッションに触れず、保存は今の人だけに行うことを確かめる。

// fakePhotos は写真の保存の代わり（人ごとに一つ）。
type fakePhotos struct {
	mu    sync.Mutex
	saved map[uuid.UUID][]byte
	err   error
	off   map[uuid.UUID]bool // 自分で写真を消した人
	asked map[uuid.UUID]bool // 自動の取り込みの同意を求めた人
}

func (p *fakePhotos) SavePhoto(_ context.Context, person uuid.UUID, img []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	if p.saved == nil {
		p.saved = map[uuid.UUID][]byte{}
	}
	p.saved[person] = append([]byte(nil), img...)
	return nil
}

func (p *fakePhotos) PhotoAuto(_ context.Context, person uuid.UUID) (bool, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.off[person], p.asked[person] || p.saved[person] != nil, nil
}

func (p *fakePhotos) MarkPhotoAsked(_ context.Context, person uuid.UUID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.asked == nil {
		p.asked = map[uuid.UUID]bool{}
	}
	p.asked[person] = true
	return nil
}

func (p *fakePhotos) get(person uuid.UUID) ([]byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	b, ok := p.saved[person]
	return b, ok
}

func (p *fakePhotos) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.saved)
}

var testJPEG = []byte{0xff, 0xd8, 0xff, 0xe0, 'x', 'y', 'z'}

// newPhotoRig は写真の試験の一式。Graph は偽の Entra と同じサーバーで受ける。
func newPhotoRig(t *testing.T) (*entraRig, *fakePhotos) {
	t.Helper()
	r := newEntraRig(t)
	ph := &fakePhotos{}
	r.svc.Photos = ph
	r.svc.Entra.cfg.GraphURL = r.fe.srv.URL
	return r, ph
}

// photoClaims は、Microsoft アカウント（oid）が person に結び付いた ID トークンの値を作る。
func photoClaims(r *entraRig, person uuid.UUID) (oid string, claims map[string]any) {
	oid = uuid.NewString()
	r.logins.people[testEntraTenant+"|"+oid] = person
	claims = r.fe.baseClaims("")
	claims["oid"] = oid
	return oid, claims
}

// sessionUntouched は、セッションも人の結び付けも増えていないことを確かめる。
func sessionUntouched(t *testing.T, r *entraRig, linksBefore int) {
	t.Helper()
	if n := len(r.sess.logins) + len(r.sess.reauthed); n != 0 {
		t.Fatalf("写真の要求はセッションを作らない（作られた数 %d）", n)
	}
	if n := len(r.logins.linkedList()); n != linksBefore {
		t.Fatalf("写真の要求は結び付けを増やさない（%d → %d）", linksBefore, n)
	}
}

func TestEntraOrdinaryLoginScopeIsUnchanged(t *testing.T) {
	r := newEntraRig(t)
	s := r.begin("/x", nil)
	q := mustParseQuery(t, s.authURL)
	if q.Get("scope") != "openid profile email" || strings.Contains(q.Get("scope"), "User.Read") {
		t.Fatalf("ふつうのログインは User.Read を求めない: %q", q.Get("scope"))
	}
	if q.Get("prompt") != "select_account" {
		t.Fatalf("prompt: %q", q.Get("prompt"))
	}
	r.linkPerson(testEntraTenant, "aaaaaaaa-0000-0000-0000-000000000001", "active")
	claims := r.fe.baseClaims("")
	claims["oid"] = "aaaaaaaa-0000-0000-0000-000000000001"
	r.finish(s, claims)
	if f := r.fe.lastForm(); f.Get("scope") != "openid profile email" {
		t.Fatalf("token の要求のスコープ: %q", f.Get("scope"))
	}
}

func TestEntraPhotoAuthorizeURLRequestsUserReadWithoutPrompt(t *testing.T) {
	r, _ := newPhotoRig(t)
	person := uuid.New()
	authURL, _, err := r.svc.BeginPhoto(context.Background(), person, "/settings")
	if err != nil {
		t.Fatal(err)
	}
	q := mustParseQuery(t, authURL)
	if q.Get("scope") != "openid profile email User.Read" {
		t.Fatalf("写真の要求のスコープ: %q", q.Get("scope"))
	}
	if q.Has("prompt") || q.Has("max_age") {
		t.Fatalf("写真の要求は prompt・max_age を付けない: %v", q)
	}
}

func TestEntraBeginPhotoNeedsEntraAndPhotos(t *testing.T) {
	r := newEntraRig(t) // Photos は nil
	if _, _, err := r.svc.BeginPhoto(context.Background(), uuid.New(), "/"); !errors.Is(err, ErrNotForEntra) {
		t.Fatalf("写真の保存がないときは ErrNotForEntra: %v", err)
	}
	r.svc.Photos = &fakePhotos{}
	r.svc.Entra = nil
	if _, _, err := r.svc.BeginPhoto(context.Background(), uuid.New(), "/"); !errors.Is(err, ErrNotForEntra) {
		t.Fatalf("Entra がないときは ErrNotForEntra: %v", err)
	}
}

// photoFlow は写真の要求を始めて、Entra が返した認可コード（ID トークンの値）を受けるところまで。
func photoFlow(t *testing.T, r *entraRig, person uuid.UUID, claims map[string]any) (CallbackResult, entraStart) {
	t.Helper()
	ctx := context.Background()
	authURL, pre, err := r.svc.BeginPhoto(ctx, person, "/settings")
	if err != nil {
		t.Fatal(err)
	}
	s := r.parse(authURL, pre)
	return r.finish(s, claims), s
}

func TestEntraPhotoOKSavesAndRedirectsWithoutSession(t *testing.T) {
	r, ph := newPhotoRig(t)
	person := r.linkPerson(testEntraTenant, "bbbbbbbb-0000-0000-0000-000000000001", "active")
	_, claims := photoClaims(r, person)
	r.fe.setGrant("graph-token-1", "openid profile email User.Read")
	r.fe.setPhoto(0, testJPEG)
	before := len(r.logins.linkedList())

	res, _ := photoFlow(t, r, person, claims)
	if res.Failure != "" || res.SessionToken != "" {
		t.Fatalf("写真の要求は失敗にも、セッションにもしない: %+v", res)
	}
	if res.Next != "/settings?photo=ok" {
		t.Fatalf("戻り先: %q", res.Next)
	}
	if got, ok := ph.get(person); !ok || !bytes.Equal(got, testJPEG) {
		t.Fatal("写真が今の人に保存されていない")
	}
	if auth := r.fe.photoAuth; len(auth) != 1 || auth[0] != "Bearer graph-token-1" {
		t.Fatalf("Graph には Bearer で送る: %v", auth)
	}
	sessionUntouched(t, r, before)
}

func TestEntraPhotoNoneLeavesSavedPhotoAlone(t *testing.T) {
	r, ph := newPhotoRig(t)
	person := r.linkPerson(testEntraTenant, "bbbbbbbb-0000-0000-0000-000000000002", "active")
	_, claims := photoClaims(r, person)
	r.fe.setGrant("graph-token-2", "openid profile email User.Read")
	r.fe.setPhoto(0, nil) // 404
	before := len(r.logins.linkedList())

	res, _ := photoFlow(t, r, person, claims)
	if res.Next != "/settings?photo=none" {
		t.Fatalf("写真がないとき: %q", res.Next)
	}
	if ph.count() != 0 {
		t.Fatal("写真がないときは保存しない")
	}
	sessionUntouched(t, r, before)
}

func TestEntraPhotoMismatchWhenAccountBelongsToAnotherPerson(t *testing.T) {
	r, ph := newPhotoRig(t)
	me := r.linkPerson(testEntraTenant, "cccccccc-0000-0000-0000-000000000001", "active")
	other := uuid.New()
	_, claims := photoClaims(r, other) // Microsoft アカウントは別の人に結び付いている
	r.fe.setGrant("graph-token-3", "openid profile email User.Read")
	r.fe.setPhoto(0, testJPEG)
	before := len(r.logins.linkedList())

	res, _ := photoFlow(t, r, me, claims)
	if res.Next != "/settings?photo=mismatch" {
		t.Fatalf("別の人の Microsoft アカウント: %q", res.Next)
	}
	if ph.count() != 0 || r.fe.photoCallCount() != 0 {
		t.Fatal("別の人のアカウントの写真は取らず、保存もしない")
	}
	sessionUntouched(t, r, before)
}

func TestEntraPhotoNeverLinksByEmail(t *testing.T) {
	r, ph := newPhotoRig(t)
	// 同じメールの人はいるが、Microsoft アカウントはまだ結び付いていない
	me := uuid.New()
	r.logins.byEmail["student@"+testEntraDomain] = me
	r.sess.status = "active"
	oid := uuid.NewString()
	claims := r.fe.baseClaims("")
	claims["oid"] = oid
	r.fe.setGrant("graph-token-4", "openid profile email User.Read")
	r.fe.setPhoto(0, testJPEG)
	before := len(r.logins.linkedList())

	res, _ := photoFlow(t, r, me, claims)
	if res.Next != "/settings?photo=mismatch" {
		t.Fatalf("メールでは結び付けない: %q", res.Next)
	}
	if ph.count() != 0 || len(r.logins.linkedList()) != before {
		t.Fatal("メールの一致で結び付けてはいけない")
	}
}

func TestEntraPhotoGraphFailureIsFailedAndSessionUntouched(t *testing.T) {
	r, ph := newPhotoRig(t)
	person := r.linkPerson(testEntraTenant, "dddddddd-0000-0000-0000-000000000001", "active")
	_, claims := photoClaims(r, person)
	r.fe.setGrant("graph-token-5", "openid profile email User.Read")
	r.fe.setPhoto(500, nil)
	before := len(r.logins.linkedList())

	res, _ := photoFlow(t, r, person, claims)
	if res.Next != "/settings?photo=failed" || res.Failure != "" {
		t.Fatalf("Graph の 500 は failed で戻す: %+v", res)
	}
	if ph.count() != 0 {
		t.Fatal("失敗のときは保存しない")
	}
	sessionUntouched(t, r, before)
}

func TestEntraPhotoTokenExchangeFailureGoesBackToNext(t *testing.T) {
	r, _ := newPhotoRig(t)
	person := r.linkPerson(testEntraTenant, "dddddddd-0000-0000-0000-000000000002", "active")
	r.fe.setTokenStatus(400)
	authURL, pre, err := r.svc.BeginPhoto(context.Background(), person, "/settings")
	if err != nil {
		t.Fatal(err)
	}
	s := r.parse(authURL, pre)
	res, err := r.svc.Callback(context.Background(), s.pre, s.state, "code-1", port.Meta{})
	if err != nil {
		t.Fatalf("写真の交換の失敗はログインの画面へ戻さない（エラーにしない）: %v", err)
	}
	if res.Next != "/settings?photo=failed" {
		t.Fatalf("交換の失敗: %+v", res)
	}
	if strings.Contains(res.Next, testEntraSecret) {
		t.Fatal("secret が戻り先に出ている")
	}
}

func TestEntraPhotoDeniedRedirectsWithDeniedOnlyForPhotoState(t *testing.T) {
	r, _ := newPhotoRig(t)
	person := uuid.New()
	ctx := context.Background()
	authURL, pre, err := r.svc.BeginPhoto(ctx, person, "/settings")
	if err != nil {
		t.Fatal(err)
	}
	s := r.parse(authURL, pre)
	if next, ok, err := r.svc.PhotoDenied(ctx, s.pre, "wrong-state"); err != nil || ok {
		t.Fatalf("state が違えば写真の拒否とは扱わない: %q %v %v", next, ok, err)
	}
	// 上の呼び出しで状態は使われたので、もう一度始める
	authURL, pre, _ = r.svc.BeginPhoto(ctx, person, "/settings")
	s = r.parse(authURL, pre)
	next, ok, err := r.svc.PhotoDenied(ctx, s.pre, s.state)
	if err != nil || !ok || next != "/settings?photo=denied" {
		t.Fatalf("同意の拒否: %q %v %v", next, ok, err)
	}
	// ふつうのログインの状態は、写真の拒否として扱わない
	plain := r.begin("/x", nil)
	if _, ok, _ := r.svc.PhotoDenied(ctx, plain.pre, plain.state); ok {
		t.Fatal("ふつうのログインの拒否は写真ではない")
	}
}

func TestEntraOrdinaryLoginDoesNotFetchPhotoWithoutUserRead(t *testing.T) {
	r, ph := newPhotoRig(t)
	oid := "eeeeeeee-0000-0000-0000-000000000001"
	r.linkPerson(testEntraTenant, oid, "active")
	claims := r.fe.baseClaims("")
	claims["oid"] = oid
	r.fe.setGrant("graph-token-6", "openid profile email")
	r.fe.setPhoto(0, testJPEG)

	s := r.begin("/x", nil)
	res := r.finish(s, claims)
	if res.Failure != "" || res.SessionToken == "" {
		t.Fatalf("ふつうのログインは成功する: %+v", res)
	}
	if r.fe.photoCallCount() != 0 || ph.count() != 0 {
		t.Fatal("User.Read がなければ写真を取りに行かない")
	}
}

func TestEntraOrdinaryLoginRefreshesPhotoWhenUserReadGranted(t *testing.T) {
	r, ph := newPhotoRig(t)
	oid := "eeeeeeee-0000-0000-0000-000000000002"
	person := r.linkPerson(testEntraTenant, oid, "active")
	claims := r.fe.baseClaims("")
	claims["oid"] = oid
	r.fe.setGrant("graph-token-7", "openid profile email User.Read")
	r.fe.setPhoto(0, testJPEG)
	_ = ph.SavePhoto(context.Background(), person, []byte("old"))

	s := r.begin("/x", nil)
	res := r.finish(s, claims)
	if res.Failure != "" || res.SessionToken == "" {
		t.Fatalf("ログインは成功する: %+v", res)
	}
	if got, ok := ph.get(person); !ok || !bytes.Equal(got, testJPEG) {
		t.Fatal("User.Read が付いていれば、ログインのあとに写真を取り直す")
	}
}

func TestEntraLoginSucceedsWhenPhotoRefreshFails(t *testing.T) {
	r, ph := newPhotoRig(t)
	oid := "eeeeeeee-0000-0000-0000-000000000003"
	person := r.linkPerson(testEntraTenant, oid, "active")
	_ = ph.SavePhoto(context.Background(), person, []byte("old"))
	claims := r.fe.baseClaims("")
	claims["oid"] = oid
	r.fe.setGrant("graph-token-8", "openid profile email User.Read")
	r.fe.setPhoto(503, nil)

	s := r.begin("/x", nil)
	res := r.finish(s, claims)
	if res.Failure != "" || res.SessionToken == "" || res.Next != "/x" {
		t.Fatalf("写真が取れなくてもログインは成功する: %+v", res)
	}
	if r.fe.photoCallCount() != 1 {
		t.Fatal("写真を取り直そうとしていない")
	}
	if got, _ := ph.get(person); string(got) != "old" {
		t.Fatal("失敗したら、保存してある写真はそのまま")
	}
}

// 許可が付いていれば、初めてのログインでも、画面を増やさずに写真を取り込む。
func TestEntraLoginImportsPhotoAutomatically(t *testing.T) {
	r, ph := newPhotoRig(t)
	oid := "eeeeeeee-0000-0000-0000-000000000004"
	person := r.linkPerson(testEntraTenant, oid, "active")
	claims := r.fe.baseClaims("")
	claims["oid"] = oid
	r.fe.setGrant("graph-token-10", "openid profile email User.Read")
	r.fe.setPhoto(0, testJPEG)

	res := r.finish(r.begin("/x", nil), claims)
	if res.SessionToken == "" || res.PhotoURL != "" {
		t.Fatalf("その場で取り込み、写真の要求へは進めない: %+v", res)
	}
	if got, _ := ph.get(person); !bytes.Equal(got, testJPEG) {
		t.Fatal("写真が取り込まれていない")
	}
}

// 自分で写真を消した人には、許可の有無にかかわらず取り込まない（同意も求めない）。
func TestEntraLoginDoesNotImportPhotoAfterRemoval(t *testing.T) {
	for _, scope := range []string{"openid profile email User.Read", "openid profile email"} {
		r, ph := newPhotoRig(t)
		oid := "eeeeeeee-0000-0000-0000-000000000005"
		person := r.linkPerson(testEntraTenant, oid, "active")
		ph.off = map[uuid.UUID]bool{person: true}
		claims := r.fe.baseClaims("")
		claims["oid"] = oid
		r.fe.setGrant("graph-token-11", scope)
		r.fe.setPhoto(0, testJPEG)

		res := r.finish(r.begin("/x", nil), claims)
		if res.SessionToken == "" || res.PhotoURL != "" || r.fe.photoCallCount() != 0 || ph.count() != 0 {
			t.Fatalf("%s: 消した人には取り込まない: %+v", scope, res)
		}
	}
}

// 許可がまだなければ、ログインを済ませてから一度だけ写真の要求へ進める。戻りは結果を付けずに next へ。
func TestEntraLoginChainsToPhotoOnce(t *testing.T) {
	setup := func(t *testing.T) (*entraRig, *fakePhotos, uuid.UUID, map[string]any, CallbackResult) {
		r, ph := newPhotoRig(t)
		oid := "eeeeeeee-0000-0000-0000-000000000006"
		person := r.linkPerson(testEntraTenant, oid, "active")
		claims := r.fe.baseClaims("")
		claims["oid"] = oid
		r.fe.setGrant("t", "openid profile email")
		r.fe.setPhoto(0, testJPEG)
		res := r.finish(r.begin("/x?a=1", nil), claims)
		if res.SessionToken == "" || res.PhotoURL == "" || res.PhotoPre == "" {
			t.Fatalf("ログインを済ませて、写真の要求へ進める: %+v", res)
		}
		return r, ph, person, claims, res
	}

	t.Run("許可すると保存して next へ。次のログインではもう進めない", func(t *testing.T) {
		r, ph, person, claims, res := setup(t)
		q := mustParseQuery(t, res.PhotoURL)
		if q.Get("scope") != photoScope || q.Has("prompt") || !strings.Contains(q.Get("login_hint"), "@") {
			t.Fatalf("写真の要求: %v", q)
		}
		claims["nonce"] = ""
		r.fe.setGrant("graph-token-12", photoScope)
		back := r.finish(r.parse(res.PhotoURL, res.PhotoPre), claims)
		if back.Next != "/x?a=1" || back.SessionToken != "" {
			t.Fatalf("戻り先: %+v", back)
		}
		if got, _ := ph.get(person); !bytes.Equal(got, testJPEG) {
			t.Fatal("写真が保存されていない")
		}
		claims["nonce"] = ""
		r.fe.setGrant("t", "openid profile email")
		if again := r.finish(r.begin("/x", nil), claims); again.SessionToken == "" || again.PhotoURL != "" {
			t.Fatalf("二回目: %+v", again)
		}
	})

	t.Run("拒んでも next へ戻り、次のログインでは求めない", func(t *testing.T) {
		r, ph, _, claims, res := setup(t)
		s := r.parse(res.PhotoURL, res.PhotoPre)
		if next, ok, err := r.svc.PhotoDenied(context.Background(), s.pre, s.state); err != nil || !ok || next != "/x?a=1" {
			t.Fatalf("拒否の戻り先: %q %v %v", next, ok, err)
		}
		claims["nonce"] = ""
		if again := r.finish(r.begin("/x", nil), claims); again.SessionToken == "" || again.PhotoURL != "" || ph.count() != 0 {
			t.Fatalf("二回目: %+v", again)
		}
	})
}

func TestWithQueryKeepsExistingQuery(t *testing.T) {
	if got := WithQuery("/settings?tab=a", "photo", "failed"); got != "/settings?photo=failed&tab=a" {
		t.Fatalf("WithQuery: %q", got)
	}
}

func TestEntraPhotoTooLargeIsNotSaved(t *testing.T) {
	r, ph := newPhotoRig(t)
	person := r.linkPerson(testEntraTenant, "ffffffff-0000-0000-0000-000000000001", "active")
	_, claims := photoClaims(r, person)
	r.fe.setGrant("graph-token-9", "openid profile email User.Read")
	r.fe.setPhoto(0, bytes.Repeat([]byte{1}, maxPhotoBody+1))

	res, _ := photoFlow(t, r, person, claims)
	if res.Next != "/settings?photo=failed" {
		t.Fatalf("上限を超えた写真は failed: %q", res.Next)
	}
	if ph.count() != 0 {
		t.Fatal("上限を超えた写真は保存しない（切り詰めない）")
	}
}

func TestHasUserRead(t *testing.T) {
	for in, want := range map[string]bool{
		"User.Read":                             true,
		"openid user.read profile":              true,
		"https://graph.microsoft.com/User.Read": true,
		"openid profile email":                  false,
		"User.ReadWrite":                        false,
		"":                                      false,
	} {
		if got := hasUserRead(in); got != want {
			t.Errorf("hasUserRead(%q) = %v", in, got)
		}
	}
}

// GraphURL の既定は本物の Graph（試験では変えている）。
func TestEntraGraphURLDefault(t *testing.T) {
	e, err := NewEntra(EntraConfig{Authority: "https://login.example", ClientID: "c", ClientSecret: "s",
		TenantID: testEntraTenant, EmailDomains: []string{testEntraDomain}})
	if err != nil {
		t.Fatal(err)
	}
	if e.cfg.GraphURL != "https://graph.microsoft.com" {
		t.Fatalf("既定の Graph: %q", e.cfg.GraphURL)
	}
}
