package app_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/app"
	relpolicy "github.com/fumikun/hr/services/system/internal/authz"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// fakeRels は人と参加の関係を、表で返す（DB を使わない）
type fakeRels map[uuid.UUID]map[uuid.UUID]relpolicy.Relations

func (f fakeRels) Resolve(_ context.Context, person uuid.UUID, res relpolicy.Resource, isAdmin bool) (relpolicy.Relations, error) {
	out := relpolicy.Relations{}
	for k, v := range f[person][res.ID] {
		out[k] = v
	}
	if isAdmin {
		out[relpolicy.RelAdmin] = true
	}
	return out, nil
}

// 関係に基づく操作の応答（09-FR-04・06）。実際の OpenAPI の規則を使う
func TestPolicyDecisionsOverHTTP(t *testing.T) {
	rules, err := app.ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	part := uuid.New()
	member, ownerStaff, otherStaff, outsider, admin := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	rels := fakeRels{
		member:     {part: {relpolicy.RelOrgMember: true}},
		ownerStaff: {part: {relpolicy.RelStaff: true, relpolicy.RelOwnerDept: true}},
		otherStaff: {part: {relpolicy.RelStaff: true}},
	}
	mw := app.AuthzMiddleware(rules, nil, nil, rels, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	ok := func(_ context.Context, w http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		w.WriteHeader(http.StatusNoContent)
		return nil, nil
	}
	serve := func(h api.StrictHandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { _, _ = h(r.Context(), w, r, nil) }
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/participations/{id}", serve(mw(ok, "GetParticipation")))
	mux.Handle("PATCH /api/v1/participations/{id}", serve(mw(ok, "UpdateParticipation")))

	do := func(method string, who *port.Principal, path string) int {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		if who != nil {
			req = req.WithContext(port.WithPrincipal(req.Context(), who))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	pr := func(id uuid.UUID, admin bool) *port.Principal {
		return &port.Principal{PersonID: id, IsAdmin: admin}
	}
	get := "/api/v1/participations/" + part.String()
	cases := []struct {
		name   string
		method string
		who    *port.Principal
		want   int
	}{
		{"read/outsider hidden", http.MethodGet, pr(outsider, false), http.StatusNotFound},
		{"read/member", http.MethodGet, pr(member, false), http.StatusNoContent},
		{"read/owner staff", http.MethodGet, pr(ownerStaff, false), http.StatusNoContent},
		{"read/other staff", http.MethodGet, pr(otherStaff, false), http.StatusNoContent},
		{"read/admin", http.MethodGet, pr(admin, true), http.StatusNoContent},
		{"read/not signed in", http.MethodGet, nil, http.StatusUnauthorized},
		{"update/other staff", http.MethodPatch, pr(otherStaff, false), http.StatusForbidden},
		{"update/owner staff", http.MethodPatch, pr(ownerStaff, false), http.StatusNoContent},
		{"update/member", http.MethodPatch, pr(member, false), http.StatusForbidden},
	}
	for _, c := range cases {
		if got := do(c.method, c.who, get); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// 存在しない id は 404（関係が空）
	if got := do(http.MethodGet, pr(member, false), "/api/v1/participations/"+uuid.New().String()); got != http.StatusNotFound {
		t.Errorf("missing participation: %d", got)
	}
}

// 関係に基づく操作の宣言（OpenAPI）が読めること
func TestPolicyOpRulesDeclared(t *testing.T) {
	rules, err := app.ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"GetParticipation", "UpdateParticipation", "ChangeParticipationStatus", "SetParticipationAdvisors", "AddParticipationMembership"} {
		if !rules[op].Policy || rules[op].Resource != "id" {
			t.Errorf("%s: policy=%v resource=%q", op, rules[op].Policy, rules[op].Resource)
		}
	}
}
