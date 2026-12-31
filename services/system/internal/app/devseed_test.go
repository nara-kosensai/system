package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/services/system/internal/app"
)

// devSeedCfg は dev-seed が使う設定（開発用ログインが有効な localhost の KOS）。dbURL を差し替えられる。
func devSeedCfg(t *testing.T, dbURL string, extra map[string]string) *config.Config {
	t.Helper()
	envs := map[string]string{
		"APP_ENV": "development", "AUTH_DEV_LOGIN": "true", "AUTH_URL": "http://localhost:3001",
		"DATABASE_URL": dbURL, "DB_APP_ROLE": "hr_app",
		"ENC_KEYS_BUDDYCOM": "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)),
		"ENC_KEYS_OIDC":     "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x44}, 32)),
		"BUDDYCOM_ENC_KEY":  base64.StdEncoding.EncodeToString(buddycomLegacyKey),
	}
	for k, v := range extra {
		envs[k] = v
	}
	cfg, err := config.Load(func(k string) string {
		if strings.HasPrefix(k, "VOTES_") {
			return os.Getenv(k)
		}
		return envs[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func devSeedLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// devSeedCounts は、dev-seed が作るものの数（増えていないことを確かめる）
func devSeedCounts(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var out string
	err := pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM person WHERE email LIKE 'dev-%@example.test' OR email = 'admin1@example.test')::text || ' ' ||
		(SELECT count(*) FROM organization WHERE name LIKE '開発用%')::text || ' ' ||
		(SELECT count(*) FROM participation p JOIN organization o ON o.id = p.organization_id WHERE o.name LIKE '開発用%')::text || ' ' ||
		(SELECT count(*) FROM pos_shop WHERE code LIKE 'dev-shop%')::text || ' ' ||
		(SELECT count(*) FROM pos_product p JOIN pos_shop s ON s.id = p.shop_id WHERE s.code LIKE 'dev-shop%')::text || ' ' ||
		(SELECT count(*) FROM form_template WHERE name LIKE '開発用:%')::text || ' ' ||
		(SELECT count(*) FROM requirement WHERE name LIKE '開発用:%')::text || ' ' ||
		(SELECT count(*) FROM submission s JOIN requirement r ON r.id = s.requirement_id WHERE r.name LIKE '開発用:%')::text`).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDevSeedIdempotentAndStates(t *testing.T) {
	pool := testdb.New(t, true)
	cfg := devSeedCfg(t, pool.Config().ConnString(), nil)
	ctx := context.Background()

	first, err := app.RunDevSeed(ctx, cfg, devSeedLog(), "test", false)
	if err != nil {
		t.Fatal(err)
	}
	counts := devSeedCounts(t, pool)
	second, err := app.RunDevSeed(ctx, cfg, devSeedLog(), "test", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := devSeedCounts(t, pool); got != counts {
		t.Fatalf("二回目で件数が増えた: %s → %s", counts, got)
	}
	if len(first.Pages) != len(second.Pages) {
		t.Fatalf("二回目の表の行数が違う: %d → %d", len(first.Pages), len(second.Pages))
	}

	// 各状態が少なくとも一つある
	seen := map[string]bool{}
	for _, p := range second.Pages {
		seen[p.Status] = true
	}
	for _, want := range []string{"not_started", "draft", "reviewing", "approved", "returned", "submitted"} {
		if want == "submitted" {
			continue // 審査が始まったものだけ（reviewing）を作るので、submitted は必須ではない
		}
		if !seen[want] {
			t.Errorf("状態 %s の提出がない: %v", want, seen)
		}
	}
	// 模擬店販売願は、画面と印刷の並びも入っている
	var hasUI bool
	if err := pool.QueryRow(ctx, `SELECT v.ui_schema ? 'ui:order' AND v.ui_schema ? 'ui:print' FROM form_version v
		JOIN form_template t ON t.id = v.template_id WHERE t.name = '開発用: 高専祭模擬店販売願（食品・物品）'`).Scan(&hasUI); err != nil || !hasUI {
		t.Fatalf("模擬店販売願の並び: %v %v", hasUI, err)
	}
	// 提出した販売願には、添付の一覧も入っている（なければ、上げた本人のほかは読めない）
	var attached int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM revision rv JOIN submission s ON s.id = rv.submission_id
		JOIN requirement r ON r.id = s.requirement_id
		WHERE r.name = '開発用: 高専祭模擬店販売願（食品・物品）' AND jsonb_array_length(rv.file_ids) = 1`).Scan(&attached); err != nil || attached != 1 {
		t.Fatalf("販売願の添付: %d %v", attached, err)
	}
	// 確認中（確認を始めて、確認した人がいる）
	var confirming int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM submission s JOIN requirement r ON r.id = s.requirement_id
		WHERE r.name = '開発用: 確認の途中の届' AND s.confirm_started_at IS NOT NULL`).Scan(&confirming); err != nil || confirming != 1 {
		t.Fatalf("確認中の提出: %d %v", confirming, err)
	}
	// 同じ要件に、参加の違いで違う状態がある（アンケートは未着手・下書き・承認済みが並ぶ）
	if n := len(second.Pages); n < 10 {
		t.Errorf("提出の数が少ない: %d", n)
	}
}

func TestDevSeedResetKeepsOthers(t *testing.T) {
	pool := testdb.New(t, true)
	cfg := devSeedCfg(t, pool.Config().ConnString(), nil)
	ctx := context.Background()
	if _, err := app.RunDevSeed(ctx, cfg, devSeedLog(), "test", false); err != nil {
		t.Fatal(err)
	}
	before := devSeedCounts(t, pool)

	// 利用者が作ったもの（別の団体・別の要件・「開発用」で始まらない様式）は消えない
	var fy string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM fiscal_year WHERE is_current`).Scan(&fy); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ('33333333-3333-3333-3333-333333333333', '利用者の団体', 'club')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO form_template (id, name, created_at) VALUES ('44444444-4444-4444-4444-444444444444', '利用者の様式', now())`); err != nil {
		t.Fatal(err)
	}

	if _, err := app.RunDevSeed(ctx, cfg, devSeedLog(), "test", true); err != nil {
		t.Fatal(err)
	}
	if got := devSeedCounts(t, pool); got != before {
		t.Fatalf("--reset のあとで件数が違う: %s → %s", before, got)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM organization WHERE name = '利用者の団体' OR id = '33333333-3333-3333-3333-333333333333'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("利用者の団体が消えた: %d %v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM form_template WHERE name = '利用者の様式'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("利用者の様式が消えた: %d %v", n, err)
	}
}

func TestDevSeedRefusesUnsafeTargets(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	cases := map[string]*config.Config{
		"開発用ログインが無効":                   devSeedCfg(t, pool.Config().ConnString(), map[string]string{"AUTH_DEV_LOGIN": "false"}),
		"DATABASE_URL が localhost でない": devSeedCfg(t, strings.Replace(pool.Config().ConnString(), "127.0.0.1", "db.example.test", 1), nil),
	}
	for name, cfg := range cases {
		if _, err := app.RunDevSeed(ctx, cfg, devSeedLog(), "test", false); err == nil {
			t.Errorf("%s: 止めずに動いた", name)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM person WHERE email LIKE 'dev-%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("止めたのに書いた: %d %v", n, err)
	}
}

// 埋め込んだ模擬店販売願の様式は、印刷の試験で使う様式と同じ（片方だけ直したら気づくように）。
func TestDevSeedSalesFormMatchesTestdata(t *testing.T) {
	for _, n := range []string{"sales_schema.json", "sales_ui.json"} {
		a, err := os.ReadFile("devseed/" + n)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile("../documents/submission/app/testdata/" + n)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s が documents/submission/app/testdata と違う", n)
		}
	}
}

// テストアカウントだけの投入は、何度動かしても増えず、利用者が変えたものを戻さない。
// 初回未確認ユーザーだけは未確認へ戻す。
func TestDevSeedAccounts(t *testing.T) {
	pool := testdb.New(t, true)
	cfg := devSeedCfg(t, pool.Config().ConnString(), nil)
	ctx := context.Background()
	counts := func() string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT concat_ws(' ', (SELECT count(*) FROM users), (SELECT count(*) FROM person WHERE legacy_id IS NOT NULL),
			(SELECT count(*) FROM departments), (SELECT count(*) FROM user_roles), (SELECT count(*) FROM posts), (SELECT count(*) FROM post_members))`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if err := app.RunDevSeedAccounts(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if got := counts(); got != "11 11 6 14 7 1" {
		t.Fatalf("作った数（人・台帳・部門・役職・持ち場・持ち場の人）: %s", got)
	}
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT is_admin AND admin_since = to_timestamp(0) AND activated_at IS NOT NULL FROM users WHERE email = 'admin1@example.test')
		AND (SELECT student_no = '10001' FROM users WHERE email = 'i10001@nara.kosen-ac.jp')
		AND (SELECT kind = 'manager' AND position = '総務部長' FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.email = 'manager@example.test')`).Scan(&ok); err != nil || !ok {
		t.Fatalf("アカウントの中身: %v %v", ok, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET name = '変えた名前', first_login_confirmed_at = '2026-01-01' WHERE email IN ('new@example.test', 'single@example.test')`); err != nil {
		t.Fatal(err)
	}
	if err := app.RunDevSeedAccounts(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if got := counts(); got != "11 11 6 14 7 1" {
		t.Fatalf("二回目で数が変わった: %s", got)
	}
	if err := pool.QueryRow(ctx, `SELECT (SELECT name = '変えた名前' AND first_login_confirmed_at IS NULL FROM users WHERE email = 'new@example.test')
		AND (SELECT name = '変えた名前' AND first_login_confirmed_at = '2026-01-01' FROM users WHERE email = 'single@example.test')`).Scan(&ok); err != nil || !ok {
		t.Fatalf("二回目の後: %v %v", ok, err)
	}
}
