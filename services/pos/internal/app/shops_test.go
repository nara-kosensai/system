package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// doH は client.do にヘッダーを足したもの。
func (c *client) doH(method, path string, body any, h map[string]string) (*http.Response, map[string]any) {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.ts.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://localhost:3001")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for k, v := range h {
		req.Header.Set(k, v)
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return res, m
}

func TestPOSCatalogHTTP(t *testing.T) {
	env := posAuthServer(t)
	ts, exec := env.pos, func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('mgr@example.test', '店長', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('other@example.test', 'ほか', now() - interval '1 hour')`)

	admin, mgr, other := newClient(t, ts), newClient(t, ts), newClient(t, ts)
	env.signIn(t, admin, "admin@example.test")
	_, me := env.signIn(t, mgr, "mgr@example.test")
	env.signIn(t, other, "other@example.test")

	if res, _ := newClient(t, ts).do("GET", "/api/v1/pos/shops", nil); res.StatusCode != 401 {
		t.Fatalf("未ログイン: %d", res.StatusCode)
	}
	if res, _ := mgr.do("POST", "/api/v1/pos/shops", map[string]any{"code": "x1", "name": "x"}); res.StatusCode != 403 {
		t.Fatalf("委員会でない人の店舗の作成: %d", res.StatusCode)
	}
	res, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "4s-yakisoba", "name": "4S 焼きそば"})
	if res.StatusCode != 201 || shop["myRole"] != "none" || shop["version"] != float64(1) {
		t.Fatalf("店舗の作成: %d %v", res.StatusCode, shop)
	}
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	if res, p := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "4s-yakisoba", "name": "y"}); res.StatusCode != 409 || p["type"] != "https://hr.nara-kosensai.com/problems/pos-code-taken" {
		t.Fatalf("コードの重複: %d %v", res.StatusCode, p)
	}
	if res, _ := admin.do("PUT", base+"/members/"+me["id"].(string), map[string]any{"role": "manager"}); res.StatusCode != 204 {
		t.Fatalf("店長の割り当て: %d", res.StatusCode)
	}
	if res, _ := other.do("GET", base, nil); res.StatusCode != 403 {
		t.Fatalf("担当でない人: %d（受け入れ基準: 担当でない店舗の画面・API は 403）", res.StatusCode)
	}
	res, list := mgr.do("GET", "/api/v1/pos/shops", nil)
	if items, _ := list["items"].([]any); res.StatusCode != 200 || len(items) != 1 || items[0].(map[string]any)["myRole"] != "manager" {
		t.Fatalf("店長の一覧: %d %v", res.StatusCode, list)
	}

	// 設定: If-Match がないと 400、古いと 412
	if res, _ := mgr.do("PATCH", base, map[string]any{"status": "open"}); res.StatusCode != 400 {
		t.Fatalf("If-Match なし: %d", res.StatusCode)
	}
	if res, s := mgr.doH("PATCH", base, map[string]any{"status": "open", "mobileEnabled": true}, map[string]string{"If-Match": `"1"`}); res.StatusCode != 200 || s["status"] != "open" {
		t.Fatalf("設定の変更: %d %v", res.StatusCode, s)
	}
	if res, _ := mgr.doH("PATCH", base, map[string]any{"name": "x"}, map[string]string{"If-Match": `"1"`}); res.StatusCode != 412 {
		t.Fatalf("古い版: %d", res.StatusCode)
	}
	// 設定の固定は重い操作（21-FR-92）: 再認証がなければ 401
	if res, _ := admin.doH("PATCH", base, map[string]any{"locked": []string{"prices"}}, map[string]string{"If-Match": `"2"`}); res.StatusCode != 401 {
		t.Fatalf("再認証なしの価格の固定: %d", res.StatusCode)
	}
	env.stepUp(t, "admin@example.test")
	if res, _ := admin.doH("PATCH", base, map[string]any{"locked": []string{"prices"}}, map[string]string{"If-Match": `"2"`}); res.StatusCode != 200 {
		t.Fatalf("価格の固定: %d", res.StatusCode)
	}

	// 商品と在庫
	res, p := mgr.do("POST", base+"/products", map[string]any{"name": "焼きそば", "price": 300, "stock": 1})
	if res.StatusCode != 201 || p["stock"] != float64(1) {
		t.Fatalf("商品の作成: %d %v", res.StatusCode, p)
	}
	pbase := base + "/products/" + p["id"].(string)
	if res, prob := mgr.doH("PATCH", pbase, map[string]any{"price": 350}, map[string]string{"If-Match": "1"}); res.StatusCode != 403 || prob["type"] != "https://hr.nara-kosensai.com/problems/pos-locked" {
		t.Fatalf("固定した価格: %d %v", res.StatusCode, prob)
	}
	if res, q := mgr.do("POST", pbase+"/stock", map[string]any{"delta": -1, "reason": "waste"}); res.StatusCode != 200 || q["soldOut"] != true {
		t.Fatalf("廃棄で品切れ: %d %v", res.StatusCode, q)
	}
	if res, _ := mgr.do("PUT", pbase+"/sold-out", map[string]any{"soldOut": false}); res.StatusCode != 409 {
		t.Fatalf("残数0で販売中: %d", res.StatusCode)
	}
	if res, q := mgr.do("POST", pbase+"/stock", map[string]any{"delta": 20, "reason": "restock"}); res.StatusCode != 200 || q["soldOut"] != false || q["stock"] != float64(20) {
		t.Fatalf("仕込みの追加: %d %v", res.StatusCode, q)
	}
	if res, logs := mgr.do("GET", pbase+"/stock", nil); res.StatusCode != 200 || len(logs["items"].([]any)) != 2 {
		t.Fatalf("増減の記録: %d %v", res.StatusCode, logs)
	}
	// アレルゲン（21-FR-10）と並び替え（21-FR-15）。未登録は項目が出ず、該当なしは空の配列で出る
	if _, has := p["allergens"]; has {
		t.Fatalf("未登録のアレルゲン: %v", p)
	}
	res, tea := mgr.do("POST", base+"/products", map[string]any{"name": "お茶", "price": 100, "allergens": []string{}})
	if al, ok := tea["allergens"].([]any); res.StatusCode != 201 || !ok || len(al) != 0 {
		t.Fatalf("該当なしのアレルゲン: %d %v", res.StatusCode, tea)
	}
	if res, _ := mgr.do("PUT", base+"/products/order", map[string]any{"productIds": []any{tea["id"], p["id"]}}); res.StatusCode != 204 {
		t.Fatalf("並び替え: %d", res.StatusCode)
	}
	if _, c := mgr.do("GET", base+"/catalog", nil); c["products"].([]any)[0].(map[string]any)["id"] != tea["id"] {
		t.Fatalf("並び替えの結果: %v", c)
	}
	_, menu := newClient(t, ts).do("GET", "/api/v1/pos/public/shops/4s-yakisoba", nil)
	if first := menu["products"].([]any)[0].(map[string]any); first["id"] != tea["id"] || first["allergens"] == nil {
		t.Fatalf("来場者のメニューの並びとアレルゲン: %v", menu)
	}
	if res, _ := mgr.do("DELETE", base+"/products/"+tea["id"].(string), nil); res.StatusCode != 204 {
		t.Fatalf("商品の削除: %d", res.StatusCode)
	}
	if res, c := other.do("GET", base+"/catalog", nil); res.StatusCode != 403 {
		t.Fatalf("担当でない人のカタログ: %d %v", res.StatusCode, c)
	}
	if res, c := admin.do("GET", base+"/catalog", nil); res.StatusCode != 200 || len(c["products"].([]any)) != 1 {
		t.Fatalf("委員会のカタログ: %d %v", res.StatusCode, c)
	}
}

func TestPOSOrdersHTTP(t *testing.T) {
	env := posAuthServer(t)
	ts, exec := env.pos, func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('staff@example.test', '担当', now() - interval '1 hour')`)
	admin, staff := newClient(t, ts), newClient(t, ts)
	env.signIn(t, admin, "admin@example.test")
	_, me := env.signIn(t, staff, "staff@example.test")

	_, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "takoyaki", "name": "たこ焼き"})
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	admin.do("PUT", base+"/members/"+me["id"].(string), map[string]any{"role": "staff"})
	admin.doH("PATCH", base, map[string]any{"status": "open"}, map[string]string{"If-Match": "1"})
	_, p := admin.do("POST", base+"/products", map[string]any{"name": "たこ焼き", "price": 400})

	id := "0193e9c8-7f00-7000-8000-000000000001"
	body := map[string]any{"id": id, "lines": []any{map[string]any{"productId": p["id"], "qty": 2}}}
	res, o := staff.do("POST", base+"/orders", body)
	if res.StatusCode != 201 || o["total"] != float64(800) || o["number"] != float64(1) || o["items"].([]any)[0].(map[string]any)["unitPrice"] != float64(400) {
		t.Fatalf("注文: %d %v", res.StatusCode, o)
	}
	if res, again := staff.do("POST", base+"/orders", body); res.StatusCode != 200 || again["id"] != id {
		t.Fatalf("再送: %d %v", res.StatusCode, again)
	}
	res, k := staff.do("GET", base+"/orders?view=kitchen", nil)
	if res.StatusCode != 200 || len(k["items"].([]any)) != 1 {
		t.Fatalf("キッチン: %d %v", res.StatusCode, k)
	}
	if res, o := staff.do("POST", base+"/orders/"+id+"/advance", map[string]any{"to": "ready"}); res.StatusCode != 200 || o["kitchenStatus"] != "ready" {
		t.Fatalf("できあがり: %d %v", res.StatusCode, o)
	}
	if res, o := staff.do("POST", base+"/orders/"+id+"/advance", map[string]any{"to": "cooking"}); res.StatusCode != 409 {
		t.Fatalf("戻すは back: %d %v", res.StatusCode, o)
	}
	if res, o := staff.do("POST", base+"/orders/"+id+"/advance", map[string]any{"to": "served"}); res.StatusCode != 200 {
		t.Fatalf("受け渡し: %d %v", res.StatusCode, o)
	}
	if res, o := staff.do("POST", base+"/orders/"+id+"/cancel", map[string]any{"reason": "x"}); res.StatusCode != 403 {
		t.Fatalf("担当の受け渡し済みの取り消し: %d %v", res.StatusCode, o)
	}
	res, d := staff.do("GET", base+"/orders/"+id, nil)
	if res.StatusCode != 200 || len(d["events"].([]any)) != 3 {
		t.Fatalf("詳細: %d %v", res.StatusCode, d)
	}
	if res, h := staff.do("GET", base+"/orders?view=history&limit=1", nil); res.StatusCode != 200 || h["nextBefore"] != nil {
		t.Fatalf("履歴（1件で終わり）: %d %v", res.StatusCode, h)
	}
	if res, _ := staff.do("GET", base+"/orders?view=unpaid", nil); res.StatusCode != 400 {
		t.Fatalf("不正な view: %d", res.StatusCode)
	}
}

