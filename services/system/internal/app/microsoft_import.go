package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
)

// ImportMicrosoftResult は `hr accounts import-microsoft` の結果。件数だけを持つ（メールや名前は持たない）。
type ImportMicrosoftResult struct {
	DryRun           bool
	Candidates       int // accounts の federated_identity（provider=microsoft）の行の数
	Inserted         int // person_microsoft に入れた（dry-run では入れる予定の数）
	Existing         int // 同じ（tid, oid, person）が既にあった
	SkippedInvalid   int // subject か tenant が GUID でない
	SkippedTenant    int // 許可のテナントでない
	SkippedWithdrawn int // accounts で退会（withdrawn）の人
	SkippedNoPerson  int // KOS の person にない人
	ActiveUnlinked   int // 取り込みのあと、KOS で active なのに Entra の結び付きがない人の数
	StatusMismatch   int // accounts と KOS で status が違う人の数
	// StatusMismatches は status が違う人（id と両方の status だけ。切り替えの前に手で合わせる）
	StatusMismatches []string
}

// microsoftCandidate は accounts の一行（取り込みの候補）。
type microsoftCandidate struct {
	Person uuid.UUID
	Tenant uuid.UUID
	OID    uuid.UUID
}

// planMicrosoftImport は accounts の行を、取り込みの候補と、除く件数に分ける（DB には触らない）。
// 除く理由は、subject か tenant が GUID でない・許可のテナントでない・accounts で退会の人。KOS にいるかは DB で確かめる。
func planMicrosoftImport(links []accountsLink, accountStatus map[uuid.UUID]string, allowed map[uuid.UUID]bool, res *ImportMicrosoftResult) []microsoftCandidate {
	var out []microsoftCandidate
	for _, l := range links {
		res.Candidates++
		if !config.IsGUID(l.Tenant) || !config.IsGUID(l.Subject) {
			res.SkippedInvalid++
			continue
		}
		t, _ := uuid.Parse(l.Tenant)
		o, _ := uuid.Parse(l.Subject)
		if !allowed[t] {
			res.SkippedTenant++
			continue
		}
		if accountStatus[l.Person] == "withdrawn" {
			res.SkippedWithdrawn++
			continue
		}
		out = append(out, microsoftCandidate{Person: l.Person, Tenant: t, OID: o})
	}
	return out
}

// accountsLink は accounts の federated_identity（provider=microsoft）の一行。
type accountsLink struct {
	Person  uuid.UUID
	Tenant  string
	Subject string
}

// ErrMicrosoftImportConflict は、既にある結び付きと、取り込む結び付きが食い違ったとき（全体を取り消す）。
var ErrMicrosoftImportConflict = errors.New("import-microsoft: 既存の結び付きと食い違うため、取り込みを取り消しました")

// RunImportMicrosoft は accounts（読み取り専用）の Microsoft の結び付きを、KOS の person_microsoft に取り込む。
// 1つのトランザクションで、何度動かしても安全（既にあるものは数えるだけ）。食い違いがあれば全体を取り消して失敗する。
// dryRun なら、最後に取り消す（件数は同じ。実際には書かない）。
func RunImportMicrosoft(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, accountsDSN string, dryRun bool, log *slog.Logger) (ImportMicrosoftResult, error) {
	res := ImportMicrosoftResult{DryRun: dryRun}
	allowed, err := allowedTenantSet(cfg.Entra.TenantIDs)
	if err != nil {
		return res, err
	}
	links, accountStatus, err := readAccountsMicrosoft(ctx, accountsDSN)
	if err != nil {
		return res, err
	}
	cands := planMicrosoftImport(links, accountStatus, allowed, &res)

	t, err := pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("import-microsoft: begin: %w", err)
	}
	defer func() { _ = t.Rollback(context.WithoutCancel(ctx)) }()

	kos, err := kosPersonStatuses(ctx, t)
	if err != nil {
		return res, err
	}
	for _, c := range cands {
		if _, ok := kos[c.Person]; !ok {
			res.SkippedNoPerson++
			continue
		}
		var have uuid.UUID
		err := t.QueryRow(ctx, `SELECT person_id FROM person_microsoft WHERE tenant = $1 AND oid = $2`, c.Tenant, c.OID).Scan(&have)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return res, err
		case have == c.Person:
			res.Existing++
			continue
		default:
			return res, ErrMicrosoftImportConflict
		}
		var other int
		if err := t.QueryRow(ctx, `SELECT count(*) FROM person_microsoft WHERE tenant = $1 AND person_id = $2`, c.Tenant, c.Person).Scan(&other); err != nil {
			return res, err
		}
		if other > 0 {
			// 同じ人に、同じテナントの別の Entra のアカウントが既に結び付いている（取り込みでは決められない）
			return res, ErrMicrosoftImportConflict
		}
		if _, err := t.Exec(ctx, `INSERT INTO person_microsoft (tenant, oid, person_id) VALUES ($1, $2, $3)`, c.Tenant, c.OID, c.Person); err != nil {
			return res, err
		}
		res.Inserted++
	}
	if err := t.QueryRow(ctx, `SELECT count(*) FROM person p WHERE p.status = 'active'
  AND NOT EXISTS (SELECT 1 FROM person_microsoft pm WHERE pm.person_id = p.id)`).Scan(&res.ActiveUnlinked); err != nil {
		return res, err
	}
	for id, st := range kos {
		if as, ok := accountStatus[id]; ok && as != st {
			res.StatusMismatch++
			res.StatusMismatches = append(res.StatusMismatches, fmt.Sprintf("%s accounts=%s kos=%s", id, as, st))
		}
	}
	slices.Sort(res.StatusMismatches)
	if dryRun {
		log.InfoContext(ctx, "import-microsoft: dry-run（書かずに取り消す）")
		return res, nil
	}
	if err := t.Commit(ctx); err != nil {
		return res, fmt.Errorf("import-microsoft: commit: %w", err)
	}
	return res, nil
}

