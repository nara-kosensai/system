package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/system/internal/api"
)

// mcpNamedExcluded は名前で除く操作（SPEC-24 24-FR-03）。OpenAPI にないものがあれば起動しない（名前の変更で穴が開かないように）。
var mcpNamedExcluded = []string{
	"withdrawMe", "getInboxPushKey", "subscribeInboxPush", "removeInboxPush", "streamInbox", "streamMapEvents",
	"getMyBuddycom", "markMyBuddycomViewed", "revealBuddycomUser", "upsertBuddycomUser", "importBuddycomCsv",
	"previewBuddycomCsv", "confirmMeOnboarding", "receiveReports", "downloadFile",
	// 接続の管理は、KOS の画面（管理者）で行う
	"listMcpConnections", "authorizeMcpConnection", "revokeMcpConnection",
}

const (
	mcpResponseMax   = 100_000 // 応答の上限（バイト）
	mcpDescribeMax   = 60_000  // 操作の詳細の上限（バイト）
	mcpFindMax       = 40
	mcpSchemaDepth   = 8
	mcpCallTimeout   = 60 * time.Second
	mcpInstructions  = "KOS（学校行事の運営システム）の管理者の操作を、この口から行います。操作は kos_find_operations で探し、kos_describe_operation で形を確かめてから呼んでください。書き込みの前には、利用者に内容を示して同意を得てください。"
	mcpOverviewQuery = "語を指定して kos_find_operations を呼ぶと、操作を探せます。見つけた操作は kos_describe_operation で詳しく見てから、GET は kos_read、それ以外は kos_write で呼びます。"
)

var pathParamRe = regexp.MustCompile(`\{([^}]+)\}`)

// mcpParam は操作のパラメータ。
type mcpParam struct {
	Name, In, Description string
	Required              bool
	Schema                *openapi3.SchemaRef
}

// mcpOp は MCP から使える操作。
type mcpOp struct {
	ID, Method, Path, Summary string
	Tags                      []string
	Write, HasBody            bool
	Params                    []mcpParam
	op                        *openapi3.Operation
}

// MCPOps は、MCP から使える操作の一覧（起動時に OpenAPI から作る）。
type MCPOps struct {
	usable   map[string]*mcpOp
	excluded map[string]bool
	list     []*mcpOp
}

// ProvideMCPOps は OpenAPI の操作から、MCP から使えるものを選ぶ（SPEC-24 24-FR-03）。
func ProvideMCPOps(rules OpRules) (*MCPOps, error) {
	sw, err := api.GetSwagger()
	if err != nil {
		return nil, err
	}
	named := map[string]bool{}
	for _, n := range mcpNamedExcluded {
		named[n] = true
	}
	found := map[string]bool{}
	o := &MCPOps{usable: map[string]*mcpOp{}, excluded: map[string]bool{}}
	for path, item := range sw.Paths.Map() {
		for method, op := range item.Operations() {
			id := op.OperationID
			key := mcpKey(id)
			if named[key] {
				found[key] = true
				o.excluded[key] = true
				continue
			}
			rule, ok := rules[id]
			if !mcpUsable(rule, ok, op) {
				o.excluded[key] = true
				continue
			}
			m := &mcpOp{ID: id, Method: method, Path: path, Summary: op.Summary, Tags: op.Tags, Write: method != http.MethodGet,
				HasBody: op.RequestBody != nil && op.RequestBody.Value != nil, op: op}
			for _, pr := range append(append([]*openapi3.ParameterRef{}, item.Parameters...), op.Parameters...) {
				if pr == nil || pr.Value == nil {
					continue
				}
				m.Params = append(m.Params, mcpParam{Name: pr.Value.Name, In: pr.Value.In, Description: pr.Value.Description,
					Required: pr.Value.Required, Schema: pr.Value.Schema})
			}
			o.usable[key] = m
			o.list = append(o.list, m)
		}
	}
	for n := range named {
		if !found[n] {
			return nil, fmt.Errorf("mcp: 除く操作 %s が OpenAPI にありません（名前を確かめてください）", n)
		}
	}
	sort.Slice(o.list, func(i, j int) bool { return o.list[i].ID < o.list[j].ID })
	return o, nil
}

