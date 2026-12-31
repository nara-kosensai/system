// Package legacyimport は、旧 KOS（system の DB）から Kosensai ID（accounts の DB）へ、人・Microsoft の結び付け・
// パスキーを移す（SPEC-02 の移行の日。KOSENSAI_ID_PLAN.md §5 の 6）。
//
// 読むのは system の DB だけ（読み取り専用のトランザクション）。書くのは accounts の DB だけで、1つのトランザクションに
// まとめる。ID（人の UUID）で突き合わせるので、何度動かしても同じ結果になる（upsert）。--dry-run は同じ処理を最後に巻き戻す。
//
// 移すもの:
//   - account: person（system の人の台帳。person.id = account.id = OIDC の sub）。メール・表示名・状態・activated_at・
//     パスキーの user handle。KOS の is_admin は移さない（ID の管理者は accounts admin grant で決める。KOS の権限は KOS が持つ）。
//   - federated_identity（provider=microsoft）: 旧 Hono の user_identities（tid・oid）と、移行の途中の表 federated_identity。
//     accounts は (provider, tenant, subject) で Microsoft のログインを引くので、oid・tid をそのまま使う。
//   - passkey: system の passkey 表があるときだけ（00081 で消えたあとは 0 件）。RP ID が一致し、COSE の公開鍵が読めるものだけ。
package legacyimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Options は取り込みの設定。
type Options struct {
	// DryRun が真なら、同じ処理をしたあと巻き戻す（何も残らない）。
	DryRun bool
	// LegacyRPID は system がパスキーを登録したときの RP ID。運用者が確かめて渡す。空ならパスキーは移さない。
	LegacyRPID string
	// RPID は accounts の WEBAUTHN_RP_ID。LegacyRPID と一致するパスキーだけ移す（ほかの RP ID のパスキーは使えないため）。
	RPID string
}

// Tally は、ある表の件数の内訳。
type Tally struct {
	Inserted, Updated, Unchanged, Conflict int
}

// Summary は取り込みの結果（件数）。
type Summary struct {
	DryRun bool

	Persons             int // system の person の数
	Users               int // Hono の users の数
	UsersWithoutPerson  int // users に対応する person が無い（移せない。通常は 0）
	UsersDrift          int // users と person でメール・名前が違う（トリガーの写しの食い違い。通常は 0）
	InvitedNotActivated int // person.status = invited。accounts では active だが activated_at を空にして、ログインさせない

	Accounts       Tally
	AccountSkipped map[string]int // 理由 → 件数（不明な状態など）

	Microsoft        Tally
	MicrosoftSkipped map[string]int

	PasskeyTable   bool // system に passkey 表があったか（00081 のあとは無い）
	PasskeysRead   int
	Passkeys       Tally
	PasskeySkipped map[string]int
}

func newSummary(dry bool) *Summary {
	return &Summary{
		DryRun:           dry,
		AccountSkipped:   map[string]int{},
		MicrosoftSkipped: map[string]int{},
		PasskeySkipped:   map[string]int{},
	}
}

// Print は結果を人が読む形で書く（末尾の要約）。
func (s *Summary) Print(w io.Writer) {
	if s.DryRun {
		fmt.Fprintln(w, "dry-run: nothing was written (the transaction was rolled back)")
	}
	fmt.Fprintf(w, "persons (system):        %d\n", s.Persons)
	fmt.Fprintf(w, "users (Hono):            %d (without person: %d, email/name drift: %d)\n", s.Users, s.UsersWithoutPerson, s.UsersDrift)
	fmt.Fprintf(w, "accounts:                inserted=%d updated=%d unchanged=%d conflict=%d invited-not-activated=%d\n",
		s.Accounts.Inserted, s.Accounts.Updated, s.Accounts.Unchanged, s.Accounts.Conflict, s.InvitedNotActivated)
	printSkipped(w, "  skipped", s.AccountSkipped)
	fmt.Fprintf(w, "microsoft links:         inserted=%d unchanged=%d conflict=%d\n", s.Microsoft.Inserted, s.Microsoft.Unchanged, s.Microsoft.Conflict)
	printSkipped(w, "  skipped", s.MicrosoftSkipped)
	if s.PasskeyTable {
		fmt.Fprintf(w, "passkeys (system):       read=%d inserted=%d unchanged=%d conflict=%d\n", s.PasskeysRead, s.Passkeys.Inserted, s.Passkeys.Unchanged, s.Passkeys.Conflict)
	} else {
		fmt.Fprintln(w, "passkeys (system):       no passkey table in the system DB (none to import)")
	}
	printSkipped(w, "  skipped", s.PasskeySkipped)
	fmt.Fprintln(w, "admins:                 not imported (KOS is_admin is not the Kosensai ID admin; use `accounts admin grant`)")
}

