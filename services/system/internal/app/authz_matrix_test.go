package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/api"
	relpolicy "github.com/fumikun/hr/services/system/internal/authz"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	identityport "github.com/fumikun/hr/services/system/internal/identity/port"
)

// 認可の期待値の表（09-FR-30・31）。
//
// 全操作 × 代表的な主体ごとに、認可の層の結果（allow・401・403・404）を
// internal/authz/testdata/matrix.json と比べる。ステップアップは満たしている前提で見る。
//
// 表を作り直すとき:
//
//	UPDATE_AUTHZ_MATRIX=1 go test -run TestUpdateAuthzMatrix ./internal/app/
//
// 作り直したら差分を読み、公開の操作は未ログインでも allow、管理者だけの操作は
// 管理者以外の全員が 403、関係に基づく操作は internal/authz の方針どおりかを確かめてからコミットする。
const matrixPath = "../authz/testdata/matrix.json"

// matrixSubjectNames は表の主体の並び。表の列はこの名前で持つ。
var matrixSubjectNames = []string{
	"anonymous", "user", "other_member", "member", "rep",
	"advisor", "owner_staff", "other_staff", "school_officer", "admin",
}

var (
	// matrixTarget は判定の対象の参加。関係に基づく操作のパスの id に入れる
	matrixTarget = uuid.MustParse("0a000000-0000-4000-8000-000000000001")
	// matrixOther は対象と別の参加。other_member の所属はここにある
	matrixOther = uuid.MustParse("0a000000-0000-4000-8000-000000000002")
	// matrixUUID は対象以外の uuid のパス値
	matrixUUID = uuid.MustParse("0a000000-0000-4000-8000-000000000003")
)

// matrixRels は人と参加の関係の表（DB を使わない）
type matrixRels map[uuid.UUID]map[uuid.UUID]relpolicy.Relations

func (f matrixRels) Resolve(_ context.Context, person uuid.UUID, res relpolicy.Resource, isAdmin bool) (relpolicy.Relations, error) {
	out := relpolicy.Relations{}
	for k, v := range f[person][res.ID] {
		out[k] = v
	}
	if isAdmin {
		out[relpolicy.RelAdmin] = true
	}
	return out, nil
}

// matrixStepUp は、ステップアップを常に満たしているとする
type matrixStepUp struct{}

func (matrixStepUp) StepUpSatisfied(context.Context, *identityport.Principal, time.Duration, []string) (bool, error) {
	return true, nil
}

// matrixFixture は主体の一覧と、その関係の表を作る。主体の並びは matrixSubjectNames と同じ。
func matrixFixture() (map[string]*identityport.Principal, matrixRels) {
	people := map[string]uuid.UUID{}
	for _, n := range matrixSubjectNames {
		people[n] = uuid.New()
	}
	rels := matrixRels{
		people["other_member"]:   {matrixOther: {relpolicy.RelOrgMember: true}},
		people["member"]:         {matrixTarget: {relpolicy.RelOrgMember: true}},
		people["rep"]:            {matrixTarget: {relpolicy.RelOrgRep: true, relpolicy.RelOrgMember: true}},
		people["advisor"]:        {matrixTarget: {relpolicy.RelAdvisor: true}},
		people["owner_staff"]:    {matrixTarget: {relpolicy.RelStaff: true, relpolicy.RelOwnerDept: true}},
		people["other_staff"]:    {matrixTarget: {relpolicy.RelStaff: true}},
		people["school_officer"]: {matrixTarget: {relpolicy.RelSchoolOfficer: true}},
	}
	subjects := map[string]*identityport.Principal{
		"anonymous": nil,
	}
	for _, n := range matrixSubjectNames[1:] {
		subjects[n] = &identityport.Principal{
			PersonID: people[n],
			IsAdmin:  n == "admin",
		}
	}
	return subjects, rels
}

// matrixOp は表の一つの操作。パスは実際のテンプレートから作った要求の形
type matrixOp struct {
	id       string
	method   string
	tmpl     string
	params   map[string]string
	resource string
	policy   bool
}