// mcpKey は operationId の比べる形（先頭を小文字にする。OpenAPI の名前と、生成物の名前の大文字の違いを吸収する）。
func mcpKey(id string) string {
	if id == "" {
		return ""
	}
	return strings.ToLower(id[:1]) + id[1:]
}

// mcpUsable は、操作が MCP から使えるか（24-FR-03）。公開・秘密の値（x-no-compress）・再認証（x-step-up）・SSE・JSON と CSV 以外の応答は除く。
func mcpUsable(r opRule, ok bool, op *openapi3.Operation) bool {
	if !ok || r.Public || r.NoCompress || r.StepUp != nil {
		return false
	}
	if op.Responses == nil {
		return true
	}
	for code, resp := range op.Responses.Map() {
		if resp == nil || resp.Value == nil {
			continue
		}
		for ct := range resp.Value.Content {
			if ct == "text/event-stream" {
				return false
			}
			if strings.HasPrefix(code, "2") && ct != "application/json" && ct != "text/csv" {
				return false
			}
		}
	}
	return true
}

// lookup は操作を引く。使えないときは、利用者に返す文を添える。
func (o *MCPOps) lookup(id string) (*mcpOp, string) {
	key := mcpKey(id)
	if op, ok := o.usable[key]; ok {
		return op, ""
	}
	if o.excluded[key] {
		return nil, "この操作は MCP からは使えません。KOS の画面で行ってください。"
	}
	return nil, fmt.Sprintf("操作 %q は見つかりません。kos_find_operations で探してください。", id)
}

// find は語で操作を探す。語をすべて含むものを探し、0件ならどれかを含むものを探す。
func (o *MCPOps) find(query string) []*mcpOp {
	terms := strings.Fields(strings.ToLower(query))
	match := func(all bool) []*mcpOp {
		var out []*mcpOp
		for _, op := range o.list {
			hay := strings.ToLower(op.ID + " " + op.Summary + " " + op.Path + " " + strings.Join(op.Tags, " "))
			hit := 0
			for _, t := range terms {
				if strings.Contains(hay, t) {
					hit++
				}
			}
			if (all && hit == len(terms)) || (!all && hit > 0) {
				out = append(out, op)
			}
		}
		return out
	}
	out := match(true)
	if len(out) == 0 {
		out = match(false)
	}
	return out
}

