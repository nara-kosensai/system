package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/rp/principal"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
	posdomain "github.com/fumikun/hr/services/pos/internal/pos/domain"
)

type fakeSteps struct{ ok bool }

func (f fakeSteps) StepUpSatisfied(context.Context, *principal.Principal, time.Duration, []string) (bool, error) {
	return f.ok, nil
}

type fakeDevice struct{ purpose posdomain.Purpose }

func (f fakeDevice) Device(context.Context, *http.Request) (*posapp.DeviceRef, error) {
	if f.purpose == "" {
		return nil, nil
	}
	return &posapp.DeviceRef{Purpose: f.purpose}, nil
}

// outcome は一つの操作の認可の層の結果（allow か状態の番号）。
func outcome(t *testing.T, rules OpRules, op string, who *principal.Principal, steps fakeSteps, dev fakeDevice) string {
	t.Helper()
	ran := false
	h := AuthzMiddleware(rules, steps, dev)(func(context.Context, http.ResponseWriter, *http.Request, any) (any, error) {
		ran = true
		return nil, nil
	}, op)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	if _, err := h(principal.WithPrincipal(r.Context(), who), rec, r, nil); err != nil {
		t.Fatal(err)
	}
	if ran {
		return "allow"
	}
	return fmt.Sprint(rec.Code)
}

// TestAuthzMatrix は、全操作 × 主体の認可の層の結果が internal/authz/testdata/matrix.json と同じかを確かめる（09-FR-30・31）。
// 操作を足したら、公開の操作は未ログインでも allow、委員会の操作は管理者以外が 403 かを確かめて、表に足す。
func TestAuthzMatrix(t *testing.T) {
	b, err := os.ReadFile("../authz/testdata/matrix.json")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	rules, err := loadOpRules()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]string{}
	for op := range rules {
		row := map[string]string{}
		for name, p := range map[string]*principal.Principal{"anonymous": nil, "user": {}, "admin": {IsAdmin: true}} {
			row[name] = outcome(t, rules, op, p, fakeSteps{ok: true}, fakeDevice{})
		}
		got[op] = row
	}
	for op := range got {
		if !reflect.DeepEqual(got[op], want[op]) {
			t.Errorf("%s: got %v, want %v", op, got[op], want[op])
		}
	}
	for op := range want {
		if _, ok := got[op]; !ok {
			t.Errorf("%s: 表にあるが OpenAPI にない", op)
		}
	}
}

// TestAuthzStepUpAndDevices は、再認証の要る操作と、端末の用途の検査を確かめる。
func TestAuthzStepUpAndDevices(t *testing.T) {
	rules := OpRules{
		"Heavy":  {Action: "pos:committee", StepUp: &stepUpRule{MaxAge: time.Minute, Factors: []string{"passkey"}}},
		"Device": {Action: "pos:operate", Devices: []string{"register"}},
	}
	admin := &principal.Principal{IsAdmin: true}
	for name, tc := range map[string]struct {
		op    string
		who   *principal.Principal
		steps bool
		dev   posdomain.Purpose
		want  string
	}{
		"再認証なし":      {"Heavy", admin, false, "", "401"},
		"再認証あり":      {"Heavy", admin, true, "", "allow"},
		"許した用途の端末":   {"Device", nil, false, "register", "allow"},
		"違う用途の端末":    {"Device", nil, false, "kitchen", "403"},
		"端末でもない":     {"Device", nil, false, "", "401"},
		"宣言のない操作":    {"Unknown", admin, true, "", "403"},
		"端末は重い操作は不可": {"Heavy", nil, true, "register", "401"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := outcome(t, rules, tc.op, tc.who, fakeSteps{ok: tc.steps}, fakeDevice{purpose: tc.dev}); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// TestParseOpRuleFailsClosed は、読めない宣言で起動しないことを確かめる。
func TestParseOpRuleFailsClosed(t *testing.T) {
	ok := map[string]any{"action": "pos:read"}
	for name, ext := range map[string]map[string]any{
		"宣言がない":       {},
		"知らない操作":      {"x-authz": map[string]any{"action": "no:such"}},
		"公開の書き間違い":    {"x-authz": "everyone"},
		"知らない用途の端末":   {"x-authz": ok, "x-pos-device": []any{"printer"}},
		"公開の操作に端末":    {"x-authz": "public", "x-pos-device": []any{"register"}},
		"再認証の値が空":     {"x-authz": ok, "x-step-up": map[string]any{}},
		"圧縮の指定が真偽でない": {"x-authz": ok, "x-no-compress": "yes"},
	} {
		if _, err := parseOpRule(ext); err == nil {
			t.Errorf("%s: 通ってしまった", name)
		}
	}
}
