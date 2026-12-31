package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// お知らせの添付を、行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる（12-FR-36）。
// 送る人が上げた PDF を添付して送り、受け手の受信箱と、読める人・読めない人の中身の取り方を見る。
func TestAnnounceFilesHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []struct{ email, name string }{
		{"sender@example.test", "送る職員"}, {"other@example.test", "ほかの職員"}, {"rep@example.test", "代表"},
		{"member@example.test", "構成員"}, {"outsider@example.test", "無関係の人"},
	} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u.email, u.name)
	}
	fy, org, p1 := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9302, '今年度', true)`, fy)
	// 送れるのは役割表に載っている人（12-FR-31）。送る人と、ほかの職員の二人
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email IN ('sender@example.test', 'other@example.test')`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', 'A店')`, p1, org, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, p1)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'member' FROM person WHERE email = 'member@example.test'`, p1)

	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	sender, other, rep, member, outsider := login("sender@example.test"), login("other@example.test"), login("rep@example.test"),
		login("member@example.test"), login("outsider@example.test")
	call := func(c *client, want int, method, path string, body any) map[string]any {
		t.Helper()
		r := wsCall(t, c, method, "/api/v1"+path, nil, body)
		if r.status != want {
			t.Fatalf("%s %s: %d（期待 %d） %s", method, path, r.status, want, r.body)
		}
		var m map[string]any
		_ = json.Unmarshal(r.body, &m)
		return m
	}
	upload := func(c *client, name, content string) string {
		t.Helper()
		m := call(c, 201, "POST", "/files", map[string]any{"name": name, "contentBase64": base64.StdEncoding.EncodeToString([]byte(content))})
		if m["status"] != "clean" {
			t.Fatalf("アップロード %s: %v", name, m)
		}
		return m["id"].(string)
	}
	guide := upload(sender, "案内.pdf", "%PDF-1.4 guide")
	table := upload(sender, "表.pdf", "%PDF-1.4 table")
	foreign := upload(outsider, "無関係.pdf", "%PDF-1.4 foreign")

	send := func(want int, fileIDs []string, dryRun bool) map[string]any {
		t.Helper()
		body := map[string]any{"fiscalYearId": fy, "title": "説明会", "body": "**大事**です\n- 持ち物", "dryRun": dryRun,
			"targets": []map[string]any{{"kind": "participation_members", "participationIds": []string{p1.String()}}}}
		if fileIDs != nil {
			body["fileIds"] = fileIDs
		}
		return call(sender, want, "POST", "/announcements", body)
	}
	// 他人のファイル・同じファイルの重複・dryRun でも、送れない添付は 400（12-FR-36）
	send(400, []string{guide, foreign}, false)
	send(400, []string{guide, foreign}, true)
	send(400, []string{guide, guide}, false)
	// 送る（table を先に）
	sentID := send(200, []string{table, guide}, false)["announcementId"].(string)

	// 受け手の受信箱に添付が出る（file_ids の並び順）。構成員も同じ
	inboxAttachments := func(c *client) []any {
		t.Helper()
		var list []any
		r := wsCall(t, c, "GET", "/api/v1/inbox?kind=notice", nil, nil)
		if err := json.Unmarshal(r.body, &list); err != nil {
			t.Fatal(err)
		}
		for _, it := range list {
			m := it.(map[string]any)
			if m["title"] == "説明会" {
				atts, _ := m["attachments"].([]any)
				return atts
			}
		}
		t.Fatal("受信箱に説明会がない")
		return nil
	}
	for _, c := range []*client{rep, member} {
		atts := inboxAttachments(c)
		if len(atts) != 2 || atts[0].(map[string]any)["id"] != table || atts[1].(map[string]any)["name"] != "案内.pdf" {
			t.Fatalf("受信箱の添付: %v", atts)
		}
	}
	// 中身: 受け手・送った人以外のスタッフは読める。無関係の人は 404
	for _, id := range []string{guide, table} {
		call(rep, 200, "GET", "/files/"+id+"/content", nil)
		call(other, 200, "GET", "/files/"+id+"/content", nil)
		call(outsider, 404, "GET", "/files/"+id+"/content", nil)
		if r := wsCall(t, rep, "GET", "/api/v1/files/"+id+"/raw", nil, nil); r.status != 200 {
			t.Fatalf("受け手の raw: %d", r.status)
		}
		if r := wsCall(t, outsider, "GET", "/api/v1/files/"+id+"/raw", nil, nil); r.status != 404 {
			t.Fatalf("無関係の人の raw: %d", r.status)
		}
	}
	// PDF の見本は作られていないので 404（part=preview）
	call(rep, 404, "GET", "/files/"+guide+"/content?part=preview", nil)
	// 中身の JSON は元のファイルの中身
	if c := call(rep, 200, "GET", "/files/"+guide+"/content", nil)["contentBase64"]; c != base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 guide")) {
		t.Fatalf("中身: %v", c)
	}
	// 履歴（送った人）に添付が出る。操作履歴には添付の数
	hist := call(sender, 200, "GET", "/announcements?fiscalYearId="+fy.String(), nil)["items"].([]any)
	if len(hist) != 1 || len(hist[0].(map[string]any)["attachments"].([]any)) != 2 {
		t.Fatalf("履歴の添付: %v", hist)
	}
	var fileCount int
	if err := pool.QueryRow(context.Background(), `SELECT (changes->>'fileCount')::int FROM audit_event WHERE action = 'notify.announcement.send' AND resource_id = $1`, sentID).Scan(&fileCount); err != nil || fileCount != 2 {
		t.Fatalf("操作履歴の fileCount: %d %v", fileCount, err)
	}
}
