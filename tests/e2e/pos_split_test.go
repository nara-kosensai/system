package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestPOSRunsApartFromHR は、KOS と POS が別のプロセスで、共用の DB の上でつながり、
// KOS が止まってもレジが動き続けることを、実際のプロセスで確かめる（SPEC-21 3-0a・段6c）。
func TestPOSRunsApartFromHR(t *testing.T) {
	s := setupStack(t)
	admin := s.newPerson(t, "pos-committee@e2e.test", "委員 花子")
	sqlExec(t, s.hrDSN, `UPDATE person SET is_admin = true, admin_since = now() WHERE id = $1`, admin.id)
	staff := s.newPerson(t, "pos-staff@e2e.test", "担当 次郎")
	b := newBrowser(t, s.posBase+"/")
	s.devLogin(t, b, admin.email)
	s.posLogin(t, b, "/")

	call := func(method, path string, in any, want int) map[string]any {
		t.Helper()
		resp, body := b.do(method, s.posBase+"/api/v1/pos"+path, s.posBase, in)
		if resp == nil || resp.StatusCode != want {
			t.Fatalf("%s %s: %v %s", method, path, resp, body)
		}
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		return m
	}
	participation := uuid.NewString()
	shop := call(http.MethodPost, "/shops", map[string]any{"code": "split", "name": "分離の店", "participationId": participation}, http.StatusCreated)["id"].(string)
	call(http.MethodPut, "/shops/"+shop+"/members/"+staff.id, map[string]any{"role": "manager"}, http.StatusNoContent)

	// POS → KOS: 委員会のお知らせが、KOS の受信箱に入る
	call(http.MethodPost, "/shops/"+shop+"/notices", map[string]any{"title": "搬入", "body": "8時です"}, http.StatusCreated)
	s.eventually("お知らせが KOS の受信箱に入る", func() bool {
		return sqlString(t, s.hrDSN, `SELECT count(*)::text FROM inbox_item WHERE person_id = $1 AND source = 'pos' AND link = $2`, staff.id, s.posBase+"/shops/"+shop) == "1"
	})

	// KOS → POS: 参加の停止で、店舗が休止になる（KOS が中継し、POS が止める）
	sqlExec(t, s.hrDSN, `UPDATE pos_shop SET status = 'open' WHERE id = $1`, shop)
	sqlExec(t, s.hrDSN, `INSERT INTO outbox_events (id, topic, aggregate_id, payload, created_at, next_attempt_at)
VALUES (gen_random_uuid(), 'directory.participation.stopped', $1::uuid, jsonb_build_object('participationId', $1::text, 'status', 'suspended', 'reason', 'e2e'), now(), now())`, participation)
	s.eventually("参加の停止で店舗が休止になる", func() bool {
		return sqlString(t, s.hrDSN, `SELECT status FROM pos_shop WHERE id = $1`, shop) == "paused"
	})
	if n := sqlString(t, s.hrDSN, `SELECT count(*)::text FROM outbox_events WHERE last_error IS NOT NULL`); n != "0" {
		t.Fatalf("失敗したイベントがある: %s", n)
	}

	// KOS を止めても、POS は動く
	s.hr.stop()
	if resp, err := http.Get(s.hrBase + "/healthz"); err == nil {
		resp.Body.Close()
		t.Fatal("KOS が止まっていない")
	}
	if resp := noRedirect(t, s.posBase+"/readyz"); resp.StatusCode != http.StatusOK {
		t.Fatalf("KOS を止めた後の POS の readyz: %d", resp.StatusCode)
	}
	call(http.MethodGet, "/shops/"+shop, nil, http.StatusOK)
	nb := newBrowser(t, s.posBase+"/")
	s.devLogin(t, nb, staff.email)
	s.posLogin(t, nb, "/")
	if resp, body := nb.do(http.MethodGet, s.posBase+"/api/v1/pos/shops", "", nil); resp == nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(body), shop) {
		t.Fatalf("KOS を止めた後の新しいログイン: %v %s", resp, body)
	}
}
