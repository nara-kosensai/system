package app

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/accounts/internal/totp/domain"
)

type memStore struct {
	mu     sync.Mutex
	f      map[uuid.UUID]*Factor
	codes  map[uuid.UUID][][]byte
	writes int
}

func newMem() *memStore {
	return &memStore{f: map[uuid.UUID]*Factor{}, codes: map[uuid.UUID][][]byte{}}
}

func (m *memStore) Factor(_ context.Context, p uuid.UUID) (*Factor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.f[p]
	if !ok {
		return nil, domain.ErrNotFound
	}
	c := *f
	return &c, nil
}

func (m *memStore) PutPending(_ context.Context, f Factor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.f[f.PersonID]; ok && old.ConfirmedAt != nil {
		return nil
	}
	m.f[f.PersonID] = &f
	return nil
}

func (m *memStore) Confirm(_ context.Context, p uuid.UUID, at time.Time, codes [][]byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.f[p].ConfirmedAt = &at
	m.codes[p] = codes
	return nil
}

func (m *memStore) SetFailure(_ context.Context, p uuid.UUID, failed int, until *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	m.f[p].FailedCount = failed
	m.f[p].LockedUntil = until
	return nil
}

func (m *memStore) Delete(_ context.Context, p uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.f, p)
	delete(m.codes, p)
	return nil
}

func (m *memStore) ReplaceCodes(_ context.Context, p uuid.UUID, codes [][]byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.codes[p] = codes
	return nil
}

type fakeRunner struct{}

func (fakeRunner) Run(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type memAudit struct{ n int }

func (a *memAudit) Record(context.Context, auditport.Event) error { a.n++; return nil }

func setup(t *testing.T) (*Service, *memStore, *clock.Fake) {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	kr, err := crypto.ParseKeyring(map[string]string{"totp": "k1:" + key})
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC))
	st := newMem()
	s := &Service{
		Store: st, Runner: fakeRunner{}, Clock: clk, Sealer: kr,
		Audit: &memAudit{}, Account: func(context.Context, uuid.UUID) (string, error) { return "alice@example.test", nil },
	}
	return s, st, clk
}

// secretOf は登録の URI から、テスト用のシークレットを取り出す。
func secretOf(t *testing.T, b *Begin) []byte {
	t.Helper()
	m := regexp.MustCompile(`secret=([A-Z2-7]+)`).FindStringSubmatch(b.OTPAuthURI)
	if m == nil {
		t.Fatalf("secret がない: %s", b.OTPAuthURI)
	}
	out, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEnrollmentFlow(t *testing.T) {
	ctx := context.Background()
	s, st, clk := setup(t)
	p := uuid.New()

	b, err := s.Begin(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.QRSVG, "<svg") || !strings.Contains(b.OTPAuthURI, "issuer=") {
		t.Fatalf("QR か URI が違う: %q", b.OTPAuthURI)
	}
	secret := secretOf(t, b)

	// 5回失敗で止まり、止まっている間は正しいコードも通らない（05-FR-07）
	for i := 0; i < domain.MaxFailures-1; i++ {
		if _, err := s.Confirm(ctx, p, "000000", nil); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("%d 回目: %v", i+1, err)
		}
	}
	if _, err := s.Confirm(ctx, p, "000000", nil); !errors.Is(err, domain.ErrLocked) {
		t.Fatalf("5回目で止まらない: %v", err)
	}
	good := domain.Code(secret, domain.Step(clk.Now()))
	if _, err := s.Confirm(ctx, p, good, nil); !errors.Is(err, domain.ErrLocked) {
		t.Fatalf("止まっている間に通った: %v", err)
	}
	clk.Advance(domain.LockFor + time.Second)
	good = domain.Code(secret, domain.Step(clk.Now())) // 時刻が進んだので、コードも今のものを使う
	codes, err := s.Confirm(ctx, p, good, nil)
	if err != nil {
		t.Fatalf("確定: %v", err)
	}
	if len(codes) != domain.RecoveryCodeCount || len(st.codes[p]) != domain.RecoveryCodeCount {
		t.Fatalf("リカバリーコード %d 個", len(codes))
	}
	if _, err := s.Begin(ctx, p); !errors.Is(err, domain.ErrAlreadyOn) {
		t.Errorf("確定済みで登録し直せた: %v", err)
	}

	// 解除のあとは、登録がない（確定済みの作り直しは解除してから）
	if err := s.Delete(ctx, p, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, p, nil); !errors.Is(err, domain.ErrNotConfigured) {
		t.Errorf("解除の二度目: %v", err)
	}
	if _, err := s.RegenerateCodes(ctx, p, nil); !errors.Is(err, domain.ErrNotConfigured) {
		t.Errorf("登録がないのに作り直せた: %v", err)
	}
}

func TestPendingExpires(t *testing.T) {
	ctx := context.Background()
	s, _, clk := setup(t)
	p := uuid.New()
	if _, err := s.Begin(ctx, p); err != nil {
		t.Fatal(err)
	}
	clk.Advance(domain.PendingTTL + time.Minute)
	if _, err := s.Confirm(ctx, p, "123456", nil); !errors.Is(err, domain.ErrNotConfigured) {
		t.Fatalf("30分過ぎた未確定が残っている: %v", err)
	}
}

