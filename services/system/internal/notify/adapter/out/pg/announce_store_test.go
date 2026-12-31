package pg_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/notify/app"
	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// 対象の解決（12-FR-30・10-FR-75）: 重複なし・有効な人・終わった参加を除く。
func TestAnnounceResolveAndRecord(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	fy, org := uuid.New(), uuid.New()
	rep, member, staffer, gone := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	shop, exhibit := uuid.New(), uuid.New()
	for _, p := range []uuid.UUID{rep, member, staffer, gone} {
		_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, 'x', 'student')`, p, p.String()+"@example.test")
		must(err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES
($1, $3, $2, 'shop', '店', 'confirmed'), ($4, $3, $2, 'exhibit', '展', 'rejected')`, shop, fy, org, exhibit)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES
(gen_random_uuid(), $1, $2, 'representative'), (gen_random_uuid(), $1, $3, 'member'),
(gen_random_uuid(), $1, $3, 'representative'), (gen_random_uuid(), $4, $5, 'member')`, shop, rep, member, exhibit, gone)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO reviewer_role (key, name) VALUES ('section', '課の担当') ON CONFLICT DO NOTHING`)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO role_assignment (fiscal_year_id, role, person_id) VALUES ($1, 'section', $2)`, fy, staffer)
	must(err)

	s := pg.NewAnnounceStore(tx.NewRunner(pool))
	// 店の全構成員: rep と member（重複なし）。展示（不採択）の人は入らない
	got, err := s.Resolve(ctx, fy, []domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop"}, {Kind: domain.TargetRepresentatives, ParticipationIDs: []string{shop.String()}}})
	must(err)
	if len(got) != 2 {
		t.Fatalf("shop members = %d, want 2 (rep, member)", len(got))
	}
	got, err = s.Resolve(ctx, fy, []domain.Target{{Kind: domain.TargetOrganizationRole, OrganizationID: org.String(), Role: "representative"}})
	must(err)
	// 代表者は rep と member（member も一度だけ代表者として登録してある）
	if len(got) != 2 {
		t.Fatalf("org representatives = %v, want rep and member", got)
	}
	got, err = s.Resolve(ctx, fy, []domain.Target{{Kind: domain.TargetAllStaff}})
	must(err)
	if len(got) != 1 || got[0] != staffer {
		t.Fatalf("all staff = %v, want the section staffer only", got)
	}
	if ok, _ := s.IsStaff(ctx, staffer, fy); !ok {
		t.Error("staffer should be staff")
	}

	sent := time.Now()
	a := app.Announcement{ID: uuid.New(), FiscalYearID: fy, SentBy: staffer, Title: "集合", Targets: []domain.Target{{Kind: domain.TargetAllStaff}}, RecipientCount: 1, CreatedAt: sent, SentAt: &sent}
	must(s.InsertAnnouncement(ctx, a))
	list, err := s.ListAnnouncements(ctx, fy, 10)
	must(err)
	if len(list) != 1 || list[0].Title != "集合" || len(list[0].Targets) != 1 || list[0].Targets[0].Kind != domain.TargetAllStaff {
		t.Fatalf("ListAnnouncements = %+v", list)
	}
}

// 条件（11-FR-10）・参加の全構成員・予約（12-FR-32）・既読（12-FR-33）を DB で確かめる。
func TestAnnounceConditionsScheduleAndRead(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	fy := uuid.New()
	a, b, c, sender := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	shop1, shop2, shop3, rejected := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, p := range []uuid.UUID{a, b, c, sender} {
		_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $2::text, 'student')`, p, p.String()+"@example.test")
		must(err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	// 団体と種類の組は一つの参加だけなので、参加ごとに団体を作る
	orgs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	for i, o := range orgs {
		_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, $2, 'club')`, o, fmt.Sprintf("団体%d", i))
		must(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, extra) VALUES
($1, $5, $9, 'shop', '店1', 'confirmed', '{"食品": "true", "区分": ["屋外"]}'),
($2, $6, $9, 'shop', '店2', 'confirmed', '{"食品": "false"}'),
($3, $7, $9, 'shop', '店3', 'confirmed', '{}'),
($4, $8, $9, 'shop', '店4', 'rejected', '{"食品": "true"}')`, shop1, shop2, shop3, rejected, orgs[0], orgs[1], orgs[2], orgs[3], fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES
(gen_random_uuid(), $1, $2, 'representative'), (gen_random_uuid(), $3, $4, 'representative'), (gen_random_uuid(), $5, $6, 'representative'),
(gen_random_uuid(), $7, $2, 'member')`, shop1, a, shop2, b, shop3, c, rejected)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation_extra_schema (fiscal_year_id, kind, schema, ui_schema, updated_at) VALUES ($1, 'shop',
'{"type":"object","properties":{"食品":{"type":"string","enum":["true","false"]},"区分":{"type":"array","items":{"type":"string","enum":["屋外","室内"]}},"メモ":{"type":"string"}}}',
'{"食品":{"ui:title":"食品を扱う","ui:enumNames":["はい","いいえ"]}}', now())`, fy)
	must(err)

	s := pg.NewAnnounceStore(tx.NewRunner(pool))
	count := func(ts []domain.Target) int {
		t.Helper()
		got, err := s.Resolve(ctx, fy, ts)
		must(err)
		return len(got)
	}
	food := func(v string) []domain.Condition { return []domain.Condition{{Key: "食品", Values: []string{v}}} }
	if n := count([]domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop", Conditions: food("true")}}); n != 1 {
		t.Errorf("食品=true: %d people, want 1 (a)", n)
	}
	if n := count([]domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop", Conditions: food("false")}}); n != 1 {
		t.Errorf("食品=false: %d, want 1 (b); 答えのない c は入らない", n)
	}
	// 複数選択（どれか一つ）・条件どうしは「かつ」
	if n := count([]domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop", Conditions: []domain.Condition{{Key: "区分", Values: []string{"室内", "屋外"}}}}}); n != 1 {
		t.Errorf("区分: %d, want 1", n)
	}
	if n := count([]domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop", Conditions: []domain.Condition{{Key: "食品", Values: []string{"true"}}, {Key: "区分", Values: []string{"室内"}}}}}); n != 0 {
		t.Errorf("かつ（屋外でない）: %d, want 0", n)
	}
	// 条件のない種類全体と、選んだ参加の全構成員（終わった・却下の参加は除く）
	if n := count([]domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop"}}); n != 3 {
		t.Errorf("shop all: %d, want 3", n)
	}
	if n := count([]domain.Target{{Kind: domain.TargetParticipationMembers, ParticipationIDs: []string{shop2.String(), shop3.String()}}}); n != 2 {
		t.Errorf("members of shop2 and shop3: %d, want 2", n)
	}

	// 予約: 送る時刻が来た予約を行ロックで取り、送ったら印を付ける。送った後は取り消せない
	past := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
	sch := app.Announcement{ID: uuid.New(), FiscalYearID: fy, SentBy: sender, Title: "予約", Targets: []domain.Target{{Kind: domain.TargetParticipationMembers, ParticipationIDs: []string{shop1.String()}}},
		RecipientCount: 1, CreatedAt: past, ScheduledAt: &past}
	must(s.InsertAnnouncement(ctx, sch))
	ids, err := s.DueIDs(ctx, time.Now(), 10)
	must(err)
	if len(ids) != 1 || ids[0] != sch.ID {
		t.Fatalf("DueIDs = %v, want the scheduled one", ids)
	}
	got, ok, err := s.LockDue(ctx, sch.ID, time.Now())
	must(err)
	if !ok || got.Status() != app.StatusScheduled || len(got.Targets) != 1 || got.Targets[0].ParticipationIDs[0] != shop1.String() {
		t.Fatalf("LockDue = %+v ok=%v", got, ok)
	}
	if st, err := s.Standing(ctx, sender); err != nil || !st.Active || st.IsAdmin {
		t.Errorf("Standing = %+v %v", st, err)
	}
	must(s.MarkSent(ctx, sch.ID, 1, time.Now()))
	if ok, err := s.CancelScheduled(ctx, sch.ID, time.Now()); err != nil || ok {
		t.Errorf("cancel after send: ok=%v err=%v, want false", ok, err)
	}
	// 予約の取り消し（送っていない予約）
	cancel := app.Announcement{ID: uuid.New(), FiscalYearID: fy, SentBy: sender, Title: "取消", Targets: []domain.Target{{Kind: domain.TargetAllStaff}},
		CreatedAt: past, ScheduledAt: &past}
	must(s.InsertAnnouncement(ctx, cancel))
	if ok, err := s.CancelScheduled(ctx, cancel.ID, time.Now()); err != nil || !ok {
		t.Errorf("cancel scheduled: ok=%v err=%v", ok, err)
	}
	if _, err := s.Get(ctx, uuid.New()); err != domain.ErrNotFound {
		t.Errorf("Get missing: %v", err)
	}

	// 既読: 結ばれた項目の既読の数。結ばれた項目がない配信は nil
	sentAt := time.Now()
	sent := app.Announcement{ID: uuid.New(), FiscalYearID: fy, SentBy: sender, Title: "送った", Targets: []domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop"}},
		RecipientCount: 2, CreatedAt: sentAt, SentAt: &sentAt}
	must(s.InsertAnnouncement(ctx, sent))
	for i, p := range []uuid.UUID{a, b} {
		var readAt any
		if i == 0 {
			readAt = sentAt
		}
		_, err := pool.Exec(ctx, `INSERT INTO inbox_item (id, person_id, kind, title, body, link, priority, source, created_at, read_at, announcement_id)
VALUES ($1, $2, 'notice', '送った', '', '', 0, 'announcement', now(), $3, $4)`, uuid.New(), p, readAt, sent.ID)
		must(err)
	}
	list, err := s.ListAnnouncements(ctx, fy, 10)
	must(err)
	byID := map[uuid.UUID]app.Announcement{}
	for _, x := range list {
		byID[x.ID] = x
	}
	if r := byID[sent.ID].ReadCount; r == nil || *r != 1 {
		t.Errorf("ReadCount sent = %v, want 1", r)
	}
	if r := byID[sch.ID].ReadCount; r != nil {
		t.Errorf("ReadCount scheduled = %v, want nil", *r)
	}
	if byID[cancel.ID].Status() != app.StatusCanceled {
		t.Errorf("canceled status = %s", byID[cancel.ID].Status())
	}
	recs, err := s.Recipients(ctx, sent.ID, fy)
	must(err)
	if len(recs) != 2 || recs[0].Read || !recs[1].Read {
		t.Fatalf("Recipients = %+v, want unread first", recs)
	}
	if len(recs[0].Participations) == 0 {
		t.Errorf("recipient participations empty: %+v", recs[0])
	}

	// 対象の選択肢: 却下を除く参加と、追加項目（トップレベルの選択・複数選択・はい/いいえは別）
	ps, err := s.TargetParticipations(ctx, fy)
	must(err)
	if len(ps) != 3 {
		t.Errorf("TargetParticipations = %d, want 3 (rejected excluded)", len(ps))
	}
	schemas, err := s.ExtraSchemas(ctx, fy)
	must(err)
	if len(schemas) != 1 || schemas[0].Kind != "shop" || len(schemas[0].UISchema) == 0 {
		t.Errorf("ExtraSchemas = %+v", schemas)
	}
}