// sseReader は SSE の応答から event と data を1件ずつ読む。
type sseReader struct{ sc *bufio.Scanner }

func (r *sseReader) next(t *testing.T, kind string) (id, data string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			panic("SSE: " + kind + " が届かない")
		}
	}()
	defer close(done)
	var ev string
	for r.sc.Scan() {
		line := r.sc.Text()
		switch {
		case strings.HasPrefix(line, "id: "):
			id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			ev = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "":
			if ev == kind {
				return id, data
			}
			id, ev, data = "", "", ""
		}
	}
	t.Fatalf("SSE が切れた: %v", r.sc.Err())
	return "", ""
}

func (c *client) stream(t *testing.T, path, lastID string) (*sseReader, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", c.ts.URL+path, nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("SSE: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	return &sseReader{sc: bufio.NewScanner(res.Body)}, func() { cancel(); res.Body.Close() }
}

func TestPOSRealtimeAndSalesHTTP(t *testing.T) {
	env := posAuthServer(t)
	ts, exec := env.pos, func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('staff@example.test', '担当', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('other@example.test', 'ほか', now() - interval '1 hour')`)
	admin, staff, other := newClient(t, ts), newClient(t, ts), newClient(t, ts)
	env.signIn(t, admin, "admin@example.test")
	_, me := env.signIn(t, staff, "staff@example.test")
	env.signIn(t, other, "other@example.test")

	_, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "crepe", "name": "クレープ"})
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	admin.do("PUT", base+"/members/"+me["id"].(string), map[string]any{"role": "staff"})
	admin.doH("PATCH", base, map[string]any{"status": "open"}, map[string]string{"If-Match": "1"})
	_, p := admin.do("POST", base+"/products", map[string]any{"name": "いちご", "price": 450})

	if res, _ := other.do("GET", base+"/events", nil); res.StatusCode != 403 {
		t.Fatalf("担当でない人の SSE: %d", res.StatusCode)
	}
	if res, _ := staff.do("GET", "/api/v1/pos/events", nil); res.StatusCode != 403 {
		t.Fatalf("委員会でない人の全店舗の SSE: %d", res.StatusCode)
	}
	sse, stop := staff.stream(t, base+"/events", "")
	sse.next(t, "ready")
	all, stopAll := admin.stream(t, "/api/v1/pos/events", "")
	all.next(t, "ready")
	time.Sleep(300 * time.Millisecond) // LISTEN が始まるのを待つ

	res, o := staff.do("POST", base+"/orders", map[string]any{"id": "0193e9c8-7f00-7000-8000-0000000000a1",
		"lines": []any{map[string]any{"productId": p["id"], "qty": 2}}})
	if res.StatusCode != 201 {
		t.Fatalf("注文: %d %v", res.StatusCode, o)
	}
	id, data := sse.next(t, "order")
	if !strings.Contains(data, `"kitchen":"received"`) || id == "" {
		t.Fatalf("注文の通知: %s %s", id, data)
	}
	if _, d := all.next(t, "order"); !strings.Contains(d, `"shop":"`+shop["id"].(string)+`"`) {
		t.Fatalf("全店舗の通知に店舗: %s", d)
	}
	stop()
	stopAll()

	// 切れている間の変更は、Last-Event-ID でつなぎ直すと届く
	staff.do("PUT", base+"/products/"+p["id"].(string)+"/sold-out", map[string]any{"soldOut": true})
	sse2, stop2 := staff.stream(t, base+"/events", id)
	defer stop2()
	sse2.next(t, "ready")
	if _, d := sse2.next(t, "product"); !strings.Contains(d, `"soldOut":true`) {
		t.Fatalf("取りこぼしの埋め合わせ: %s", d)
	}

	// 日ごとの集計（店長・委員会）
	if res, _ := staff.do("GET", base+"/sales", nil); res.StatusCode != 403 {
		t.Fatalf("担当の集計: %d", res.StatusCode)
	}
	res, s := admin.do("GET", base+"/sales", nil)
	if res.StatusCode != 200 || s["total"] != float64(900) || s["products"].([]any)[0].(map[string]any)["qty"] != float64(2) {
		t.Fatalf("集計: %d %v", res.StatusCode, s)
	}
	res, ov := admin.do("GET", "/api/v1/pos/overview", nil)
	if res.StatusCode != 200 || ov["total"] != float64(900) || len(ov["items"].([]any)) != 1 {
		t.Fatalf("委員会の一覧: %d %v", res.StatusCode, ov)
	}
}

func TestPOSMobileHTTP(t *testing.T) {
	env := posAuthServer(t)
	ts, exec := env.pos, func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('staff@example.test', '担当', now() - interval '1 hour')`)
	admin, staff, guest := newClient(t, ts), newClient(t, ts), newClient(t, ts)
	env.signIn(t, admin, "admin@example.test")
	_, me := env.signIn(t, staff, "staff@example.test")

	_, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "karaage", "name": "からあげ"})
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	admin.do("PUT", base+"/members/"+me["id"].(string), map[string]any{"role": "staff"})
	_, p := admin.do("POST", base+"/products", map[string]any{"name": "からあげ", "price": 350})
	admin.do("POST", base+"/products", map[string]any{"name": "裏メニュー", "price": 1, "mobile": false})

	// 準備中は見せない → 営業中・受付中にするとメニューに価格が出る
	if res, _ := guest.do("GET", "/api/v1/pos/public/shops/karaage", nil); res.StatusCode != 404 {
		t.Fatalf("準備中: %d", res.StatusCode)
	}
	admin.doH("PATCH", base, map[string]any{"status": "open", "mobileEnabled": true}, map[string]string{"If-Match": "1"})
	res, menu := guest.do("GET", "/api/v1/pos/public/shops/KARAAGE", nil)
	prods, _ := menu["products"].([]any)
	if res.StatusCode != 200 || menu["accepting"] != true || len(prods) != 1 || prods[0].(map[string]any)["price"] != float64(350) ||
		menu["pushKey"] != nil {
		t.Fatalf("メニュー: %d %v", res.StatusCode, menu)
	}

	token := "c2VjcmV0LXRva2VuLWZvci10ZXN0"
	body := map[string]any{"id": "0193e9c8-7f00-7000-8000-0000000000a1", "token": token, "deviceId": "device-abcdef-123456",
		"lines": []any{map[string]any{"productId": p["id"], "qty": 2}}}
	res, o := guest.do("POST", "/api/v1/pos/public/shops/karaage/orders", body)
	if res.StatusCode != 201 || o["total"] != float64(700) || o["number"] != float64(1) || o["kitchenStatus"] != "received" || o["cancellable"] != true {
		t.Fatalf("注文: %d %v", res.StatusCode, o)
	}
	if res, _ := guest.do("POST", "/api/v1/pos/public/shops/karaage/orders", body); res.StatusCode != 200 {
		t.Fatalf("再送: %d", res.StatusCode)
	}
	if res, _ := guest.do("GET", "/api/v1/pos/public/orders/bm90LWEtdG9rZW4tYXQtYWxs", nil); res.StatusCode != 404 {
		t.Fatalf("知らないトークン: %d", res.StatusCode)
	}

	// SSE: 最初に今の状態、調理中にすると届く
	sse, stop := guest.stream(t, "/api/v1/pos/public/orders/"+token+"/events", "")
	defer stop()
	if _, data := sse.next(t, "order"); !strings.Contains(data, `"kitchenStatus":"received"`) {
		t.Fatalf("最初: %s", data)
	}
	_, k := staff.do("GET", base+"/orders?view=kitchen", nil)
	id := k["items"].([]any)[0].(map[string]any)["id"].(string)
	if res, _ := staff.do("POST", base+"/orders/"+id+"/advance", map[string]any{"to": "cooking"}); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	if _, data := sse.next(t, "order"); !strings.Contains(data, `"kitchenStatus":"cooking"`) || !strings.Contains(data, `"cancellable":false`) {
		t.Fatalf("調理中: %s", data)
	}
	if res, pr := guest.do("POST", "/api/v1/pos/public/orders/"+token+"/cancel", nil); res.StatusCode != 409 || pr["type"] != "https://hr.nara-kosensai.com/problems/pos-transition" {
		t.Fatalf("調理中の取り消し: %d %v", res.StatusCode, pr)
	}
	// VAPID の鍵がないので Push は使えない
	if res, pr := guest.do("POST", "/api/v1/pos/public/orders/"+token+"/push", map[string]any{"endpoint": "https://fcm.googleapis.com/x",
		"keys": map[string]any{"p256dh": "x", "auth": "y"}}); res.StatusCode != 409 || pr["type"] != "https://hr.nara-kosensai.com/problems/pos-push-off" {
		t.Fatalf("Push: %d %v", res.StatusCode, pr)
	}

	// 委員会が全店舗の受付を止める
	if res, _ := staff.do("PUT", "/api/v1/pos/mobile", map[string]any{"paused": true}); res.StatusCode != 403 {
		t.Fatalf("担当の全店舗の停止: %d", res.StatusCode)
	}
	// 全店舗の停止は重い操作（21-FR-92）: 直近の再認証がなければ step-up-required
	if res, pr := admin.do("PUT", "/api/v1/pos/mobile", map[string]any{"paused": true}); res.StatusCode != 401 || pr["type"] != "https://hr.nara-kosensai.com/problems/step-up-required" {
		t.Fatalf("再認証なしの全店舗の停止: %d %v", res.StatusCode, pr)
	}
	env.stepUp(t, "admin@example.test")
	if res, m := admin.do("PUT", "/api/v1/pos/mobile", map[string]any{"paused": true}); res.StatusCode != 200 || m["paused"] != true {
		t.Fatalf("全店舗の停止: %d %v", res.StatusCode, m)
	}
	if _, menu := guest.do("GET", "/api/v1/pos/public/shops/karaage", nil); menu["accepting"] != false || menu["closedReason"] != "global" {
		t.Fatalf("停止中のメニュー: %v", menu)
	}
	body["id"], body["token"] = "0193e9c8-7f00-7000-8000-0000000000a2", "YW5vdGhlci1zZWNyZXQtdG9rZW4"
	if res, pr := guest.do("POST", "/api/v1/pos/public/shops/karaage/orders", body); res.StatusCode != 409 || pr["type"] != "https://hr.nara-kosensai.com/problems/pos-mobile-closed" {
		t.Fatalf("停止中の注文: %d %v", res.StatusCode, pr)
	}
	if res, c := staff.do("POST", base+"/orders/cancel-stale", map[string]any{}); res.StatusCode != 200 || c["cancelled"] != float64(0) {
		t.Fatalf("一括取り消し（調理中は対象外）: %d %v", res.StatusCode, c)
	}
}

