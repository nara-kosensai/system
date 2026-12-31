package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/files/domain"
)

type memFiles struct {
	files    map[uuid.UUID]File
	blobs    map[string][]byte // DB の保存先（鍵は ID の文字列）
	previews map[uuid.UUID]memPreview
}

type memPreview struct {
	status string
	data   []byte
	err    string
}

func newMemFiles() *memFiles {
	return &memFiles{files: map[uuid.UUID]File{}, blobs: map[string][]byte{}, previews: map[uuid.UUID]memPreview{}}
}

// memFiles は DB の保存先（backend db）も兼ねる（Blobs に入れる）。
func (m *memFiles) Backend() string { return BackendDB }

func (m *memFiles) PutBlob(_ context.Context, key string, d []byte) error {
	m.blobs[key] = d
	return nil
}

func (m *memFiles) GetBlob(_ context.Context, key string) ([]byte, error) {
	d, ok := m.blobs[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return d, nil
}

func (m *memFiles) DeleteBlob(_ context.Context, key string) error {
	delete(m.blobs, key)
	return nil
}

func (m *memFiles) InsertPreview(_ context.Context, id uuid.UUID, _ time.Time) error {
	m.previews[id] = memPreview{status: PreviewQueued}
	return nil
}

func (m *memFiles) PreviewByID(_ context.Context, id uuid.UUID) (string, []byte, error) {
	p, ok := m.previews[id]
	if !ok {
		return PreviewNone, nil, nil
	}
	return p.status, p.data, nil
}

// WorkPreview は待ちの一件を変換して保存する（pg 版と同じ流れ）。
func (m *memFiles) WorkPreview(ctx context.Context, convert func(context.Context, PreviewJob) PreviewResult) (bool, error) {
	for id, p := range m.previews {
		if p.status != PreviewQueued {
			continue
		}
		f := m.files[id]
		res := convert(ctx, PreviewJob{FileID: id, Name: f.Name, Kind: f.Kind, Backend: f.Backend, Key: f.Key})
		m.previews[id] = memPreview{status: res.Status, data: res.Data, err: res.Error}
		return true, nil
	}
	return false, nil
}

// fakeOffice は決まった結果を返す PDF の変換（呼ばれた名前を覚える）。
type fakeOffice struct {
	out   []byte
	err   error
	names []string
}

func (f *fakeOffice) OfficeToPDF(_ context.Context, name string, _ []byte) ([]byte, error) {
	f.names = append(f.names, name)
	return f.out, f.err
}

func (m *memFiles) InsertFile(_ context.Context, f File) error {
	if f.Backend == "" {
		f.Backend, f.Key = BackendDB, f.ID.String()
	}
	m.files[f.ID] = f
	return nil
}

func (m *memFiles) FileByID(_ context.Context, id uuid.UUID) (File, error) {
	f, ok := m.files[id]
	if !ok {
		return File{}, domain.ErrNotFound
	}
	f.PreviewStatus = PreviewNone
	if p, ok := m.previews[id]; ok {
		f.PreviewStatus = p.status
	}
	return f, nil
}

func (m *memFiles) SetFileStatus(_ context.Context, id uuid.UUID, status, reason string, at time.Time) error {
	f := m.files[id]
	f.Status, f.RejectReason, f.UpdatedAt = status, reason, at
	m.files[id] = f
	return nil
}

func (m *memFiles) UpdateFileInfo(_ context.Context, f File) error {
	cur := m.files[f.ID]
	cur.Kind, cur.Size, cur.SHA256, cur.ThumbKey, cur.UpdatedAt = f.Kind, f.Size, f.SHA256, f.ThumbKey, f.UpdatedAt
	m.files[f.ID] = cur
	return nil
}

// DeleteOrphans は memFiles では何も参照しないので、古いものを全部片づける（DB は消し、R2 は印だけ）。参照の判断は pg 側のテストで見る。
func (m *memFiles) DeleteOrphans(_ context.Context, olderThan, at time.Time) (int64, error) {
	var n int64
	for id, f := range m.files {
		if !f.CreatedAt.Before(olderThan) {
			continue
		}
		switch {
		case f.Backend == BackendR2 && f.DeletedAt == nil:
			t := at
			f.DeletedAt = &t
			m.files[id] = f
			n++
		case f.Backend == BackendDB:
			delete(m.files, id)
			n++
		}
	}
	return n, nil
}

func (m *memFiles) ListPurgeable(_ context.Context, before time.Time, limit int) ([]File, error) {
	var out []File
	for _, f := range m.files {
		if f.Backend == BackendR2 && f.DeletedAt != nil && f.DeletedAt.Before(before) && len(out) < limit {
			out = append(out, f)
		}
	}
	return out, nil
}

func (m *memFiles) DeleteRow(_ context.Context, id uuid.UUID) error {
	delete(m.files, id)
	return nil
}

func (m *memFiles) ListBackend(_ context.Context, backend string, after uuid.UUID, limit int) ([]File, error) {
	var out []File
	for id, f := range m.files {
		if f.Backend == backend && f.DeletedAt == nil && after.String() < id.String() && len(out) < limit {
			out = append(out, f)
		}
	}
	sortFiles(out)
	return out, nil
}

func (m *memFiles) SwitchBackend(_ context.Context, id uuid.UUID, backend, key string, at time.Time) error {
	f := m.files[id]
	f.Backend, f.Key, f.UpdatedAt = backend, key, at
	m.files[id] = f
	return nil
}

func sortFiles(fs []File) {
	for i := 1; i < len(fs); i++ {
		for j := i; j > 0 && fs[j].ID.String() < fs[j-1].ID.String(); j-- {
			fs[j], fs[j-1] = fs[j-1], fs[j]
		}
	}
}

// memObjects は R2 の代わり（backend r2 の Storage と、署名付き PUT の Presigner）。
type memObjects struct {
	objects map[string][]byte
	// putURL は署名付き PUT の URL を組む（テストが検める）。presigned は発行した回数
	presigned int
	lastTTL   time.Duration
	lastType  string
	lastSize  int64
	// missing は、中身を置いていないと見せる鍵（送信がまだの状態）
	failGet bool
}

func newMemObjects() *memObjects { return &memObjects{objects: map[string][]byte{}} }

func (o *memObjects) Backend() string { return BackendR2 }

func (o *memObjects) PutBlob(_ context.Context, key string, d []byte) error {
	o.objects[key] = d
	return nil
}

func (o *memObjects) GetBlob(_ context.Context, key string) ([]byte, error) {
	if o.failGet {
		return nil, errors.New("r2 is down")
	}
	d, ok := o.objects[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return d, nil
}

func (o *memObjects) DeleteBlob(_ context.Context, key string) error {
	delete(o.objects, key)
	return nil
}

func (o *memObjects) PresignPut(_ context.Context, key, contentType string, size int64, ttl time.Duration) (PresignedPut, error) {
	o.presigned++
	o.lastTTL, o.lastType, o.lastSize = ttl, contentType, size
	return PresignedPut{URL: "https://r2.example/b/" + key + "?X-Amz-Expires=300", Headers: map[string]string{"Content-Type": contentType}, ExpiresAt: time.Now().Add(ttl)}, nil
}

func (o *memObjects) Size(_ context.Context, key string) (int64, error) {
	d, ok := o.objects[key]
	if !ok {
		return 0, domain.ErrNotFound
	}
	return int64(len(d)), nil
}

// fakeAttachments は、添付先を読める人の集合を持つ添付先の口（ファイルによらず）。
type fakeAttachments map[uuid.UUID]bool

func (f fakeAttachments) CanRead(_ context.Context, viewer uuid.UUID, _ bool, _ uuid.UUID) (bool, error) {
	return f[viewer], nil
}

type rejectAll struct{}

func (rejectAll) Scan(context.Context, []byte) (bool, string) { return false, "ウイルスの疑い" }

// 添付（11-FR-50〜53）: 種類は中身で決め、検査を通るまで本人以外に見せず、配るのは検査を通ったものだけ。
func TestAttachmentVisibilityAndScan(t *testing.T) {
	ctx := context.Background()
	st := newMemFiles()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Now: func() time.Time { return now }}
	owner, other := uuid.New(), uuid.New()
	pdf := []byte("%PDF-1.4 hello")

	f, err := svc.Upload(ctx, owner, "誓約書.pdf", pdf)
	if err != nil || f.Status != domain.StatusClean || f.Kind != "pdf" || f.SHA256 == "" {
		t.Fatalf("アップロード: %+v %v", f, err)
	}
	if _, err := svc.Get(ctx, other, false, f.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ほかの人が見た: %v", err)
	}
	data, got, err := svc.Download(ctx, owner, false, f.ID)
	if err != nil || string(data) != string(pdf) || got.ID != f.ID {
		t.Fatalf("本人のダウンロード: %v", err)
	}
	if _, err := svc.Upload(ctx, owner, "a.exe", []byte("MZ")); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("exe を通した: %v", err)
	}

	// 検査で止まったものは配らない
	bad := &Service{Store: st, Blobs: st, Scanner: rejectAll{}, Now: func() time.Time { return now }}
	r, err := bad.Upload(ctx, owner, "x.pdf", pdf)
	if err != nil || r.Status != domain.StatusRejected || r.RejectReason == "" {
		t.Fatalf("検査で止まらない: %+v %v", r, err)
	}
	if _, _, err := bad.Download(ctx, owner, false, r.ID); !errors.Is(err, domain.ErrNotClean) {
		t.Fatalf("検査で止まったものを配った: %v", err)
	}
}

