package pg

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 部門・課・班・持ち場・枠（管理者の設定）と、本人のシフトの表。旧 Hono と同じ表を同じ形で読み書きする（02-FR-08）。

var _ app.StructureStore = (*Store)(nil)

const publishedAtKey = "shifts_published_at"

func (s *Store) InsertDepartment(ctx context.Context, name string) (app.Department, error) {
	var d app.Department
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO departments (name) VALUES ($1) RETURNING id, name, activated_at`, name).
		Scan(&d.ID, &d.Name, &d.ActivatedAt)
	return d, err
}

func (s *Store) RenameDepartment(ctx context.Context, id int, name string) (app.Department, error) {
	var d app.Department
	err := s.q(ctx).QueryRow(ctx, `UPDATE departments SET name = $2 WHERE id = $1::bigint RETURNING id, name, activated_at`, id, name).
		Scan(&d.ID, &d.Name, &d.ActivatedAt)
	return d, err
}

func (s *Store) DepartmentInUse(ctx context.Context, id int) (bool, error) {
	var used bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_roles WHERE department_id = $1::bigint)
OR EXISTS (SELECT 1 FROM shift_slots WHERE department_id = $1::bigint)`, id).Scan(&used)
	return used, err
}

// DeleteDepartment は部門の受付設定を消してから部門を消す（課・班・持ち場などは外部キーの連鎖で消える）。
func (s *Store) DeleteDepartment(ctx context.Context, id int) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM scope_settings WHERE scope_type = 'department' AND scope_id = $1::bigint`, id); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM departments WHERE id = $1::bigint`, id)
	return err
}

func (s *Store) Units(ctx context.Context) ([]app.Unit, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, name FROM department_units ORDER BY department_id, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Unit{}
	for rows.Next() {
		var u app.Unit
		if err := rows.Scan(&u.ID, &u.DepartmentID, &u.Name); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) InsertUnit(ctx context.Context, departmentID int, name string) (app.Unit, error) {
	var u app.Unit
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO department_units (department_id, name) VALUES ($1::int, $2) RETURNING id, department_id, name`,
		departmentID, name).Scan(&u.ID, &u.DepartmentID, &u.Name)
	return u, err
}

func (s *Store) RenameUnit(ctx context.Context, id int, name string) (app.Unit, error) {
	var u app.Unit
	err := s.q(ctx).QueryRow(ctx, `UPDATE department_units SET name = $2 WHERE id = $1::bigint RETURNING id, department_id, name`,
		id, name).Scan(&u.ID, &u.DepartmentID, &u.Name)
	return u, err
}

func (s *Store) UnitInUse(ctx context.Context, id int) (bool, error) {
	var used bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_roles WHERE unit_id = $1::bigint)`, id).Scan(&used)
	return used, err
}

func (s *Store) DeleteUnit(ctx context.Context, id int) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM department_units WHERE id = $1::bigint`, id)
	return err
}

// PostRows は持ち場（旧 loadPosts と同じ並び・同じ中身）。制限なしの持ち場のメンバーは、保存されていなければ空。
func (s *Store) PostRows(ctx context.Context) ([]app.Post, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, name, restricted FROM posts ORDER BY department_id, id`)
	if err != nil {
		return nil, err
	}
	out := []app.Post{}
	for rows.Next() {
		var p app.Post
		if err := rows.Scan(&p.ID, &p.DepartmentID, &p.Name, &p.Restricted); err != nil {
			rows.Close()
			return nil, err
		}
		p.MemberIDs, p.SharedDepartmentIDs = []int{}, []int{}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	idx := map[int]int{}
	for i, p := range out {
		idx[p.ID] = i
	}
	members, err := s.q(ctx).Query(ctx, `SELECT post_id, user_id FROM post_members ORDER BY post_id, user_id`)
	if err != nil {
		return nil, err
	}
	defer members.Close()
	for members.Next() {
		var postID, userID int
		if err := members.Scan(&postID, &userID); err != nil {
			return nil, err
		}
		if i, ok := idx[postID]; ok {
			out[i].MemberIDs = append(out[i].MemberIDs, userID)
		}
	}
	if err := members.Err(); err != nil {
		return nil, err
	}
	shared, err := s.q(ctx).Query(ctx, `SELECT post_id, department_id FROM post_departments ORDER BY post_id, department_id`)
	if err != nil {
		return nil, err
	}
	defer shared.Close()
	for shared.Next() {
		var postID, deptID int
		if err := shared.Scan(&postID, &deptID); err != nil {
			return nil, err
		}
		if i, ok := idx[postID]; ok {
			out[i].SharedDepartmentIDs = append(out[i].SharedDepartmentIDs, deptID)
		}
	}
	return out, shared.Err()
}

