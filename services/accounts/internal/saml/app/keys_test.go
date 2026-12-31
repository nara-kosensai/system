package app_test

import (
	"context"
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/saml/app"
	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// certsIn は、メタデータの中の署名用の証明書の数（base64 の DER）。
func certsIn(t *testing.T, md []byte) []string {
	t.Helper()
	ed := parseMetadata(t, md)
	var out []string
	for _, kd := range ed.IDPSSODescriptors[0].KeyDescriptors {
		for _, c := range kd.KeyInfo.X509Data.X509Certificates {
			out = append(out, c.Data)
		}
	}
	return out
}

// 鍵の更新（08-FR-42）: 準備 → 両方のメタデータ → 二者承認で切り替え → 新しい鍵で署名する。
func TestKeyRotationStateMachine(t *testing.T) {
	f := newFx(t)
	ctx := f.ctx

	keys, err := f.svc.ListKeys(ctx)
	if err != nil || len(keys) != 1 || keys[0].State != domain.KeyActive || !keys[0].Valid {
		t.Fatalf("keys after setup: %+v %v", keys, err)
	}
	// 準備していないのに切り替えは申請できない
	if _, err := f.svc.RequestActivateKey(ctx, f.admin); !errors.Is(err, app.ErrNoNextKey) {
		t.Fatalf("activate without prepared key: %v", err)
	}
	if err := f.svc.RetireNextKey(ctx, f.admin); !errors.Is(err, app.ErrNoNextKey) {
		t.Fatalf("retire without prepared key: %v", err)
	}
	// 準備中の鍵 next の証明書
	next, err := f.svc.PrepareKey(ctx, f.admin)
	if err != nil || next.State != domain.KeyNext {
		t.Fatalf("prepare: %+v %v", next, err)
	}
	if _, err := f.svc.PrepareKey(ctx, f.admin); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("second prepared key: %v", err)
	}

	// メタデータ: both は現役と準備中の2つ。next は準備中の1つだけ
	active, err := f.svc.Store.ActiveKey(ctx)
	if err != nil || active == nil {
		t.Fatal(err)
	}
	both, err := f.svc.AdminMetadata(ctx, "both")
	if err != nil {
		t.Fatal(err)
	}
	if got := certsIn(t, both); len(got) != 2 {
		t.Fatalf("both variant has %d certs, want 2", len(got))
	}
	onlyNext, err := f.svc.AdminMetadata(ctx, app.MetadataNext)
	if err != nil {
		t.Fatal(err)
	}
	if got := certsIn(t, onlyNext); len(got) != 1 || got[0] != certB64(t, next.CertPEM) {
		t.Fatalf("next variant: %v", got)
	}
	if _, err := f.svc.AdminMetadata(ctx, "other"); !errors.Is(err, app.ErrBadVariant) {
		t.Fatalf("unknown variant: %v", err)
	}

	// 切り替えは二者承認。申請の時点の準備中の鍵を覚える
	dr, err := f.svc.RequestActivateKey(ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	// 承認の内容が違う鍵 id なら切り替えない
	f.dual.mu.Lock()
	bad := f.dual.reqs[dr.ID]
	f.dual.mu.Unlock()
	bad.Data = []byte(`{"keyId":"` + uuid.New().String() + `"}`)
	if err := f.svc.ApplyDual(ctx, f.approver, bad); !errors.Is(err, app.ErrNoNextKey) {
		t.Fatalf("activate with a different key: %v", err)
	}
	f.approve(t, dr)

	keys, err = f.svc.ListKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	states := map[uuid.UUID]string{}
	for _, k := range keys {
		states[k.ID] = k.State
	}
	if states[active.ID] != domain.KeyRetired || states[next.ID] != domain.KeyActive {
		t.Fatalf("states after activation: %v", states)
	}
	if _, err := f.svc.AdminMetadata(ctx, app.MetadataNext); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("next variant after activation: %v", err)
	}
	md, err := f.svc.Metadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := certsIn(t, md); len(got) != 1 || got[0] != certB64(t, next.CertPEM) {
		t.Fatalf("metadata after activation: %v", got)
	}

	// 切り替えの後の応答は新しい鍵で署名される（SP は新しいメタデータで検証する）
	f.sp.IDPMetadata = parseMetadata(t, md)
	ar := f.authnRequest(t)
	pid, err := f.svc.Accept(ctx, f.postRequest(t, marshal(t, ar), ""))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := f.svc.Respond(ctx, f.caller("aal1"), pid, f.personal)
	if err != nil {
		t.Fatal(err)
	}
	f.finish(t, resp, ar.ID)

	// 切り替えの後に、準備中の鍵を捨てても何も起きない（もうない）
	if err := f.svc.RetireNextKey(ctx, f.admin); !errors.Is(err, app.ErrNoNextKey) {
		t.Fatalf("retire after activation: %v", err)
	}
}

