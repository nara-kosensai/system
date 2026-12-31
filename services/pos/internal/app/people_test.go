package app_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/webpush"
)

const problemBase = "https://hr.nara-kosensai.com/problems/"

// queryInt は1つの整数を返す SQL の結果（テストの確認用）。
func queryInt(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seedParticipation は模擬店の参加と、所属（SPEC-10）の人を作り、参加の id を返す。
func seedParticipation(t *testing.T, env posEnv) uuid.UUID {
	t.Helper()
	fy, org, part := uuid.New(), uuid.New(), uuid.New()
	env.exec(t, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 9001, 'テスト年度')`, fy)
	env.exec(t, `INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体', 'club')`, org)
	env.exec(t, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '模擬店')`, part, org, fy)
	return part
}

// memberOf は人（メール）を、参加の所属（SPEC-10 の役割）に入れる。
func memberOf(t *testing.T, env posEnv, part uuid.UUID, email, role string) {
	t.Helper()
	env.exec(t, `INSERT INTO membership (id, participation_id, person_id, role)
SELECT gen_random_uuid(), $1, id, $3 FROM person WHERE lower(email) = lower($2)`, part, email, role)
}

func TestPOSMeCandidatesAndDirectoryRolesHTTP(t *testing.T) {
	env := posAuthServer(t)
	exec := func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('rep@example.test', '代表', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('seller@example.test', '販売', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('outsider@example.test', 'ほか', now() - interval '1 hour')`)
	exec(`UPDATE person SET kana = 'やきそば', student_no = '24A0001', affiliation = 'student' WHERE lower(email) = 'seller@example.test'`)
	part := seedParticipation(t, env)
	memberOf(t, env, part, "rep@example.test", "representative")
	memberOf(t, env, part, "seller@example.test", "seller")
	for i := 1; i <= 25; i++ {
		email := fmt.Sprintf("bulk%02d@example.test", i)
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, email, fmt.Sprintf("参加者%02d", i))
		memberOf(t, env, part, email, "member")
	}

	admin, rep, seller, outsider := newClient(t, env.pos), newClient(t, env.pos), newClient(t, env.pos), newClient(t, env.pos)
	env.signIn(t, admin, "admin@example.test")
	repRes, repMe := env.signIn(t, rep, "rep@example.test")
	_ = repRes
	env.signIn(t, seller, "seller@example.test")
	env.signIn(t, outsider, "outsider@example.test")
	repID := repMe["id"].(string)
	sellerID := personIDOf(t, env.pool, "seller@example.test")

	res, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "dir-shop", "name": "名簿の店", "participationId": part.String()})
	if res.StatusCode != 201 {
		t.Fatalf("店舗の作成: %d %v", res.StatusCode, shop)
	}
	base := "/api/v1/pos/shops/" + shop["id"].(string)

	// 所属から役割が決まる（21-FR-02）: 代表者は店長、販売従事者は担当。名簿（pos_shop_member）には入れていない
	if res, me := rep.do("GET", "/api/v1/pos/me", nil); res.StatusCode != 200 || me["name"] != "代表" || me["committee"] != false {
		t.Fatalf("自分（代表者）: %d %v", res.StatusCode, me)
	} else if shops := me["shops"].([]any); len(shops) != 1 || shops[0].(map[string]any)["role"] != "manager" {
		t.Fatalf("代表者の店舗: %v", shops)
	}
	if res, me := seller.do("GET", "/api/v1/pos/me", nil); res.StatusCode != 200 || me["shops"].([]any)[0].(map[string]any)["role"] != "staff" {
		t.Fatalf("販売従事者の店舗: %d %v", res.StatusCode, me)
	}
	if res, me := admin.do("GET", "/api/v1/pos/me", nil); res.StatusCode != 200 || me["committee"] != true || len(me["shops"].([]any)) != 0 {
		t.Fatalf("委員会の自分（担当の店舗は入らない）: %d %v", res.StatusCode, me)
	}
	if res, me := outsider.do("GET", "/api/v1/pos/me", nil); res.StatusCode != 200 || len(me["shops"].([]any)) != 0 {
		t.Fatalf("担当でない人: %d %v", res.StatusCode, me)
	}
	if res, _ := outsider.do("GET", base, nil); res.StatusCode != 403 {
		t.Fatalf("担当でない人の店舗: %d", res.StatusCode)
	}
	if res, l := admin.do("GET", base+"/members", nil); res.StatusCode != 200 || len(l["items"].([]any)) != 2 {
		t.Fatalf("名簿（所属から2人）: %d %v", res.StatusCode, l)
	} else {
		for _, it := range l["items"].([]any) {
			if m := it.(map[string]any); m["source"] != "directory" {
				t.Fatalf("所属から決まった人の出どころ: %v", m)
			}
		}
	}

	// 担当者の候補: 名前・ふりがな・学籍番号で探す。参加の所属の人だけ（ほかの人は出ない）
	cands := func(q string) []any {
		t.Helper()
		res, c := rep.do("GET", base+"/member-candidates?q="+url.QueryEscape(q), nil)
		if res.StatusCode != 200 {
			t.Fatalf("候補 %q: %d %v", q, res.StatusCode, c)
		}
		return c["items"].([]any)
	}
	if items := cands("販"); len(items) != 1 || items[0].(map[string]any)["name"] != "販売" || items[0].(map[string]any)["member"] != true {
		t.Fatalf("名前で探す: %v", items)
	}
	if items := cands("やき"); len(items) != 1 { // ふりがな
		t.Fatalf("ふりがなで探す: %v", items)
	}
	if items := cands("24A0001"); len(items) != 1 || items[0].(map[string]any)["personId"] != sellerID {
		t.Fatalf("学籍番号で探す: %v", items)
	}
	if items := cands("ほか"); len(items) != 0 {
		t.Fatalf("参加の所属でない人は候補にならない: %v", items)
	}
	if items := cands(""); len(items) != 0 {
		t.Fatalf("空の検索は候補なし: %v", items)
	}
	if items := cands("参加者"); len(items) != 20 {
		t.Fatalf("候補は最大20件: %d", len(items))
	}
	if res, _ := seller.do("GET", base+"/member-candidates?q="+url.QueryEscape("販"), nil); res.StatusCode != 403 {
		t.Fatalf("担当（店長でない）の候補: %d", res.StatusCode)
	}

	// 所属で決まる人は、名簿からは外せない（409）。手で割り当てた分は外せる
	if res, pr := admin.do("DELETE", base+"/members/"+repID, nil); res.StatusCode != 409 || pr["type"] != problemBase+"pos-directory-member" {
		t.Fatalf("所属で決まる人を名簿から外す: %d %v", res.StatusCode, pr)
	}
	if res, _ := admin.do("PUT", base+"/members/"+repID, map[string]any{"role": "staff"}); res.StatusCode != 204 {
		t.Fatalf("手での割り当て: %d", res.StatusCode)
	}
	if res, _ := rep.do("GET", base, nil); res.StatusCode != 200 {
		t.Fatalf("手で下げた後も店舗は見える（参加の所属に店長がいる）: %d", res.StatusCode)
	}
	if res, _ := admin.do("DELETE", base+"/members/"+repID, nil); res.StatusCode != 204 {
		t.Fatalf("手での割り当てを外す: %d", res.StatusCode)
	}
	if res, me := rep.do("GET", "/api/v1/pos/me", nil); res.StatusCode != 200 || me["shops"].([]any)[0].(map[string]any)["role"] != "manager" {
		t.Fatalf("外した後も所属から店長: %d %v", res.StatusCode, me)
	}

	// 所属を外すと、担当でなくなる（403）
	exec(`DELETE FROM membership WHERE person_id = $1`, sellerID)
	if res, _ := seller.do("GET", base, nil); res.StatusCode != 403 {
		t.Fatalf("所属を外した人: %d", res.StatusCode)
	}
	if res, me := seller.do("GET", "/api/v1/pos/me", nil); res.StatusCode != 200 || len(me["shops"].([]any)) != 0 {
		t.Fatalf("所属を外した人の店舗: %d %v", res.StatusCode, me)
	}
}

