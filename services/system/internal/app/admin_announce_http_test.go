package app_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 役割表にも部門にも載っていない管理者が、どの宛先にもお知らせを出せる（12-FR-31）。行レベルセキュリティの効く接続で確かめる。
func TestAdminAnnounceHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('rep@example.test', '代表', now() - interval '1 hour')`)
	fy, org, p := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9303, '今年度', true)`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', 'A店')`, p, org, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, p)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	call := func(name string, want int, method, path string, body any) map[string]any {
		t.Helper()
		r := wsCall(t, admin, method, "/api/v1"+path, nil, body)
		if r.status != want {
			t.Errorf("%s: %s %s: %d（期待 %d） %s", name, method, path, r.status, want, r.body)
		}
		var m map[string]any
		_ = json.Unmarshal(r.body, &m)
		return m
	}
	opt := call("候補", 200, "GET", "/announcements/target-options?fiscalYearId="+fy.String(), nil)
	if ps, _ := opt["participations"].([]any); len(ps) != 1 {
		t.Errorf("宛先の候補: %v", opt)
	}
	file, _ := call("添付", 201, "POST", "/files", map[string]any{"name": "案内.pdf",
		"contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 x"))})["id"].(string)
	ids := []string{p.String()}
	for _, c := range []struct {
		name   string
		target map[string]any
	}{
		{"全体", map[string]any{"kind": "all_staff"}},
		{"種類", map[string]any{"kind": "participation_kind", "participationKind": "shop"}},
		{"代表者", map[string]any{"kind": "participation_representatives", "participationIds": ids}},
		{"構成員", map[string]any{"kind": "participation_members", "participationIds": ids}},
	} {
		for _, dry := range []bool{true, false} {
			body := map[string]any{"fiscalYearId": fy, "title": c.name, "body": "本文", "link": "/inbox", "dryRun": dry,
				"targets": []any{c.target}, "fileIds": []string{file}}
			if m := call(c.name, 200, "POST", "/announcements", body); m["recipientCount"] != float64(1) {
				t.Errorf("%s dry=%v の宛先の数: %v", c.name, dry, m["recipientCount"])
			}
		}
	}
	plan, _ := call("予約", 200, "POST", "/announcements", map[string]any{"fiscalYearId": fy, "title": "予約", "dryRun": false,
		"targets": []any{map[string]any{"kind": "all_staff"}}, "scheduledAt": time.Now().Add(time.Hour).Format(time.RFC3339)})["announcementId"].(string)
	call("予約の取り消し", 204, "POST", "/announcements/"+plan+"/cancel", nil)
	if items, _ := call("履歴", 200, "GET", "/announcements?fiscalYearId="+fy.String(), nil)["items"].([]any); len(items) != 5 {
		t.Errorf("履歴の件数: %d", len(items))
	}
}
