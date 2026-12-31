package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// 方針の表。各操作について、許される関係と拒まれる関係を確かめる（SPEC-09 §4-2）。
func TestPolicies(t *testing.T) {
	cases := []struct {
		name   string
		action string
		rels   Relations
		want   error // nil は許可
	}{
		// participation:read（見せない。拒否は 404）
		{"read/admin", "participation:read", Relations{RelAdmin: true}, nil},
		{"read/staff", "participation:read", Relations{RelStaff: true}, nil},
		{"read/member", "participation:read", Relations{RelOrgMember: true}, nil},
		{"read/advisor", "participation:read", Relations{RelAdvisor: true}, nil},
		{"read/officer", "participation:read", Relations{RelSchoolOfficer: true}, nil},
		{"read/outsider", "participation:read", Relations{}, ErrNotFound},
		{"read/rep-only", "participation:read", Relations{RelOrgRep: true}, ErrNotFound},

		// participation:update（拒否は 403）
		{"update/admin", "participation:update", Relations{RelAdmin: true}, nil},
		{"update/owner", "participation:update", Relations{RelOwnerDept: true}, nil},
		{"update/other-staff", "participation:update", Relations{RelStaff: true}, ErrForbidden},
		{"update/member", "participation:update", Relations{RelOrgMember: true}, ErrForbidden},
		{"update/rep", "participation:update", Relations{RelOrgRep: true}, ErrForbidden},
		{"update/outsider", "participation:update", Relations{}, ErrForbidden},

		// participation:transition
		// 資料の確認は、代表者だけ（管理者も代わりにはできない）
		{"material-confirm/rep", "material:confirm", Relations{RelOrgRep: true}, nil},
		{"material-confirm/member", "material:confirm", Relations{RelOrgMember: true}, ErrForbidden},
		{"material-confirm/admin", "material:confirm", Relations{RelAdmin: true}, ErrForbidden},

		{"transition/admin", "participation:transition", Relations{RelAdmin: true}, nil},
		{"transition/owner", "participation:transition", Relations{RelOwnerDept: true}, nil},
		{"transition/other-staff", "participation:transition", Relations{RelStaff: true}, ErrForbidden},
		{"transition/rep", "participation:transition", Relations{RelOrgRep: true}, ErrForbidden},

		// membership:read（名簿。一般の構成員と回答者には見せない。拒否は 403）
		{"membership-read/admin", "membership:read", Relations{RelAdmin: true}, nil},
		{"membership-read/owner", "membership:read", Relations{RelOwnerDept: true}, nil},
		{"membership-read/rep", "membership:read", Relations{RelOrgRep: true, RelOrgMember: true}, nil},
		{"membership-read/advisor", "membership:read", Relations{RelAdvisor: true}, nil},
		{"membership-read/officer", "membership:read", Relations{RelSchoolOfficer: true}, nil},
		{"membership-read/member", "membership:read", Relations{RelOrgMember: true}, ErrForbidden},
		{"membership-read/staff", "membership:read", Relations{RelStaff: true}, ErrForbidden},
		{"membership-read/outsider", "membership:read", Relations{}, ErrForbidden},
		// membership:manage
		{"membership/admin", "membership:manage", Relations{RelAdmin: true}, nil},
		{"membership/owner", "membership:manage", Relations{RelOwnerDept: true}, nil},
		{"membership/rep", "membership:manage", Relations{RelOrgRep: true}, nil},
		{"membership/member", "membership:manage", Relations{RelOrgMember: true}, ErrForbidden},
		{"membership/other-staff", "membership:manage", Relations{RelStaff: true}, ErrForbidden},
		{"membership/advisor", "membership:manage", Relations{RelAdvisor: true}, ErrForbidden},

		// advisor:manage
		{"advisor/admin", "advisor:manage", Relations{RelAdmin: true}, nil},
		{"advisor/owner", "advisor:manage", Relations{RelOwnerDept: true}, nil},
		{"advisor/rep", "advisor:manage", Relations{RelOrgRep: true}, ErrForbidden},
		{"advisor/advisor", "advisor:manage", Relations{RelAdvisor: true}, ErrForbidden},
		{"advisor/other-staff", "advisor:manage", Relations{RelStaff: true}, ErrForbidden},

		// 未知の操作は拒む（閉じた側）
		{"unknown", "no:such", Relations{RelAdmin: true}, ErrForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Check(c.action, c.rels)
			if !errors.Is(got, c.want) && got != c.want {
				t.Fatalf("Check(%s) = %v, want %v", c.action, got, c.want)
			}
		})
	}
}