// overview は語のないときの案内（分類ごとの件数）。
func (o *MCPOps) overview() string {
	counts := map[string]int{}
	for _, op := range o.list {
		if len(op.Tags) == 0 {
			counts["(分類なし)"]++
		}
		for _, t := range op.Tags {
			counts[t]++
		}
	}
	tags := make([]string, 0, len(counts))
	for t := range counts {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	var b strings.Builder
	b.WriteString(mcpOverviewQuery + "\n分類ごとの操作の数:\n")
	for _, t := range tags {
		fmt.Fprintf(&b, "- %s: %d 件\n", t, counts[t])
	}
	return b.String()
}

// expandSchema は JSON Schema を、$ref を展開して作る（循環と深さは打ち切る）。
func expandSchema(sr *openapi3.SchemaRef, depth int, stack map[*openapi3.Schema]bool) any {
	if sr == nil {
		return nil
	}
	if sr.Value == nil {
		return map[string]any{"$ref": sr.Ref}
	}
	if depth > mcpSchemaDepth {
		return map[string]any{"note": "深いため省略"}
	}
	v := sr.Value
	if stack[v] {
		return map[string]any{"note": "循環のため省略", "$ref": sr.Ref}
	}
	stack[v] = true
	defer delete(stack, v)
	m := map[string]any{}
	if v.Type != nil && len(*v.Type) > 0 {
		if t := v.Type.Slice(); len(t) == 1 {
			m["type"] = t[0]
		} else {
			m["type"] = t
		}
	}
	if v.Format != "" {
		m["format"] = v.Format
	}
	if v.Description != "" {
		m["description"] = v.Description
	}
	if len(v.Enum) > 0 {
		m["enum"] = v.Enum
	}
	if v.Nullable {
		m["nullable"] = true
	}
	if len(v.Required) > 0 {
		m["required"] = v.Required
	}
	if len(v.Properties) > 0 {
		props := map[string]any{}
		for name, ps := range v.Properties {
			props[name] = expandSchema(ps, depth+1, stack)
		}
		m["properties"] = props
	}
	if v.Items != nil {
		m["items"] = expandSchema(v.Items, depth+1, stack)
	}
	for k, list := range map[string]openapi3.SchemaRefs{"allOf": v.AllOf, "anyOf": v.AnyOf, "oneOf": v.OneOf} {
		if len(list) > 0 {
			arr := make([]any, 0, len(list))
			for _, s := range list {
				arr = append(arr, expandSchema(s, depth+1, stack))
			}
			m[k] = arr
		}
	}
	if v.AdditionalProperties.Schema != nil {
		m["additionalProperties"] = expandSchema(v.AdditionalProperties.Schema, depth+1, stack)
	}
	return m
}

// describe は操作の詳しい説明（パラメータ・本文・2xx の応答）を JSON にする。全体で 60KB まで。
func describe(op *mcpOp) string {
	doc := map[string]any{"operationId": op.ID, "method": op.Method, "path": op.Path, "summary": op.Summary, "write": op.Write}
	params := []any{}
	for _, p := range op.Params {
		params = append(params, map[string]any{"name": p.Name, "in": p.In, "required": p.Required, "description": p.Description,
			"schema": expandSchema(p.Schema, 0, map[*openapi3.Schema]bool{})})
	}
	doc["parameters"] = params
	if op.HasBody {
		if mt := op.op.RequestBody.Value.Content["application/json"]; mt != nil {
			doc["requestBody"] = expandSchema(mt.Schema, 0, map[*openapi3.Schema]bool{})
		}
	}
	for code, resp := range op.op.Responses.Map() {
		if !strings.HasPrefix(code, "2") || resp == nil || resp.Value == nil {
			continue
		}
		if mt := resp.Value.Content["application/json"]; mt != nil {
			doc["response"] = expandSchema(mt.Schema, 0, map[*openapi3.Schema]bool{})
			break
		}
	}
	b, _ := json.Marshal(doc)
	if len(b) > mcpDescribeMax {
		delete(doc, "response")
		doc["note"] = "応答の形は大きいので省きました"
		b, _ = json.Marshal(doc)
	}
	if len(b) > mcpDescribeMax {
		delete(doc, "requestBody")
		b, _ = json.Marshal(doc)
	}
	return string(b)
}

// buildTarget は、パスと query の値から、/api/v1 から後の URL（escape 済み）を作る（24-FR-02・道具の検査）。
func buildTarget(op *mcpOp, pathArgs, queryArgs map[string]any) (string, error) {
	names := map[string]bool{}
	path := op.Path
	for _, m := range pathParamRe.FindAllStringSubmatch(op.Path, -1) {
		names[m[1]] = true
	}
	for k := range pathArgs {
		if !names[k] {
			return "", fmt.Errorf("パスの %q は、この操作にはありません", k)
		}
	}
	for n := range names {
		v, ok := pathArgs[n]
		if !ok {
			return "", fmt.Errorf("パスの %q が足りません", n)
		}
		s, ok := scalarString(v)
		if !ok || s == "" || s == "." || s == ".." {
			return "", fmt.Errorf("パスの %q の値が正しくありません", n)
		}
		path = strings.Replace(path, "{"+n+"}", url.PathEscape(s), 1)
	}
	allowed := map[string]bool{}
	required := []string{}
	for _, p := range op.Params {
		if p.In == "query" {
			allowed[p.Name] = true
			if p.Required {
				required = append(required, p.Name)
			}
		}
	}
	for k := range queryArgs {
		if !allowed[k] {
			return "", fmt.Errorf("query の %q は、この操作にはありません", k)
		}
	}
	for _, r := range required {
		if _, ok := queryArgs[r]; !ok {
			return "", fmt.Errorf("query の %q が足りません", r)
		}
	}
	values := url.Values{}
	for k, v := range queryArgs {
		items, isList := v.([]any)
		if !isList {
			items = []any{v}
		}
		for _, it := range items {
			s, ok := scalarString(it)
			if !ok {
				return "", fmt.Errorf("query の %q の値が正しくありません", k)
			}
			values.Add(k, s)
		}
	}
	if len(values) > 0 {
		return path + "?" + values.Encode(), nil
	}
	return path, nil
}

// scalarString は値を文字列にする（文字列・数・真偽のみ）。
func scalarString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

// captureWriter は、道具の呼び出しの応答を溜める（上限を超えた分は捨て、Write は成功を返す）。
type captureWriter struct {
	h         http.Header
	status    int
	wrote     bool
	buf       bytes.Buffer
	truncated bool
}

func newCapture() *captureWriter { return &captureWriter{h: http.Header{}, status: http.StatusOK} }

func (c *captureWriter) Header() http.Header { return c.h }

func (c *captureWriter) WriteHeader(s int) {
	if !c.wrote {
		c.status, c.wrote = s, true
	}
}

func (c *captureWriter) Write(b []byte) (int, error) {
	c.WriteHeader(http.StatusOK)
	room := mcpResponseMax - c.buf.Len()
	switch {
	case room <= 0:
		c.truncated = c.truncated || len(b) > 0
	case len(b) > room:
		c.buf.Write(b[:room])
		c.truncated = true
	default:
		c.buf.Write(b)
	}
	return len(b), nil
}

// cutUTF8 は、UTF-8 の文字の途中で切れた末尾を落とす。
func cutUTF8(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			return b
		}
	}
	return b
}