func (s *Store) InsertPost(ctx context.Context, departmentID int, name string, restricted bool) (int, error) {
	var id int
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO posts (department_id, name, restricted) VALUES ($1::int, $2, $3) RETURNING id`,
		departmentID, name, restricted).Scan(&id)
	return id, err
}

func (s *Store) UpdatePost(ctx context.Context, id int, name string, restricted bool) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE posts SET name = $2, restricted = $3 WHERE id = $1::bigint`, id, name, restricted)
	return err
}

// SetPostLinks はメンバーと合同の部門を入れ替える（旧 setMembers）。制限なしの持ち場はメンバーを残さない。
func (s *Store) SetPostLinks(ctx context.Context, p app.Post) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM post_members WHERE post_id = $1::bigint`, p.ID); err != nil {
		return err
	}
	if p.Restricted && len(p.MemberIDs) > 0 {
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO post_members (post_id, user_id) SELECT $1::int, u FROM unnest($2::int[]) AS u`,
			p.ID, int32s(p.MemberIDs)); err != nil {
			return err
		}
	}
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM post_departments WHERE post_id = $1::bigint`, p.ID); err != nil {
		return err
	}
	var shared []int
	for _, d := range p.SharedDepartmentIDs {
		if d != p.DepartmentID {
			shared = append(shared, d)
		}
	}
	if len(shared) > 0 {
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO post_departments (post_id, department_id) SELECT $1::int, d FROM unnest($2::int[]) AS d`,
			p.ID, int32s(shared)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) PostHasSlots(ctx context.Context, id int) (bool, error) {
	var used bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM shift_slots WHERE post_id = $1::bigint)`, id).Scan(&used)
	return used, err
}

// DeletePost は持ち場の受付設定を消してから持ち場を消す。
func (s *Store) DeletePost(ctx context.Context, id int) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM scope_settings WHERE scope_type = 'post' AND scope_id = $1::bigint`, id); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM posts WHERE id = $1::bigint`, id)
	return err
}

func (s *Store) CountMembersIn(ctx context.Context, userIDs []int, deptIDs []int) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(DISTINCT user_id) FROM user_roles
WHERE user_id = ANY($1::bigint[]) AND department_id = ANY($2::bigint[])`, int64s(userIDs), int64s(deptIDs)).Scan(&n)
	return n, err
}