// NoneOf が効くこと（今の方針には使っていないが、規則の意味を確かめる）
func TestRuleNoneOf(t *testing.T) {
	orig, had := Policies["test:none"]
	Policies["test:none"] = Policy{Rules: []Rule{{AnyOf: []Rel{RelStaff}, NoneOf: []Rel{RelOrgMember}}}}
	defer func() {
		if had {
			Policies["test:none"] = orig
		} else {
			delete(Policies, "test:none")
		}
	}()
	if err := Check("test:none", Relations{RelStaff: true}); err != nil {
		t.Fatalf("staff alone: %v", err)
	}
	if err := Check("test:none", Relations{RelStaff: true, RelOrgMember: true}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("staff and member: %v", err)
	}
}

// 同じ人と参加の関係は、要求の中で一度だけ引く（09-FR-07）
type countingResolver struct {
	calls int
	rels  Relations
}

func (c *countingResolver) Resolve(_ context.Context, _ uuid.UUID, _ Resource, _ bool) (Relations, error) {
	c.calls++
	return c.rels, nil
}

func TestCachedResolverOncePerRequest(t *testing.T) {
	ctx := WithRequestCache(context.Background())
	inner := &countingResolver{rels: Relations{RelStaff: true}}
	r := CachedResolver{Next: inner}
	p, id := uuid.New(), uuid.New()
	res := Resource{Kind: KindParticipation, ID: id}
	for i := 0; i < 3; i++ {
		if _, err := r.Resolve(ctx, p, res, false); err != nil {
			t.Fatal(err)
		}
	}
	if inner.calls != 1 {
		t.Fatalf("calls = %d, want 1", inner.calls)
	}
	// 入れ物がなければ、毎回引く
	if _, err := r.Resolve(context.Background(), p, res, false); err != nil {
		t.Fatal(err)
	}
	if inner.calls != 2 {
		t.Fatalf("calls without cache = %d, want 2", inner.calls)
	}
}

// 09-FR-08: OIDC のアクセストークンで来た要求は、スコープと方針の両方を満たすときだけ許す。
func TestCheckTokenNeedsScopeAndPolicy(t *testing.T) {
	staff := Relations{RelStaff: true, RelOwnerDept: true}
	// 方針は満たすが、スコープがない → 拒む（スコープ）
	if err := CheckToken("participation:update", "kosensai:orgs", []string{"openid"}, staff); !errors.Is(err, ErrScope) {
		t.Fatalf("policy ok, scope missing: %v", err)
	}
	// スコープはあるが、方針を満たさない → 拒む（方針）
	if err := CheckToken("participation:update", "kosensai:orgs", []string{"kosensai:orgs"}, Relations{RelOrgMember: true}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("scope ok, policy unmet: %v", err)
	}
	// 両方ある → 許す
	if err := CheckToken("participation:update", "kosensai:orgs", []string{"kosensai:orgs"}, staff); err != nil {
		t.Fatalf("scope and policy: %v", err)
	}
	// スコープの指定がない・未知の操作は拒む（閉じた側に倒す）
	if err := CheckToken("participation:update", "", []string{"kosensai:orgs"}, staff); err == nil {
		t.Fatal("empty required scope accepted")
	}
	if err := CheckToken("no:such:action", "openid", []string{"openid"}, staff); err == nil {
		t.Fatal("unknown action accepted")
	}
}