func printSkipped(w io.Writer, prefix string, m map[string]int) {
	if len(m) == 0 {
		return
	}
	fmt.Fprintf(w, "%s:", prefix)
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(w, " %s=%d", k, m[k])
	}
	fmt.Fprintln(w)
}

// Run は system の DB から accounts の DB へ取り込む。accounts の DB がマイグレーション済みであること。
func Run(ctx context.Context, systemPool, accountsPool *pgxpool.Pool, opts Options, log *slog.Logger) (*Summary, error) {
	if err := requireDistinctDatabases(ctx, systemPool, accountsPool); err != nil {
		return nil, err
	}
	src, err := readSource(ctx, systemPool)
	if err != nil {
		return nil, fmt.Errorf("read system db: %w", err)
	}
	tx, err := accountsPool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }() // Commit のあとは何もしない

	if err := requireAccountsSchema(ctx, tx); err != nil {
		return nil, err
	}
	sum := newSummary(opts.DryRun)
	sum.Persons = len(src.persons)
	sum.Users = len(src.users)
	sum.PasskeyTable = src.passkeyTable
	sum.PasskeysRead = len(src.passkeys)
	checkUsers(src, sum)

	imported, err := writeAccounts(ctx, tx, src, sum)
	if err != nil {
		return nil, fmt.Errorf("accounts: %w", err)
	}
	if err := writeMicrosoft(ctx, tx, src, imported, sum); err != nil {
		return nil, fmt.Errorf("microsoft links: %w", err)
	}
	if err := writePasskeys(ctx, tx, src, imported, opts, sum); err != nil {
		return nil, fmt.Errorf("passkeys: %w", err)
	}
	if opts.DryRun {
		if err := tx.Rollback(ctx); err != nil {
			return nil, err
		}
	} else if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if log != nil {
		log.InfoContext(ctx, "legacy import finished", "dry_run", opts.DryRun,
			"accounts_inserted", sum.Accounts.Inserted, "accounts_updated", sum.Accounts.Updated,
			"accounts_conflict", sum.Accounts.Conflict, "microsoft_inserted", sum.Microsoft.Inserted,
			"passkeys_inserted", sum.Passkeys.Inserted)
	}
	return sum, nil
}

// requireDistinctDatabases は、system と accounts が同じデータベースを指していないことを確かめる。
// 同じだと、読むつもりの DB に書いてしまう（Kosensai ID と KOS は別の DB を持つ）。
func requireDistinctDatabases(ctx context.Context, a, b *pgxpool.Pool) error {
	const q = `SELECT current_database(), coalesce(inet_server_addr()::text, ''), coalesce(inet_server_port()::text, '')`
	var na, ha, pa, nb, hb, pb string
	if err := a.QueryRow(ctx, q).Scan(&na, &ha, &pa); err != nil {
		return err
	}
	if err := b.QueryRow(ctx, q).Scan(&nb, &hb, &pb); err != nil {
		return err
	}
	if na == nb && ha == hb && pa == pb {
		return errors.New("system と accounts が同じデータベースを指しています（別々の DB が要ります）")
	}
	return nil
}

func requireAccountsSchema(ctx context.Context, tx pgx.Tx) error {
	for _, name := range []string{"account", "federated_identity", "passkey"} {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("accounts の DB に表 %s がありません（accounts migrate up を先に）", name)
		}
	}
	return nil
}

// ---- 読み取り（system）----

type srcPerson struct {
	ID          uuid.UUID
	LegacyID    *int32
	Email       string
	DisplayName string
	Status      string
	ActivatedAt *time.Time
	CreatedAt   time.Time
	Handle      []byte // webauthn_user_handle（列が無い版では nil）
}

type srcUser struct {
	ID    int32
	Email string
	Name  string
}

type srcIdentity struct { // Hono の user_identities
	UserID   int32
	Tid, Oid string
	BoundAt  time.Time
}

type srcLink struct { // federated_identity（00081 より前の版にだけある）
	PersonID uuid.UUID
	Provider string
	Tenant   string
	Subject  string
	LinkedAt time.Time
}

type srcPasskey struct {
	ID             uuid.UUID
	PersonID       uuid.UUID
	CredentialID   []byte
	PublicKey      []byte
	SignCount      int64
	Transports     []string
	BackupEligible bool
	BackupState    bool
	AAGUID         *uuid.UUID
	Nickname       *string
	FlaggedAt      *time.Time
	LastUsedAt     *time.Time
	CreatedAt      time.Time
}

