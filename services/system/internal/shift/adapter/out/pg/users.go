package pg

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 利用者（旧 users・user_roles）・有効化・操作履歴（旧 audit_logs）・初回確認の表。旧 Hono と同じ表を同じ形で読み書きする。
// person・アカウント・編成の台帳への写しは、表のトリガーが書く（00003・00083・00099）ので、ここでは書かない。

var _ app.UsersStore = (*Store)(nil)

// activatedNow は、利用者が今ログインできるかの条件（旧 activationOf の active と同じ）。
const activatedNow = `u.is_admin
  OR EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id AND r.kind = 'manager')
  OR (u.activated_at IS NOT NULL AND u.activated_at <= $2)
  OR EXISTS (SELECT 1 FROM user_roles r JOIN departments d ON d.id = r.department_id
             WHERE r.user_id = u.id AND d.activated_at IS NOT NULL AND d.activated_at <= $2)`

// Users は利用者の一覧（id の順。役職は部門の順）。ids が nil なら全員。
func (s *Store) Users(ctx context.Context, ids []int) ([]domain.User, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT u.id, p.id, u.email, u.name, u.is_admin, u.target_minutes, u.max_minutes
FROM users u LEFT JOIN person p ON p.legacy_id = u.id WHERE ($1::int[] IS NULL OR u.id = ANY($1::int[])) ORDER BY u.id`, ids)
	if err != nil {
		return nil, err
	}
	out := []domain.User{}
	index := map[int]int{}
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.PersonID, &u.Email, &u.Name, &u.IsAdmin, &u.TargetMinutes, &u.MaxMinutes); err != nil {
			rows.Close()
			return nil, err
		}
		u.Roles = []domain.UserRole{}
		index[u.ID] = len(out)
		out = append(out, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	roles, err := s.q(ctx).Query(ctx, `SELECT user_id, department_id, requires_availability, kind::text, position, unit_id
FROM user_roles WHERE ($1::int[] IS NULL OR user_id = ANY($1::int[])) ORDER BY user_id, department_id`, ids)
	if err != nil {
		return nil, err
	}
	defer roles.Close()
	for roles.Next() {
		var uid int
		var r domain.UserRole
		if err := roles.Scan(&uid, &r.DepartmentID, &r.RequiresAvailability, &r.Kind, &r.Position, &r.UnitID); err != nil {
			return nil, err
		}
		if i, ok := index[uid]; ok {
			out[i].Roles = append(out[i].Roles, r)
		}
	}
	if err := roles.Err(); err != nil {
		return nil, err
	}
	// 執行部・放送部の所属（license_group_member。人を通して利用者に結ぶ）
	groups, err := s.q(ctx).Query(ctx, `SELECT p.legacy_id, m.group_code, m.title
FROM license_group_member m JOIN person p ON p.id = m.person_id
WHERE p.legacy_id IS NOT NULL AND m.group_code <> 'committee' AND ($1::int[] IS NULL OR p.legacy_id = ANY($1::int[]))
ORDER BY p.legacy_id, m.group_code`, ids)
	if err != nil {
		return nil, err
	}
	defer groups.Close()
	for groups.Next() {
		var uid int
		var g domain.UserGroup
		if err := groups.Scan(&uid, &g.Code, &g.Title); err != nil {
			return nil, err
		}
		if i, ok := index[uid]; ok {
			out[i].Groups = append(out[i].Groups, g)
		}
	}
	return out, groups.Err()
}

func (s *Store) AdminStateByID(ctx context.Context, id int) (*app.AdminState, error) {
	var a app.AdminState
	err := s.q(ctx).QueryRow(ctx, `SELECT id, email, is_admin, admin_since FROM users WHERE id = $1`, id).
		Scan(&a.ID, &a.Email, &a.IsAdmin, &a.AdminSince)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (s *Store) AdminStatesByEmail(ctx context.Context, emails []string) ([]app.AdminState, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, email, is_admin, admin_since FROM users WHERE email = ANY($1::text[])`, emails)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.AdminState
	for rows.Next() {
		var a app.AdminState
		if err := rows.Scan(&a.ID, &a.Email, &a.IsAdmin, &a.AdminSince); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) EmailTaken(ctx context.Context, email string, except int) (bool, error) {
	var taken bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1 AND id <> $2)`, email, except).Scan(&taken)
	return taken, err
}

func (s *Store) StudentNoTaken(ctx context.Context, studentNo string, except int) (bool, error) {
	var taken bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE student_no = $1 AND id <> $2)`, studentNo, except).Scan(&taken)
	return taken, err
}

func (s *Store) InsertUser(ctx context.Context, in domain.UserInput, studentNo *string, adminSince *time.Time, activatedAt time.Time) (int, error) {
	var id int
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO users (email, student_no, name, is_admin, target_minutes, max_minutes, admin_since, activated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		in.Email, studentNo, in.Name, in.IsAdmin, in.TargetMinutes, in.MaxMinutes, adminSince, activatedAt).Scan(&id)
	return id, err
}

