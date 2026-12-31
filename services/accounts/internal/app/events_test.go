package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// fakeSigner は署名の代わりに、typ と中身を記録し、JWT の形の文字列（3つの部分）を返す。
type fakeSigner struct {
	mu     sync.Mutex
	typs   []string
	claims []map[string]any
}

func (f *fakeSigner) SignToken(_ context.Context, typ string, claims any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return "", err
	}
	f.typs = append(f.typs, typ)
	f.claims = append(f.claims, m)
	return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s", nil
}

// fakePeople は配る時点の人の値を返す。
type fakePeople struct {
	p   *domain.Person
	fed []string
	err error
}

func (f fakePeople) PersonByID(context.Context, uuid.UUID) (*domain.Person, error) {
	return f.p, nil
}

func (f fakePeople) FederatedProviders(context.Context, uuid.UUID) ([]string, error) {
	return f.fed, f.err
}

// eventFor は outbox の1件（人の状態の変化）を作る。
func eventFor(person uuid.UUID, event string) outbox.Event {
	b, _ := json.Marshal(map[string]any{"personId": person, "event": event})
	return outbox.Event{ID: uuid.New(), Topic: idapp.TopicAccountLifecycle, AggregateID: person, Payload: b}
}

// TestSystemEventsJWTShape は、KOS へ送る JWT の typ・iss・aud・jti・events と、account の写し（連携の提供元を含む）を確かめる。
func TestSystemEventsJWTShape(t *testing.T) {
	var got []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.Header.Get("Content-Type")+"|"+string(b))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	person := uuid.New()
	sig := &fakeSigner{}
	sub := &SystemEventsSubscriber{URL: srv.URL, Audience: "system-client", Issuer: "https://accounts.example.test", Signer: sig,
		People: fakePeople{p: &domain.Person{ID: person, Email: "a@example.test", DisplayName: "山田", Status: domain.StatusActive}, fed: []string{"microsoft"}},
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil))}
	fixed := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	sub.Now = func() time.Time { return fixed }

	if err := sub.Handle(context.Background(), eventFor(person, "updated")); err != nil {
		t.Fatalf("handle updated: %v", err)
	}
	if len(sig.typs) != 1 || sig.typs[0] != SystemEventTyp {
		t.Fatalf("typ = %v, want %q", sig.typs, SystemEventTyp)
	}
	c := sig.claims[0]
	if c["iss"] != "https://accounts.example.test" || c["aud"] != "system-client" || c["sub"] != person.String() {
		t.Fatalf("iss/aud/sub = %v %v %v", c["iss"], c["aud"], c["sub"])
	}
	if jti, _ := c["jti"].(string); jti == "" {
		t.Fatalf("jti is empty")
	}
	if exp, iat := c["exp"].(float64), c["iat"].(float64); exp-iat != float64(int64(systemEventTTL/time.Second)) {
		t.Fatalf("ttl = %v", exp-iat)
	}
	events, _ := c["events"].(map[string]any)
	if _, ok := events["urn:kosensai:event:account.updated"]; !ok || len(events) != 1 {
		t.Fatalf("events = %v", events)
	}
	acct, _ := c["account"].(map[string]any)
	fed, _ := acct["federations"].([]any)
	if acct["email"] != "a@example.test" || acct["displayName"] != "山田" || len(fed) != 1 || fed[0] != "microsoft" {
		t.Fatalf("account snapshot = %v", acct)
	}
	if strings.Contains(string(mustJSON(t, c)), "oid") {
		t.Fatalf("external subject leaked into the event")
	}
	if got[0] == "" || !strings.HasPrefix(got[0], "application/jwt|h.") {
		t.Fatalf("request = %q", got[0])
	}

	// 退会は写しを送り、停止は写しを送らない
	if err := sub.Handle(context.Background(), eventFor(person, "withdrawn")); err != nil {
		t.Fatal(err)
	}
	if _, ok := sig.claims[1]["account"]; !ok {
		t.Fatalf("withdrawn event has no account snapshot")
	}
	if err := sub.Handle(context.Background(), eventFor(person, "suspended")); err != nil {
		t.Fatal(err)
	}
	if _, ok := sig.claims[2]["account"]; ok {
		t.Fatalf("suspended event should not carry the account snapshot")
	}
	if sig.claims[2]["jti"] == sig.claims[1]["jti"] {
		t.Fatalf("jti must be new for every delivery")
	}
}

// TestSystemEventsRetriesOnNon2xx は、KOS が 2xx を返さなければエラーを返す（outbox がやり直す）ことを確かめる。
func TestSystemEventsRetriesOnNon2xx(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	person := uuid.New()
	sig := &fakeSigner{}
	sub := &SystemEventsSubscriber{URL: srv.URL, Audience: "system-client", Issuer: "https://accounts.example.test", Signer: sig,
		People: fakePeople{p: &domain.Person{ID: person, Email: "a@example.test", DisplayName: "山田"}}}
	ev := eventFor(person, "suspended")
	for i := 1; i <= 2; i++ {
		if err := sub.Handle(context.Background(), ev); err == nil {
			t.Fatalf("attempt %d: a 503 must be an error so that the outbox retries", i)
		}
	}
	if err := sub.Handle(context.Background(), ev); err != nil {
		t.Fatalf("attempt 3 after the KOS recovered: %v", err)
	}
	if calls != 3 || len(sig.typs) != 3 {
		t.Fatalf("calls = %d, signed = %d", calls, len(sig.typs))
	}
}

// TestSystemEventsPropagatesReaderErrors は、人の読み出しが失敗したら送らずにエラーを返す。
func TestSystemEventsPropagatesReaderErrors(t *testing.T) {
	person := uuid.New()
	sub := &SystemEventsSubscriber{URL: "http://127.0.0.1:1", Audience: "a", Issuer: "i", Signer: &fakeSigner{},
		People: fakePeople{p: &domain.Person{ID: person}, err: errors.New("db down")}}
	if err := sub.Handle(context.Background(), eventFor(person, "withdrawn")); err == nil {
		t.Fatalf("expected the reader error")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