type source struct {
	persons      []srcPerson
	users        []srcUser
	identities   []srcIdentity
	links        []srcLink
	passkeyTable bool
	passkeys     []srcPasskey
}

func readSource(ctx context.Context, pool *pgxpool.Pool) (*source, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	has := func(table string) (bool, error) {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&ok)
		return ok, err
	}
	src := &source{}
	for _, t := range []string{"person", "users"} {
		ok, err := has(t)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("system の DB に表 %s がありません（KOS の DB を指定してください）", t)
		}
	}

	handle := "NULL::bytea"
	var hasHandle bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'person' AND column_name = 'webauthn_user_handle')`).Scan(&hasHandle); err != nil {
		return nil, err
	}
	if hasHandle {
		handle = "webauthn_user_handle"
	}
	rows, err := tx.Query(ctx, `SELECT id, legacy_id, email, display_name, status, activated_at, created_at, `+handle+`
		FROM person ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p srcPerson
		if err := rows.Scan(&p.ID, &p.LegacyID, &p.Email, &p.DisplayName, &p.Status, &p.ActivatedAt, &p.CreatedAt, &p.Handle); err != nil {
			rows.Close()
			return nil, err
		}
		src.persons = append(src.persons, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = tx.Query(ctx, `SELECT id, email, name FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var u srcUser
		if err := rows.Scan(&u.ID, &u.Email, &u.Name); err != nil {
			rows.Close()
			return nil, err
		}
		src.users = append(src.users, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if ok, err := has("user_identities"); err != nil {
		return nil, err
	} else if ok {
		rows, err := tx.Query(ctx, `SELECT user_id, tid, oid, bound_at FROM user_identities ORDER BY user_id`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var x srcIdentity
			if err := rows.Scan(&x.UserID, &x.Tid, &x.Oid, &x.BoundAt); err != nil {
				rows.Close()
				return nil, err
			}
			src.identities = append(src.identities, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	if ok, err := has("federated_identity"); err != nil {
		return nil, err
	} else if ok {
		rows, err := tx.Query(ctx, `SELECT person_id, provider, tenant, subject, linked_at FROM federated_identity ORDER BY linked_at, id`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var x srcLink
			if err := rows.Scan(&x.PersonID, &x.Provider, &x.Tenant, &x.Subject, &x.LinkedAt); err != nil {
				rows.Close()
				return nil, err
			}
			src.links = append(src.links, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	if ok, err := has("passkey"); err != nil {
		return nil, err
	} else if ok {
		src.passkeyTable = true
		rows, err := tx.Query(ctx, `SELECT id, person_id, credential_id, public_key, sign_count, transports,
			backup_eligible, backup_state, aaguid, nickname, flagged_at, last_used_at, created_at
			FROM passkey ORDER BY created_at, id`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k srcPasskey
			if err := rows.Scan(&k.ID, &k.PersonID, &k.CredentialID, &k.PublicKey, &k.SignCount, &k.Transports,
				&k.BackupEligible, &k.BackupState, &k.AAGUID, &k.Nickname, &k.FlaggedAt, &k.LastUsedAt, &k.CreatedAt); err != nil {
				rows.Close()
				return nil, err
			}
			src.passkeys = append(src.passkeys, k)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return src, nil
}

// checkUsers は、Hono の users と person の対応（移せない人・写しの食い違い）を数える。
func checkUsers(src *source, sum *Summary) {
	byLegacy := map[int32]srcPerson{}
	for _, p := range src.persons {
		if p.LegacyID != nil {
			byLegacy[*p.LegacyID] = p
		}
	}
	for _, u := range src.users {
		p, ok := byLegacy[u.ID]
		if !ok {
			sum.UsersWithoutPerson++
			continue
		}
		if p.Email != u.Email || p.DisplayName != u.Name {
			sum.UsersDrift++
		}
	}
}

// ---- 書き込み（accounts）----

type accRow struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	Status      string
	ActivatedAt *time.Time
	Handle      []byte
}

// mapStatus は system の状態を accounts の状態へ写す。invited は accounts に無いので active にし、
// activated_at を空にする（accounts はアクティベートされていない人をログインさせない）。
func mapStatus(s string) (string, bool) {
	switch s {
	case "active", "suspended", "dormant":
		return s, true
	case "invited":
		return "active", true
	}
	return "", false
}

// writeAccounts は person を account に写す。戻り値は、accounts に存在する（新規・更新・変更なし）人の ID の集合。
func writeAccounts(ctx context.Context, tx pgx.Tx, src *source, sum *Summary) (map[uuid.UUID]bool, error) {
	byID := map[uuid.UUID]accRow{}
	emailOwner := map[string]uuid.UUID{}
	handleOwner := map[string]uuid.UUID{}
	rows, err := tx.Query(ctx, `SELECT id, email, display_name, status, activated_at, webauthn_user_handle FROM account`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var a accRow
		if err := rows.Scan(&a.ID, &a.Email, &a.DisplayName, &a.Status, &a.ActivatedAt, &a.Handle); err != nil {
			rows.Close()
			return nil, err
		}
		byID[a.ID] = a
		emailOwner[a.Email] = a.ID
		if a.Handle != nil {
			handleOwner[string(a.Handle)] = a.ID
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	imported := map[uuid.UUID]bool{}
	for _, p := range src.persons {
		status, ok := mapStatus(p.Status)
		if !ok {
			sum.AccountSkipped["unknown_status:"+p.Status]++
			continue
		}
		activated := p.ActivatedAt
		if p.Status == "invited" {
			activated = nil
			sum.InvitedNotActivated++
		}
		if owner, taken := emailOwner[p.Email]; taken && owner != p.ID {
			sum.Accounts.Conflict++
			continue
		}
		handle := p.Handle
		if handle != nil {
			if owner, taken := handleOwner[string(handle)]; taken && owner != p.ID {
				sum.Accounts.Conflict++
				continue
			}
		}
		cur, exists := byID[p.ID]
		if !exists {
			if _, err := tx.Exec(ctx, `INSERT INTO account (id, email, display_name, status, is_admin, activated_at, webauthn_user_handle, created_at, updated_at)
				VALUES ($1, $2, $3, $4, false, $5, $6, $7, $7)`,
				p.ID, p.Email, p.DisplayName, status, activated, handle, p.CreatedAt); err != nil {
				return nil, err
			}
			sum.Accounts.Inserted++
			byID[p.ID] = accRow{ID: p.ID, Email: p.Email, DisplayName: p.DisplayName, Status: status, ActivatedAt: activated, Handle: handle}
			emailOwner[p.Email] = p.ID
			if handle != nil {
				handleOwner[string(handle)] = p.ID
			}
			imported[p.ID] = true
			continue
		}
		imported[p.ID] = true
		if handle == nil {
			handle = cur.Handle // 元の写しに無いときは、accounts の既存の値を残す
		}
		if cur.Email == p.Email && cur.DisplayName == p.DisplayName && cur.Status == status &&
			sameTime(cur.ActivatedAt, activated) && string(cur.Handle) == string(handle) {
			sum.Accounts.Unchanged++
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE account SET email = $2, display_name = $3, status = $4, activated_at = $5,
			webauthn_user_handle = $6, version = version + 1, updated_at = now() WHERE id = $1`,
			p.ID, p.Email, p.DisplayName, status, activated, handle); err != nil {
			return nil, err
		}
		sum.Accounts.Updated++
		if cur.Email != p.Email {
			delete(emailOwner, cur.Email)
		}
		emailOwner[p.Email] = p.ID
		if handle != nil {
			handleOwner[string(handle)] = p.ID
		}
		byID[p.ID] = accRow{ID: p.ID, Email: p.Email, DisplayName: p.DisplayName, Status: status, ActivatedAt: activated, Handle: handle}
	}
	return imported, nil
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// writeMicrosoft は Microsoft の結び付けを写す。accounts は (provider, tenant, subject) で引き、人は Microsoft を1つだけ持つ。
func writeMicrosoft(ctx context.Context, tx pgx.Tx, src *source, imported map[uuid.UUID]bool, sum *Summary) error {
	ownerOf := map[string]uuid.UUID{}   // tenant \x00 subject → person
	subjectOf := map[uuid.UUID]string{} // person → tenant \x00 subject
	rows, err := tx.Query(ctx, `SELECT person_id, tenant, subject FROM federated_identity WHERE provider = 'microsoft'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid uuid.UUID
		var tenant, subject string
		if err := rows.Scan(&pid, &tenant, &subject); err != nil {
			rows.Close()
			return err
		}
		k := tenant + "\x00" + subject
		ownerOf[k] = pid
		subjectOf[pid] = k
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	legacyToPerson := map[int32]uuid.UUID{}
	for _, p := range src.persons {
		if p.LegacyID != nil {
			legacyToPerson[*p.LegacyID] = p.ID
		}
	}

	type cand struct {
		person          uuid.UUID
		tenant, subject string
		linkedAt        time.Time
	}
	var cands []cand
	for _, x := range src.identities {
		pid, ok := legacyToPerson[x.UserID]
		if !ok {
			sum.MicrosoftSkipped["no_person"]++
			continue
		}
		cands = append(cands, cand{pid, x.Tid, x.Oid, x.BoundAt})
	}
	for _, l := range src.links {
		if l.Provider != "microsoft" {
			sum.MicrosoftSkipped["provider:"+l.Provider]++
			continue
		}
		cands = append(cands, cand{l.PersonID, l.Tenant, l.Subject, l.LinkedAt})
	}

	for _, c := range cands {
		if !imported[c.person] {
			sum.MicrosoftSkipped["person_not_imported"]++
			continue
		}
		if c.tenant == "" || c.subject == "" {
			sum.MicrosoftSkipped["empty_identity"]++
			continue
		}
		k := c.tenant + "\x00" + c.subject
		if owner, ok := ownerOf[k]; ok {
			if owner == c.person {
				sum.Microsoft.Unchanged++
			} else {
				sum.Microsoft.Conflict++
			}
			continue
		}
		if _, ok := subjectOf[c.person]; ok {
			sum.Microsoft.Conflict++ // 既に別の Microsoft に結び付いている
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO federated_identity (id, person_id, provider, subject, tenant, linked_at)
			VALUES (gen_random_uuid(), $1, 'microsoft', $2, $3, $4)`, c.person, c.subject, c.tenant, c.linkedAt); err != nil {
			return err
		}
		sum.Microsoft.Inserted++
		ownerOf[k] = c.person
		subjectOf[c.person] = k
	}
	return nil
}