func TestPOSNoticesHTTP(t *testing.T) {
	env := posAuthServer(t)
	exec := func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('mgr@example.test', '店長', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('staff@example.test', '担当', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('outsider@example.test', 'ほか', now() - interval '1 hour')`)
	admin, mgr, staff, outsider := newClient(t, env.pos), newClient(t, env.pos), newClient(t, env.pos), newClient(t, env.pos)
	env.signIn(t, admin, "admin@example.test")
	_, m := env.signIn(t, mgr, "mgr@example.test")
	_, s := env.signIn(t, staff, "staff@example.test")
	env.signIn(t, outsider, "outsider@example.test")

	_, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "notice-shop", "name": "お知らせの店"})
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	admin.do("PUT", base+"/members/"+m["id"].(string), map[string]any{"role": "manager"})
	admin.do("PUT", base+"/members/"+s["id"].(string), map[string]any{"role": "staff"})

	// 送るのは委員会だけ（店長や担当は 403）
	if res, _ := mgr.do("POST", base+"/notices", map[string]any{"title": "x", "body": "y"}); res.StatusCode != 403 {
		t.Fatalf("店長がお知らせを送る: %d", res.StatusCode)
	}
	if res, _ := admin.do("POST", base+"/notices", map[string]any{"title": "", "body": "y"}); res.StatusCode != 400 {
		t.Fatalf("題名が空: %d", res.StatusCode)
	}
	res, n := admin.do("POST", base+"/notices", map[string]any{"title": "搬入のお知らせ", "body": "明日8時に搬入です"})
	if res.StatusCode != 201 || n["read"] != false || n["title"] != "搬入のお知らせ" {
		t.Fatalf("送る: %d %v", res.StatusCode, n)
	}
	// SPEC-12 の受信箱に入れる頼み（notify.pos-notice）が1件、担当の全員を宛先にして出る（入れるのは KOS の購読者）
	var payload struct {
		People            []string `json:"people"`
		Title, Body, Link string
	}
	var raw []byte
	if err := env.pool.QueryRow(t.Context(), `SELECT payload FROM outbox_events WHERE topic = 'notify.pos-notice'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.People) != 2 || !slices.Contains(payload.People, m["id"].(string)) || !slices.Contains(payload.People, s["id"].(string)) ||
		payload.Title != "搬入のお知らせ" || payload.Body != "明日8時に搬入です" || payload.Link != posTestOrigin+"/shops/"+shop["id"].(string) {
		t.Fatalf("受信箱への頼み: %s", raw)
	}
	if got := queryInt(t, env.pool, `SELECT count(*) FROM outbox_events WHERE topic = 'notify.pos-notice'`); got != 1 {
		t.Fatalf("頼みの数: %d", got)
	}

	// 未読の印: 人ごと。読んだら消える
	if res, l := mgr.do("GET", base+"/notices", nil); res.StatusCode != 200 || l["unread"] != float64(1) || l["items"].([]any)[0].(map[string]any)["read"] != false {
		t.Fatalf("店長の未読: %d %v", res.StatusCode, l)
	}
	noticeID := n["id"].(string)
	if res, _ := mgr.do("POST", base+"/notices/"+noticeID+"/read", nil); res.StatusCode != 204 {
		t.Fatalf("読んだ印: %d", res.StatusCode)
	}
	mgr.do("POST", base+"/notices/"+noticeID+"/read", nil) // 二度目は何もしない
	if res, l := mgr.do("GET", base+"/notices", nil); res.StatusCode != 200 || l["unread"] != float64(0) {
		t.Fatalf("読んだ後: %d %v", res.StatusCode, l)
	}
	if res, l := staff.do("GET", base+"/notices", nil); res.StatusCode != 200 || l["unread"] != float64(1) {
		t.Fatalf("担当の未読（人ごと）: %d %v", res.StatusCode, l)
	}
	if res, _ := admin.do("POST", base+"/notices/00000000-0000-7000-8000-000000000000/read", nil); res.StatusCode != 404 {
		t.Fatalf("ない店舗のお知らせ: %d", res.StatusCode)
	}
	if res, _ := outsider.do("GET", base+"/notices", nil); res.StatusCode != 403 {
		t.Fatalf("担当でない人のお知らせ: %d", res.StatusCode)
	}
}

func TestPOSOrderStatusFilterAndServedCancelStepUpHTTP(t *testing.T) {
	env := posAuthServer(t)
	exec := func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('mgr@example.test', '店長', now() - interval '1 hour')`)
	admin, mgr := newClient(t, env.pos), newClient(t, env.pos)
	env.signIn(t, admin, "admin@example.test")
	_, m := env.signIn(t, mgr, "mgr@example.test")

	_, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "status-shop", "name": "状態の店"})
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	admin.do("PUT", base+"/members/"+m["id"].(string), map[string]any{"role": "manager"})
	admin.doH("PATCH", base, map[string]any{"status": "open"}, map[string]string{"If-Match": "1"})
	_, p := mgr.do("POST", base+"/products", map[string]any{"name": "たこ焼き", "price": 500, "needsKitchen": true})
	line := []map[string]any{{"productId": p["id"], "qty": 1}}

	order := func(id string) {
		t.Helper()
		if res, o := mgr.do("POST", base+"/orders", map[string]any{"id": id, "lines": line}); res.StatusCode != 201 {
			t.Fatalf("注文 %s: %d %v", id, res.StatusCode, o)
		}
	}
	advance := func(id, to string) {
		t.Helper()
		if res, o := mgr.do("POST", base+"/orders/"+id+"/advance", map[string]any{"to": to}); res.StatusCode != 200 {
			t.Fatalf("進める %s→%s: %d %v", id, to, res.StatusCode, o)
		}
	}
	served := "0193e9c8-7f00-7000-8000-0000000000b2"
	open := "0193e9c8-7f00-7000-8000-0000000000b1"
	waiting := "0193e9c8-7f00-7000-8000-0000000000b3"
	order(open)
	order(served)
	advance(served, "cooking")
	advance(served, "ready")
	advance(served, "served")
	order(waiting)

	count := func(q string) int {
		t.Helper()
		res, l := mgr.do("GET", base+"/orders?"+q, nil)
		if res.StatusCode != 200 {
			t.Fatalf("一覧 %q: %d %v", q, res.StatusCode, l)
		}
		return len(l["items"].([]any))
	}
	if got := count("view=history&status=served"); got != 1 {
		t.Fatalf("受け渡し済みだけ: %d", got)
	}
	if got := count("view=history"); got != 3 {
		t.Fatalf("その日のすべて: %d", got)
	}
	if got := count("view=kitchen"); got != 2 {
		t.Fatalf("キッチン（受け渡し前）: %d", got)
	}
	if got := count("view=kitchen&status=served"); got != 1 {
		t.Fatalf("キッチンで状態を指定: %d", got)
	}
	if res, _ := mgr.do("GET", base+"/orders?view=history&status=bogus", nil); res.StatusCode != 400 {
		t.Fatalf("知らない状態: %d", res.StatusCode)
	}

	// 受け渡し済みの取り消しは店長・理由必須・再認証が要る（21-FR-24・92）
	if res, pr := mgr.do("POST", base+"/orders/"+served+"/cancel", map[string]any{"reason": "打ち間違い"}); res.StatusCode != 401 || pr["type"] != problemBase+"step-up-required" {
		t.Fatalf("再認証なしの受け渡し済みの取り消し: %d %v", res.StatusCode, pr)
	}
	if res, _ := mgr.do("POST", base+"/orders/"+waiting+"/cancel", map[string]any{}); res.StatusCode != 200 {
		t.Fatalf("受け渡し前の取り消しは再認証なしでよい: %d", res.StatusCode)
	}
	env.stepUp(t, "mgr@example.test")
	if res, o := mgr.do("POST", base+"/orders/"+served+"/cancel", map[string]any{"reason": "打ち間違い"}); res.StatusCode != 200 || o["kitchenStatus"] != "cancelled" {
		t.Fatalf("再認証の後の取り消し: %d %v", res.StatusCode, o)
	}
}

func TestPOSPublicMenuPushKeyWithVAPIDHTTP(t *testing.T) {
	key, err := webpush.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	sender, err := webpush.NewSender(key, "mailto:pos@example.com")
	if err != nil {
		t.Fatal(err)
	}
	env := posAuthServerWith(t, map[string]string{"WEBPUSH_VAPID_PRIVATE_KEY": key, "WEBPUSH_SUBJECT": "mailto:pos@example.com"})
	exec := func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	admin, guest := newClient(t, env.pos), newClient(t, env.pos)
	env.signIn(t, admin, "admin@example.test")
	admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "push-shop", "name": "通知の店"})
	admin.doH("PATCH", "/api/v1/pos/shops/"+shopIDByCode(t, env, "push-shop"), map[string]any{"status": "open", "mobileEnabled": true}, map[string]string{"If-Match": "1"})

	// VAPID の鍵があるので、来場者のメニューに applicationServerKey（公開鍵）が出る（21-FR-53）
	res, menu := guest.do("GET", "/api/v1/pos/public/shops/push-shop", nil)
	if res.StatusCode != 200 || menu["pushKey"] != sender.PublicKey() {
		t.Fatalf("pushKey: %d %v（want %s）", res.StatusCode, menu["pushKey"], sender.PublicKey())
	}
}

// shopIDByCode は店舗のコードから id を引く（テストの確認用）。
func shopIDByCode(t *testing.T, env posEnv, code string) string {
	t.Helper()
	var id uuid.UUID
	if err := env.pool.QueryRow(t.Context(), `SELECT id FROM pos_shop WHERE code = $1`, code).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id.String()
}