// toolResult は道具の結果（テキスト）。
func toolResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: isError}
}

// toolArgs は道具の引数を読む（空なら何も読まない）。
func toolArgs(req *mcp.CallToolRequest, v any) error {
	if req == nil || req.Params == nil || len(req.Params.Arguments) == 0 {
		return nil
	}
	return json.Unmarshal(req.Params.Arguments, v)
}

// toolCaller は道具を呼んだ人（主体と、外の要求）。SDK が TokenInfo の Extra に入れたもの。
func toolCaller(req *mcp.CallToolRequest) (*principal.Principal, *http.Request, error) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return nil, nil, errors.New("mcp: no token")
	}
	p, ok1 := req.Extra.TokenInfo.Extra[tokenPrincipal].(*principal.Principal)
	r, ok2 := req.Extra.TokenInfo.Extra[tokenRequest].(*http.Request)
	if !ok1 || !ok2 {
		return nil, nil, errors.New("mcp: no principal")
	}
	return p, r, nil
}

// newServer は道具（4つ）を持つ MCP サーバーを作る（要求ごと。状態は持たない）。
func (h *MCPHTTP) newServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "kos", Version: string(h.Version)}, &mcp.ServerOptions{Instructions: mcpInstructions})
	ro := func(title string) *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: boolPtr(false)}
	}
	srv.AddTool(&mcp.Tool{Name: "kos_find_operations", Annotations: ro("KOS の操作を探す"),
		Description: "KOS の操作（API）を語で探します。空白で区切った語をすべて含む操作を探し、0件なら、どれかを含む操作を探します。" +
			"語を空にすると、分類ごとの件数と使い方を返します。",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string", "description": "探す語（空白で区切る）"}}}},
		h.findTool)
	srv.AddTool(&mcp.Tool{Name: "kos_describe_operation", Annotations: ro("KOS の操作の詳細"),
		Description: "操作の詳しい説明（パラメータ、要求の本文、成功時の応答の JSON Schema）を返します。kos_read か kos_write を使う前に読んでください。",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"operationId": map[string]any{"type": "string"}}, "required": []string{"operationId"}}},
		h.describeTool)
	srv.AddTool(&mcp.Tool{Name: "kos_read", Annotations: ro("KOS から読む（GET）"),
		Description: "KOS の情報を読みます（GET の操作だけ）。path にはパスのパラメータ、query には絞り込みを入れます。応答には個人情報を含むことがあり、その内容はつないだ AI のサービスに送られます。",
		InputSchema: map[string]any{"type": "object", "properties": callProps(false), "required": []string{"operationId"}}},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return h.callTool(ctx, req, false)
		})
	srv.AddTool(&mcp.Tool{Name: "kos_write", Annotations: &mcp.ToolAnnotations{Title: "KOS へ書く（GET 以外）", ReadOnlyHint: false,
		DestructiveHint: boolPtr(true), OpenWorldHint: boolPtr(false)},
		Description: "KOS の情報を変えます（GET 以外の操作）。実行の前に、何をどう変えるかを利用者に示して同意を得る。お知らせの配信は dryRun で人数を確かめてから行う。",
		InputSchema: map[string]any{"type": "object", "properties": callProps(true), "required": []string{"operationId"}}},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return h.callTool(ctx, req, true)
		})
	h.addPDFTools(srv)
	return srv
}