// matrixOps は OpenAPI の全操作を、ID の順に並べて返す。
func matrixOps(t *testing.T, rules OpRules) []matrixOp {
	t.Helper()
	sw, err := api.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	var out []matrixOp
	for tmpl, item := range sw.Paths.Map() {
		for method, op := range item.Operations() {
			r := rules[op.OperationID]
			out = append(out, matrixOp{
				id:       op.OperationID,
				method:   method,
				tmpl:     tmpl,
				params:   matrixParams(item, op),
				resource: r.Resource,
				policy:   r.Policy,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// matrixParams は操作のパスパラメータに入れる値を決める。
// 関係に基づく操作の資源の id には対象の参加を入れ、uuid には固定の uuid、整数には 1、ほかには "x" を入れる。
func matrixParams(item *openapi3.PathItem, op *openapi3.Operation) map[string]string {
	schemas := map[string]*openapi3.Schema{}
	collect := func(ps openapi3.Parameters) {
		for _, p := range ps {
			if p == nil || p.Value == nil || p.Value.In != "path" {
				continue
			}
			s := &openapi3.Schema{}
			if p.Value.Schema != nil && p.Value.Schema.Value != nil {
				s = p.Value.Schema.Value
			}
			schemas[p.Value.Name] = s
		}
	}
	collect(item.Parameters)
	collect(op.Parameters)
	out := map[string]string{}
	for name, s := range schemas {
		switch {
		case s.Format == "uuid":
			out[name] = matrixUUID.String()
		case s.Type != nil && s.Type.Is("integer"):
			out[name] = "1"
		default:
			out[name] = "x"
		}
	}
	return out
}

// matrixActing は代理操作を記録しない（表の検査は代理操作の中の要求を含まない）
type matrixActing struct{}

func (matrixActing) RecordActing(context.Context, *identityport.Principal, idapp.Meta, string, string) error {
	return nil
}

// matrixOutcome は一つの要求の結果を、allow・401・403・404 などの語で返す
func matrixOutcome(mw api.StrictMiddlewareFunc, op matrixOp, who *identityport.Principal, target string) (string, error) {
	ran := false
	stub := func(_ context.Context, w http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		ran = true
		w.WriteHeader(http.StatusNoContent)
		return nil, nil
	}
	h := mw(stub, op.id)
	vals := map[string]string{}
	for name, v := range op.params {
		if name == op.resource {
			v = target
		}
		vals[name] = v
	}
	path := op.tmpl
	for name, v := range vals {
		path = strings.ReplaceAll(path, "{"+name+"}", v)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(op.method, path, nil)
	if who != nil {
		r = r.WithContext(identityport.WithPrincipal(r.Context(), who))
	}
	for name, v := range vals {
		r.SetPathValue(name, v)
	}
	if _, err := h(r.Context(), rec, r, nil); err != nil {
		return "", err
	}
	if ran {
		return "allow", nil
	}
	return fmt.Sprint(rec.Code), nil
}

// matrixActual は全操作 × 主体の結果を作る。
func matrixActual(t *testing.T) map[string]map[string]string {
	t.Helper()
	rules, err := ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	subjects, rels := matrixFixture()
	mw := AuthzMiddleware(rules, matrixStepUp{}, matrixActing{}, rels, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	out := map[string]map[string]string{}
	for _, op := range matrixOps(t, rules) {
		row := map[string]string{}
		for _, name := range matrixSubjectNames {
			got, err := matrixOutcome(mw, op, subjects[name], matrixTarget.String())
			if err != nil {
				t.Fatalf("%s as %s: %v", op.id, name, err)
			}
			row[name] = got
		}
		out[op.id] = row
	}
	return out
}

// TestUpdateAuthzMatrix は UPDATE_AUTHZ_MATRIX=1 のときだけ、現在の動きで表のファイルを書き直す。
func TestUpdateAuthzMatrix(t *testing.T) {
	if os.Getenv("UPDATE_AUTHZ_MATRIX") != "1" {
		t.Skip("set UPDATE_AUTHZ_MATRIX=1 to rewrite " + matrixPath)
	}
	b, err := json.MarshalIndent(matrixActual(t), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(matrixPath, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAuthzMatrix は、全操作 × 主体の結果が表のファイルと同じかを確かめる（09-FR-30・31）。
// 操作の増減や結果の違いは失敗にする。
func TestAuthzMatrix(t *testing.T) {
	b, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatalf("%s: %v", matrixPath, err)
	}
	got := matrixActual(t)
	const hint = " (review, then regenerate with UPDATE_AUTHZ_MATRIX=1 go test -run TestUpdateAuthzMatrix ./internal/app/)"
	for id := range got {
		if _, ok := want[id]; !ok {
			t.Errorf("%s: in the OpenAPI but not in %s%s", id, matrixPath, hint)
		}
	}
	for id := range want {
		if _, ok := got[id]; !ok {
			t.Errorf("%s: in %s but not in the OpenAPI%s", id, matrixPath, hint)
		}
	}
	ids := make([]string, 0, len(got))
	for id := range got {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		w, ok := want[id]
		if !ok {
			continue
		}
		subjects := map[string]bool{}
		for s := range got[id] {
			subjects[s] = true
		}
		for s := range w {
			subjects[s] = true
		}
		names := make([]string, 0, len(subjects))
		for s := range subjects {
			names = append(names, s)
		}
		sort.Strings(names)
		for _, s := range names {
			if got[id][s] != w[s] {
				t.Errorf("%s as %s: got %q, want %q", id, s, got[id][s], w[s])
			}
		}
	}
}
