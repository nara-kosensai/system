package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 割り当て（自動割り当て・手動の編集・公開）の SQL。旧 Hono の assign/store.ts と同じ表と条件を使う。
// 部門の枠（合同の持ち場の枠を含む）の条件は inDept（旧 inDepartment）と同じ。

var _ app.AssignStore = (*Store)(nil)

// inDept は部門の枠（合同の持ち場の枠を含む）の条件。table は shift_slots か published_shifts（どちらも department_id と post_id を持つ）。
const inDept = `(%[1]s.department_id = $%[2]d OR %[1]s.post_id IN (SELECT post_id FROM post_departments WHERE department_id = $%[2]d))`

// runStaleError は再起動で中断された実行の error（旧 Hono と同じ文言）
const runStaleError = "サーバー再起動で中断されました"

func (s *Store) SolveSlots(ctx context.Context) ([]domain.SolveSlot, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, post_id, starts_at, ends_at, min_people, max_people FROM shift_slots ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SolveSlot{}
	for rows.Next() {
		var sl domain.SolveSlot
		var start, end time.Time
		if err := rows.Scan(&sl.ID, &sl.DepartmentID, &sl.PostID, &start, &end, &sl.MinPeople, &sl.MaxPeople); err != nil {
			return nil, err
		}
		sl.Start, sl.End = start.UnixMilli(), end.UnixMilli()
		out = append(out, sl)
	}
	return out, rows.Err()
}