func TestPOSDevicesHTTP(t *testing.T) {
	env := posAuthServer(t)
	ts, exec := env.pos, func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('mgr@example.test', '店長', now() - interval '1 hour')`)
	admin, mgr, tablet, kitchen := newClient(t, ts), newClient(t, ts), newClient(t, ts), newClient(t, ts)
	env.signIn(t, admin, "admin@example.test")
	_, me := env.signIn(t, mgr, "mgr@example.test")
	_, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "wataame", "name": "わたあめ"})
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	admin.do("PUT", base+"/members/"+me["id"].(string), map[string]any{"role": "manager"})
	mgr.doH("PATCH", base, map[string]any{"status": "open"}, map[string]string{"If-Match": "1"})
	_, p := mgr.do("POST", base+"/products", map[string]any{"name": "わたあめ", "price": 200})

	// 登録コード → 端末の登録（Cookie）
	res, pc := mgr.do("POST", base+"/devices", map[string]any{"purpose": "register", "name": "レジ1"})
	if res.StatusCode != 201 || len(pc["code"].(string)) != 6 {
		t.Fatalf("コード: %d %v", res.StatusCode, pc)
	}
	if res, _ := tablet.do("GET", "/api/v1/pos/device", nil); res.StatusCode != 404 {
		t.Fatalf("未登録: %d", res.StatusCode)
	}
	res, self := tablet.do("POST", "/api/v1/pos/devices/pair", map[string]any{"code": pc["code"]})
	if res.StatusCode != 201 || self["purpose"] != "register" || self["shop"].(map[string]any)["code"] != "wataame" {
		t.Fatalf("登録: %d %v", res.StatusCode, self)
	}
	if res, _ := tablet.do("GET", "/api/v1/pos/device", nil); res.StatusCode != 200 {
		t.Fatalf("登録した端末: %d", res.StatusCode)
	}

	// レジの端末: メニュー・注文・品切れ・呼び出し表示・SSE はできる。商品・端末の管理・調理の状態・売上はできない
	if res, _ := tablet.do("GET", base+"/catalog", nil); res.StatusCode != 200 {
		t.Fatalf("端末のメニュー: %d", res.StatusCode)
	}
	res, o := tablet.do("POST", base+"/orders", map[string]any{"id": "0193e9c8-7f00-7000-8000-0000000000d1",
		"lines": []any{map[string]any{"productId": p["id"], "qty": 1}}})
	if res.StatusCode != 201 || !strings.HasPrefix(o["id"].(string), "0193e9c8") {
		t.Fatalf("端末の注文: %d %v", res.StatusCode, o)
	}
	if res, _ := tablet.do("POST", base+"/products", map[string]any{"name": "x", "price": 1}); res.StatusCode != 401 {
		t.Fatalf("端末の商品の追加: %d", res.StatusCode)
	}
	if res, _ := tablet.do("GET", base+"/sales", nil); res.StatusCode != 401 {
		t.Fatalf("端末の売上: %d", res.StatusCode)
	}
	if res, _ := tablet.do("POST", base+"/orders/"+o["id"].(string)+"/advance", map[string]any{"to": "cooking"}); res.StatusCode != 403 {
		t.Fatalf("レジの端末の調理の状態: %d", res.StatusCode)
	}
	if res, b := tablet.do("GET", base+"/board", nil); res.StatusCode != 200 || len(b["preparing"].([]any)) != 1 {
		t.Fatalf("呼び出し表示: %d %v", res.StatusCode, b)
	}
	_, other := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "other", "name": "ほか"})
	if res, _ := tablet.do("GET", "/api/v1/pos/shops/"+other["id"].(string)+"/catalog", nil); res.StatusCode != 403 {
		t.Fatalf("ほかの店舗: %d", res.StatusCode)
	}
	sse, stop := tablet.stream(t, base+"/events", "")
	sse.next(t, "ready")
	stop()

	// キッチンの端末は調理の状態を進められる
	_, kc := mgr.do("POST", base+"/devices", map[string]any{"purpose": "kitchen", "name": "キッチン"})
	kitchen.do("POST", "/api/v1/pos/devices/pair", map[string]any{"code": kc["code"]})
	if res, _ := kitchen.do("POST", base+"/orders/"+o["id"].(string)+"/advance", map[string]any{"to": "cooking"}); res.StatusCode != 200 {
		t.Fatalf("キッチンの端末: %d", res.StatusCode)
	}

	// 一覧と取り消し → 使えなくなる。自分で外すと Cookie が消える
	res, list := mgr.do("GET", base+"/devices", nil)
	items := list["items"].([]any)
	if res.StatusCode != 200 || len(items) != 2 {
		t.Fatalf("一覧: %d %v", res.StatusCode, list)
	}
	if res, _ := tablet.do("GET", base+"/devices", nil); res.StatusCode != 401 {
		t.Fatalf("端末の一覧は見られない: %d", res.StatusCode)
	}
	if res, _ := mgr.do("DELETE", base+"/devices/"+self["id"].(string), nil); res.StatusCode != 204 {
		t.Fatalf("取り消し: %d", res.StatusCode)
	}
	if res, _ := tablet.do("GET", base+"/catalog", nil); res.StatusCode != 401 {
		t.Fatalf("取り消した端末: %d", res.StatusCode)
	}
	if res, _ := kitchen.do("DELETE", "/api/v1/pos/device", nil); res.StatusCode != 204 {
		t.Fatalf("登録を外す: %d", res.StatusCode)
	}
	if res, _ := kitchen.do("GET", base+"/orders?view=kitchen", nil); res.StatusCode != 401 {
		t.Fatalf("外した端末: %d", res.StatusCode)
	}
}