// 準備中の鍵は、捨てられる（08-FR-42）。捨てたあとは next の証明書が出ない。
func TestRetireNextKeyDiscardsPreparedKey(t *testing.T) {
	f := newFx(t)
	if _, err := f.svc.PrepareKey(f.ctx, f.admin); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RetireNextKey(f.ctx, f.admin); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AdminMetadata(f.ctx, app.MetadataNext); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("next variant after retire: %v", err)
	}
	md, err := f.svc.AdminMetadata(f.ctx, app.MetadataBoth)
	if err != nil {
		t.Fatal(err)
	}
	if got := certsIn(t, md); len(got) != 1 {
		t.Fatalf("both after retire has %d certs", len(got))
	}
	// 捨てたあとは、また準備できる
	if _, err := f.svc.PrepareKey(f.ctx, f.admin); err != nil {
		t.Fatalf("prepare again: %v", err)
	}
}

// 二者承認の操作は、知らない種類を受け付けない。
func TestApplyDualRejectsUnknownAction(t *testing.T) {
	f := newFx(t)
	err := f.svc.ApplyDual(f.ctx, f.approver, app.DualAction{ID: uuid.New(), Action: "x.y", RequestedBy: f.admin.PersonID})
	if !errors.Is(err, app.ErrBadRequest) {
		t.Fatalf("unknown action: %v", err)
	}
}

// 証明書の期限の通知（08-FR-41）: 30日前と7日前に、鍵ごと・日数ごとに一度ずつ、管理者全員へ送る。
func TestExpiryNoticesFireOncePerThreshold(t *testing.T) {
	f := newFx(t)
	ctx := f.ctx
	admins := &fakeAdmins{ids: []uuid.UUID{uuid.New(), uuid.New()}}
	notify := &fakeNotify{}
	f.svc.Admins, f.svc.Notify = admins, notify
	active, err := f.svc.Store.ActiveKey(ctx)
	if err != nil || active == nil {
		t.Fatal(err)
	}
	at := func(d time.Duration) { f.svc.Now = func() time.Time { return active.NotAfter.Add(d) } }

	// 期限の40日前: まだ通知しない
	at(-40 * 24 * time.Hour)
	if n, err := f.svc.NotifyExpiry(ctx); err != nil || n != 0 {
		t.Fatalf("40 days before: %d %v", n, err)
	}
	// 29日前: 30日の通知が、管理者の数だけ
	at(-29 * 24 * time.Hour)
	if n, err := f.svc.NotifyExpiry(ctx); err != nil || n != 1 {
		t.Fatalf("30-day notice: %d %v", n, err)
	}
	if n, err := f.svc.NotifyExpiry(ctx); err != nil || n != 0 {
		t.Fatalf("30-day notice again: %d %v", n, err)
	}
	if got := notify.count(); got != 2 {
		t.Fatalf("30-day notices sent to %d people, want 2", got)
	}
	// 6日前: 7日の通知（30日のものは二度目を出さない）
	at(-6 * 24 * time.Hour)
	if n, err := f.svc.NotifyExpiry(ctx); err != nil || n != 1 {
		t.Fatalf("7-day notice: %d %v", n, err)
	}
	if n, err := f.svc.NotifyExpiry(ctx); err != nil || n != 0 {
		t.Fatalf("7-day notice again: %d %v", n, err)
	}
	if got := notify.count(); got != 4 {
		t.Fatalf("notices sent %d, want 4", got)
	}
}

// 期限の通知の宛先と通知の口がなければ何もしない（組み立ての途中）。
func TestExpiryNoticeWithoutRecipientsIsNoop(t *testing.T) {
	f := newFx(t)
	at := time.Now().Add(365 * 24 * time.Hour * 3)
	f.svc.Now = func() time.Time { return at }
	if n, err := f.svc.NotifyExpiry(f.ctx); err != nil || n != 0 {
		t.Fatalf("no recipients: %d %v", n, err)
	}
}

func certB64(t *testing.T, certPEM string) string {
	t.Helper()
	c, err := domain.ParseCertPEM(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(c.Raw)
}

type fakeAdmins struct{ ids []uuid.UUID }

func (f *fakeAdmins) ActiveAdmins(context.Context) ([]uuid.UUID, error) { return f.ids, nil }

type fakeNotify struct {
	mu    sync.Mutex
	items []string
}

func (f *fakeNotify) Notify(_ context.Context, _ uuid.UUID, title, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = append(f.items, title)
	return nil
}

func (f *fakeNotify) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.items)
}

var _ port.Admins = (*fakeAdmins)(nil)
var _ port.Notifier = (*fakeNotify)(nil)
