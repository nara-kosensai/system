package app_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// rawGET は JSON ではない応答（CSV）を読む。
func rawGET(t *testing.T, c *client, path string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", c.ts.URL+path, nil)
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// TestPOSSalesExportsAndSignageHTTP は CSV の出力（店長・委員会）、サイネージの端末の売れた数の経路を確かめる（21-FR-62・63・73）。
func TestPOSSalesExportsAndSignageHTTP(t *testing.T) {
	env := posAuthServer(t)
	ts, exec := env.pos, func(sql string, args ...any) { env.exec(t, sql, args...) }
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('mgr@example.test', '店長', now() - interval '1 hour')`)
	admin, mgr, sign, nobody := newClient(t, ts), newClient(t, ts), newClient(t, ts), newClient(t, ts)
	env.signIn(t, admin, "admin@example.test")
	_, me := env.signIn(t, mgr, "mgr@example.test")
	_, shop := admin.do("POST", "/api/v1/pos/shops", map[string]any{"code": "yakisoba-x", "name": "焼きそば店"})
	base := "/api/v1/pos/shops/" + shop["id"].(string)
	admin.do("PUT", base+"/members/"+me["id"].(string), map[string]any{"role": "manager"})
	mgr.doH("PATCH", base, map[string]any{"status": "open"}, map[string]string{"If-Match": "1"})
	_, p := mgr.do("POST", base+"/products", map[string]any{"name": "焼きそば", "price": 300})
	if res, o := mgr.do("POST", base+"/orders", map[string]any{"id": "0193e9c8-7f00-7000-8000-0000000000e1",
		"lines": []any{map[string]any{"productId": p["id"], "qty": 2}}}); res.StatusCode != 201 {
		t.Fatalf("注文: %d %v", res.StatusCode, o)
	}

	// 店長は CSV を出せない（委員会だけ。21-FR-62）。画面の売上は見られる
	if res, _ := rawGET(t, mgr, base+"/sales.csv"); res.StatusCode != 403 {
		t.Errorf("店長の店舗の CSV: %d", res.StatusCode)
	}
	if res, _ := rawGET(t, mgr, base+"/sales"); res.StatusCode != 200 {
		t.Errorf("店長の売上の表示: %d", res.StatusCode)
	}
	// 委員会の店舗の CSV: BOM・見出し・商品の行・合計の行
	res, body := rawGET(t, admin, base+"/sales.csv")
	if res.StatusCode != 200 || !strings.HasPrefix(body, "\ufeffdate,product,quantity,sales\r\n") ||
		!strings.Contains(body, ",焼きそば,2,600\r\n") || !strings.Contains(body, ",合計,2,600\r\n") {
		t.Fatalf("店舗の CSV: %d %q", res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type: %s", ct)
	}
	// 委員会の全店舗の CSV と JSON
	res, all := rawGET(t, admin, "/api/v1/pos/sales.csv")
	if res.StatusCode != 200 || !strings.HasPrefix(all, "\ufeffdate,shop_name,orders,sales\r\n") ||
		!strings.Contains(all, ",焼きそば店,1,600\r\n") || !strings.Contains(all, ",全店舗の合計,1,600\r\n") {
		t.Fatalf("全店舗の CSV: %d %q", res.StatusCode, all)
	}
	if res, _ := rawGET(t, mgr, "/api/v1/pos/sales.csv"); res.StatusCode != 403 {
		t.Errorf("店長は全店舗の CSV を見られない: %d", res.StatusCode)
	}
	if res, _ := rawGET(t, nobody, base+"/sales.csv"); res.StatusCode != 401 {
		t.Errorf("未ログインの CSV: %d", res.StatusCode)
	}
	if res, js := rawGET(t, admin, "/api/v1/pos/sales"); res.StatusCode != 200 || !strings.HasPrefix(js, "[{") ||
		!strings.Contains(js, `"name":"焼きそば店"`) || !strings.Contains(js, `"totalSales":600`) {
		t.Fatalf("全店舗の JSON: %d %s", res.StatusCode, js)
	}

	// サイネージの端末: 用途 signage で登録し、売れた数だけを返す
	_, pc := mgr.do("POST", base+"/devices", map[string]any{"purpose": "signage", "name": "看板"})
	if pc["code"] == nil {
		t.Fatalf("サイネージの登録コード: %v", pc)
	}
	if res, _ := rawGET(t, nobody, "/api/v1/pos/device/signage"); res.StatusCode != 404 {
		t.Fatalf("端末でない要求: %d", res.StatusCode)
	}
	if res, self := sign.do("POST", "/api/v1/pos/devices/pair", map[string]any{"code": pc["code"]}); res.StatusCode != 201 || self["purpose"] != "signage" {
		t.Fatalf("サイネージの登録: %d %v", res.StatusCode, self)
	}
	res3, sg := sign.do("GET", "/api/v1/pos/device/signage", nil)
	if res3.StatusCode != 200 {
		t.Fatalf("サイネージ: %d %v", res3.StatusCode, sg)
	}
	items := sg["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["qty"] != float64(2) || items[0].(map[string]any)["name"] != "焼きそば" {
		t.Fatalf("売れた数: %v", sg)
	}
	for k := range items[0].(map[string]any) {
		if k != "productId" && k != "name" && k != "qty" {
			t.Errorf("サイネージに金額などが出ている: %s", k)
		}
	}
	if _, has := sg["total"]; has {
		t.Errorf("サイネージに総売上高: %v", sg)
	}
	// サイネージの端末は、ほかの操作（メニュー・注文）には使えない（用途の外）
	if res, _ := sign.do("GET", base+"/catalog", nil); res.StatusCode != 403 {
		t.Errorf("サイネージの端末のメニュー: %d", res.StatusCode)
	}
}