func callProps(withBody bool) map[string]any {
	p := map[string]any{
		"operationId": map[string]any{"type": "string", "description": "kos_find_operations で見つけた operationId"},
		"path":        map[string]any{"type": "object", "description": "パスのパラメータ（名前と値）", "additionalProperties": true},
		"query":       map[string]any{"type": "object", "description": "query（定義にあるものだけ。配列は値の一覧）", "additionalProperties": true},
	}
	if withBody {
		p["body"] = map[string]any{"type": []string{"object", "array"}, "description": "要求の本文（JSON）"}
	}
	return p
}

func boolPtr(b bool) *bool { return &b }

func (h *MCPHTTP) findTool(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var a struct {
		Query string `json:"query"`
	}
	if err := toolArgs(req, &a); err != nil {
		return toolResult("引数が正しくありません。", true), nil
	}
	if strings.TrimSpace(a.Query) == "" {
		return toolResult(h.Ops.overview(), false), nil
	}
	ops := h.Ops.find(a.Query)
	if len(ops) == 0 {
		return toolResult("見つかりません。語を変えて試してください。", false), nil
	}
	more := ""
	if len(ops) > mcpFindMax {
		more = fmt.Sprintf("\n（他に %d 件あります。語を足して絞り込んでください）", len(ops)-mcpFindMax)
		ops = ops[:mcpFindMax]
	}
	out := make([]map[string]any, 0, len(ops))
	for _, op := range ops {
		out = append(out, map[string]any{"operationId": op.ID, "method": op.Method, "path": op.Path, "summary": op.Summary, "write": op.Write})
	}
	b, _ := json.Marshal(out)
	return toolResult(string(b)+more, false), nil
}

func (h *MCPHTTP) describeTool(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var a struct {
		OperationID string `json:"operationId"`
	}
	if err := toolArgs(req, &a); err != nil {
		return toolResult("引数が正しくありません。", true), nil
	}
	op, msg := h.Ops.lookup(a.OperationID)
	if msg != "" {
		return toolResult(msg, true), nil
	}
	return toolResult(describe(op), false), nil
}

