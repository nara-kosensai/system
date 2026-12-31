package legacyimport

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	accountsmigrations "github.com/fumikun/hr/services/accounts/db/migrations"
)

const (
	rpID = "nara-kosensai.com"
	// preSplit は 00081（Kosensai ID の分離）より前の版。passkey・federated_identity・user_identities のトリガーが生きている
	preSplit = "00080_rp_login.sql"
)

// systemFS は services/system の SQL マイグレーション。upTo が空でなければ、その版まで（"00080" など）にする。
// 00081（Kosensai ID の分離）は passkey などの表を消すので、移す前の状態を作るときは upTo を使う。
func systemFS(t *testing.T, upTo string) fs.FS {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "system", "db", "migrations")
	src := os.DirFS(dir)
	entries, err := fs.ReadDir(src, ".")
	if err != nil {
		t.Fatal(err)
	}
	m := fstest.MapFS{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if upTo != "" && e.Name() > upTo && strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		b, err := fs.ReadFile(src, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		m[e.Name()] = &fstest.MapFile{Data: b}
	}
	return m
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// seedHR は Hono の users（トリガーで person になる）と、Microsoft の結び付け、Go 時代の人（legacy なし）を作る。
// 戻り値は、移す対象の人の ID（alice・bob・carol）。
// withIdentity が真なら user_identities も作る（00081 より前の版だけ。00081 のあとは、その表へのトリガーが失敗する）。
func seedHR(t *testing.T, sys *pgxpool.Pool, withIdentity bool) (alice, bob, carol uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := sys.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// users への INSERT で person が作られる（トリガー）。is_admin は移さないことを確かめるため true にする
	exec(`INSERT INTO users (id, email, name, is_admin, activated_at) VALUES
		(1, 'Alice@nara.kosen-ac.jp', 'Alice', true, now()),
		(2, 'bob@nara-k.ac.jp', 'Bob', false, now()),
		(3, 'pending@example.jp', 'Pending', false, NULL)`)
	if withIdentity {
		exec(`INSERT INTO user_identities (user_id, tid, oid) VALUES (1, 'tenant-a', 'oid-alice')`)
	}
	exec(`UPDATE person SET status = 'invited' WHERE legacy_id = 3`)
	exec(`INSERT INTO person (id, email, display_name, affiliation, status, activated_at)
		VALUES ('00000000-0000-4000-8000-0000000000cc', 'carol@example.jp', 'Carol', 'external', 'suspended', now())`)
	var a, b uuid.UUID
	if err := sys.QueryRow(ctx, `SELECT id FROM person WHERE legacy_id = 1`).Scan(&a); err != nil {
		t.Fatal(err)
	}
	if err := sys.QueryRow(ctx, `SELECT id FROM person WHERE legacy_id = 2`).Scan(&b); err != nil {
		t.Fatal(err)
	}
	return a, b, uuid.MustParse("00000000-0000-4000-8000-0000000000cc")
}

func count(t *testing.T, pool *pgxpool.Pool, q string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestImportCopiesPeopleAndMicrosoftAndIsIdempotent(t *testing.T) {
	sys := testdb.NewWith(t, systemFS(t, preSplit))
	acc := testdb.NewWith(t, accountsmigrations.FS)
	alice, bob, carol := seedHR(t, sys, true)
	ctx := context.Background()

	sum, err := Run(ctx, sys, acc, Options{RPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum.Accounts.Inserted != 4 || sum.Persons != 4 {
		// 3 人（users 由来）と carol（Go 時代）のはず。persons の数は 4
		t.Fatalf("accounts: %+v persons=%d", sum.Accounts, sum.Persons)
	}
	// user_identities から1件（残りは、トリガーが federated_identity に写した同じ行なので変更なし）
	if sum.Microsoft.Inserted != 1 || sum.Microsoft.Unchanged != 1 || sum.InvitedNotActivated != 1 {
		t.Fatalf("microsoft=%+v invited=%d", sum.Microsoft, sum.InvitedNotActivated)
	}
	if !sum.PasskeyTable || sum.PasskeysRead != 0 {
		t.Fatalf("00080 の system DB: passkey 表=%v 読んだ数=%d", sum.PasskeyTable, sum.PasskeysRead)
	}

	// id は person.id そのもの。メールは小文字。admin は移さない
	var email, status string
	var isAdmin bool
	var activated bool
	if err := acc.QueryRow(ctx, `SELECT email, status, is_admin, activated_at IS NOT NULL FROM account WHERE id = $1`, alice).
		Scan(&email, &status, &isAdmin, &activated); err != nil {
		t.Fatal(err)
	}
	if email != "alice@nara.kosen-ac.jp" || status != "active" || isAdmin || !activated {
		t.Fatalf("alice: email=%q status=%q admin=%v activated=%v", email, status, isAdmin, activated)
	}
	// invited は active だが activated_at を空にする（ログインさせない）
	if n := count(t, acc, `SELECT count(*) FROM account WHERE email = 'pending@example.jp' AND status = 'active' AND activated_at IS NULL`); n != 1 {
		t.Fatalf("invited の写し: %d", n)
	}
	if n := count(t, acc, `SELECT count(*) FROM account WHERE id = $1 AND status = 'suspended'`, carol); n != 1 {
		t.Fatal("Go 時代の停止中の人の状態が写っていない")
	}
	// Microsoft は (provider, tenant, subject) で引ける形
	if n := count(t, acc, `SELECT count(*) FROM federated_identity WHERE provider = 'microsoft' AND tenant = 'tenant-a' AND subject = 'oid-alice' AND person_id = $1`, alice); n != 1 {
		t.Fatal("Microsoft の結び付けが写っていない")
	}
	if n := count(t, acc, `SELECT count(*) FROM federated_identity WHERE person_id = $1`, bob); n != 0 {
		t.Fatal("結び付けの無い人に Microsoft が出来た")
	}
	if n := count(t, acc, `SELECT count(*) FROM account`); n != 4 {
		t.Fatalf("account の数: %d", n)
	}

	// 2回目は何も変えない（upsert）
	sum2, err := Run(ctx, sys, acc, Options{RPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum2.Accounts.Inserted != 0 || sum2.Accounts.Updated != 0 || sum2.Accounts.Unchanged != 4 {
		t.Fatalf("2回目の accounts: %+v", sum2.Accounts)
	}
	if sum2.Microsoft.Inserted != 0 || sum2.Microsoft.Unchanged != 2 {
		t.Fatalf("2回目の microsoft: %+v", sum2.Microsoft)
	}
	if n := count(t, acc, `SELECT count(*) FROM account`); n != 4 {
		t.Fatalf("2回目で行が増えた: %d", n)
	}

	// KOS 側で名前が変わったら、次の取り込みで反映する（写しの更新）
	if _, err := sys.Exec(ctx, `UPDATE person SET display_name = 'Bobby' WHERE id = $1`, bob); err != nil {
		t.Fatal(err)
	}
	sum3, err := Run(ctx, sys, acc, Options{RPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum3.Accounts.Updated != 1 {
		t.Fatalf("名前の変更の取り込み: %+v", sum3.Accounts)
	}
	if n := count(t, acc, `SELECT count(*) FROM account WHERE id = $1 AND display_name = 'Bobby'`, bob); n != 1 {
		t.Fatal("名前が更新されていない")
	}
}

func TestDryRunMakesNoChanges(t *testing.T) {
	sys := testdb.NewWith(t, systemFS(t, preSplit))
	acc := testdb.NewWith(t, accountsmigrations.FS)
	seedHR(t, sys, true)
	ctx := context.Background()

	sum, err := Run(ctx, sys, acc, Options{DryRun: true, RPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if !sum.DryRun || sum.Accounts.Inserted != 4 || sum.Microsoft.Inserted != 1 {
		t.Fatalf("dry-run の件数: %+v microsoft=%+v", sum.Accounts, sum.Microsoft)
	}
	if n := count(t, acc, `SELECT count(*) FROM account`); n != 0 {
		t.Fatalf("dry-run で account が %d 件できた", n)
	}
	if n := count(t, acc, `SELECT count(*) FROM federated_identity`); n != 0 {
		t.Fatalf("dry-run で federated_identity が %d 件できた", n)
	}
	var buf bytes.Buffer
	sum.Print(&buf)
	if !strings.Contains(buf.String(), "dry-run") {
		t.Fatalf("dry-run の表示が無い: %s", buf.String())
	}
}

func TestConflictingEmailIsNotOverwritten(t *testing.T) {
	sys := testdb.NewWith(t, systemFS(t, preSplit))
	acc := testdb.NewWith(t, accountsmigrations.FS)
	alice, _, _ := seedHR(t, sys, true)
	ctx := context.Background()
	// accounts に、同じメールで別の ID の人がいる（admin grant などで先に作られた）
	other := uuid.New()
	if _, err := acc.Exec(ctx, `INSERT INTO account (id, email, display_name, status, is_admin, activated_at, created_at, updated_at)
		VALUES ($1, 'alice@nara.kosen-ac.jp', 'Existing', 'active', false, now(), now(), now())`, other); err != nil {
		t.Fatal(err)
	}
	sum, err := Run(ctx, sys, acc, Options{RPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum.Accounts.Conflict != 1 {
		t.Fatalf("conflict: %+v", sum.Accounts)
	}
	if n := count(t, acc, `SELECT count(*) FROM account WHERE id = $1 AND display_name = 'Existing'`, other); n != 1 {
		t.Fatal("既存の人を上書きした")
	}
	if n := count(t, acc, `SELECT count(*) FROM account WHERE id = $1`, alice); n != 0 {
		t.Fatal("衝突した person を別の行として作った")
	}
	// 衝突した人の Microsoft は、その人が accounts に無いので移さない
	// user_identities と、トリガーが写した federated_identity の2件（同じ人）
	if sum.MicrosoftSkipped["person_not_imported"] != 2 || sum.Microsoft.Inserted != 0 {
		t.Fatalf("microsoft: %+v skipped=%v", sum.Microsoft, sum.MicrosoftSkipped)
	}
}

func TestRefusesSameDatabase(t *testing.T) {
	pool := testdb.NewWith(t, accountsmigrations.FS)
	if _, err := Run(context.Background(), pool, pool, Options{RPID: rpID}, quietLog()); err == nil {
		t.Fatal("同じ DB を読み書きする取り込みが通った")
	}
}

// 00081 より前の system DB（passkey・federated_identity がある）から、パスキーを移す条件を試す。
func TestPasskeysRequireMatchingRPAndValidKey(t *testing.T) {
	sys := testdb.NewWith(t, systemFS(t, preSplit))
	seedHR(t, sys, true)
	ctx := context.Background()
	alice := uuid.MustParse(strings.TrimSpace(mustOne(t, sys, `SELECT id::text FROM person WHERE legacy_id = 1`)))

	good := coseP256(t)
	insert := func(credID byte, pk []byte, signCount int64, transports []string) {
		t.Helper()
		if _, err := sys.Exec(ctx, `INSERT INTO passkey (id, person_id, credential_id, public_key, sign_count, transports, backup_eligible, backup_state, aaguid, nickname)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, true, true, NULL, 'phone')`,
			alice, []byte{credID, 1, 2, 3}, pk, signCount, transports); err != nil {
			t.Fatal(err)
		}
	}
	insert(1, good, 5, []string{"internal", "hybrid"}) // 移せる
	insert(2, []byte{0xff, 0x00}, 1, []string{})       // COSE でない
	insert(3, good, 1, []string{"carrier-pigeon"})     // 不明な transport

	acc := testdb.NewWith(t, accountsmigrations.FS)

	// RP ID が違う: 1件も移さない
	sum, err := Run(ctx, sys, acc, Options{RPID: rpID, LegacyRPID: "hr.nara-kosensai.com"}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if !sum.PasskeyTable || sum.PasskeysRead != 3 || sum.Passkeys.Inserted != 0 || sum.PasskeySkipped["rp_id_mismatch"] != 3 {
		t.Fatalf("RP ID 不一致: %+v skipped=%v", sum.Passkeys, sum.PasskeySkipped)
	}
	if n := count(t, acc, `SELECT count(*) FROM passkey`); n != 0 {
		t.Fatalf("RP ID が違うのに passkey が %d 件できた", n)
	}

	// 旧の RP ID が分からない: 移さない
	sum, err = Run(ctx, sys, acc, Options{RPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum.PasskeySkipped["legacy_rp_id_unset"] != 3 || sum.Passkeys.Inserted != 0 {
		t.Fatalf("RP ID 未指定: %v", sum.PasskeySkipped)
	}

	// 一致している: 正しいものだけ移す。2回目は変えない
	sum, err = Run(ctx, sys, acc, Options{RPID: rpID, LegacyRPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum.Passkeys.Inserted != 1 || sum.PasskeySkipped["bad_public_key"] != 1 || sum.PasskeySkipped["bad_transports"] != 1 {
		t.Fatalf("一致: %+v skipped=%v", sum.Passkeys, sum.PasskeySkipped)
	}
	if n := count(t, acc, `SELECT count(*) FROM passkey WHERE person_id = $1 AND sign_count = 5 AND 'hybrid' = ANY(transports)`, alice); n != 1 {
		t.Fatal("移したパスキーの中身が違う")
	}
	sum, err = Run(ctx, sys, acc, Options{RPID: rpID, LegacyRPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum.Passkeys.Inserted != 0 || sum.Passkeys.Unchanged != 1 {
		t.Fatalf("2回目のパスキー: %+v", sum.Passkeys)
	}
}

func TestPasskeyTableIsGoneAfterSplit(t *testing.T) {
	// 00081 の後は passkey 表が無い。取り込みは落ちず、パスキーは 0 件として扱う
	sys := testdb.NewWith(t, systemFS(t, ""))
	seedHR(t, sys, false)
	acc := testdb.NewWith(t, accountsmigrations.FS)
	sum, err := Run(context.Background(), sys, acc, Options{RPID: rpID, LegacyRPID: rpID}, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if sum.PasskeyTable || sum.PasskeysRead != 0 {
		t.Fatalf("passkey: table=%v read=%d", sum.PasskeyTable, sum.PasskeysRead)
	}
}

func mustOne(t *testing.T, pool *pgxpool.Pool, q string) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(context.Background(), q).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// coseP256 は EC2・P-256・ES256 の COSE 公開鍵（go-webauthn が読める形）を作る。
func coseP256(t *testing.T) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := k.PublicKey.X.FillBytes(make([]byte, 32))
	y := k.PublicKey.Y.FillBytes(make([]byte, 32))
	b, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