func TestRegenerateReplacesCodes(t *testing.T) {
	ctx := context.Background()
	s, st, clk := setup(t)
	p := uuid.New()
	b, _ := s.Begin(ctx, p)
	secret := secretOf(t, b)
	if _, err := s.Confirm(ctx, p, domain.Code(secret, domain.Step(clk.Now())), nil); err != nil {
		t.Fatal(err)
	}
	before := st.codes[p]
	codes, err := s.RegenerateCodes(ctx, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != domain.RecoveryCodeCount || &before[0] == &st.codes[p][0] {
		t.Fatal("作り直していない")
	}
}

func (m *memStore) AcceptStep(_ context.Context, p uuid.UUID, step int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	s := step
	m.f[p].LastUsedStep = &s
	m.f[p].FailedCount = 0
	m.f[p].LockedUntil = nil
	return nil
}

func (m *memStore) ConsumeRecoveryCode(_ context.Context, p uuid.UUID, hash []byte, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, h := range m.codes[p] {
		if bytes.Equal(h, hash) {
			m.codes[p] = append(m.codes[p][:i:i], m.codes[p][i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

// enrollFor は確定済みの登録を作り、シークレットと、リカバリーコードを返す。
func enrollFor(t *testing.T, s *Service, clk *clock.Fake, p uuid.UUID) ([]byte, []string) {
	t.Helper()
	ctx := context.Background()
	b, err := s.Begin(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	secret := secretOf(t, b)
	clk.Advance(time.Minute)
	codes, err := s.Confirm(ctx, p, domain.Code(secret, domain.Step(clk.Now())), nil)
	if err != nil {
		t.Fatalf("確定: %v", err)
	}
	clk.Advance(time.Minute) // 登録に使ったステップとは別の時刻でログインを試す
	return secret, codes
}

func TestLoginSecondFactorTOTP(t *testing.T) {
	ctx := context.Background()
	s, _, clk := setup(t)
	p := uuid.New()

	if ok, err := s.Enrolled(ctx, p); err != nil || ok {
		t.Fatalf("登録前: %v %v", ok, err)
	}
	if err := s.VerifyLogin(ctx, p, "123456"); !errors.Is(err, domain.ErrNotConfigured) {
		t.Fatalf("登録前にログインの検査: %v", err)
	}
	secret, _ := enrollFor(t, s, clk, p)
	if ok, err := s.Enrolled(ctx, p); err != nil || !ok {
		t.Fatalf("登録後: %v %v", ok, err)
	}

	// 正しいコードは1回だけ通る（05-FR-05 の再利用の防止）
	code := domain.Code(secret, domain.Step(clk.Now()))
	if err := s.VerifyLogin(ctx, p, code); err != nil {
		t.Fatalf("正しいコード: %v", err)
	}
	if err := s.VerifyLogin(ctx, p, code); !errors.Is(err, domain.ErrReplayed) {
		t.Fatalf("同じコードの再利用: %v", err)
	}

	// 5回失敗で止まり、止まっている間は正しいコードも通らない（05-FR-07）
	clk.Advance(time.Minute)
	for i := 0; i < domain.MaxFailures-1; i++ {
		if err := s.VerifyLogin(ctx, p, "000000"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("%d 回目: %v", i+1, err)
		}
	}
	if err := s.VerifyLogin(ctx, p, "000000"); !errors.Is(err, domain.ErrLocked) {
		t.Fatalf("5回目で止まらない: %v", err)
	}
	good := domain.Code(secret, domain.Step(clk.Now()))
	if err := s.VerifyLogin(ctx, p, good); !errors.Is(err, domain.ErrLocked) {
		t.Fatalf("止まっている間に通った: %v", err)
	}
	clk.Advance(domain.LockFor + time.Minute)
	if err := s.VerifyLogin(ctx, p, domain.Code(secret, domain.Step(clk.Now()))); err != nil {
		t.Fatalf("止めた後の正しいコード: %v", err)
	}
}

func TestLoginSecondFactorRecoveryCode(t *testing.T) {
	ctx := context.Background()
	s, st, clk := setup(t)
	p := uuid.New()
	_, codes := enrollFor(t, s, clk, p)

	if err := s.UseRecoveryCode(ctx, p, codes[0]); err != nil {
		t.Fatalf("リカバリーコード: %v", err)
	}
	// 使ったコードは二度と通らない（05-FR-08）
	if err := s.UseRecoveryCode(ctx, p, codes[0]); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("使用済みのコード: %v", err)
	}
	if len(st.codes[p]) != domain.RecoveryCodeCount-1 {
		t.Fatalf("残りの数 %d", len(st.codes[p]))
	}
	// 使用済みのコードの試みも間違いに数える。残りの4回で上限の5回になる
	for i := 0; i < domain.MaxFailures-2; i++ {
		if err := s.UseRecoveryCode(ctx, p, "aaaa-bbbb"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("%d 回目: %v", i+1, err)
		}
	}
	if err := s.UseRecoveryCode(ctx, p, "aaaa-bbbb"); !errors.Is(err, domain.ErrLocked) {
		t.Fatalf("5回目で止まらない: %v", err)
	}
	if err := s.UseRecoveryCode(ctx, p, codes[1]); !errors.Is(err, domain.ErrLocked) {
		t.Fatalf("止まっている間に通った: %v", err)
	}
}

// UnusedCodes は現行の世代の未使用のコードの数を返す（メモリの実装は世代を持たないので、残っている数）。
func (m *memStore) UnusedCodes(_ context.Context, p uuid.UUID) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.codes[p]), nil
}
