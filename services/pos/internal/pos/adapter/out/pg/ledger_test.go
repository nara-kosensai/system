package pg

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// TestLedger は、KOS の台帳の読み（承認済みの販売届の最新の本文・様式・模擬店の参加の候補）を、本物の表で確かめる（21-FR-75・76）。
func TestLedger(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	l := Ledger{R: tx.NewRunner(pool)}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := uuid.New
	oldFY, fy, org, org2, by := id(), id(), id(), id(), id()
	shop, oldShop, stage, rejected := id(), id(), id(), id()
	exec(`INSERT INTO person (id, email, display_name, affiliation, status) VALUES ($1, 'rep@example.test', '代表', 'student', 'active')`, by)
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 61, '2026年度'), ($2, 62, '2027年度')`, oldFY, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '4S', 'class'), ($2, '5S', 'class')`, org, org2)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES
  ($1, $5, $6, 'shop', '焼きそば', 'confirmed'), ($2, $5, $7, 'shop', '前の年の店', 'ended'),
  ($3, $5, $6, 'stage', '劇', 'confirmed'), ($4, $8, $6, 'shop', '不採択の店', 'rejected')`, shop, oldShop, stage, rejected, org, fy, oldFY, org2)

	got, err := l.ShopParticipations(ctx)
	if err != nil || len(got) != 2 || got[0].ID != shop.String() || got[1].ID != oldShop.String() ||
		got[0].OrganizationName != "4S" || got[0].FiscalYearName != "2027年度" || got[0].Status != "confirmed" {
		t.Fatalf("候補（新しい年度から。模擬店だけ・不採択は出さない）: %+v %v", got, err)
	}

	tmpl, ver, approvedReq, draftReq := id(), id(), id(), id()
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '販売届', now())`, tmpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}', now())`, ver, tmpl)
	for _, r := range []struct {
		id   uuid.UUID
		name string
	}{{approvedReq, "模擬店の販売届"}, {draftReq, "まだ承認されていない届"}} {
		exec(`INSERT INTO requirement (id, fiscal_year_id, form_version_id, name, required, status, created_at) VALUES ($1, $2, $3, $4, true, 'published', now())`, r.id, fy, ver, r.name)
	}
	sub, pending := id(), id()
	exec(`INSERT INTO submission (id, requirement_id, participation_id, status, updated_at) VALUES ($1, $2, $5, 'approved', now()), ($3, $4, $5, 'submitted', now())`, sub, approvedReq, pending, draftReq, shop)
	exec(`INSERT INTO revision (id, submission_id, number, data, submitted_by, submitted_at) VALUES
  ($1, $4, 1, '{"v":1}', $6, now()), ($2, $4, 2, '{"v":2}', $6, now()), ($3, $5, 1, '{"v":9}', $6, now())`, id(), id(), id(), sub, pending, by)

	if data, err := l.ApprovedData(ctx, shop, approvedReq); err != nil || string(data) != `{"v": 2}` {
		t.Fatalf("承認済みの最新の本文: %s %v", data, err)
	}
	for name, a := range map[string][2]uuid.UUID{"承認されていない": {shop, draftReq}, "ほかの参加": {oldShop, approvedReq}} {
		if _, err := l.ApprovedData(ctx, a[0], a[1]); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	forms, err := l.ApprovedForms(ctx, shop)
	if err != nil || len(forms) != 1 || forms[0].RequirementID != approvedReq || forms[0].Name != "模擬店の販売届" || string(forms[0].Schema) != `{"type": "object"}` {
		t.Fatalf("様式: %+v %v", forms, err)
	}
}