// 閲覧: 本人は常に、ほかの人は検査を通ったものだけ。管理者と、添付先を読める人に見える（11-FR-53）。
func TestGetVisibility(t *testing.T) {
	ctx := context.Background()
	st := newMemFiles()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	owner, reader, admin, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	clean := File{ID: uuid.New(), OwnerID: owner, Name: "a.pdf", Kind: "pdf", Status: domain.StatusClean, CreatedAt: now}
	pending := File{ID: uuid.New(), OwnerID: owner, Name: "b.pdf", Kind: "pdf", Status: domain.StatusPending, CreatedAt: now}
	st.files[clean.ID], st.files[pending.ID] = clean, pending
	svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Now: func() time.Time { return now },
		Attachments: fakeAttachments{reader: true}}

	cases := []struct {
		name    string
		viewer  uuid.UUID
		isAdmin bool
		file    File
		want    bool
	}{
		{"本人は検査前でも見られる", owner, false, pending, true},
		{"本人は検査後も見られる", owner, false, clean, true},
		{"添付先を読める人は検査を通ったものを見られる", reader, false, clean, true},
		{"添付先を読める人でも検査前は見られない", reader, false, pending, false},
		{"管理者は検査を通ったものを見られる", admin, true, clean, true},
		{"管理者でも検査前は見られない", admin, true, pending, false},
		{"ほかの人は見られない", other, false, clean, false},
	}
	for _, c := range cases {
		_, err := svc.Get(ctx, c.viewer, c.isAdmin, c.file.ID)
		if got := err == nil; got != c.want {
			t.Errorf("%s: got %v (%v), want %v", c.name, got, err, c.want)
		}
		if !c.want && err != nil && !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: ErrNotFound ではない: %v", c.name, err)
		}
	}

	// 添付先の口がなければ、本人と管理者だけ
	bare := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Now: func() time.Time { return now }}
	if _, err := bare.Get(ctx, reader, false, clean.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("添付先の口がないのに見られた: %v", err)
	}
	if _, err := bare.Get(ctx, admin, true, clean.ID); err != nil {
		t.Fatalf("管理者が見られない: %v", err)
	}
}

// 後始末: 24時間より古いものだけ消す（11-FR-56）。
func TestCleanupOrphansKeepsRecent(t *testing.T) {
	ctx := context.Background()
	st := newMemFiles()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	old := File{ID: uuid.New(), Backend: BackendDB, CreatedAt: now.Add(-25 * time.Hour)}
	recent := File{ID: uuid.New(), Backend: BackendDB, CreatedAt: now.Add(-23 * time.Hour)}
	st.files[old.ID], st.files[recent.ID] = old, recent
	svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Now: func() time.Time { return now }}
	if err := svc.CleanupOrphans(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.files[old.ID]; ok {
		t.Error("24時間より古い未参照のファイルが残った")
	}
	if _, ok := st.files[recent.ID]; !ok {
		t.Error("24時間以内のファイルが消えた")
	}
}
