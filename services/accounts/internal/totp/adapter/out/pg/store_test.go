package pg

import (
	"context"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/totp/domain"
)

func TestFactorAndCodesLifecycle(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewWith(t, migrations.FS)
	r := tx.NewRunner(pool)
	s := NewStore(r)

	person := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO account (id, email, display_name) VALUES ($1, $2, 'テスト')`,
		person, person.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	if _, err := s.Factor(ctx, person); err != domain.ErrNotFound {
		t.Fatalf("登録前: %v", err)
	}
	if err := s.PutPending(ctx, appFactor(person, []byte("enc1"), now)); err != nil {
		t.Fatal(err)
	}
	// 作り直しで、暗号文と時刻が替わる（未確定のまま）
	if err := s.PutPending(ctx, appFactor(person, []byte("enc2"), now.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	f, err := s.Factor(ctx, person)
	if err != nil || string(f.SecretEnc) != "enc2" || f.ConfirmedAt != nil {
		t.Fatalf("作り直し: %+v %v", f, err)
	}
	if err := s.SetFailure(ctx, person, 3, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Confirm(ctx, person, now.Add(2*time.Minute), hashes(3)); err != nil {
		t.Fatal(err)
	}
	f, _ = s.Factor(ctx, person)
	if f.ConfirmedAt == nil || f.FailedCount != 0 {
		t.Fatalf("確定: %+v", f)
	}
	// 確定済みは PutPending で上書きされない（05-FR-04）
	if err := s.PutPending(ctx, appFactor(person, []byte("enc3"), now)); err != nil {
		t.Fatal(err)
	}
	if f, _ = s.Factor(ctx, person); string(f.SecretEnc) != "enc2" {
		t.Fatal("確定済みの登録を上書きした")
	}
	// 作り直しで古い世代が消え、新しい世代が入る（05-FR-09）
	if err := s.ReplaceCodes(ctx, person, hashes(10)); err != nil {
		t.Fatal(err)
	}
	var n, gens int
	_ = pool.QueryRow(ctx, `SELECT count(*), count(DISTINCT generation) FROM recovery_code WHERE person_id = $1`, person).Scan(&n, &gens)
	if n != 10 || gens != 1 {
		t.Fatalf("コード数 %d 世代 %d", n, gens)
	}
	// 未使用の数は、現行の世代のものだけ数える（05-FR-16 の判定に使う）
	if u, err := s.UnusedCodes(ctx, person); err != nil || u != 10 {
		t.Fatalf("未使用の数 %d %v", u, err)
	}
	if err := s.Delete(ctx, person); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM recovery_code WHERE person_id = $1`, person).Scan(&n)
	if _, err := s.Factor(ctx, person); err != domain.ErrNotFound || n != 0 {
		t.Fatalf("解除後: %v 残り %d", err, n)
	}
}

func hashes(n int) [][]byte {
	out := make([][]byte, n)
	for i := range out {
		out[i] = domain.HashRecoveryCode(uuid.NewString())
	}
	return out
}
