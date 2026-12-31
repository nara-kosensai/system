package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 除く操作（名前・step-up・公開・秘密の値・SSE・JSON と CSV 以外）が、一覧に出ないこと（24-FR-03）。
func TestMCPOpsExcludes(t *testing.T) {
	rules, err := ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	o, err := ProvideMCPOps(rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"withdrawMe", "revealBuddycomUser", "upsertBuddycomUser", "downloadFile", "suspendPerson", "listMcpConnections"} {
		if _, ok := o.usable[mcpKey(n)]; ok {
			t.Errorf("除くべき操作が使える: %s", n)
		}
	}
	for _, n := range []string{"listFiscalYears", "createFiscalYear", "getBuddycomStatus"} {
		if _, ok := o.usable[mcpKey(n)]; !ok {
			t.Errorf("使えるべき操作が除かれた: %s", n)
		}
	}
	if msg := o.overview(); !strings.Contains(msg, "件") {
		t.Errorf("案内: %s", msg)
	}
	if _, msg := o.lookup("revealBuddycomUser"); !strings.Contains(msg, "KOS の画面") {
		t.Errorf("除いた操作の案内: %s", msg)
	}
	if _, msg := o.lookup("noSuchOp"); msg == "" {
		t.Error("無い操作の案内がない")
	}
}

func TestBuildTarget(t *testing.T) {
	op := &mcpOp{ID: "x", Path: "/admin/people/{id}/roles/{roleId}", Params: []mcpParam{
		{Name: "id", In: "path", Required: true}, {Name: "roleId", In: "path", Required: true},
		{Name: "q", In: "query"}, {Name: "ids", In: "query"}}}
	got, err := buildTarget(op, map[string]any{"id": "a/b", "roleId": "c d"}, map[string]any{"q": "x&y", "ids": []any{1.0, true}})
	if err != nil {
		t.Fatal(err)
	}
	if got != "/admin/people/a%2Fb/roles/c%20d?ids=1&ids=true&q=x%26y" {
		t.Fatalf("URL: %s", got)
	}
	for _, bad := range []map[string]any{{"id": ".."}, {"id": ""}, {"id": "a", "roleId": "b", "extra": "1"}, {"id": "a"}} {
		if _, err := buildTarget(op, bad, nil); err == nil {
			t.Errorf("拒むべきパスを通した: %v", bad)
		}
	}
	if _, err := buildTarget(op, map[string]any{"id": "a", "roleId": "b"}, map[string]any{"nope": 1}); err == nil {
		t.Error("定義にない query を通した")
	}
}

func TestCaptureWriterLimit(t *testing.T) {
	c := newCapture()
	big := strings.Repeat("あ", 40_000) // 120,000 バイト
	if n, err := c.Write([]byte(big)); n != len(big) || err != nil {
		t.Fatalf("Write は全部を成功させる: %d %v", n, err)
	}
	if !c.truncated || c.buf.Len() != mcpResponseMax {
		t.Fatalf("上限で切る: %d %v", c.buf.Len(), c.truncated)
	}
	body := cutUTF8(c.buf.Bytes())
	if !strings.HasPrefix(big, string(body)) || len(body) > mcpResponseMax || !utf8.Valid(body) {
		t.Fatal("UTF-8 の境界で切れていない")
	}
	res := formatCall(c, false)
	if res.IsError || !strings.Contains(textOf(res), "切りました") {
		t.Fatalf("切ったことを添えていない: %s", textOf(res))
	}
	if txt := textOf(formatCall(&captureWriter{status: http.StatusNoContent, h: http.Header{}}, false)); txt != "完了しました。" {
		t.Fatalf("204 の文: %s", txt)
	}
	if !formatCall(&captureWriter{status: 404, buf: *bytes.NewBufferString("{}"), h: http.Header{}}, false).IsError {
		t.Fatal("404 は IsError")
	}
}

func textOf(r *mcp.CallToolResult) string {
	if tc, ok := r.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

func TestExpandSchemaCycle(t *testing.T) {
	node := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	node.Properties = openapi3.Schemas{"child": &openapi3.SchemaRef{Value: node}}
	out, _ := json.Marshal(expandSchema(&openapi3.SchemaRef{Value: node}, 0, map[*openapi3.Schema]bool{}))
	if !strings.Contains(string(out), "循環") {
		t.Fatalf("循環を打ち切っていない: %s", out)
	}
}

// 本文は、JSON の文字列で渡されても元の形に戻す。JSON でなければそのまま。
func TestBodyValue(t *testing.T) {
	if m, ok := bodyValue(`{"a":1}`).(map[string]any); !ok || m["a"] != float64(1) {
		t.Fatal("文字列の JSON を戻せない")
	}
	if bodyValue("x") != "x" || bodyValue(nil) != nil {
		t.Fatal("JSON でない値が変わった")
	}
}
