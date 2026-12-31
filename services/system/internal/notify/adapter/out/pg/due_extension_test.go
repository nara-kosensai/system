package pg_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/notify/app"
)

// 11-FR-87: 督促は団体ごとに延ばした締切で数える。締切が変わると、前の督促は終わり、同じ種類をもう一度送れる。
func TestRemindersFollowDueExtension(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewReminderStore(tx.NewRunner(pool))
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	person, fy, org, org2, part, part2, tmpl, ver := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	req, member := uuid.New(), uuid.New()
	exec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'r@example.test', 'r', 'student')`, person)
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '甲', 'club'), ($2, '乙', 'club')`, org, org2)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $5, 'exhibit', '甲の展示'), ($3, $4, $5, 'exhibit', '乙の展示')`, part, org, part2, org2, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES (gen_random_uuid(), $1, $3, 'representative'), (gen_random_uuid(), $2, $3, 'representative')`, part, part2, person)
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '様式', now())`, tmpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema) VALUES ($1, $2, 1, '{}')`, ver, tmpl)
	due := time.Date(2026, 12, 20, 14, 59, 0, 0, time.UTC)
	ext := due.AddDate(0, 0, 10)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, respondent_scope)
VALUES ($1, $3, '企画書', $4, true, $5, 'published', now(), 'participation'), ($2, $3, '健康調査', $4, false, $5, 'published', now(), 'member')`, req, member, fy, ver, due)
	exec(`INSERT INTO submission (id, participation_id, requirement_id, respondent_person_id, status, updated_at) VALUES (gen_random_uuid(), $1, $3, $4, 'draft', now()), (gen_random_uuid(), $2, $3, $4, 'draft', now())`, part, part2, member, person)
	exec(`INSERT INTO requirement_due_extension (requirement_id, participation_id, due_at, granted_by, updated_at) VALUES ($1, $3, $4, $5, now()), ($2, $3, $4, $5, now())`, req, member, part, ext, person)

	for name, read := range map[string]func(from, to time.Time) ([]app.Deadline, error){
		"代表者": func(from, to time.Time) ([]app.Deadline, error) { return s.DeadlinesBetween(ctx, from, to) },
		"回答者": func(from, to time.Time) ([]app.Deadline, error) { return s.RespondentDeadlinesBetween(ctx, from, to) },
	} {
		for _, c := range []struct {
			at   time.Time
			part uuid.UUID
		}{{due, part2}, {ext, part}} {
			got, err := read(c.at.Add(-time.Hour), c.at.Add(time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].ParticipationID != c.part || !got[0].DueAt.Equal(c.at) {
				t.Fatalf("%s %v: %+v", name, c.at, got)
			}
		}
	}

	claim := func(p uuid.UUID) bool {
		t.Helper()
		ok, err := s.ClaimReminder(ctx, req, p, person, "day_before", due)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for _, p := range []uuid.UUID{part, part2} {
		claim(p)
		exec(`INSERT INTO inbox_item (id, person_id, kind, title, body, link, due_at, source, created_at) VALUES (gen_random_uuid(), $1, 'todo', '明日が締切です', '', $2, $3, 'documents', now())`, person, app.ReminderLink(req, p), due)
	}
	if err := s.ResetReminders(ctx, req, part, due); err != nil {
		t.Fatal(err)
	}
	var link string
	if err := pool.QueryRow(ctx, `SELECT string_agg(link, ',') FROM inbox_item WHERE done_at IS NULL`).Scan(&link); err != nil || link != app.ReminderLink(req, part2) {
		t.Fatalf("残ったやること: %q %v", link, err)
	}
	if !claim(part) || claim(part2) {
		t.Fatal("延ばした団体だけ、もう一度送れるはず")
	}
}
