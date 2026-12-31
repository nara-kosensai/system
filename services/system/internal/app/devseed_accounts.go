package app

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/tx"
	bcdomain "github.com/fumikun/hr/services/system/internal/buddycom/domain"
)

// devSeedRole はテストアカウントの部門での役職。Kind が空なら一般。
type devSeedRole struct {
	Department string
	Requires   bool // シフト希望の入力が要る
	Kind       string
	Position   string
}

type devSeedAccount struct {
	Email, Name string
	Admin       bool
	Unconfirmed bool // 初回の確認をまだしていない
	Roles       []devSeedRole
}

var devSeedDepartments = []string{"総務部", "企画部", "模擬店部", "デコレ部", "展示部", "放送部"}

// devSeedAccounts はシフトなどを試すためのテストアカウント（PLAN.md 10.1）。
var devSeedAccounts = []devSeedAccount{
	{Email: "admin1@example.test", Name: "管理者1", Admin: true, Roles: []devSeedRole{{Department: "総務部", Requires: true}}},
	{Email: "admin2@example.test", Name: "管理者2", Admin: true, Roles: []devSeedRole{{Department: "総務部", Requires: true}}},
	{Email: "single@example.test", Name: "単一部門ユーザー", Roles: []devSeedRole{{Department: "模擬店部", Requires: true}}},
	{Email: "multi@example.test", Name: "掛け持ちユーザー", Roles: []devSeedRole{
		{Department: "デコレ部", Requires: true}, {Department: "展示部", Requires: true}, {Department: "放送部", Requires: true}}},
	{Email: "new@example.test", Name: "初回未確認ユーザー", Unconfirmed: true, Roles: []devSeedRole{{Department: "展示部", Requires: true}}},
	{Email: "norequire@example.test", Name: "入力不要ユーザー", Roles: []devSeedRole{{Department: "総務部"}}},
	// 幹部（組織図の確認用）
	{Email: "manager@example.test", Name: "幹部（総務部長）", Roles: []devSeedRole{{Department: "総務部", Kind: "manager", Position: "総務部長"}}},
	{Email: "manager-multi@example.test", Name: "幹部（模擬店部長・放送部は一般）", Roles: []devSeedRole{
		{Department: "模擬店部", Kind: "manager", Position: "部長"}, {Department: "放送部", Requires: true}}},
	// Buddycom の確認用（学籍番号はメールアドレスから決まる）。scripts/buddycom/sample-import.csv に 10001・10002 の分がある
	{Email: "i10001@nara.kosen-ac.jp", Name: "学生A（Buddycomあり）", Roles: []devSeedRole{{Department: "模擬店部", Requires: true}}},
	{Email: "i10002@nara.kosen-ac.jp", Name: "学生B（Buddycomあり）", Roles: []devSeedRole{{Department: "放送部", Requires: true}}},
	{Email: "i10003@nara.kosen-ac.jp", Name: "学生C（Buddycomなし）", Roles: []devSeedRole{{Department: "総務部", Requires: true}}},
}

// RunDevSeedAccounts はテストアカウント・部門・持ち場・シフトの日程だけを作る（hr dev-seed --accounts）。
// 既にあるものは書き換えない。初回未確認ユーザーだけは、確認画面を何度でも試せるように、毎回未確認へ戻す。
func RunDevSeedAccounts(ctx context.Context, cfg *config.Config) error {
	if err := devSeedGuard(cfg); err != nil {
		return err
	}
	pool, err := db.OpenRole(ctx, cfg.DatabaseURL, cfg.DBAppRole)
	if err != nil {
		return err
	}
	defer pool.Close()
	return pgx.BeginFunc(tx.WithSystem(ctx), pool, func(t pgx.Tx) error { return seedAccounts(ctx, t) })
}

func seedAccounts(ctx context.Context, t pgx.Tx) error {
	type stmt struct {
		sql  string
		args []any
	}
	var ss []stmt
	add := func(sql string, args ...any) { ss = append(ss, stmt{sql, args}) }

	add(`INSERT INTO departments (name) SELECT unnest($1::text[]) ON CONFLICT DO NOTHING`, devSeedDepartments)
	for _, a := range devSeedAccounts {
		var student *string
		if n, ok := bcdomain.StudentNoFromEmail(a.Email); ok {
			student = &n
		}
		// 有効化済みで作る。管理者は、すべての操作履歴を見られるように、任命の日時を最も古くする
		add(`INSERT INTO users (email, name, student_no, is_admin, activated_at, admin_since, first_login_confirmed_at)
			VALUES ($1, $2, $3, $4, now(), CASE WHEN $4 THEN to_timestamp(0) END, CASE WHEN $5 THEN NULL ELSE now() END)
			ON CONFLICT DO NOTHING`, a.Email, a.Name, student, a.Admin, a.Unconfirmed)
		for _, r := range a.Roles {
			kind := r.Kind
			if kind == "" {
				kind = "general"
			}
			add(`INSERT INTO user_roles (user_id, department_id, requires_availability, kind, position)
				SELECT u.id, d.id, $3, $4, NULLIF($5, '') FROM users u, departments d WHERE u.email = $1 AND d.name = $2
				ON CONFLICT DO NOTHING`, a.Email, r.Department, r.Requires, kind, r.Position)
		}
		if a.Unconfirmed {
			add(`UPDATE users SET first_login_confirmed_at = NULL WHERE email = $1`, a.Email)
			add(`UPDATE user_roles SET confirmed_at = NULL WHERE user_id = (SELECT id FROM users WHERE email = $1)`, a.Email)
		}
	}
	// 持ち場: 各部門に「全体」（誰でも可）と、模擬店部に一部の人だけの「調理」
	add(`INSERT INTO posts (department_id, name) SELECT id, '全体' FROM departments WHERE name = ANY($1) ON CONFLICT DO NOTHING`, devSeedDepartments)
	add(`WITH p AS (INSERT INTO posts (department_id, name, restricted) SELECT id, '調理', true FROM departments WHERE name = '模擬店部'
			ON CONFLICT DO NOTHING RETURNING id)
		INSERT INTO post_members (post_id, user_id) SELECT p.id, u.id FROM p, users u WHERE u.email = 'single@example.test' ON CONFLICT DO NOTHING`)
	// シフト調整の日程（日本時間）。管理者の画面で変更できる
	add(`INSERT INTO settings (key, value) VALUES ('event_days', '["2026-11-07","2026-11-08"]') ON CONFLICT DO NOTHING`)

	for _, s := range ss {
		if _, err := t.Exec(ctx, s.sql, s.args...); err != nil {
			return err
		}
	}
	return nil
}