func (s *Store) SlotRows(ctx context.Context) ([]app.SlotRecord, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, post_id, starts_at, ends_at, min_people, max_people
FROM shift_slots ORDER BY starts_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.SlotRecord{}
	for rows.Next() {
		var r app.SlotRecord
		if err := rows.Scan(&r.ID, &r.DepartmentID, &r.PostID, &r.StartsAt, &r.EndsAt, &r.MinPeople, &r.MaxPeople); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// InsertSlots は枠を作る。作った順（id の昇順）で返す。
func (s *Store) InsertSlots(ctx context.Context, inputs []app.SlotInput) ([]app.SlotRecord, error) {
	dept, post := make([]int32, 0, len(inputs)), make([]int32, 0, len(inputs))
	starts, ends := make([]time.Time, 0, len(inputs)), make([]time.Time, 0, len(inputs))
	minP, maxP := make([]int32, 0, len(inputs)), make([]int32, 0, len(inputs))
	for _, in := range inputs {
		dept = append(dept, int32(in.DepartmentID)) // #nosec G115 -- ID と人数は int4 の列から来たか、入力の検査で範囲を確かめた値
		post = append(post, int32(in.PostID))       // #nosec G115 -- ID と人数は int4 の列から来たか、入力の検査で範囲を確かめた値
		starts = append(starts, in.StartsAt)
		ends = append(ends, in.EndsAt)
		minP = append(minP, int32(in.MinPeople)) // #nosec G115 -- ID と人数は int4 の列から来たか、入力の検査で範囲を確かめた値
		maxP = append(maxP, int32(in.MaxPeople)) // #nosec G115 -- ID と人数は int4 の列から来たか、入力の検査で範囲を確かめた値
	}
	rows, err := s.q(ctx).Query(ctx, `WITH ins AS (
  INSERT INTO shift_slots (department_id, post_id, starts_at, ends_at, min_people, max_people)
  SELECT * FROM unnest($1::int[], $2::int[], $3::timestamptz[], $4::timestamptz[], $5::int[], $6::int[])
  RETURNING id, department_id, post_id, starts_at, ends_at, min_people, max_people
) SELECT id, department_id, post_id, starts_at, ends_at, min_people, max_people FROM ins ORDER BY id`,
		dept, post, starts, ends, minP, maxP)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.SlotRecord{}
	for rows.Next() {
		var r app.SlotRecord
		if err := rows.Scan(&r.ID, &r.DepartmentID, &r.PostID, &r.StartsAt, &r.EndsAt, &r.MinPeople, &r.MaxPeople); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpdateSlot(ctx context.Context, id int, b domain.SlotBody) (app.SlotRecord, error) {
	var r app.SlotRecord
	err := s.q(ctx).QueryRow(ctx, `UPDATE shift_slots SET starts_at = $2, ends_at = $3, min_people = $4, max_people = $5
WHERE id = $1::bigint RETURNING id, department_id, post_id, starts_at, ends_at, min_people, max_people`,
		id, b.StartsAt, b.EndsAt, b.MinPeople, b.MaxPeople).
		Scan(&r.ID, &r.DepartmentID, &r.PostID, &r.StartsAt, &r.EndsAt, &r.MinPeople, &r.MaxPeople)
	return r, err
}

func (s *Store) DeleteSlot(ctx context.Context, id int) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM shift_slots WHERE id = $1::bigint`, id)
	return err
}

func (s *Store) DeleteDepartmentSlots(ctx context.Context, departmentID int) (int, error) {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM shift_slots WHERE department_id = $1::bigint`, departmentID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// MyConfirmedShifts は本人の公開済みのシフト（公開版。編集中の割り当ては見ない。SPEC-22 22-FR-70）。
// 持ち場の名前は今の名前を出し、持ち場が消えていれば公開した時点の名前にする。
func (s *Store) MyConfirmedShifts(ctx context.Context, userID int) ([]app.MyShift, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT s.slot_id, s.starts_at, s.ends_at, COALESCE(d.name, ''), s.post_id, COALESCE(p.name, s.post_name)
FROM published_shifts s
LEFT JOIN departments d ON d.id = s.department_id
LEFT JOIN posts p ON p.id = s.post_id
WHERE s.user_id = $1::bigint
ORDER BY s.starts_at, s.slot_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.MyShift{}
	for rows.Next() {
		var m app.MyShift
		if err := rows.Scan(&m.SlotID, &m.StartsAt, &m.EndsAt, &m.Department, &m.PostID, &m.Post); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MyShiftChanges は本人がまだ確認していない、公開後の変更（SPEC-22 22-FR-65）。
func (s *Store) MyShiftChanges(ctx context.Context, userID int) ([]app.ShiftChange, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, before, after FROM shift_changes
WHERE user_id = $1::bigint AND acknowledged_at IS NULL
ORDER BY COALESCE(after, before) ->> 'startsAt', id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ShiftChange{}
	for rows.Next() {
		var c app.ShiftChange
		if err := rows.Scan(&c.ID, &c.Before, &c.After); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) AckShiftChanges(ctx context.Context, userID int, ids []int) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE shift_changes SET acknowledged_at = now()
WHERE user_id = $1::bigint AND id = ANY($2::int[]) AND acknowledged_at IS NULL`, userID, int32s(ids))
	return err
}

// PublishedAt は公開した日時。値が読めなければ nil（旧 Hono の Invalid Date を null で返すのと同じ）。
func (s *Store) PublishedAt(ctx context.Context) (*time.Time, error) {
	raw, found, err := s.settingValue(ctx, publishedAtKey)
	if err != nil || !found {
		return nil, err
	}
	var v string
	if json.Unmarshal(raw, &v) != nil {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}

func int32s(xs []int) []int32 {
	out := make([]int32, len(xs))
	for i, x := range xs {
		out[i] = int32(x) // #nosec G115 -- int4 の列の ID
	}
	return out
}

func int64s(xs []int) []int64 {
	out := make([]int64, len(xs))
	for i, x := range xs {
		out[i] = int64(x)
	}
	return out
}
