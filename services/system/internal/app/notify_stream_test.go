package app

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
)

// countOnly は件数だけ答える受信箱の保存先（SSE の試験用）。
type countOnly struct {
	notifyapp.Store
	n notifyapp.Counts
}

func (c countOnly) CountItems(context.Context, uuid.UUID) (notifyapp.Counts, error) {
	return c.n, nil
}

// 受信箱の SSE は、接続したときに件数を送り、文脈が終わると止まる（12-FR-06）。
func TestInboxStreamSendsCountAndStops(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s := inboxStream{ctx: ctx, svc: &notifyapp.Service{Store: countOnly{n: notifyapp.Counts{Unread: 2, OpenTodos: 1}}, Now: time.Now}, person: uuid.New()}
	rec := httptest.NewRecorder()
	if err := s.VisitStreamInboxResponse(rec); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: count") || !strings.Contains(body, `"unread":2`) || !strings.Contains(body, `"openTodos":1`) {
		t.Fatalf("body: %q", body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type: %q", ct)
	}
}
