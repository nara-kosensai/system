package app_test

import (
	"strings"
	"testing"
)

// 提出前の確認の宣誓（11-FR-85）を HTTP で最初から最後まで通す。
// 代表者は二つの宣誓、担当教員は一つの宣誓に、両方とも同意しないと確認できない。

const (
	pledgeRepExplain = "この届について、担当教員に十分な説明をし、確認を得ています。"
	pledgeRepRules   = "私は、教員への説明が十分でなく、確認を得られていないことが発覚した場合、出店取り消し等の指示に従います。"
	pledgeTeacher    = "担当教員として、届の内容を確認しました。"
)

func pledgeSettings() map[string]any {
	return map[string]any{
		"confirmRoles": []string{"representative", "supervising_teacher"},
		"confirmPledges": []any{
			map[string]any{"role": "representative", "statements": []string{pledgeRepExplain, pledgeRepRules}},
			map[string]any{"role": "supervising_teacher", "statements": []string{pledgeTeacher}},
		},
	}
}

func TestPledgesHTTP(t *testing.T) {
	w := newReviseWorld(t)
	req, v1 := w.publish("販売届", obj(map[string]any{"name": text("名前"), "memo": text("備考")}), pledgeSettings(), nil)
	s1 := w.submission(req, w.p1)

	// 宣誓の設定は確認の役割にあるものだけ（役割のない宣誓は不正）
	bad := w.settings("販売届", v1, map[string]any{"confirmRoles": []string{"representative"},
		"confirmPledges": []any{map[string]any{"role": "supervising_teacher", "statements": []string{"x"}}}})
	w.call(w.admin, 400, "POST", "/fiscal-years/"+w.fy.String()+"/requirements", 0, bad)

	d := w.call(w.rep, 200, "PUT", "/submissions/"+s1+"/draft", 1, map[string]any{"data": map[string]any{"name": "焼きそば", "memo": "火気"}})
	d = w.call(w.rep, 200, "POST", "/submissions/"+s1+"/confirmation/start", versionOf(d), nil)

	// 同意しない・足りない同意は 409 pledges-required
	pledgesRequired := func(e map[string]any) {
		t.Helper()
		if !strings.HasSuffix(e["type"].(string), "pledges-required") {
			t.Fatalf("宣誓の不足: %v", e)
		}
	}
	pledgesRequired(w.call(w.rep, 409, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d), nil))
	pledgesRequired(w.call(w.rep, 409, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d),
		map[string]any{"pledges": []string{pledgeRepExplain}}))
	// 担当教員の宣誓は、代表者の宣誓に同意しても足りない
	pledgesRequired(w.call(w.teacher, 409, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d),
		map[string]any{"pledges": []string{pledgeRepExplain, pledgeRepRules}}))

	// 自分の宣誓すべてに同意すれば確認できる（担当教員は、代表者の文を送っても構わない）
	w.call(w.rep, 200, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d),
		map[string]any{"pledges": []string{pledgeRepExplain, pledgeRepRules}})
	if c := w.call(w.rep, 200, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d), nil); c["complete"] != false {
		t.Fatalf("担当教員が未確認なのに完了: %v", c)
	}
	st := w.call(w.teacher, 200, "GET", "/submissions/"+s1+"/confirmation", 0, nil)
	for _, c := range st["confirmers"].([]any) {
		m := c.(map[string]any)
		if m["name"] == "teacher" && len(m["pledges"].([]any)) != 1 {
			t.Fatalf("担当教員の宣誓: %v", m)
		}
	}
	w.call(w.teacher, 200, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d),
		map[string]any{"pledges": []string{pledgeTeacher}})
	d = w.call(w.rep, 200, "POST", "/submissions/"+s1+"/submit", versionOf(d), nil)
	if d["status"] != "approved" {
		t.Fatalf("提出: %v", d)
	}

	// 提出した改訂に、確認した人の記録（名前・役割・宣誓・時刻）が残る。審査する人にも見える
	for _, c := range []*client{w.admin, w.rep} {
		revs := wsRows(t, wsCall(t, c, "GET", "/api/v1/submissions/"+s1+"/revisions", nil, nil))
		confs, _ := revs[0]["confirmations"].([]any)
		if len(confs) != 2 {
			t.Fatalf("改訂の確認の記録: %v", revs[0])
		}
		for _, x := range confs {
			m := x.(map[string]any)
			if m["name"] == "" || m["name"] == nil || m["confirmedAt"] == nil {
				t.Fatalf("記録の名前や時刻がない: %v", m)
			}
			switch m["name"] {
			case "rep":
				if len(m["pledges"].([]any)) != 2 || m["roles"].([]any)[0] != "representative" {
					t.Fatalf("代表者の記録: %v", m)
				}
			case "teacher":
				if len(m["pledges"].([]any)) != 1 || m["roles"].([]any)[0] != "supervising_teacher" {
					t.Fatalf("担当教員の記録: %v", m)
				}
			default:
				t.Fatalf("知らない人の記録: %v", m)
			}
		}
	}
	// 記録は提出の版にだけ付く。提出の前の改訂（なし）は増えない
	if n := len(wsRows(t, wsCall(t, w.rep, "GET", "/api/v1/submissions/"+s1+"/revisions", nil, nil))); n != 1 {
		t.Fatalf("改訂の数: %d", n)
	}
}

// 公開後の編集で宣誓だけを変えると、進行中の確認は止まる（確認の役割を変えたときと同じ）。
func TestPledgeEditStopsConfirmationHTTP(t *testing.T) {
	w := newReviseWorld(t)
	schema := obj(map[string]any{"name": text("名前"), "memo": text("備考")})
	req, v1 := w.publish("販売届", schema, map[string]any{"confirmRoles": []string{"representative"},
		"confirmPledges": []any{map[string]any{"role": "representative", "statements": []string{pledgeRepExplain}}}}, nil)
	s2 := w.submission(req, w.p2)
	d := w.call(w.other, 200, "PUT", "/submissions/"+s2+"/draft", 1, map[string]any{"data": map[string]any{"name": "B", "memo": "x"}})
	d = w.call(w.other, 200, "POST", "/submissions/"+s2+"/confirmation/start", versionOf(d), nil)
	if d["confirming"] != true {
		t.Fatalf("確認が始まっていない: %v", d)
	}
	// 宣誓の文だけを変える。版は上がらないが、確認は止まる
	edit := map[string]any{
		"requirement": w.settings("販売届", v1, map[string]any{"confirmRoles": []string{"representative"},
			"confirmPledges": []any{map[string]any{"role": "representative", "statements": []string{pledgeRepExplain + "（改）"}}}}),
		"baseFormVersionId": v1, "schema": schema, "uiSchema": map[string]any{}, "notify": false,
	}
	if r := w.call(w.admin, 200, "POST", "/requirements/"+req+"/revise", 0, edit); r["formVersionId"] != v1 {
		t.Fatalf("宣誓だけの変更で版が増えた: %v", r)
	}
	got := w.call(w.other, 200, "GET", "/submissions/"+s2, 0, nil)
	if got["confirming"] != false {
		t.Fatalf("宣誓を変えたのに確認が止まらない: %v", got)
	}
}
