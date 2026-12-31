package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/notify/app"
	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// お知らせの添付（12-FR-36）: 並びは file_ids の順、受信箱の項目と予約の送信で見える、読める人、上げた人の数の確かめ。
func TestAnnouncementFiles(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	r := tx.NewRunner(pool)
	anns, inbox := pg.NewAnnounceStore(r), pg.NewStore(r)
	fy, org, shop := uuid.New(), uuid.New(), uuid.New()
	sender, rep, staffer, outsider, cand := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, p := range []uuid.UUID{sender, rep, staffer, outsider, cand} {
		_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, 'x', 'student')`, p, p.String()+"@example.test")
		must(err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'shop', '店', 'confirmed')`, shop, org, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES (gen_random_uuid(), $1, $2, 'member')`, shop, cand)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO reviewer_role (key, name) VALUES ('section', '課の担当') ON CONFLICT DO NOTHING`)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO role_assignment (fiscal_year_id, role, person_id) VALUES ($1, 'section', $2)`, fy, staffer)
	must(err)

	// 送る人が上げた検査済みのファイル（案内・表）。ほかに、削除の印つき・検査中のもの
	file := func(owner uuid.UUID, name, status string, deleted bool) uuid.UUID {
		t.Helper()
		id := uuid.New()
		var del *time.Time
		if deleted {
			now := time.Now()
			del = &now
		}
		_, err := pool.Exec(ctx, `INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, deleted_at, created_at, updated_at)
VALUES ($1, $2, $3, 'pdf', 3, 'abc', $4, $5, now(), now())`, id, owner, name, status, del)
		must(err)
		return id
	}
	guide, table := file(sender, "案内.pdf", "clean", false), file(sender, "表.pdf", "clean", false)
	deleted, scanning := file(sender, "削除.pdf", "clean", true), file(sender, "検査中.pdf", "scanning", false)
	scheduledFile := file(sender, "予約.pdf", "clean", false)
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	target := []domain.Target{{Kind: domain.TargetParticipationMembers, ParticipationIDs: []string{shop.String()}}}

	// 送ったお知らせ（添付は table → guide の順）。rep に受信箱の項目が届いている
	sent := uuid.New()
	must(anns.InsertAnnouncement(ctx, app.Announcement{ID: sent, FiscalYearID: fy, SentBy: sender, Title: "説明会", Body: "本文", Targets: target,
		RecipientCount: 1, CreatedAt: now, SentAt: &now, FileIDs: []uuid.UUID{table, guide}}))
	item := uuid.New()
	must(inbox.InsertItem(ctx, app.Item{ID: item, PersonID: rep, Kind: domain.KindNotice, Title: "説明会", Body: "本文", Source: "announcement", CreatedAt: now, AnnouncementID: &sent}))

	// 1. 並びは file_ids の順（名前の順ではない）
	got, err := anns.Get(ctx, sent)
	must(err)
	if names := attachNames(got.Attachments); len(names) != 2 || names[0] != "表.pdf" || names[1] != "案内.pdf" {
		t.Fatalf("Get の添付の並び: %v", names)
	}
	list, err := anns.ListAnnouncements(ctx, fy, 10)
	must(err)
	if len(list) != 1 || len(list[0].Attachments) != 2 || list[0].Attachments[0].ID != table {
		t.Fatalf("一覧の添付: %+v", list)
	}
	// 2. 受信箱の項目にも同じ並び
	items, err := inbox.ListItems(ctx, rep, app.Filter{})
	must(err)
	if len(items) != 1 || len(items[0].Attachments) != 2 || items[0].Attachments[1].ID != guide {
		t.Fatalf("受信箱の添付: %+v", items)
	}
	// 3. 送り先の配信の本文には、添付の名前が順番に載る（Lock）
	must(inbox.Queue(ctx, item, "email", now))
	ids, err := inbox.DueIDs(ctx, now, 10)
	must(err)
	p, ok, err := inbox.Lock(ctx, ids[0], now)
	must(err)
	if !ok || p.ItemID != item || len(p.AttachmentNames) != 2 || p.AttachmentNames[0] != "表.pdf" {
		t.Fatalf("配信の添付の名前: ok=%v %+v", ok, p)
	}

	// 予約（まだ送らない）。添付は scheduledFile の一つ
	sched := uuid.New()
	later := now.Add(time.Hour)
	must(anns.InsertAnnouncement(ctx, app.Announcement{ID: sched, FiscalYearID: fy, SentBy: sender, Title: "予約", Targets: target,
		CreatedAt: now, ScheduledAt: &later, FileIDs: []uuid.UUID{scheduledFile}}))
	due, ok, err := anns.LockDue(ctx, sched, later)
	must(err)
	if !ok || len(due.Attachments) != 1 || due.Attachments[0].ID != scheduledFile {
		t.Fatalf("予約の送信で添付が見えない: ok=%v %+v", ok, due.Attachments)
	}

	// 4. 読める人: 受け手・年度の役割表の人は読める。無関係の人・予約中の宛先候補は読めない
	can := func(who uuid.UUID, f uuid.UUID) bool {
		t.Helper()
		ok, err := anns.CanReadFile(ctx, who, f)
		must(err)
		return ok
	}
	if !can(rep, guide) {
		t.Error("受け手は読める")
	}
	if can(outsider, guide) {
		t.Error("無関係の人は読めない")
	}
	if !can(staffer, guide) || !can(staffer, scheduledFile) {
		t.Error("年度の役割表の人は読める（送った後も、予約中も）")
	}
	if can(cand, scheduledFile) {
		t.Error("予約中の宛先候補は読めない（まだ送っていない）")
	}

	// 5. 上げた人の確かめ: 検査を通り・削除の印がなく・自分のものだけ数える
	n, err := anns.OwnCleanFiles(ctx, sender, []uuid.UUID{guide, table})
	must(err)
	if n != 2 {
		t.Errorf("上げた検査済みの数 = %d, want 2", n)
	}
	if n, err = anns.OwnCleanFiles(ctx, sender, []uuid.UUID{guide, deleted, scanning}); err != nil || n != 1 {
		t.Errorf("削除・検査中は数えない: %d %v", n, err)
	}
	if n, err = anns.OwnCleanFiles(ctx, outsider, []uuid.UUID{guide}); err != nil || n != 0 {
		t.Errorf("ほかの人のファイルは数えない: %d %v", n, err)
	}
}

func attachNames(list []app.Attachment) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.Name)
	}
	return out
}