// callTool は kos_read（GET）と kos_write（GET 以外）を実行する。応答は画面と同じ /api/v1 のハンドラから。
func (h *MCPHTTP) callTool(ctx context.Context, req *mcp.CallToolRequest, write bool) (*mcp.CallToolResult, error) {
	var a struct {
		OperationID string         `json:"operationId"`
		Path        map[string]any `json:"path"`
		Query       map[string]any `json:"query"`
		Body        any            `json:"body"`
	}
	if err := toolArgs(req, &a); err != nil {
		return toolResult("引数が正しくありません。", true), nil
	}
	op, msg := h.Ops.lookup(a.OperationID)
	if msg != "" {
		return toolResult(msg, true), nil
	}
	if write && !op.Write {
		return toolResult("この操作は読み取りです。kos_read を使ってください。", true), nil
	}
	if !write && op.Write {
		return toolResult("この操作は書き込みです。kos_write を使ってください（実行の前に、何をどう変えるかを利用者に示して同意を得る）。", true), nil
	}
	a.Body = bodyValue(a.Body)
	hasBody := a.Body != nil
	if hasBody && !op.HasBody {
		return toolResult("この操作には本文がありません。", true), nil
	}
	target, err := buildTarget(op, a.Path, a.Query)
	if err != nil {
		return toolResult(err.Error(), true), nil
	}
	var body []byte
	if hasBody {
		if body, err = json.Marshal(a.Body); err != nil {
			return toolResult("本文が正しくありません。", true), nil
		}
	}
	p, outer, err := toolCaller(req)
	if err != nil {
		return toolResult("認証が確かめられませんでした。", true), nil
	}
	cw, panicked := h.invoke(ctx, outer, p, op.Method, target, body, hasBody)
	if write {
		result := "error"
		switch {
		case panicked:
		case cw.status >= 200 && cw.status < 300:
			result = "success"
		case cw.status == http.StatusUnauthorized || cw.status == http.StatusForbidden:
			result = "denied"
		}
		if err := h.Audit.Record(ctx, auditport.Event{ActorPersonID: p.PersonID, ActorSessionID: p.SessionID, Action: "mcp.call",
			ResourceKind: "operation", ResourceID: op.ID, Result: result, RequestID: httpx.RequestID(ctx), IP: web.ClientIP(outer, h.Cfg.TrustProxy),
			Changes: map[string]any{"status": cw.status}}); err != nil {
			h.Log.ErrorContext(ctx, "mcp: 操作履歴を書けませんでした", "err", err, "operation", op.ID)
			return toolResult("操作は行われた可能性がありますが、操作履歴に記録できませんでした。KOS の画面で確かめてください。", true), nil
		}
	}
	res := formatCall(cw, panicked)
	// 領収書の下書きを作った返事には、二重登録の確かめを添える（同じ購入先・日付・金額が既にないか）
	if mcpKey(op.ID) == mcpKey("createAccountingReceipt") && !res.IsError {
		res = h.receiptDraftNote(ctx, outer, p, a.Body, res)
	}
	return res, nil
}

// bodyValue は、JSON を文字列にして渡された本文を元の形に戻す（AI アプリがよく間違える。本文はどの操作もオブジェクトか配列）。
func bodyValue(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	var out any
	if json.Unmarshal([]byte(s), &out) != nil {
		return v
	}
	return out
}

// invoke は /api/v1 のハンドラを、その人の主体で直接呼ぶ（Cookie・Authorization は写さない）。
func (h *MCPHTTP) invoke(ctx context.Context, outer *http.Request, p *principal.Principal, method, target string, body []byte, hasBody bool) (cw *captureWriter, panicked bool) {
	ctx, cancel := context.WithTimeout(ctx, mcpCallTimeout)
	defer cancel()
	ctx = principal.WithPrincipal(ctx, p)
	ctx = tx.WithActor(ctx, tx.Actor{PersonID: p.PersonID, IsAdmin: p.IsAdmin})
	var rdr io.Reader
	if hasBody {
		rdr = bytes.NewReader(body)
	}
	r, err := http.NewRequestWithContext(ctx, method, "/api/v1"+target, rdr)
	cw = newCapture()
	if err != nil {
		cw.status = http.StatusBadRequest
		return cw, false
	}
	r.RemoteAddr = outer.RemoteAddr
	if xff := outer.Header.Get("X-Forwarded-For"); xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	r.Header.Set("User-Agent", "KOS-MCP")
	r.Header.Set("Accept", "application/json")
	if hasBody {
		r.Header.Set("Content-Type", "application/json")
	}
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				h.Log.ErrorContext(ctx, "mcp: 操作の呼び出しで panic", "panic", fmt.Sprint(rec), "operation", target)
				panicked = true
				cw.status = http.StatusInternalServerError
			}
		}()
		h.API.ServeHTTP(cw, r)
	}()
	return cw, panicked
}