func (s *Store) UpdateUser(ctx context.Context, id int, in domain.UserInput, studentNo *string, adminSince *time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE users SET email = $2, student_no = $3, name = $4, is_admin = $5,
target_minutes = $6, max_minutes = $7, admin_since = $8 WHERE id = $1`,
		id, in.Email, studentNo, in.Name, in.IsAdmin, in.TargetMinutes, in.MaxMinutes, adminSince)
	return err
}

func (s *Store) DeleteIdentity(ctx context.Context, userID int) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM user_identities WHERE user_id = $1`, userID)
	return err
}

// DeleteUser は利用者を消す。役職・持ち場のメンバー・Entra の固定は外部キーで一緒に消える。
// 執行部・放送部の所属は、人の行と一緒に消す（消した人に所属が残らないように。同じ tx の中で呼ぶ）。
func (s *Store) DeleteUser(ctx context.Context, id int) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM license_group_member WHERE person_id IN (SELECT id FROM person WHERE legacy_id = $1)`, id); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	return err
}

// SetUserGroups は執行部・放送部の所属を置き換える。一覧にない所属は外し、ある所属は役職を変える（変わるときだけ更新の時刻）。
// 人の行がない利用者には、所属を足さない（利用者の作成と同じ tx で人の行ができている）。
func (s *Store) SetUserGroups(ctx context.Context, id int, groups []domain.UserGroup) error {
	codes := make([]string, 0, len(groups))
	titles := make([]string, 0, len(groups))
	for _, g := range groups {
		codes = append(codes, g.Code)
		titles = append(titles, g.Title)
	}
	person := `(SELECT id FROM person WHERE legacy_id = $1)`
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM license_group_member
WHERE person_id = `+person+` AND NOT (group_code = ANY($2::text[]))`, id, codes); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO license_group_member (group_code, person_id, title, created_at, updated_at)
SELECT g.code, `+person+`, g.title, now(), now()
FROM unnest($2::text[], $3::text[]) AS g(code, title)
ON CONFLICT (group_code, person_id) DO UPDATE SET title = EXCLUDED.title, updated_at = now()
WHERE license_group_member.title IS DISTINCT FROM EXCLUDED.title`, id, codes, titles)
	return err
}

// SetRoles は役職を差分で置き換える（旧 setRoles）。残る役職の確認日時は保つ。
// 外れた部門しか持たない持ち場からは、そのメンバーを外す。
func (s *Store) SetRoles(ctx context.Context, userID int, roles []domain.UserRole) error {
	rows, err := s.q(ctx).Query(ctx, `SELECT department_id FROM user_roles WHERE user_id = $1`, userID)
	if err != nil {
		return err
	}
	existing := map[int]bool{}
	for rows.Next() {
		var d int
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return err
		}
		existing[d] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	wanted := map[int]bool{}
	for _, r := range roles {
		wanted[r.DepartmentID] = true
	}
	var removed []int
	for d := range existing {
		if !wanted[d] {
			removed = append(removed, d)
		}
	}
	slices.Sort(removed)
	if len(removed) > 0 {
		if _, err := s.q(ctx).Exec(ctx, `DELETE FROM user_roles WHERE user_id = $1 AND department_id = ANY($2::int[])`, userID, removed); err != nil {
			return err
		}
		if err := s.dropStaleMembers(ctx, userID, wanted); err != nil {
			return err
		}
	}
	for _, r := range roles {
		if existing[r.DepartmentID] {
			if _, err := s.q(ctx).Exec(ctx, `UPDATE user_roles SET requires_availability = $3, kind = $4::role_kind, position = $5, unit_id = $6
WHERE user_id = $1 AND department_id = $2`, userID, r.DepartmentID, r.RequiresAvailability, r.Kind, r.Position, r.UnitID); err != nil {
				return err
			}
			continue
		}
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO user_roles (user_id, department_id, requires_availability, kind, position, unit_id)
VALUES ($1, $2, $3, $4::role_kind, $5, $6)`, userID, r.DepartmentID, r.RequiresAvailability, r.Kind, r.Position, r.UnitID); err != nil {
			return err
		}
	}
	return nil
}

// dropStaleMembers は、持ち場の部門（合同の部門を含む）のどれにも所属しなくなった持ち場から、その人を外す（旧 setRoles）。
func (s *Store) dropStaleMembers(ctx context.Context, userID int, wanted map[int]bool) error {
	rows, err := s.q(ctx).Query(ctx, `SELECT post_id FROM post_members WHERE user_id = $1`, userID)
	if err != nil {
		return err
	}
	var mine []int
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return err
		}
		mine = append(mine, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(mine) == 0 {
		return err
	}
	posts, err := s.q(ctx).Query(ctx, `SELECT p.id, p.department_id, COALESCE(array_agg(pd.department_id)
FILTER (WHERE pd.department_id IS NOT NULL), '{}')::int[] FROM posts p
LEFT JOIN post_departments pd ON pd.post_id = p.id WHERE p.id = ANY($1::int[]) GROUP BY p.id, p.department_id`, mine)
	if err != nil {
		return err
	}
	var stale []int
	for posts.Next() {
		var id, dept int
		var shared []int
		if err := posts.Scan(&id, &dept, &shared); err != nil {
			posts.Close()
			return err
		}
		ok := wanted[dept]
		for _, d := range shared {
			ok = ok || wanted[d]
		}
		if !ok {
			stale = append(stale, id)
		}
	}
	posts.Close()
	if err := posts.Err(); err != nil || len(stale) == 0 {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `DELETE FROM post_members WHERE user_id = $1 AND post_id = ANY($2::int[])`, userID, stale)
	return err
}

