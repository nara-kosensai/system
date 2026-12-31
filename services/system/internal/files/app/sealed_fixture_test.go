package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// insertSealedFile は封じてある添付（encrypted = true。要配慮の仕組みを廃止する前に作られた行）を直接入れる。
// 新しく封じる経路はないので、試験は行と中身を組み立てる。blobs は保存先（DB か R2）。
func insertSealedFile(t *testing.T, st Store, blobs Storage, sealer crypto.Envelope, owner uuid.UUID, name, kind, backend string, plain []byte, now time.Time) File {
	t.Helper()
	ctx := context.Background()
	sealed, err := sealer.Seal(ctx, crypto.PurposeFiles, plain)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	f := File{ID: id, OwnerID: owner, Name: name, Kind: kind, Size: int64(len(plain)), SHA256: sha256Hex(plain),
		Status: domain.StatusClean, Encrypted: true, PreviewStatus: PreviewNone, Backend: backend, Key: keyFor(backend, id), CreatedAt: now, UpdatedAt: now}
	if err := st.InsertFile(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := blobs.PutBlob(ctx, f.Key, sealed); err != nil {
		t.Fatal(err)
	}
	return f
}
