package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/testdb"
)

const (
	impTenant   = "11111111-2222-3333-4444-555555555555"
	impOtherTen = "99999999-8888-7777-6666-555555555555"
	impOID1     = "aaaaaaaa-0000-0000-0000-000000000001"
	impOID2     = "aaaaaaaa-0000-0000-0000-000000000002"
	impOID3     = "aaaaaaaa-0000-0000-0000-000000000003"
	impOID4     = "aaaaaaaa-0000-0000-0000-000000000004"
	impOID5     = "aaaaaaaa-0000-0000-0000-000000000005"
)

// dsnOf は、同じサーバーの別のデータベース（pool の名前）への接続文字列を返す（TEST_DATABASE_URL から作る）。
func dsnOf(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	return u.String()
}

// accountsDB は services/accounts の移行を適用した試験の DB を作る。
func accountsDB(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	pool := testdb.NewWith(t, os.DirFS("../../../accounts/db/migrations"))
	return pool, dsnOf(t, pool)
}

func addAccount(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, email, status string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO account (id, email, display_name, status) VALUES ($1, $2, $3, $4)`, id, email, "名前", status); err != nil {
		t.Fatal(err)
	}
}

func addFed(t *testing.T, pool *pgxpool.Pool, person uuid.UUID, tenant, subject string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO federated_identity (id, person_id, provider, subject, tenant) VALUES ($1, $2, 'microsoft', $3, $4)`,
		uuid.New(), person, subject, tenant); err != nil {
		t.Fatal(err)
	}
}

