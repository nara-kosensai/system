package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// PurgeDeleted は削除の印から30日たった R2 の中身を消し、行を消す（SPEC-19 19-NFR-21）。消した件数を返す。
// 中身を消してから行を消す。中身の削除が失敗したら行を残し、次の日にもう一度試す。
func (s *Service) PurgeDeleted(ctx context.Context) (int, error) {
	if s.Objects == nil {
		return 0, domain.ErrStorageUnavailable
	}
	cutoff := s.Now().Add(-domain.PurgeAfterDelete)
	n := 0
	for {
		batch, err := s.Store.ListPurgeable(ctx, cutoff, 100)
		if err != nil {
			return n, err
		}
		if len(batch) == 0 {
			return n, nil
		}
		for _, f := range batch {
			if f.Key != "" {
				if err := s.Objects.DeleteBlob(ctx, f.Key); err != nil {
					return n, err
				}
			}
			if f.ThumbKey != "" {
				if err := s.Objects.DeleteBlob(ctx, f.ThumbKey); err != nil {
					return n, err
				}
			}
			if err := s.Store.DeleteRow(ctx, f.ID); err != nil {
				return n, err
			}
			n++
		}
	}
}

// MigrationResult は DB から R2 への移行の結果。
type MigrationResult struct {
	Migrated int
	// Skipped は中身のない行（DB に中身が残っていないもの）
	Skipped  int
	Failures []MigrationFailure
}

// MigrationFailure は移行できなかった一件と、理由（中身は含めない）。
type MigrationFailure struct {
	ID     uuid.UUID
	Reason string
}

// MigrateToR2 は DB に置いた中身を R2 にコピーし、行の保存先を切り替える（hr files migrate-to-r2）。
// 一件ずつ、R2 に書き、読み直して sha256 を比べ、合ったものだけ切り替える。切り替えた行は次から対象にならないので、
// 途中で止まっても同じ命令をもう一度動かせば続きから動く（何度動かしても安全）。
// 要配慮の中身は封じたまま（bytes のまま）コピーする。開かない（鍵を使わない）。
func (s *Service) MigrateToR2(ctx context.Context) (MigrationResult, error) {
	var res MigrationResult
	if s.Objects == nil {
		return res, domain.ErrStorageUnavailable
	}
	after := uuid.Nil
	for {
		batch, err := s.Store.ListBackend(ctx, BackendDB, after, 50)
		if err != nil {
			return res, err
		}
		if len(batch) == 0 {
			return res, nil
		}
		for _, f := range batch {
			after = f.ID
			switch err := s.migrateOne(ctx, f); {
			case err == nil:
				res.Migrated++
			case errors.Is(err, domain.ErrNotFound):
				res.Skipped++
			default:
				res.Failures = append(res.Failures, MigrationFailure{ID: f.ID, Reason: err.Error()})
			}
		}
	}
}

// migrateOne は一件を移す。読み直した中身の sha256 が DB の中身と合うまでは、行を切り替えない。
// 封じていない中身は、行に記録した sha256（付属情報を落としたあとの中身の値）とも比べる。
func (s *Service) migrateOne(ctx context.Context, f File) error {
	data, err := s.Blobs.GetBlob(ctx, f.Key)
	if err != nil {
		return err
	}
	want := sha256Hex(data)
	if !f.Encrypted && want != f.SHA256 {
		return fmt.Errorf("the stored bytes do not match the recorded sha256")
	}
	key := keyFor(BackendR2, f.ID)
	if err := s.Objects.PutBlob(ctx, key, data); err != nil {
		return fmt.Errorf("writing to R2: %w", err)
	}
	back, err := s.Objects.GetBlob(ctx, key)
	if err != nil {
		return fmt.Errorf("reading back from R2: %w", err)
	}
	if sha256Hex(back) != want {
		return fmt.Errorf("the R2 copy does not match (sha256)")
	}
	if err := s.Store.SwitchBackend(ctx, f.ID, BackendR2, key, s.Now()); err != nil {
		return err
	}
	// 切り替えたあと、DB の中身は要らない。消せなくても、行は R2 を指しているので害はない
	_ = s.Blobs.DeleteBlob(ctx, f.Key)
	return nil
}
