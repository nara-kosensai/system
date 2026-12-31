package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// 領収書: 登録（明細の検算・PDF・部署）、一覧と見える範囲、PDF、確定（自分の分は別の人が確定する）、残りが足りないとき
func TestAccountingReceiptHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"acct", "member", "head", "chair"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u+"@example.test", u)
	}
	exec(`INSERT INTO users (email, name, is_admin, activated_at) VALUES ('admin@example.test', '管理者', true, now() - interval '1 hour')`)
	fy, planning := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9404, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部')`, planning)
	exec(`INSERT INTO accounting_staff (fiscal_year_id, person_id) SELECT $1, id FROM person WHERE email = 'acct@example.test'`, fy)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'head' FROM person WHERE email = 'head@example.test'`, fy, planning)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'chair' FROM person WHERE email = 'chair@example.test'`, fy, planning)
	headID := wsPersonID(t, pool, "head@example.test")

	login := func(name string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": name + "@example.test"})
		return c
	}
	acct, member, head, chair := login("acct"), login("member"), login("head"), login("chair")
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
	// PDF を送る（送った人のものになる）
	upload := func(c *client, name string) string {
		t.Helper()
		m := call(c, http.StatusCreated, "POST", "/files", map[string]any{"name": name, "contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 receipt " + name))})
		return m["id"].(string)
	}
	headPDF, acctPDF, memberPDF := upload(head, "head.pdf"), upload(acct, "acct.pdf"), upload(member, "member.pdf")

	q := "?fiscalYearId=" + fy.String()
	call(acct, http.StatusNoContent, "PUT", "/accounting/budget/sources/committee_fee", map[string]any{"fiscalYearId": fy, "totalYen": 100000})
	call(acct, http.StatusCreated, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "amountYen": 10000, "reason": "予算案"})

	item := func(name string, qty string, unit, amount int64) map[string]any {
		return map[string]any{"kind": "item", "name": name, "quantity": qty, "unitPriceYen": unit, "amountYen": amount}
	}
	// 明細つきの登録（部署は企画部、払い方は立替）
	body := func(file string, amount int64) map[string]any {
		return map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "payerPersonId": headID,
			"payee": "〇〇商店", "purchasedOn": "2026-10-01", "paymentKind": "advance", "amountYen": amount, "originalKind": "paper", "paperReceived": true,
			"fileId": file, "lines": []any{item("紙コップ", "2", 1000, 2000), map[string]any{"kind": "shipping", "name": "送料", "amountYen": amount - 2000}}}
	}

	call(member, http.StatusForbidden, "POST", "/accounting/receipts", body(memberPDF, 3000))
	first := call(head, http.StatusCreated, "POST", "/accounting/receipts", body(headPDF, 3000))["id"].(string)

	// 検算: 和が合わない・数量×単価が合わない・PDF がない・ほかの人の PDF は 400
	bad := body(acctPDF, 3000)
	bad["amountYen"] = 3100 // 明細の和（3000）と合計がずれる
	call(acct, http.StatusBadRequest, "POST", "/accounting/receipts", bad)
	bad2 := body(acctPDF, 3000)
	bad2["lines"] = []any{item("紙コップ", "2", 1000, 1500), map[string]any{"kind": "shipping", "name": "送料", "amountYen": 1500}}
	call(acct, http.StatusBadRequest, "POST", "/accounting/receipts", bad2)
	// ほかの人の PDF は、見えないので 404
	call(acct, http.StatusNotFound, "POST", "/accounting/receipts", body(memberPDF, 3000))
	call(acct, http.StatusBadRequest, "POST", "/accounting/receipts", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "payerPersonId": headID, "paymentKind": "advance", "amountYen": 100, "originalKind": "paper", "lines": []any{}, "fileId": acctPDF})

	// 提出: 登録した本人だけ。提出すると確認待ちになる。二度目は 409
	call(acct, http.StatusForbidden, "POST", "/accounting/receipts/"+first+"/submit"+q, nil)
	if got := call(head, http.StatusOK, "POST", "/accounting/receipts/"+first+"/submit"+q, nil); got["status"] != "submitted" {
		t.Fatalf("提出したら確認待ちのはず: %v", got)
	}
	call(head, http.StatusConflict, "POST", "/accounting/receipts/"+first+"/submit"+q, nil)
	// 下書きは確定も差し戻しもできない（提出してから）
	draftOnly := call(head, http.StatusCreated, "POST", "/accounting/receipts", body(upload(head, "draft.pdf"), 3000))["id"].(string)
	call(acct, http.StatusConflict, "POST", "/accounting/receipts/"+draftOnly+"/confirm"+q, nil)
	call(acct, http.StatusConflict, "POST", "/accounting/receipts/"+draftOnly+"/return"+q, map[string]any{"reason": "下書き"})

	// 会計が自分で登録したもの（chair が確定する）
	ownBody := body(acctPDF, 3000)
	ownBody["payee"] = "△△商店"
	own := call(acct, http.StatusCreated, "POST", "/accounting/receipts", ownBody)["id"].(string)
	call(acct, http.StatusOK, "POST", "/accounting/receipts/"+own+"/submit"+q, nil)

	// 一覧: 会計は全部、部長は自分の部署の分（企画部）
	if items := call(acct, http.StatusOK, "GET", "/accounting/receipts"+q, nil)["items"].([]any); len(items) != 3 {
		t.Fatalf("会計は 3 件見えるはず: %v", items)
	}
	if items := call(head, http.StatusOK, "GET", "/accounting/receipts"+q, nil)["items"].([]any); len(items) != 3 {
		t.Fatalf("部長は自分の部署の 3 件見えるはず: %v", items)
	}
	call(member, http.StatusForbidden, "GET", "/accounting/receipts"+q, nil)

	// 同じ PDF の領収書は提出できない（二重登録）
	dupe := call(head, http.StatusCreated, "POST", "/accounting/receipts", body(headPDF, 3000))["id"].(string)
	call(head, http.StatusConflict, "POST", "/accounting/receipts/"+dupe+"/submit"+q, nil)
	if got := call(head, http.StatusOK, "GET", "/accounting/receipts/"+dupe+q, nil); len(got["duplicateOf"].([]any)) < 1 {
		t.Fatalf("二重登録の候補が出ていない: %v", got)
	}

	// 同じ購入先・日付・金額だけなら止めない。提出でき、相手の領収書への候補が出る
	sameBody := call(head, http.StatusCreated, "POST", "/accounting/receipts", body(upload(head, "same-body.pdf"), 3000))["id"].(string)
	if got := call(head, http.StatusOK, "POST", "/accounting/receipts/"+sameBody+"/submit"+q, nil); got["status"] != "submitted" {
		t.Fatalf("購入先・日付・金額だけの重なりは止めないはず: %v", got)
	}
	if got := call(head, http.StatusOK, "GET", "/accounting/receipts/"+sameBody+q, nil); len(got["duplicateOf"].([]any)) < 1 {
		t.Fatalf("重なりの候補が出ていない: %v", got)
	}

	// 1件（明細つき・PDF の id）
	one := call(head, http.StatusOK, "GET", "/accounting/receipts/"+first+q, nil)
	if lines := one["lines"].([]any); len(lines) != 2 || one["fileId"] != headPDF {
		t.Fatalf("1件の明細か PDF が違う: %v", one)
	}

	// PDF: 見られる人だけ読める。役割のない人は 403
	pdf := wsCall(t, acct, "GET", "/api/v1/accounting/receipts/"+first+"/pdf"+q, nil, nil)
	if pdf.status != http.StatusOK || !strings.Contains(string(pdf.body), "%PDF-1.4 receipt head.pdf") {
		t.Fatalf("PDF が読めない: %d %s", pdf.status, pdf.body)
	}
	if r := wsCall(t, member, "GET", "/api/v1/accounting/receipts/"+first+"/pdf"+q, nil, nil); r.status != http.StatusForbidden {
		t.Fatalf("役割のない人の PDF は 403 のはず: %d", r.status)
	}

	// 確定: 部長の分は会計が確定する。番号は 1
	if c := call(acct, http.StatusOK, "POST", "/accounting/receipts/"+first+"/confirm"+q, nil); c["receiptNo"] != float64(1) {
		t.Fatalf("1 件目の番号は 1 のはず: %v", c)
	}
	call(acct, http.StatusConflict, "POST", "/accounting/receipts/"+first+"/confirm"+q, nil)
	// 自分が登録したものは、自分では確定できない（403）。委員長は会計の分を確定できる
	call(acct, http.StatusForbidden, "POST", "/accounting/receipts/"+own+"/confirm"+q, nil)
	call(head, http.StatusForbidden, "POST", "/accounting/receipts/"+own+"/confirm"+q, nil)
	if c := call(chair, http.StatusOK, "POST", "/accounting/receipts/"+own+"/confirm"+q, nil); c["receiptNo"] != float64(2) {
		t.Fatalf("委員長が確定した番号は 2 のはず: %v", c)
	}

	// 残り（10000 − 3000 − 3000 = 4000）を超える領収書は確定できない（融通へ）
	big := call(head, http.StatusCreated, "POST", "/accounting/receipts", func() map[string]any {
		b := body(upload(head, "big.pdf"), 99999)
		b["lines"] = []any{map[string]any{"kind": "shipping", "name": "大きい買い物", "amountYen": 99999}}
		return b
	}())["id"].(string)
	call(head, http.StatusOK, "POST", "/accounting/receipts/"+big+"/submit"+q, nil)
	call(acct, http.StatusConflict, "POST", "/accounting/receipts/"+big+"/confirm"+q, nil)

	// 明細ごとの部署（pr は別の部署）: 保存して 1 件で読める
	prDept := uuid.New()
	exec(`INSERT INTO department (id, name) VALUES ($1, '広報部')`, prDept)
	split := body(acctPDF, 3000)
	split["lines"] = []any{map[string]any{"kind": "item", "name": "ポスター", "quantity": "1", "unitPriceYen": 1000, "amountYen": 1000, "deptId": prDept.String()},
		map[string]any{"kind": "shipping", "name": "送料", "amountYen": 2000}}
	sid := call(acct, http.StatusCreated, "POST", "/accounting/receipts", split)["id"].(string)
	if ls := call(acct, http.StatusOK, "GET", "/accounting/receipts/"+sid+q, nil)["lines"].([]any); ls[0].(map[string]any)["deptId"] != prDept.String() {
		t.Fatalf("明細の部署が残っていない: %v", ls)
	}

	// 下書き: PDF と基本の項目だけで登録できる。明細がなければ確定できない
	basics := map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "payerPersonId": headID,
		"paymentKind": "advance", "originalKind": "pdf", "fileId": headPDF}
	dr := call(head, http.StatusCreated, "POST", "/accounting/receipts", basics)["id"].(string)
	// 基本の項目だけでは提出できない（明細・購入先・日付・金額が要る）
	call(head, http.StatusBadRequest, "POST", "/accounting/receipts/"+dr+"/submit"+q, nil)
	drPDF := upload(head, "dr.pdf")
	drBody := body(drPDF, 3000)
	drBody["payee"] = "□□商店"
	call(head, http.StatusNoContent, "PUT", "/accounting/receipts/"+dr, drBody)
	call(head, http.StatusOK, "POST", "/accounting/receipts/"+dr+"/submit"+q, nil)
	// 読み取り: 鍵がなければ使えない（手で入力へ）。ほかの人には見えない
	call(head, http.StatusServiceUnavailable, "POST", "/accounting/receipts/"+dr+"/read"+q, nil)
	call(acct, http.StatusForbidden, "POST", "/accounting/receipts/"+dr+"/read"+q, nil)
	call(member, http.StatusForbidden, "POST", "/accounting/receipts/"+dr+"/read"+q, nil)
	// 会計が理由つきで差し戻す。差し戻し中は確定できず、直すと確認待ちに戻る
	call(member, http.StatusForbidden, "POST", "/accounting/receipts/"+dr+"/return"+q, map[string]any{"reason": "宛名が違う"})
	call(acct, http.StatusNoContent, "POST", "/accounting/receipts/"+dr+"/return"+q, map[string]any{"reason": "宛名が違う"})
	call(acct, http.StatusConflict, "POST", "/accounting/receipts/"+dr+"/confirm"+q, nil)
	if got := call(head, http.StatusOK, "GET", "/accounting/receipts/"+dr+q, nil); got["status"] != "returned" || got["returnReason"] != "宛名が違う" {
		t.Fatalf("差し戻しの状態が違う: %v", got)
	}
	call(member, http.StatusNotFound, "PUT", "/accounting/receipts/"+dr, drBody)
	call(head, http.StatusNoContent, "PUT", "/accounting/receipts/"+dr, drBody)
	if got := call(head, http.StatusOK, "GET", "/accounting/receipts/"+dr+q, nil); got["status"] != "draft" || got["returnReason"] != nil {
		t.Fatalf("直したあとは下書きに戻るはず: %v", got)
	}
	call(acct, http.StatusConflict, "POST", "/accounting/receipts/"+dr+"/confirm"+q, nil)
	call(head, http.StatusOK, "POST", "/accounting/receipts/"+dr+"/submit"+q, nil)
	if c := call(acct, http.StatusOK, "POST", "/accounting/receipts/"+dr+"/confirm"+q, nil); c["receiptNo"] == nil {
		t.Fatalf("直したものは確定できるはず: %v", c)
	}

	// 原本を受け取った: 会計の担当だけ。紙の原本の領収書だけ（PDF の原本は 400）
	call(head, http.StatusForbidden, "POST", "/accounting/receipts/"+first+"/paper-received"+q, map[string]any{"received": false})
	if got := call(acct, http.StatusOK, "POST", "/accounting/receipts/"+first+"/paper-received"+q, map[string]any{"received": false}); got["paperReceived"] != false {
		t.Fatalf("原本の受け取りを残せていない: %v", got)
	}

	// 宛名と書類の種類は保存して、画面に出る
	ab := body(upload(head, "addr.pdf"), 1000)
	ab["payee"], ab["addressee"], ab["documentKind"] = "宛名店", "学生会 御中", "invoice"
	ab["lines"] = []any{map[string]any{"kind": "item", "name": "看板", "quantity": "1", "unitPriceYen": 1000, "amountYen": 1000}}
	ab["originalKind"] = "pdf"
	aid := call(head, http.StatusCreated, "POST", "/accounting/receipts", ab)["id"].(string)
	if got := call(head, http.StatusOK, "GET", "/accounting/receipts/"+aid+q, nil); got["addressee"] != "学生会 御中" || got["documentKind"] != "invoice" {
		t.Fatalf("宛名か書類の種類が保存されていない: %v", got)
	}
	call(acct, http.StatusBadRequest, "POST", "/accounting/receipts/"+aid+"/paper-received"+q, map[string]any{"received": true})

	// 立替えた人ごとの合計: 会計だけ。下書きと差し戻しは含まない
	call(head, http.StatusForbidden, "GET", "/accounting/advances"+q, nil)
	adv := call(acct, http.StatusOK, "GET", "/accounting/advances"+q, nil)["items"].([]any)
	if len(adv) == 0 {
		t.Fatalf("立替の合計が出ていない")
	}
	for _, it := range adv {
		if it.(map[string]any)["receiptCount"].(float64) < 1 {
			t.Fatalf("件数が 0 の人は出ないはず: %v", it)
		}
	}

	// 後援会の現金: 会計の担当だけが記録し、部署ごとに出る。部長は見られず、0 円は 400
	call(head, http.StatusForbidden, "POST", "/accounting/cash-funds/receipts"+q, map[string]any{"deptId": planning, "amountYen": 5000, "receivedOn": "2026-10-02"})
	call(acct, http.StatusBadRequest, "POST", "/accounting/cash-funds/receipts"+q, map[string]any{"deptId": planning, "amountYen": 0, "receivedOn": "2026-10-02"})
	call(acct, http.StatusNoContent, "POST", "/accounting/cash-funds/receipts"+q, map[string]any{"deptId": planning, "amountYen": 5000, "receivedOn": "2026-10-02"})
	call(head, http.StatusForbidden, "GET", "/accounting/cash-funds"+q, nil)
	found := false
	for _, it := range call(acct, http.StatusOK, "GET", "/accounting/cash-funds"+q, nil)["items"].([]any) {
		m := it.(map[string]any)
		if m["deptId"] == planning.String() {
			found = true
			if m["receivedYen"] != float64(5000) || m["remainingYen"] != float64(5000) {
				t.Fatalf("受け取った現金が合わない: %v", m)
			}
		}
	}
	if !found {
		t.Fatalf("企画部の後援会の現金が出ていない")
	}

	// 提出: 立替の確定済みで、紙の原本があるものだけ選べる（振込先は関係ない）。1枚は1つの提出だけ
	call(acct, http.StatusCreated, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "amountYen": 20000, "reason": "追加"})
	memberID := wsPersonID(t, pool, "member@example.test").String()
	mb := map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "payerPersonId": memberID,
		"payee": "△△商店", "purchasedOn": "2026-10-03", "paymentKind": "advance", "amountYen": 3000, "originalKind": "paper", "paperReceived": true,
		"fileId": upload(acct, "member-receipt.pdf"), "lines": []any{item("ペン", "3", 1000, 3000)}}
	mbID := call(acct, http.StatusCreated, "POST", "/accounting/receipts", mb)["id"].(string)
	call(acct, http.StatusOK, "POST", "/accounting/receipts/"+mbID+"/submit"+q, nil)
	call(chair, http.StatusOK, "POST", "/accounting/receipts/"+mbID+"/confirm"+q, nil)
	call(head, http.StatusForbidden, "GET", "/accounting/submissions/candidates"+q, nil)
	eligible := false
	for _, c := range call(acct, http.StatusOK, "GET", "/accounting/submissions/candidates"+q, nil)["items"].([]any) {
		m := c.(map[string]any)
		if m["id"] == mbID && m["eligible"] == true {
			eligible = true
		}
		if m["id"] == first && m["eligible"] != false {
			t.Fatalf("確定していない・原本が届いていない領収書は選べないはず: %v", m)
		}
	}
	if !eligible {
		t.Fatalf("確定済みで原本がある領収書が選べない")
	}
	call(head, http.StatusForbidden, "POST", "/accounting/submissions"+q, map[string]any{"receiptIds": []string{mbID}})
	call(acct, http.StatusBadRequest, "POST", "/accounting/submissions"+q, map[string]any{"receiptIds": []string{}})
	call(acct, http.StatusBadRequest, "POST", "/accounting/submissions"+q, map[string]any{"receiptIds": []string{first}})
	sub := call(acct, http.StatusCreated, "POST", "/accounting/submissions"+q, map[string]any{"title": "7月の立替", "receiptIds": []string{mbID}})["id"].(string)
	call(acct, http.StatusBadRequest, "POST", "/accounting/submissions"+q, map[string]any{"receiptIds": []string{mbID}})
	call(head, http.StatusForbidden, "GET", "/accounting/submissions"+q, nil)
	rows := call(acct, http.StatusOK, "GET", "/accounting/submissions"+q, nil)["items"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["receiptCount"] != float64(1) || rows[0].(map[string]any)["amountYen"] != float64(3000) {
		t.Fatalf("提出の一覧が合わない: %v", rows)
	}
	// 詳細: 領収書と立替えた人ごとの金額。作成中は編集できる（振込日・題・領収書）
	call(head, http.StatusForbidden, "GET", "/accounting/submissions/"+sub+q, nil)
	det := call(acct, http.StatusOK, "GET", "/accounting/submissions/"+sub+q, nil)
	if len(det["receipts"].([]any)) != 1 || len(det["payees"].([]any)) != 1 || det["recorded"] != false {
		t.Fatalf("提出の詳細が合わない: %v", det)
	}
	call(head, http.StatusForbidden, "PUT", "/accounting/submissions/"+sub+q, map[string]any{"title": "変更", "payOn": "2026-10-20", "receiptIds": []string{mbID}})
	call(acct, http.StatusBadRequest, "PUT", "/accounting/submissions/"+sub+q, map[string]any{"title": "変更", "payOn": "2026/10/20", "receiptIds": []string{mbID}})
	call(acct, http.StatusBadRequest, "PUT", "/accounting/submissions/"+sub+q, map[string]any{"title": "変更", "payOn": "2026-10-20", "receiptIds": []string{first}})
	call(acct, http.StatusNoContent, "PUT", "/accounting/submissions/"+sub+q, map[string]any{"title": "9月の立替", "payOn": "2026-10-20", "receiptIds": []string{mbID}})
	if r := call(acct, http.StatusOK, "GET", "/accounting/submissions"+q, nil)["items"].([]any); r[0].(map[string]any)["payOn"] != "2026-10-20" || r[0].(map[string]any)["title"] != "9月の立替" {
		t.Fatalf("振込日と題が一覧に出ない: %v", r)
	}
	call(head, http.StatusForbidden, "POST", "/accounting/submissions/"+sub+"/record"+q, nil)
	call(acct, http.StatusNoContent, "POST", "/accounting/submissions/"+sub+"/record"+q, nil)
	call(acct, http.StatusConflict, "POST", "/accounting/submissions/"+sub+"/record"+q, nil)
	if r := call(acct, http.StatusOK, "GET", "/accounting/submissions"+q, nil)["items"].([]any); r[0].(map[string]any)["recorded"] != true {
		t.Fatalf("記録した提出が記録ずみになっていない: %v", r)
	}
	// PDF の変換サービスは試験では未設定なので 503。権限は会計の担当だけ
	call(head, http.StatusForbidden, "GET", "/accounting/submissions/"+sub+"/statement"+q, nil)
	call(acct, http.StatusServiceUnavailable, "GET", "/accounting/submissions/"+sub+"/statement"+q, nil)
	call(acct, http.StatusServiceUnavailable, "GET", "/accounting/submissions/"+sub+"/payee-amounts"+q, nil)
	call(head, http.StatusForbidden, "GET", "/accounting/submissions/"+sub+"/numbered-receipts"+q, nil)
	call(head, http.StatusForbidden, "GET", "/accounting/submissions/"+sub+"/slip-copy"+q, nil)
	// 支出伝票は後援会援助金の提出だけ。学生会費の提出は拒む
	call(acct, http.StatusConflict, "GET", "/accounting/submissions/"+sub+"/slip-copy"+q, nil)
	call(acct, http.StatusServiceUnavailable, "GET", "/accounting/submissions/"+sub+"/numbered-receipts"+q, nil)

	// 後援会の現金の精算: 会計の担当だけ。1回だけ、戻す額は受け取った額（確定した領収書はない）
	settle := "/accounting/cash-funds/" + planning.String() + "/settle" + q
	call(head, http.StatusForbidden, "POST", settle, map[string]any{"returnedOn": "2026-10-31"})
	call(acct, http.StatusBadRequest, "POST", settle, map[string]any{"returnedOn": "2026/10/31"})
	call(acct, http.StatusNoContent, "POST", settle, map[string]any{"returnedOn": "2026-10-31"})
	call(acct, http.StatusConflict, "POST", settle, map[string]any{"returnedOn": "2026-10-31"})
	for _, it := range call(acct, http.StatusOK, "GET", "/accounting/cash-funds"+q, nil)["items"].([]any) {
		m := it.(map[string]any)
		if m["deptId"] == planning.String() && (m["settled"] != true || m["returnedYen"] != float64(5000) || m["returnedOn"] != "2026-10-31") {
			t.Fatalf("精算が出ていない: %v", m)
		}
	}

	// 預り金の様式2（支出依頼書）: 受け取った額・使った額・戻入額だけ入る。役割がなければ 403
	formPath := "/accounting/cash-funds/" + planning.String() + "/form" + q
	if r := wsCall(t, head, "GET", "/api/v1"+formPath, nil, nil); r.status != http.StatusForbidden {
		t.Fatalf("様式2: 部長が出せてしまう: %d", r.status)
	}
	fr := wsCall(t, acct, "GET", "/api/v1"+formPath, nil, nil)
	if fr.status != http.StatusOK {
		t.Fatalf("様式2: %d %s", fr.status, fr.body)
	}
	xf, err := excelize.OpenReader(bytes.NewReader(fr.body))
	if err != nil {
		t.Fatalf("様式2の Excel が開けない: %v", err)
	}
	if v, _ := xf.GetCellValue("支出依頼書（様式2）", "P10", excelize.Options{RawCellValue: true}); v != "5000" {
		t.Fatalf("精算の概算額（P10）: %q", v)
	}
	if v, _ := xf.GetCellValue("支出依頼書（様式2）", "P12", excelize.Options{RawCellValue: true}); v != "5000" {
		t.Fatalf("戻入額（P12）: %q", v)
	}
	_ = xf.Close()

	// 預り金の様式1〜3の空の Excel: 部長は出せない。3シート
	if r := wsCall(t, head, "GET", "/api/v1/accounting/yokarikin-form/blank"+q, nil, nil); r.status != http.StatusForbidden {
		t.Fatalf("様式の空: 部長が出せてしまう: %d", r.status)
	}
	br := wsCall(t, acct, "GET", "/api/v1/accounting/yokarikin-form/blank"+q, nil, nil)
	if br.status != http.StatusOK {
		t.Fatalf("様式の空: %d", br.status)
	}
	bx, err := excelize.OpenReader(bytes.NewReader(br.body))
	if err != nil {
		t.Fatalf("様式の空が開けない: %v", err)
	}
	if n := len(bx.GetSheetList()); n != 3 {
		t.Fatalf("様式の空のシート数: %d", n)
	}
	_ = bx.Close()

	// 様式2を件名と概算の内訳で出す。内訳の合計が受け取った額（5000）と合わないと 400
	fp := "/api/v1/accounting/cash-funds/" + planning.String() + "/form" + q
	if r := wsCall(t, acct, "POST", fp, nil, map[string]any{"mode": "estimate", "title": "備品代", "estimates": []any{map[string]any{"name": "紙", "amountYen": 1000}}}); r.status != http.StatusBadRequest {
		t.Fatalf("様式2: 内訳の合計が合わないのに通った: %d", r.status)
	}
	frm := wsCall(t, acct, "POST", fp, nil, map[string]any{"mode": "estimate", "title": "備品代", "estimates": []any{map[string]any{"name": "紙", "amountYen": 3000}, map[string]any{"name": "ペン", "amountYen": 2000}}})
	if frm.status != http.StatusOK {
		t.Fatalf("様式2（内訳つき）: %d", frm.status)
	}
	frx, err := excelize.OpenReader(bytes.NewReader(frm.body))
	if err != nil {
		t.Fatalf("様式2が開けない: %v", err)
	}
	if v, _ := frx.GetCellValue("支出依頼書（様式2）", "B16"); v != "ペン" {
		t.Fatalf("様式2の内訳（B16）: %q", v)
	}
	if v, _ := frx.GetCellValue("支出依頼書（様式2）", "C10"); v != "備品代" {
		t.Fatalf("様式2の件名（C10）: %q", v)
	}
	_ = frx.Close()

	// 様式1・3: 入れた値で埋める。部長は出せない。入力が足りないと 400
	tr := "/api/v1/accounting/yokarikin-form/transfer" + q
	trBody := map[string]any{"date": "2026-10-05", "count": 2, "amountYen": 5000}
	if r := wsCall(t, head, "POST", tr, nil, trBody); r.status != http.StatusForbidden {
		t.Fatalf("様式1: 部長が出せてしまう: %d", r.status)
	}
	if r := wsCall(t, acct, "POST", tr, nil, map[string]any{"date": "2026-10-05", "count": 0, "amountYen": 5000}); r.status != http.StatusBadRequest {
		t.Fatalf("様式1: 回数が0なのに通った: %d", r.status)
	}
	trr := wsCall(t, acct, "POST", tr, nil, trBody)
	if trr.status != http.StatusOK {
		t.Fatalf("様式1: %d", trr.status)
	}
	tx, err := excelize.OpenReader(bytes.NewReader(trr.body))
	if err != nil {
		t.Fatalf("様式1が開けない: %v", err)
	}
	if v, _ := tx.GetCellValue("振替依頼書（様式1）", "B15", excelize.Options{RawCellValue: true}); v != "5000" {
		t.Fatalf("様式1の振替額（B15）: %q", v)
	}
	if v, _ := tx.GetCellValue("振替依頼書（様式1）", "S7"); v != "令和8年10月5日" {
		t.Fatalf("様式1の日付（S7）: %q", v)
	}
	if v, _ := tx.GetCellValue("振替依頼書（様式1）", "C12"); v != "高専祭運営費振替（\u30002\u3000）回目" {
		t.Fatalf("様式1の件名（C12）: %q", v)
	}
	_ = tx.Close()

	iv := "/api/v1/accounting/yokarikin-form/invoice" + q
	ivBody := map[string]any{"date": "2026-10-05", "title": "備品", "billedYen": 3000, "feeYen": 0, "payee": "購入店", "byTransfer": false}
	if r := wsCall(t, head, "POST", iv, nil, ivBody); r.status != http.StatusForbidden {
		t.Fatalf("様式3: 部長が出せてしまう: %d", r.status)
	}
	ivr := wsCall(t, acct, "POST", iv, nil, ivBody)
	if ivr.status != http.StatusOK {
		t.Fatalf("様式3: %d", ivr.status)
	}
	ix, err := excelize.OpenReader(bytes.NewReader(ivr.body))
	if err != nil {
		t.Fatalf("様式3が開けない: %v", err)
	}
	if v, _ := ix.GetCellValue("支出依頼書請求書払（様式3）", "C16", excelize.Options{RawCellValue: true}); v != "3000" {
		t.Fatalf("様式3の請求額（C16）: %q", v)
	}
	if v, _ := ix.GetCellValue("支出依頼書請求書払（様式3）", "K31"); v != "○" {
		t.Fatalf("様式3の現金払の○（K31）: %q", v)
	}
	_ = ix.Close()

	// 決算: 部長は見られない。部署の予算の合計は財源の額（未配当を含む）と合う
	closing := "/accounting/closing" + q
	call(head, http.StatusForbidden, "GET", closing, nil)
	cl := call(acct, http.StatusOK, "GET", closing, nil)
	srcs := cl["sources"].([]any)
	if len(srcs) != 3 {
		t.Fatalf("決算の財源: %d", len(srcs))
	}
	for _, sv := range srcs {
		m := sv.(map[string]any)
		var sum float64
		for _, dv := range m["depts"].([]any) {
			sum += dv.(map[string]any)["budgetYen"].(float64)
		}
		if sum != m["budgetYen"].(float64) {
			t.Fatalf("決算: 部署の予算の合計（%v）と財源の額（%v）が合わない: %v", sum, m["budgetYen"], m["label"])
		}
	}
	// 確定した領収書の一覧（Excel）。部長は出せない。PDF は Gotenberg がないとき 503
	if r := wsCall(t, head, "GET", "/api/v1/accounting/closing/spends"+q, nil, nil); r.status != http.StatusForbidden {
		t.Fatalf("決算の Excel: 部長が出せてしまう: %d", r.status)
	}
	sr := wsCall(t, acct, "GET", "/api/v1/accounting/closing/spends"+q, nil, nil)
	if sr.status != http.StatusOK {
		t.Fatalf("決算の Excel: %d %s", sr.status, sr.body)
	}
	sx, err := excelize.OpenReader(bytes.NewReader(sr.body))
	if err != nil {
		t.Fatalf("決算の Excel が開けない: %v", err)
	}
	if v, _ := sx.GetCellValue("支出の一覧", "A1"); v != "番号" {
		t.Fatalf("決算の Excel の見出し: %q", v)
	}
	_ = sx.Close()
	call(acct, http.StatusServiceUnavailable, "GET", "/accounting/closing/pdf"+q, nil)

	// 見込み: 下書きは見込みに出る
	if !strings.Contains(fmt.Sprint(call(acct, http.StatusOK, "GET", "/accounting/budget"+q, nil)), "pendingYen") {
		t.Fatalf("予算に見込みが出ていない")
	}

	// 削除: 登録した本人だけ。下書きと差し戻しは消せて、提出したもの（確認待ち・確定）は消せない
	delBody := body(upload(head, "delete.pdf"), 3000)
	delBody["payee"] = "消す商店"
	del := call(head, http.StatusCreated, "POST", "/accounting/receipts", delBody)["id"].(string)
	call(member, http.StatusForbidden, "DELETE", "/accounting/receipts/"+del+q, nil)
	call(acct, http.StatusForbidden, "DELETE", "/accounting/receipts/"+del+q, nil)
	canDelete := func(c *client, id string) any {
		t.Helper()
		return call(c, http.StatusOK, "GET", "/accounting/receipts/"+id+q, nil)["canDelete"]
	}
	if canDelete(head, del) != true || canDelete(acct, del) != false {
		t.Fatal("下書きを削除できるのは、登録した本人だけのはず")
	}
	call(head, http.StatusOK, "POST", "/accounting/receipts/"+del+"/submit"+q, nil)
	if canDelete(head, del) != false {
		t.Fatal("提出したら削除できないはず")
	}
	if got := call(head, http.StatusConflict, "DELETE", "/accounting/receipts/"+del+q, nil); !strings.Contains(fmt.Sprint(got), "receipt-not-deletable") {
		t.Fatalf("削除できない理由が違う: %v", got)
	}
	call(head, http.StatusConflict, "DELETE", "/accounting/receipts/"+dr+q, nil) // 確定
	// 確認待ちは、保存し直して下書きに戻すこともできない（戻せると、削除できてしまう）
	if got := call(head, http.StatusConflict, "PUT", "/accounting/receipts/"+del, delBody); !strings.Contains(fmt.Sprint(got), "receipt-not-editable") {
		t.Fatalf("直せない理由が違う: %v", got)
	}
	if got := call(head, http.StatusOK, "GET", "/accounting/receipts/"+del+q, nil); got["status"] != "submitted" {
		t.Fatalf("確認待ちのままのはず: %v", got)
	}
	call(acct, http.StatusNoContent, "POST", "/accounting/receipts/"+del+"/return"+q, map[string]any{"reason": "二重"})
	call(head, http.StatusNoContent, "DELETE", "/accounting/receipts/"+del+q, nil)
	call(head, http.StatusNotFound, "GET", "/accounting/receipts/"+del+q, nil)
	call(head, http.StatusNotFound, "DELETE", "/accounting/receipts/"+del+q, nil)
	call(head, http.StatusNoContent, "DELETE", "/accounting/receipts/"+draftOnly+q, nil) // 下書き
}