func addKosPerson(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, email, status string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO person (id, email, display_name, affiliation, status, is_admin) VALUES ($1, $2, '名前', 'student', $3, false)`,
		id, email, status); err != nil {
		t.Fatal(err)
	}
}

func importCfg() *config.Config {
	return &config.Config{Entra: config.EntraSettings{TenantIDs: []string{impTenant}}}
}

func countLinks(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM person_microsoft`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// planMicrosoftImport は DB なしで、除く理由の数え方を確かめる。
func TestPlanMicrosoftImportCountsSkipsWithoutDB(t *testing.T) {
	ok, gone, other, bad := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	allowed := map[uuid.UUID]bool{uuid.MustParse(impTenant): true}
	links := []accountsLink{
		{Person: ok, Tenant: impTenant, Subject: impOID1},
		{Person: gone, Tenant: impTenant, Subject: impOID2},
		{Person: other, Tenant: impOtherTen, Subject: impOID3},
		{Person: bad, Tenant: impTenant, Subject: "sub-not-an-oid"},
	}
	statuses := map[uuid.UUID]string{ok: "active", gone: "withdrawn", other: "active", bad: "active"}
	var res ImportMicrosoftResult
	cands := planMicrosoftImport(links, statuses, allowed, &res)
	if len(cands) != 1 || cands[0].Person != ok {
		t.Fatalf("候補は一つ: %+v", cands)
	}
	if res.Candidates != 4 || res.SkippedWithdrawn != 1 || res.SkippedTenant != 1 || res.SkippedInvalid != 1 {
		t.Fatalf("件数: %+v", res)
	}
}

func TestAllowedTenantsAreRequired(t *testing.T) {
	if _, err := allowedTenantSet(nil); err == nil {
		t.Fatal("許可のテナントがないなら取り込めない")
	}
}

func TestImportMicrosoftDryRunIdempotentAndCollisions(t *testing.T) {
	ctx := context.Background()
	acc, accDSN := accountsDB(t)
	kos := testdb.NewWith(t, testdb.Migrations(t))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	pOK, pGone, pNoKOS, pSusp, pExtra := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	addAccount(t, acc, pOK, "ok@nara-k.ac.jp", "active")
	addAccount(t, acc, pGone, "gone@nara-k.ac.jp", "withdrawn")
	addAccount(t, acc, pNoKOS, "nokos@nara-k.ac.jp", "active")
	addAccount(t, acc, pSusp, "susp@nara-k.ac.jp", "active")
	addFed(t, acc, pOK, impTenant, impOID1)
	addFed(t, acc, pGone, impTenant, impOID2)
	addFed(t, acc, pNoKOS, impTenant, impOID3)
	addFed(t, acc, pSusp, impTenant, impOID4)
	addAccount(t, acc, pExtra, "extra@nara-k.ac.jp", "active")
	addFed(t, acc, pExtra, impOtherTen, impOID5) // 許可のテナントでない

	addKosPerson(t, kos, pOK, "ok@nara-k.ac.jp", "active")
	addKosPerson(t, kos, pGone, "gone@nara-k.ac.jp", "active") // accounts では退会
	addKosPerson(t, kos, pSusp, "susp@nara-k.ac.jp", "suspended")
	addKosPerson(t, kos, pExtra, "extra@nara-k.ac.jp", "active")

	// dry-run は書かない（件数だけ）
	res, err := RunImportMicrosoft(ctx, importCfg(), kos, accDSN, true, log)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if countLinks(t, kos) != 0 {
		t.Fatal("dry-run で書いてはいけない")
	}
	// pOK と pSusp は入る（停止中の人も KOS の人なので、結び付きは入れる。ログインは停止で止まる）
	if res.Inserted != 2 || res.SkippedWithdrawn != 1 || res.SkippedNoPerson != 1 || res.SkippedTenant != 1 {
		t.Fatalf("dry-run の件数: %+v", res)
	}
	if res.StatusMismatch != 2 { // gone（accounts withdrawn・KOS active）と susp（suspended と active）
		t.Fatalf("status が違う人: %+v", res)
	}

	// 本当に取り込む
	res, err = RunImportMicrosoft(ctx, importCfg(), kos, accDSN, false, log)
	if err != nil {
		t.Fatalf("取り込み: %v", err)
	}
	if res.Inserted != 2 || countLinks(t, kos) != 2 {
		t.Fatalf("取り込んだ件数: %+v links=%d", res, countLinks(t, kos))
	}
	// 二回目は何も増えない（冪等）
	res, err = RunImportMicrosoft(ctx, importCfg(), kos, accDSN, false, log)
	if err != nil || res.Inserted != 0 || res.Existing != 2 || countLinks(t, kos) != 2 {
		t.Fatalf("二回目は既存として数える: %+v %v links=%d", res, err, countLinks(t, kos))
	}
}

func TestImportMicrosoftFailsAndRollsBackOnConflict(t *testing.T) {
	ctx := context.Background()
	acc, accDSN := accountsDB(t)
	kos := testdb.NewWith(t, testdb.Migrations(t))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	a, b := uuid.New(), uuid.New()
	addAccount(t, acc, a, "a@nara-k.ac.jp", "active")
	addAccount(t, acc, b, "b@nara-k.ac.jp", "active")
	addFed(t, acc, a, impTenant, impOID1)
	addFed(t, acc, b, impTenant, impOID2)
	addKosPerson(t, kos, a, "a@nara-k.ac.jp", "active")
	addKosPerson(t, kos, b, "b@nara-k.ac.jp", "active")

	// KOS には、同じ (tid, oid) が別の人に既にある（食い違い）
	if _, err := kos.Exec(ctx, `INSERT INTO person_microsoft (tenant, oid, person_id) VALUES ($1, $2, $3)`,
		uuid.MustParse(impTenant), uuid.MustParse(impOID1), b); err != nil {
		t.Fatal(err)
	}
	_, err := RunImportMicrosoft(ctx, importCfg(), kos, accDSN, false, log)
	if !errors.Is(err, ErrMicrosoftImportConflict) {
		t.Fatalf("食い違いは失敗: %v", err)
	}
	// 全体を取り消す（b の行も、a の行も入らない）
	if countLinks(t, kos) != 1 {
		t.Fatalf("取り消されていない: links=%d", countLinks(t, kos))
	}
}

func TestImportMicrosoftRefusesSecondOIDForSamePerson(t *testing.T) {
	ctx := context.Background()
	acc, accDSN := accountsDB(t)
	kos := testdb.NewWith(t, testdb.Migrations(t))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := uuid.New()
	addAccount(t, acc, a, "a@nara-k.ac.jp", "active")
	addFed(t, acc, a, impTenant, impOID2)
	addKosPerson(t, kos, a, "a@nara-k.ac.jp", "active")
	if _, err := kos.Exec(ctx, `INSERT INTO person_microsoft (tenant, oid, person_id) VALUES ($1, $2, $3)`,
		uuid.MustParse(impTenant), uuid.MustParse(impOID1), a); err != nil {
		t.Fatal(err)
	}
	if _, err := RunImportMicrosoft(ctx, importCfg(), kos, accDSN, false, log); !errors.Is(err, ErrMicrosoftImportConflict) {
		t.Fatalf("同じ人に別の oid は取り込まない: %v", err)
	}
}
