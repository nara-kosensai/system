package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/app"
)

// eventRec は outbox の代役（出したイベントを集める）。
type eventRec struct {
	topics   []string
	payloads []map[string]any
}

func (r *eventRec) Publish(_ context.Context, topic string, _ uuid.UUID, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	r.topics = append(r.topics, topic)
	r.payloads = append(r.payloads, m)
	return nil
}

// 停止（人の全部）と、ログアウト（そのセッション）は、終了のイベントを同じトランザクションで出す（06-FR-15・41）。
func TestSessionEndsPublishEvents(t *testing.T) {
	e := newEnv(t)
	rec := &eventRec{}
	e.svc.Events = rec
	e.user(t, "admin@example.test", true, true)
	e.user(t, "member@example.test", false, true)
	adm := e.dev(t, "admin@example.test")
	m := e.dev(t, "member@example.test")

	if err := e.svc.Suspend(e.ctx, adm.Principal, m.Principal.PersonID, e.m); err != nil {
		t.Fatal(err)
	}
	// 停止は、セッションの終わり（OIDC）と、人の状態の変化（KOS への同期）の両方を書く
	var ended []map[string]any
	for i, topic := range rec.topics {
		if topic == app.TopicSessionsEnded {
			ended = append(ended, rec.payloads[i])
		}
	}
	if len(ended) != 1 || len(rec.topics) != 2 {
		t.Fatalf("topics after suspend = %v", rec.topics)
	}
	p := ended[0]
	if p["reason"] != "suspended" || p["sessionId"] != nil || p["personId"] != m.Principal.PersonID.String() {
		t.Fatalf("suspend payload = %v", p)
	}

	// 自分のログアウトは、そのセッションだけを出す
	if err := e.svc.Logout(e.ctx, adm.Principal, e.m); err != nil {
		t.Fatal(err)
	}
	// （停止の後の人の状態の変化と、セッションの終わりを分けて数える）
	var endedAll []map[string]any
	for i, topic := range rec.topics {
		if topic == app.TopicSessionsEnded {
			endedAll = append(endedAll, rec.payloads[i])
		}
	}
	if len(endedAll) != 2 {
		t.Fatalf("session-ended events = %d, want 2", len(endedAll))
	}
	p = endedAll[1]
	if p["reason"] != "logout" || p["sessionId"] != adm.Principal.SessionID.String() {
		t.Fatalf("logout payload = %v", p)
	}
}