// receiptDraftNote は、下書きを作った返事に、同じ購入先・日付・金額の領収書が既にあるときだけ、そのリンクを添える。
// 判定はサーバーで、画面の一覧と同じ人の見える範囲で行う（この人に見えない領収書は含まれない）。
func (h *MCPHTTP) receiptDraftNote(ctx context.Context, outer *http.Request, p *principal.Principal, draft any, res *mcp.CallToolResult) *mcp.CallToolResult {
	var d struct {
		FiscalYearID string `json:"fiscalYearId"`
		Payee        string `json:"payee"`
		PurchasedOn  string `json:"purchasedOn"`
		AmountYen    *int64 `json:"amountYen"`
	}
	raw, err := json.Marshal(draft)
	if err != nil || json.Unmarshal(raw, &d) != nil || d.FiscalYearID == "" || d.Payee == "" {
		return res
	}
	text := ""
	if len(res.Content) > 0 {
		if c, ok := res.Content[0].(*mcp.TextContent); ok {
			text = c.Text
		}
	}
	var created struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(text), &created) != nil || created.ID == "" {
		return res
	}
	cw, panicked := h.invoke(ctx, outer, p, http.MethodGet, "/accounting/receipts?fiscalYearId="+url.QueryEscape(d.FiscalYearID), nil, false)
	if panicked || cw.status != http.StatusOK {
		return res
	}
	var list struct {
		Items []struct {
			ID          string  `json:"id"`
			Payee       string  `json:"payee"`
			PurchasedOn *string `json:"purchasedOn"`
			AmountYen   int64   `json:"amountYen"`
		} `json:"items"`
	}
	if json.Unmarshal(cw.buf.Bytes(), &list) != nil {
		return res
	}
	origin := ownOrigin(h.Cfg)
	var links []string
	for _, it := range list.Items {
		if it.ID == created.ID || it.Payee != d.Payee || d.AmountYen == nil || *d.AmountYen != it.AmountYen {
			continue
		}
		if d.PurchasedOn != "" && (it.PurchasedOn == nil || *it.PurchasedOn != d.PurchasedOn) {
			continue
		}
		links = append(links, origin+"/accounting/receipts/"+it.ID)
	}
	if len(links) == 0 {
		return res
	}
	return toolResult(text+"\n\n同じ購入先・日付・金額の領収書が、既にあります。内容を確かめてください:\n"+strings.Join(links, "\n"), false)
}

// formatCall は応答を道具の結果にする（2xx は本文、204 は完了、3xx は画面、4xx・5xx は IsError で状態と本文）。
func formatCall(cw *captureWriter, panicked bool) *mcp.CallToolResult {
	body := cutUTF8(cw.buf.Bytes())
	note := ""
	if cw.truncated {
		note = "\n\n（応答が長いので 100,000 バイトで切りました。query で期間や件数を絞り込んでください）"
	}
	switch {
	case panicked:
		return toolResult("操作に失敗しました（サーバーの内部のエラー）。", true)
	case cw.status == http.StatusNoContent || (cw.status >= 200 && cw.status < 300 && len(body) == 0):
		return toolResult("完了しました。", false)
	case cw.status >= 200 && cw.status < 300:
		return toolResult(string(body)+note, false)
	case cw.status >= 300 && cw.status < 400:
		return toolResult("この操作は KOS の画面で開いてください。", false)
	default:
		return toolResult(fmt.Sprintf("状態 %d\n%s%s", cw.status, body, note), true)
	}
}