func (s *Store) ClearIdentity(ctx context.Context, userID int) (string, string, bool, error) {
	var tid, oid string
	err := s.q(ctx).QueryRow(ctx, `DELETE FROM user_identities WHERE user_id = $1 RETURNING tid, oid`, userID).Scan(&tid, &oid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	return tid, oid, err == nil, err
}

func (s *Store) UserActivations(ctx context.Context) ([]app.UserActivation, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, activated_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.UserActivation
	for rows.Next() {
		var a app.UserActivation
		if err := rows.Scan(&a.UserID, &a.ActivatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetActivation は個人の有効になる日時を設定する（nil で停止）。管理者と幹部は対象にしない（旧 setActivation）。
func (s *Store) SetActivation(ctx context.Context, ids []int, at *time.Time) ([]int, error) {
	rows, err := s.q(ctx).Query(ctx, `UPDATE users SET activated_at = $2 WHERE id = ANY($1::int[]) AND is_admin = false
AND id NOT IN (SELECT user_id FROM user_roles WHERE kind = 'manager') RETURNING id`, ids, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out, rows.Err()
}

func (s *Store) InactiveUsers(ctx context.Context, ids []int, now time.Time) ([]int, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT u.id FROM users u WHERE u.id = ANY($1::int[]) AND NOT (`+activatedNow+`) ORDER BY u.id`,
		ids, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RevokeSessions は旧 users の人のセッションを失効させる（役職の管理者の解除と同じ、session の revoked_at）。
func (s *Store) RevokeSessions(ctx context.Context, legacyIDs []int, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE session SET revoked_at = $2 WHERE revoked_at IS NULL
AND person_id IN (SELECT id FROM person WHERE legacy_id = ANY($1::int[]))`, legacyIDs, now)
	return err
}

func (s *Store) AdminSince(ctx context.Context, id int) (*time.Time, error) {
	var since *time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT admin_since FROM users WHERE id = $1 AND is_admin`, id).Scan(&since)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return since, err
}

func (s *Store) AuditLogs(ctx context.Context, limit int, before *int, since time.Time) ([]app.AuditLog, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT a.id, a.actor_id, a.action, a.target, a.before, a.after, a.created_at, u.name
FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_id
WHERE ($1::int IS NULL OR a.id < $1) AND a.created_at >= $2
ORDER BY a.id DESC LIMIT $3`, before, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.AuditLog{}
	for rows.Next() {
		var l app.AuditLog
		var before, after []byte
		if err := rows.Scan(&l.ID, &l.ActorID, &l.Action, &l.Target, &before, &after, &l.CreatedAt, &l.ActorName); err != nil {
			return nil, err
		}
		if l.Before, err = jsonObject(before); err != nil {
			return nil, err
		}
		if l.After, err = jsonObject(after); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// jsonObject は jsonb の値を読む（SQL の NULL と JSON の null は nil）。
func jsonObject(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *Store) LegacyUser(ctx context.Context, id int) (app.LegacyUser, bool, error) {
	var u app.LegacyUser
	err := s.q(ctx).QueryRow(ctx, `SELECT email, name, is_admin, first_login_confirmed_at FROM users WHERE id = $1`, id).
		Scan(&u.Email, &u.Name, &u.IsAdmin, &u.ConfirmedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.LegacyUser{}, false, nil
	}
	return u, err == nil, err
}

func (s *Store) Active(ctx context.Context, id int, now time.Time) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT `+activatedNow+` FROM users u WHERE u.id = $1`, id, now).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

// OnboardingRoles は初回確認で見せる役職（希望の入力が要る、一般の役職）。
func (s *Store) OnboardingRoles(ctx context.Context, id int) ([]app.OnboardingRole, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT r.department_id, d.name, r.requires_availability FROM user_roles r
JOIN departments d ON d.id = r.department_id
WHERE r.user_id = $1 AND r.requires_availability AND r.kind = 'general' ORDER BY r.department_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.OnboardingRole{}
	for rows.Next() {
		var r app.OnboardingRole
		if err := rows.Scan(&r.DepartmentID, &r.Name, &r.RequiresAvailability); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ConfirmOnboarding は初回確認の日時を、利用者と役職に書く（旧 confirmOnboarding）。
func (s *Store) ConfirmOnboarding(ctx context.Context, id int, now time.Time) error {
	if _, err := s.q(ctx).Exec(ctx, `UPDATE users SET first_login_confirmed_at = $2 WHERE id = $1`, id, now); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `UPDATE user_roles SET confirmed_at = $2 WHERE user_id = $1`, id, now)
	return err
}