func (s *Store) SolveUsers(ctx context.Context) ([]domain.SolveUser, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, target_minutes, max_minutes FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out := []domain.SolveUser{}
	index := map[int]int{}
	for rows.Next() {
		var u domain.SolveUser
		if err := rows.Scan(&u.ID, &u.TargetMinutes, &u.MaxMinutes); err != nil {
			rows.Close()
			return nil, err
		}
		u.DepartmentIDs = []int{}
		index[u.ID] = len(out)
		out = append(out, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	roles, err := s.q(ctx).Query(ctx, `SELECT user_id, department_id FROM user_roles ORDER BY user_id, department_id`)
	if err != nil {
		return nil, err
	}
	defer roles.Close()
	for roles.Next() {
		var userID, deptID int
		if err := roles.Scan(&userID, &deptID); err != nil {
			return nil, err
		}
		if i, ok := index[userID]; ok {
			out[i].DepartmentIDs = append(out[i].DepartmentIDs, deptID)
		}
	}
	return out, roles.Err()
}

func (s *Store) SolveAvailabilities(ctx context.Context) ([]domain.SolveAvailability, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT user_id, type, department_id, starts_at, ends_at FROM availabilities ORDER BY starts_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SolveAvailability{}
	for rows.Next() {
		var a domain.SolveAvailability
		var start, end time.Time
		if err := rows.Scan(&a.UserID, &a.Type, &a.DepartmentID, &start, &end); err != nil {
			return nil, err
		}
		a.Start, a.End = start.UnixMilli(), end.UnixMilli()
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) Assignments(ctx context.Context) ([]domain.Assignment, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT user_id, slot_id, source, locked, status FROM assignments ORDER BY slot_id, user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Assignment{}
	for rows.Next() {
		var a domain.Assignment
		if err := rows.Scan(&a.UserID, &a.SlotID, &a.Source, &a.Locked, &a.Status); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// scanPublished は公開版の行（user_id, slot_id, department_id, post_id, post, starts_at, ends_at）を読む。
func scanPublished(rows pgx.Rows) ([]domain.PublishedShift, error) {
	defer rows.Close()
	out := []domain.PublishedShift{}
	for rows.Next() {
		var p domain.PublishedShift
		if err := rows.Scan(&p.UserID, &p.SlotID, &p.DepartmentID, &p.PostID, &p.Post, &p.StartsAt, &p.EndsAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Published は公開版。持ち場の名前は今の名前を出し、持ち場が消えていれば公開した時点の名前にする（旧 publishedRows）。
func (s *Store) Published(ctx context.Context, departmentID *int) ([]domain.PublishedShift, error) {
	const q = `SELECT ps.user_id, ps.slot_id, ps.department_id, ps.post_id, COALESCE(p.name, ps.post_name), ps.starts_at, ps.ends_at
FROM published_shifts ps LEFT JOIN posts p ON p.id = ps.post_id
WHERE ($1::int IS NULL OR (ps.department_id = $1::int OR ps.post_id IN (SELECT post_id FROM post_departments WHERE department_id = $1::int)))
ORDER BY ps.starts_at, ps.slot_id, ps.user_id`
	rows, err := s.q(ctx).Query(ctx, q, departmentID)
	if err != nil {
		return nil, err
	}
	return scanPublished(rows)
}

// DepartmentRows は部門の枠の今の割り当て（持ち場の名前つき）。公開のときの「今」になる。
func (s *Store) DepartmentRows(ctx context.Context, departmentID int) ([]domain.PublishedShift, error) {
	const q = `SELECT a.user_id, a.slot_id, sl.department_id, sl.post_id, p.name, sl.starts_at, sl.ends_at
FROM assignments a
JOIN shift_slots sl ON sl.id = a.slot_id
JOIN posts p ON p.id = sl.post_id
WHERE (sl.department_id = $1 OR sl.post_id IN (SELECT post_id FROM post_departments WHERE department_id = $1))
ORDER BY sl.starts_at, a.slot_id, a.user_id`
	rows, err := s.q(ctx).Query(ctx, q, departmentID)
	if err != nil {
		return nil, err
	}
	return scanPublished(rows)
}

func (s *Store) Unconfirmed(ctx context.Context) ([]app.UnconfirmedChange, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT DISTINCT user_id, department_id FROM shift_changes WHERE acknowledged_at IS NULL ORDER BY user_id, department_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.UnconfirmedChange{}
	for rows.Next() {
		var c app.UnconfirmedChange
		if err := rows.Scan(&c.UserID, &c.DepartmentID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// runCols は実行の行の列（scanRun の順）。
const runCols = `id, status, phase, started_at, finished_at, options, result, error, proposal, closed_at`

// scanRun は実行の行を読む。案は閉じていれば nil（旧 toRun）。
func scanRun(row pgx.Row) (domain.Run, error) {
	var (
		r                         domain.Run
		options, result, proposal []byte
		errText                   *string
		closedAt                  *time.Time
	)
	if err := row.Scan(&r.ID, &r.Status, &r.Phase, &r.StartedAt, &r.FinishedAt, &options, &result, &errText, &proposal, &closedAt); err != nil {
		return domain.Run{}, err
	}
	r.Error = errText
	if options != nil {
		// 部門の指定がない古い実行（全部門）は nil のまま
		var o struct {
			DepartmentID *int `json:"departmentId"`
		}
		if err := json.Unmarshal(options, &o); err != nil {
			return domain.Run{}, err
		}
		r.DepartmentID = o.DepartmentID
	}
	if result != nil {
		var sum domain.RunSummary
		if err := json.Unmarshal(result, &sum); err != nil {
			return domain.Run{}, err
		}
		r.Result = &sum
	}
	if proposal != nil && closedAt == nil {
		var p domain.Proposal
		if err := json.Unmarshal(proposal, &p); err != nil {
			return domain.Run{}, err
		}
		if p.Add == nil {
			p.Add = []domain.Pair{}
		}
		if p.Remove == nil {
			p.Remove = []domain.Pair{}
		}
		r.Proposal = &p
	}
	return r, nil
}

func (s *Store) LatestRun(ctx context.Context, departmentID *int) (*domain.Run, error) {
	const q = `SELECT ` + runCols + ` FROM assignment_runs
WHERE ($1::text IS NULL OR options ->> 'departmentId' = $1::text)
ORDER BY id DESC LIMIT 1`
	var dept *string
	if departmentID != nil {
		v := itoa(*departmentID)
		dept = &v
	}
	r, err := scanRun(s.q(ctx).QueryRow(ctx, q, dept))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) GetRun(ctx context.Context, id int) (*domain.Run, error) {
	r, err := scanRun(s.q(ctx).QueryRow(ctx, `SELECT `+runCols+` FROM assignment_runs WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) Lock(ctx context.Context, key string) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, key)
	return err
}

func (s *Store) HasRunningRun(ctx context.Context) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assignment_runs WHERE status = 'running')`).Scan(&ok)
	return ok, err
}

func (s *Store) InsertRun(ctx context.Context, startedBy int, o domain.RunOptions) (domain.Run, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return domain.Run{}, err
	}
	var by *int
	if startedBy != 0 {
		by = &startedBy
	}
	return scanRun(s.q(ctx).QueryRow(ctx,
		`INSERT INTO assignment_runs (status, started_by, options) VALUES ('running', $1, $2::jsonb) RETURNING `+runCols,
		by, b))
}

func (s *Store) UpdateRun(ctx context.Context, id int, p app.RunPatch) error {
	sets := []string{}
	args := []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if p.Status != nil {
		add("status", *p.Status)
		if *p.Status != "running" {
			sets = append(sets, "finished_at = now()")
		}
	}
	if p.Phase != nil {
		add("phase", *p.Phase)
	}
	if p.Error != nil {
		add("error", *p.Error)
	}
	if p.Result != nil {
		b, err := json.Marshal(p.Result)
		if err != nil {
			return err
		}
		add("result", b)
		sets[len(sets)-1] = sets[len(sets)-1] + "::jsonb"
	}
	if p.Proposal != nil {
		b, err := json.Marshal(p.Proposal)
		if err != nil {
			return err
		}
		add("proposal", b)
		sets[len(sets)-1] = sets[len(sets)-1] + "::jsonb"
	}
	if len(sets) == 0 {
		return nil
	}
	_, err := s.q(ctx).Exec(ctx, "UPDATE assignment_runs SET "+join(sets)+" WHERE id = $1", args...)
	return err
}

func (s *Store) FailStaleRuns(ctx context.Context, cutoff time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE assignment_runs SET status = 'failed', phase = 'failed', error = $2, finished_at = now()
WHERE status = 'running' AND started_at < $1`, cutoff, runStaleError)
	return err
}

// ClaimProposal は適用を待つ案を閉じて返す。案がない・閉じている・部門がない実行は ok=false（閉じない）。
func (s *Store) ClaimProposal(ctx context.Context, id int) (*domain.Run, bool, error) {
	r, err := scanRun(s.q(ctx).QueryRow(ctx, `UPDATE assignment_runs SET closed_at = now()
WHERE id = $1 AND closed_at IS NULL AND proposal IS NOT NULL AND options ->> 'departmentId' IS NOT NULL
RETURNING `+runCols, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	// 閉じた行の案は scanRun が外すので、閉じる前の案を読み直す（ここで閉じた案の中身が要る）
	proposal, err := s.proposalOf(ctx, id)
	if err != nil {
		return nil, false, err
	}
	r.Proposal = proposal
	return &r, proposal != nil, nil
}

// proposalOf は閉じた実行の案（ClaimProposal のあとに中身を読むため）。
func (s *Store) proposalOf(ctx context.Context, id int) (*domain.Proposal, error) {
	var raw []byte
	if err := s.q(ctx).QueryRow(ctx, `SELECT proposal FROM assignment_runs WHERE id = $1`, id).Scan(&raw); err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, nil
	}
	var p domain.Proposal
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Add == nil {
		p.Add = []domain.Pair{}
	}
	if p.Remove == nil {
		p.Remove = []domain.Pair{}
	}
	return &p, nil
}

func (s *Store) CloseProposal(ctx context.Context, id int) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE assignment_runs SET closed_at = now()
WHERE id = $1 AND closed_at IS NULL AND proposal IS NOT NULL`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) ApplyAssignments(ctx context.Context, add, remove []domain.Pair) error {
	q := s.q(ctx)
	for _, p := range remove {
		if _, err := q.Exec(ctx, `DELETE FROM assignments WHERE user_id = $1 AND slot_id = $2 AND status = 'draft' AND locked = false`, p.UserID, p.SlotID); err != nil {
			return err
		}
	}
	for _, p := range add {
		if _, err := q.Exec(ctx, `INSERT INTO assignments (user_id, slot_id, source, locked) VALUES ($1, $2, 'auto', false) ON CONFLICT DO NOTHING`, p.UserID, p.SlotID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) InsertManual(ctx context.Context, p domain.Pair) (bool, error) {
	var userID int
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO assignments (user_id, slot_id, source, locked) VALUES ($1, $2, 'manual', true)
ON CONFLICT DO NOTHING RETURNING user_id`, p.UserID, p.SlotID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) DeleteAssignment(ctx context.Context, p domain.Pair) (*domain.Assignment, error) {
	var a domain.Assignment
	err := s.q(ctx).QueryRow(ctx, `DELETE FROM assignments WHERE user_id = $1 AND slot_id = $2
RETURNING user_id, slot_id, source, locked, status`, p.UserID, p.SlotID).
		Scan(&a.UserID, &a.SlotID, &a.Source, &a.Locked, &a.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) SetLocked(ctx context.Context, p domain.Pair, locked bool) (bool, error) {
	var userID int
	err := s.q(ctx).QueryRow(ctx, `UPDATE assignments SET locked = $3 WHERE user_id = $1 AND slot_id = $2 RETURNING user_id`,
		p.UserID, p.SlotID, locked).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) SetDepartmentStatus(ctx context.Context, departmentID int, from, to string) error {
	q := `UPDATE assignments SET status = $3 WHERE status = $2 AND slot_id IN (
SELECT sl.id FROM shift_slots sl WHERE ` + sprintfDept("sl", 1) + `)`
	_, err := s.q(ctx).Exec(ctx, q, departmentID, from, to)
	return err
}

func (s *Store) ReplacePublished(ctx context.Context, departmentID int, rows []domain.PublishedShift) error {
	q := s.q(ctx)
	if _, err := q.Exec(ctx, `DELETE FROM published_shifts WHERE `+sprintfDept("published_shifts", 1), departmentID); err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := q.Exec(ctx, `INSERT INTO published_shifts (user_id, slot_id, department_id, post_id, post_name, starts_at, ends_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, r.UserID, r.SlotID, r.DepartmentID, r.PostID, r.Post, r.StartsAt, r.EndsAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Unpublish(ctx context.Context, departmentID int) ([]domain.Pair, error) {
	rows, err := s.q(ctx).Query(ctx, `DELETE FROM published_shifts WHERE `+sprintfDept("published_shifts", 1)+` RETURNING user_id, slot_id`, departmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Pair{}
	for rows.Next() {
		var p domain.Pair
		if err := rows.Scan(&p.UserID, &p.SlotID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) DeleteOpenChange(ctx context.Context, userID, slotID int) (bool, *domain.ShiftAt, error) {
	var raw []byte
	err := s.q(ctx).QueryRow(ctx, `DELETE FROM shift_changes WHERE user_id = $1 AND slot_id = $2 AND acknowledged_at IS NULL RETURNING before`,
		userID, slotID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	if raw == nil {
		return true, nil, nil
	}
	var at domain.ShiftAt
	if err := json.Unmarshal(raw, &at); err != nil {
		return false, nil, err
	}
	return true, &at, nil
}

func (s *Store) InsertChange(ctx context.Context, c domain.ShiftChange) error {
	before, err := jsonOrNil(c.Before)
	if err != nil {
		return err
	}
	after, err := jsonOrNil(c.After)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO shift_changes (user_id, slot_id, department_id, before, after)
VALUES ($1, $2, $3, $4::jsonb, $5::jsonb)`, c.UserID, c.SlotID, c.DepartmentID, before, after)
	return err
}

// jsonOrNil は値を JSON にする。nil は SQL の NULL（any(nil)）。
func jsonOrNil(v *domain.ShiftAt) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	return b, err
}

func (s *Store) SetPublishedAt(ctx context.Context, at time.Time) error {
	b, err := json.Marshal(domain.IsoMillis(at))
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ('shifts_published_at', $1::jsonb)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, b)
	return err
}

func itoa(n int) string { return strconv.Itoa(n) }

func join(xs []string) string { return strings.Join(xs, ", ") }

// sprintfDept は inDept の条件（table の部門の枠）を、引数番号 n の部門の ID で作る。
func sprintfDept(table string, n int) string { return fmt.Sprintf(inDept, table, n) }
