package app

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// 保存先の名前（file_object.storage_backend）。db は今の仮置き（開発・テスト、R2 を設定するまで）。r2 は Cloudflare R2。
const (
	BackendDB = "db"
	BackendR2 = "r2"
)

// Storage は中身の保存先の口（SPEC-11 11-FR-50・55、SPEC-19 19-NFR-21）。DB の adapter と R2 の adapter が満たす。
// key は保存先ごとの鍵（file_object.storage_key）。DB は file の ID、R2 は "files/<ID>"。
type Storage interface {
	// Backend は保存先の名前（db・r2）
	Backend() string
	// PutBlob は中身を置く（同じ鍵は上書き）
	PutBlob(ctx context.Context, key string, data []byte) error
	// GetBlob は中身を返す。なければ domain.ErrNotFound
	GetBlob(ctx context.Context, key string) ([]byte, error)
	// DeleteBlob は中身を消す。なくても nil
	DeleteBlob(ctx context.Context, key string) error
}

// Presigner は利用者が直接 PUT する先の署名付き URL を出す（R2 の adapter だけが満たす。11-FR-50）。
type Presigner interface {
	// PresignPut は鍵に、Content-Type と Content-Length を署名に含めた PUT の URL を出す（ttl の間だけ有効）
	PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (PresignedPut, error)
	// Size は置かれた中身の大きさを返す。なければ domain.ErrNotFound
	Size(ctx context.Context, key string) (int64, error)
}

// PresignedPut は署名付き PUT。Headers は利用者が送るヘッダー（署名に含めたもの。Content-Length はブラウザが付けるので含めない）。
type PresignedPut struct {
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

// PresignTTL は署名付き PUT の有効期間（11-FR-50）。
const PresignTTL = 5 * time.Minute

// keyFor は保存先の鍵を決める（ID から、保存先ごとの形で）。
func keyFor(backend string, id uuid.UUID) string {
	if backend == BackendR2 {
		return "files/" + id.String()
	}
	return id.String()
}

// thumbKeyOf はサムネイルの鍵。R2 だけに作る（DB の鍵は ID で一つなので、サムネイルは置かない）。
func thumbKeyOf(key string) string { return key + ".thumb" }