var transportSet = map[string]bool{"usb": true, "nfc": true, "ble": true, "smart-card": true, "hybrid": true, "internal": true}

// writePasskeys は system のパスキーを写す。移すのは、RP ID が一致し、資格情報が完全で、COSE の公開鍵が読めるものだけ。
// signCount の後退などの判定は行わない（移した後の最初のログインで通常どおり検査される）。
func writePasskeys(ctx context.Context, tx pgx.Tx, src *source, imported map[uuid.UUID]bool, opts Options, sum *Summary) error {
	if len(src.passkeys) == 0 {
		return nil
	}
	credOwner := map[string]uuid.UUID{}
	idSet := map[uuid.UUID]bool{}
	rows, err := tx.Query(ctx, `SELECT id, person_id, credential_id FROM passkey`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, pid uuid.UUID
		var cred []byte
		if err := rows.Scan(&id, &pid, &cred); err != nil {
			rows.Close()
			return err
		}
		credOwner[string(cred)] = pid
		idSet[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, k := range src.passkeys {
		if opts.LegacyRPID == "" {
			sum.PasskeySkipped["legacy_rp_id_unset"]++
			continue
		}
		if opts.LegacyRPID != opts.RPID {
			sum.PasskeySkipped["rp_id_mismatch"]++
			continue
		}
		if !imported[k.PersonID] {
			sum.PasskeySkipped["person_not_imported"]++
			continue
		}
		if len(k.CredentialID) == 0 {
			sum.PasskeySkipped["empty_credential_id"]++
			continue
		}
		if _, err := webauthncose.ParsePublicKey(k.PublicKey); err != nil {
			sum.PasskeySkipped["bad_public_key"]++
			continue
		}
		if k.SignCount < 0 || k.SignCount > math.MaxUint32 {
			sum.PasskeySkipped["bad_sign_count"]++
			continue
		}
		if !transportsOK(k.Transports) {
			sum.PasskeySkipped["bad_transports"]++
			continue
		}
		if owner, ok := credOwner[string(k.CredentialID)]; ok {
			if owner == k.PersonID {
				sum.Passkeys.Unchanged++
			} else {
				sum.Passkeys.Conflict++
			}
			continue
		}
		if idSet[k.ID] {
			sum.Passkeys.Conflict++
			continue
		}
		transports := k.Transports
		if transports == nil {
			transports = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO passkey (id, person_id, credential_id, public_key, sign_count, transports,
			backup_eligible, backup_state, aaguid, nickname, flagged_at, last_used_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)`,
			k.ID, k.PersonID, k.CredentialID, k.PublicKey, k.SignCount, transports,
			k.BackupEligible, k.BackupState, k.AAGUID, k.Nickname, k.FlaggedAt, k.LastUsedAt, k.CreatedAt); err != nil {
			return err
		}
		sum.Passkeys.Inserted++
		credOwner[string(k.CredentialID)] = k.PersonID
		idSet[k.ID] = true
	}
	return nil
}

func transportsOK(ts []string) bool {
	for _, t := range ts {
		if !transportSet[t] {
			return false
		}
	}
	return true
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