// allowedTenantSet は許可のテナント（GUID）の集合を返す。一つもなければ取り込めない（許可のないものは入れない）。
func allowedTenantSet(tenants []string) (map[uuid.UUID]bool, error) {
	if len(tenants) == 0 {
		return nil, errors.New("ALLOWED_TENANT_IDS が未設定のため、取り込めません（許可のテナントがないものは入れない）")
	}
	out := map[uuid.UUID]bool{}
	for _, s := range tenants {
		if !config.IsGUID(s) {
			return nil, errors.New("ALLOWED_TENANT_IDS に GUID でない値があります")
		}
		u, _ := uuid.Parse(s)
		out[u] = true
	}
	return out, nil
}

// readAccountsMicrosoft は accounts を読み取り専用のトランザクションで読む（Microsoft の結び付きと、全員の status）。
// 接続の失敗のエラーには DSN を含めない（パスワードを出さないため）。
func readAccountsMicrosoft(ctx context.Context, dsn string) ([]accountsLink, map[uuid.UUID]string, error) {
	if dsn == "" {
		return nil, nil, errors.New("accounts の DB の接続先（--accounts-database-url か ACCOUNTS_DATABASE_URL）が未設定です")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, nil, errors.New("accounts の DB に接続できません")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	t, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, errors.New("accounts の DB の読み取り専用のトランザクションを始められません")
	}
	defer func() { _ = t.Rollback(context.WithoutCancel(ctx)) }()

	statuses := map[uuid.UUID]string{}
	srows, err := t.Query(ctx, `SELECT id, status FROM account`)
	if err != nil {
		return nil, nil, fmt.Errorf("accounts の account を読めません: %w", err)
	}
	for srows.Next() {
		var id uuid.UUID
		var st string
		if err := srows.Scan(&id, &st); err != nil {
			srows.Close()
			return nil, nil, err
		}
		statuses[id] = st
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return nil, nil, err
	}

	rows, err := t.Query(ctx, `SELECT person_id, tenant, subject FROM federated_identity WHERE provider = 'microsoft' ORDER BY linked_at, person_id`)
	if err != nil {
		return nil, nil, fmt.Errorf("accounts の federated_identity を読めません: %w", err)
	}
	defer rows.Close()
	var links []accountsLink
	for rows.Next() {
		var l accountsLink
		if err := rows.Scan(&l.Person, &l.Tenant, &l.Subject); err != nil {
			return nil, nil, err
		}
		links = append(links, l)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return links, statuses, nil
}

// kosPersonStatuses は KOS の人の id と status を読む（取り込みの対象の確かめ）。
func kosPersonStatuses(ctx context.Context, t pgx.Tx) (map[uuid.UUID]string, error) {
	rows, err := t.Query(ctx, `SELECT id, status FROM person`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var st string
		if err := rows.Scan(&id, &st); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}
