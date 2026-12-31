// Package pg は添付ファイルの PostgreSQL 実装（情報と、DB の中の中身）。
package pg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/files/app"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// Store は app.Store と、DB の保存先（app.Storage。backend db）の PostgreSQL 実装。
type Store struct{ R *tx.PgxRunner }

var (
	_ app.Store   = (*Store)(nil)
	_ app.Storage = (*Store)(nil)
)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// Backend は保存先の名前（db）。
func (s *Store) Backend() string { return app.BackendDB }

// keyID は DB の鍵（file の ID）を uuid にする。
func keyID(key string) (uuid.UUID, error) {
	id, err := uuid.Parse(key)
	if err != nil {
		return uuid.Nil, fmt.Errorf("files: a database blob key must be a file id: %w", err)
	}
	return id, nil
}

// PutBlob は DB に中身を置く（同じ鍵は上書き）。鍵は file の ID。
func (s *Store) PutBlob(ctx context.Context, key string, data []byte) error {
	id, err := keyID(key)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO file_blob (file_id, data) VALUES ($1, $2)
ON CONFLICT (file_id) DO UPDATE SET data = EXCLUDED.data`, id, data)
	return err
}

// GetBlob は DB の中身を返す。なければ domain.ErrNotFound。
func (s *Store) GetBlob(ctx context.Context, key string) ([]byte, error) {
	id, err := keyID(key)
	if err != nil {
		return nil, err
	}
	var data []byte
	err = s.q(ctx).QueryRow(ctx, `SELECT data FROM file_blob WHERE file_id = $1`, id).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return data, err
}

// DeleteBlob は DB の中身を消す（なくても nil）。
func (s *Store) DeleteBlob(ctx context.Context, key string) error {
	id, err := keyID(key)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `DELETE FROM file_blob WHERE file_id = $1`, id)
	return err
}

// fileColumns は FileByID などで読む列（順は scanFile と揃える）。
const fileColumns = `f.id, f.owner_id, f.name, f.kind, f.size, f.sha256, f.status, f.reject_reason, f.encrypted,
  COALESCE((SELECT p.status FROM file_preview p WHERE p.file_id = f.id), 'none'), f.storage_backend, f.storage_key, f.thumb_key,
  f.deleted_at, f.created_at, f.updated_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanFile(r rowScanner) (app.File, error) {
	var f app.File
	err := r.Scan(&f.ID, &f.OwnerID, &f.Name, &f.Kind, &f.Size, &f.SHA256, &f.Status, &f.RejectReason, &f.Encrypted,
		&f.PreviewStatus, &f.Backend, &f.Key, &f.ThumbKey, &f.DeletedAt, &f.CreatedAt, &f.UpdatedAt)
	return f, err
}

// InsertFile は添付ファイルの情報を作る。保存先が空なら DB（鍵は ID）として作る。
func (s *Store) InsertFile(ctx context.Context, f app.File) error {
	if f.Backend == "" {
		f.Backend, f.Key = app.BackendDB, f.ID.String()
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, reject_reason, encrypted,
  storage_backend, storage_key, thumb_key, deleted_at, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
		f.ID, f.OwnerID, f.Name, f.Kind, f.Size, f.SHA256, f.Status, f.RejectReason, f.Encrypted,
		f.Backend, f.Key, f.ThumbKey, f.DeletedAt, f.CreatedAt, f.UpdatedAt)
	return err
}

// FileByID は添付ファイルの情報を一つ返す。
func (s *Store) FileByID(ctx context.Context, id uuid.UUID) (app.File, error) {
	f, err := scanFile(s.q(ctx).QueryRow(ctx, `SELECT `+fileColumns+` FROM file_object f WHERE f.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.File{}, domain.ErrNotFound
	}
	return f, err
}

// SetFileStatus は状態を変える。
func (s *Store) SetFileStatus(ctx context.Context, id uuid.UUID, status, reason string, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE file_object SET status = $2, reject_reason = $3, updated_at = $4 WHERE id = $1`, id, status, reason, at)
	return err
}

// UpdateFileInfo は、検める処理の後の種類・大きさ・確認値・サムネイルの鍵を書き直す。
func (s *Store) UpdateFileInfo(ctx context.Context, f app.File) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE file_object SET kind = $2, size = $3, sha256 = $4, thumb_key = $5, updated_at = $6 WHERE id = $1`,
		f.ID, f.Kind, f.Size, f.SHA256, f.ThumbKey, f.UpdatedAt)
	return err
}

// orphanCond は、どの提出・改訂・様式の雛形・お問い合わせ・お知らせ・資料からも参照されていないことの条件（11-FR-56・23-FR-15・12-FR-36・25-FR-07）。
// 提出の表を読むのは、今ファイルを参照しているのが提出だけだから（提出の下書きと改訂の file_ids）。参照の先が増えたら、ここも増やす。
// 様式の雛形（11-FR-06。様式の定義の templateFileId）も参照として数える。雛形を消すと、配れなくなるため。
// お問い合わせのやり取り（inquiry_message の file_ids）も数える。消すと、書き込みの添付が開けなくなるため。
// お知らせの添付（announcement の file_ids）も数える。消すと、届いたお知らせの添付が開けなくなるため（12-FR-36）。
const orphanCond = `NOT EXISTS (SELECT 1 FROM submission s WHERE s.draft_file_ids ? (f.id::text))
AND NOT EXISTS (SELECT 1 FROM revision r WHERE r.file_ids ? (f.id::text))
AND NOT EXISTS (SELECT 1 FROM form_version v WHERE jsonb_path_exists(v.schema, '$.**.templateFileId ? (@ == $fid)', jsonb_build_object('fid', f.id::text)))
AND NOT EXISTS (SELECT 1 FROM inquiry_message m WHERE m.file_ids ? (f.id::text))
AND NOT EXISTS (SELECT 1 FROM announcement a WHERE a.file_ids ? (f.id::text))
AND NOT EXISTS (SELECT 1 FROM material_version mv WHERE mv.file_id = f.id)
AND NOT EXISTS (SELECT 1 FROM accounting_receipt ar WHERE ar.file_id = f.id)`

// DeleteOrphans は olderThan より前に作られ、どの提出からも参照されていない情報を片づけ、その数を返す。
// DB の行は消す（中身は外部キーで一緒に消える）。R2 の行は削除の印（deleted_at = at）だけ付け、中身は30日後に消す（19-NFR-21）。
func (s *Store) DeleteOrphans(ctx context.Context, olderThan, at time.Time) (int64, error) {
	q := s.q(ctx)
	tag, err := q.Exec(ctx, `DELETE FROM file_object f WHERE f.storage_backend = 'db' AND f.created_at < $1 AND `+orphanCond, olderThan)
	if err != nil {
		return 0, err
	}
	n := tag.RowsAffected()
	tag, err = q.Exec(ctx, `UPDATE file_object f SET deleted_at = $2 WHERE f.storage_backend = 'r2' AND f.deleted_at IS NULL AND f.created_at < $1 AND `+orphanCond,
		olderThan, at)
	if err != nil {
		return 0, err
	}
	return n + tag.RowsAffected(), nil
}

// ListPurgeable は削除の印が before より前の R2 の行を、削除の印の古い順に最大 limit 件返す。
func (s *Store) ListPurgeable(ctx context.Context, before time.Time, limit int) ([]app.File, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+fileColumns+` FROM file_object f
WHERE f.storage_backend = 'r2' AND f.deleted_at IS NOT NULL AND f.deleted_at < $1
ORDER BY f.deleted_at, f.id LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteRow は情報の行を消す（中身は呼ぶ側が先に消しておく）。
func (s *Store) DeleteRow(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM file_object WHERE id = $1`, id)
	return err
}

// ListBackend は保存先が backend で削除の印のない行を、id の順に after より後から最大 limit 件返す（移行に使う）。
func (s *Store) ListBackend(ctx context.Context, backend string, after uuid.UUID, limit int) ([]app.File, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+fileColumns+` FROM file_object f
WHERE f.storage_backend = $1 AND f.deleted_at IS NULL AND f.id > $2
ORDER BY f.id LIMIT $3`, backend, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SwitchBackend は中身の場所を書き換える（移行の最後に一度だけ）。
func (s *Store) SwitchBackend(ctx context.Context, id uuid.UUID, backend, key string, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE file_object SET storage_backend = $2, storage_key = $3, updated_at = $4 WHERE id = $1`,
		id, backend, key, at)
	return err
}

// InsertPreview は見本の待ちの行を作る。
func (s *Store) InsertPreview(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO file_preview (file_id, status, error, updated_at) VALUES ($1, 'queued', '', $2)`, id, at)
	return err
}

// PreviewByID は見本の状態と中身を返す。行がなければ状態は none。
func (s *Store) PreviewByID(ctx context.Context, id uuid.UUID) (string, []byte, error) {
	var status string
	var data []byte
	err := s.q(ctx).QueryRow(ctx, `SELECT status, data FROM file_preview WHERE file_id = $1`, id).Scan(&status, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.PreviewNone, nil, nil
	}
	return status, data, err
}

// WorkPreview は待ちの一件を取って変換し、結果を保存する。取った行は同じ transaction の中で押さえ、
// 他の作業とは SKIP LOCKED で分ける。中身は変換の中で保存先から読む（R2 のときもあるため）。
func (s *Store) WorkPreview(ctx context.Context, convert func(context.Context, app.PreviewJob) app.PreviewResult) (bool, error) {
	did := false
	err := s.R.Run(ctx, func(ctx context.Context) error {
		var job app.PreviewJob
		err := s.q(ctx).QueryRow(ctx, `SELECT p.file_id, f.name, f.kind, f.storage_backend, f.storage_key
FROM file_preview p
JOIN file_object f ON f.id = p.file_id
WHERE p.status = 'queued'
ORDER BY p.updated_at, p.file_id
FOR UPDATE OF p SKIP LOCKED
LIMIT 1`).Scan(&job.FileID, &job.Name, &job.Kind, &job.Backend, &job.Key)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		res := convert(ctx, job)
		did = true
		_, err = s.q(ctx).Exec(ctx, `UPDATE file_preview SET status = $2, data = $3, error = $4, updated_at = $5 WHERE file_id = $1`,
			job.FileID, res.Status, res.Data, res.Error, time.Now())
		return err
	})
	return did, err
}
