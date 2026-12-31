package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/files/domain"
)

var r2Now = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

// r2Env は R2 を設定した状態の Service と、その中身の偽物。時計は動かせる。
type r2Env struct {
	st  *memFiles
	obj *memObjects
	svc *Service
	now time.Time
	dlv *Delivery
}

func newR2Env(t *testing.T) *r2Env {
	t.Helper()
	e := &r2Env{st: newMemFiles(), obj: newMemObjects(), now: r2Now}
	key := bytes.Repeat([]byte{9}, 32)
	e.dlv = NewDelivery("https://files.nara-kosensai.com", key, func() time.Time { return e.now })
	e.svc = &Service{Store: e.st, Blobs: e.st, Objects: e.obj, Presigner: e.obj, Scanner: PassScanner{}, Sealer: testKeyring(t, true),
		Office: &fakeOffice{out: []byte("%PDF-converted")}, Delivery: e.dlv, Now: func() time.Time { return e.now }}
	return e
}

// jpegWithEXIF は EXIF（APP1）を入れた JPEG。付属情報の除去の確かめに使う。
func jpegWithEXIF(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		img.Set(x, 0, color.RGBA{R: 255, A: 255})
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes() // FF D8 で始まる
	payload := append([]byte("Exif\x00\x00GPS-secret-location"), 0)
	n := len(payload) + 2
	app1 := append([]byte{0xFF, 0xE1, byte(n >> 8), byte(n)}, payload...)
	return append(append([]byte{0xFF, 0xD8}, app1...), b[2:]...)
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 署名付き PUT の発行（11-FR-50）: 5分、Content-Type と大きさを渡す。行は pending で R2 を指す。
func TestPresignReservesPendingRow(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	res, err := e.svc.Presign(ctx, owner, "誓約書.pdf", 1234, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if e.obj.lastTTL != 5*time.Minute || e.obj.lastType != "application/pdf" || e.obj.lastSize != 1234 {
		t.Fatalf("presign params: ttl=%v type=%q size=%d", e.obj.lastTTL, e.obj.lastType, e.obj.lastSize)
	}
	f := res.File
	if f.Status != domain.StatusPending || f.Backend != BackendR2 || f.Key != "files/"+f.ID.String() || f.Size != 1234 || f.OwnerID != owner {
		t.Fatalf("row: %+v", f)
	}
	if !strings.Contains(res.Put.URL, f.Key) || res.Put.Headers["Content-Type"] != "application/pdf" {
		t.Fatalf("put: %+v", res.Put)
	}
	// 種類が決まる前なので、種類は空のまま（Complete で決まる）
	if f.Kind != "" {
		t.Fatalf("kind before completion = %q", f.Kind)
	}
	// 既定の Content-Type
	res2, err := e.svc.Presign(ctx, owner, "a.png", 10, "")
	if err != nil || e.obj.lastType != "application/octet-stream" || res2.Put.Headers["Content-Type"] != "application/octet-stream" {
		t.Fatalf("default type: %v %q", err, e.obj.lastType)
	}
}

// 署名付き PUT の前の断り: 上限（20MB）、大きさ 0、マクロ付き、未許可の拡張子。R2 がなければ使えない。
func TestPresignRefusals(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	cases := map[string]struct {
		name string
		size int64
		want error
	}{
		"上限を超える":    {"a.pdf", domain.MaxSize + 1, domain.ErrTooLarge},
		"大きさが0":     {"a.pdf", 0, domain.ErrTooLarge},
		"マクロ付き":     {"a.xlsm", 10, domain.ErrMacro},
		"未許可の拡張子":   {"a.exe", 10, domain.ErrNotAllowed},
		"上限ちょうどは通る": {"a.pdf", domain.MaxSize, nil},
	}
	for name, c := range cases {
		_, err := e.svc.Presign(ctx, owner, c.name, c.size, "")
		if !errors.Is(err, c.want) && !(c.want == nil && err == nil) {
			t.Errorf("%s: %v want %v", name, err, c.want)
		}
	}
	if domain.MaxSize != 20<<20 {
		t.Fatalf("MaxSize = %d, 11-FR-50 says 20MB", domain.MaxSize)
	}
	bare := &Service{Store: e.st, Blobs: e.st, Scanner: PassScanner{}, Now: func() time.Time { return e.now }}
	if bare.CanPresign() {
		t.Fatal("without R2 the presign must be off")
	}
	if _, err := bare.Presign(ctx, owner, "a.pdf", 10, ""); !errors.Is(err, domain.ErrStorageUnavailable) {
		t.Fatalf("without R2: %v", err)
	}
}

// 完了（11-FR-50・52・53）: 中身を検めて clean にする。送信前は ErrUploadIncomplete、大きさが違えば拒否。二度目は今の状態。
func TestCompleteFlow(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner, other := uuid.New(), uuid.New()
	body := []byte("%PDF-1.4 the form")
	res, err := e.svc.Presign(ctx, owner, "誓約書.pdf", int64(len(body)), "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	id := res.File.ID
	if _, err := e.svc.Complete(ctx, owner, id); !errors.Is(err, domain.ErrUploadIncomplete) {
		t.Fatalf("before PUT: %v", err)
	}
	if _, err := e.svc.Complete(ctx, other, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other owner completed: %v", err)
	}
	e.obj.objects[res.File.Key] = body
	f, err := e.svc.Complete(ctx, owner, id)
	if err != nil || f.Status != domain.StatusClean || f.Kind != "pdf" || f.SHA256 == "" || f.Size != int64(len(body)) {
		t.Fatalf("complete: %+v %v", f, err)
	}
	again, err := e.svc.Complete(ctx, owner, id)
	if err != nil || again.Status != domain.StatusClean {
		t.Fatalf("second complete should return the current state: %+v %v", again, err)
	}
	if got, _, err := e.svc.Download(ctx, owner, false, id); err != nil || string(got) != string(body) {
		t.Fatalf("download from R2: %q %v", got, err)
	}

	// 大きさが違う → 拒否（rejected）
	bad, _ := e.svc.Presign(ctx, owner, "b.pdf", 5, "application/pdf")
	e.obj.objects[bad.File.Key] = []byte("%PDF-1.4 much longer than declared")
	if _, err := e.svc.Complete(ctx, owner, bad.File.ID); !errors.Is(err, domain.ErrSizeMismatch) {
		t.Fatalf("size mismatch: %v", err)
	}
	if got, _ := e.st.FileByID(ctx, bad.File.ID); got.Status != domain.StatusRejected {
		t.Fatalf("size mismatch should be rejected, got %q", got.Status)
	}
}

// マクロ付きの中身は、名前が docx でも拒否される（中身で決める。11-FR-51）。未許可の中身も同じく拒否する。
func TestCompleteRejectsMacroByContent(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	macro := minimalDocxWithVBA(t)
	res, _ := e.svc.Presign(ctx, owner, "表.docx", int64(len(macro)), "")
	e.obj.objects[res.File.Key] = macro
	if _, err := e.svc.Complete(ctx, owner, res.File.ID); !errors.Is(err, domain.ErrMacro) {
		t.Fatalf("macro document accepted: %v", err)
	}
	if got, _ := e.st.FileByID(ctx, res.File.ID); got.Status != domain.StatusRejected || got.RejectReason == "" {
		t.Fatalf("row: %+v", got)
	}
	exe, _ := e.svc.Presign(ctx, owner, "表.pdf", 4, "application/pdf")
	e.obj.objects[exe.File.Key] = []byte("MZ\x90\x00")
	if _, err := e.svc.Complete(ctx, owner, exe.File.ID); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("not an allowed type: %v", err)
	}
}

// minimalDocxWithVBA は vbaProject.bin を含む docx（マクロ付き）。
func minimalDocxWithVBA(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"word/document.xml": "<w:document/>", "word/vbaProject.bin": "macro"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 付属情報: 画像の EXIF は、保存の前に落ち、R2 の中身も置き換わる（11-FR-52）。サムネイルも作る。
func TestCompleteStripsEXIFAndMakesThumbnail(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	body := jpegWithEXIF(t)
	res, _ := e.svc.Presign(ctx, owner, "写真.jpg", int64(len(body)), "image/jpeg")
	e.obj.objects[res.File.Key] = body
	f, err := e.svc.Complete(ctx, owner, res.File.ID)
	if err != nil || f.Status != domain.StatusClean || f.Kind != "jpeg" {
		t.Fatalf("complete: %+v %v", f, err)
	}
	stored := e.obj.objects[f.Key]
	if bytes.Contains(stored, []byte("GPS-secret-location")) {
		t.Fatal("EXIF was not stripped from the R2 object")
	}
	if f.Size != int64(len(stored)) || f.SHA256 == "" {
		t.Fatalf("size/sha not updated to the stripped bytes: %+v", f)
	}
	if !f.HasThumbnail() {
		t.Fatal("a JPEG should get a thumbnail on R2")
	}
	thumb, got, err := e.svc.Thumbnail(ctx, owner, false, f.ID)
	if err != nil || got.ID != f.ID {
		t.Fatalf("thumbnail: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(thumb)); err != nil {
		t.Fatalf("thumbnail is not a JPEG: %v", err)
	}
}

// 見本（11-FR-52）: R2 の docx から見本を作る。PDF（サムネイルなし）は見本もサムネイルもない。
func TestPreviewFromR2AndNoThumbForPDF(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	docx := minimalDocx(t)
	res, _ := e.svc.Presign(ctx, owner, "予算.docx", int64(len(docx)), "")
	e.obj.objects[res.File.Key] = docx
	if _, err := e.svc.Complete(ctx, owner, res.File.ID); err != nil {
		t.Fatal(err)
	}
	if did, err := e.svc.WorkPreview(ctx); err != nil || !did {
		t.Fatalf("work: %v %v", did, err)
	}
	pdfBytes, _, err := e.svc.Preview(ctx, owner, false, res.File.ID)
	if err != nil || string(pdfBytes) != "%PDF-converted" {
		t.Fatalf("preview: %q %v", pdfBytes, err)
	}
	pdfRes, _ := e.svc.Presign(ctx, owner, "a.pdf", 8, "application/pdf")
	e.obj.objects[pdfRes.File.Key] = []byte("%PDF-1.4")
	pf, err := e.svc.Complete(ctx, owner, pdfRes.File.ID)
	if err != nil || pf.HasThumbnail() {
		t.Fatalf("a PDF should be clean without a thumbnail: %+v %v", pf, err)
	}
	if _, _, err := e.svc.Thumbnail(ctx, owner, false, pdfRes.File.ID); !errors.Is(err, domain.ErrThumbnailNotReady) {
		t.Fatalf("pdf thumbnail: %v", err)
	}
}

// 封じてある添付（11-FR-55）: R2 の中身は封じたままで、閲覧で元に戻る。サムネイルは作らない。鍵がなければ開けない。
func TestSealedR2FileOpens(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	plain := pngOf(t, 8, 8)
	f := insertSealedFile(t, e.st, e.obj, e.svc.Sealer, owner, "診断書.png", "png", BackendR2, plain, e.now)
	if bytes.Contains(e.obj.objects[f.Key], []byte("IHDR")) {
		t.Fatal("the R2 copy of a sealed file must stay sealed")
	}
	got, _, err := e.svc.Download(ctx, owner, false, f.ID)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %v", err)
	}
	noKey := *e.svc
	noKey.Sealer = nil
	if _, _, err := noKey.Download(ctx, owner, false, f.ID); !errors.Is(err, domain.ErrEncryptionUnavailable) {
		t.Fatalf("without a key: %v", err)
	}
}

// 直接の送信（R2 があれば R2 に置く。なければ DB）。
func TestDirectUploadUsesDefaultBackend(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	f, err := e.svc.Upload(ctx, owner, "a.pdf", []byte("%PDF-1.4 x"))
	if err != nil || f.Backend != BackendR2 || e.obj.objects[f.Key] == nil {
		t.Fatalf("with R2 the direct upload should go to R2: %+v %v", f, err)
	}
	plainSvc := &Service{Store: e.st, Blobs: e.st, Scanner: PassScanner{}, Now: func() time.Time { return e.now }}
	g, err := plainSvc.Upload(ctx, owner, "b.pdf", []byte("%PDF-1.4 y"))
	if err != nil || g.Backend != BackendDB || e.st.blobs[g.Key] == nil {
		t.Fatalf("without R2 it stays in the DB: %+v %v", g, err)
	}
}

// 配信の URL（11-FR-54）: 5分。署名は改ざんで壊れ、期限で切れ、鍵が違えば合わない。部品・人・表示は署名の中。
func TestSignedLinkExpiryTamperAndBinding(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	f, _ := e.svc.Upload(ctx, owner, "a.pdf", []byte("%PDF-1.4 x"))
	url, exp, err := e.svc.Link(ctx, owner, false, f.ID, PartFile, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "https://files.nara-kosensai.com/f/") || exp.Sub(e.now) != 5*time.Minute {
		t.Fatalf("url=%s exp=%v", url, exp.Sub(e.now))
	}
	token := strings.TrimPrefix(url, "https://files.nara-kosensai.com/f/")
	g, err := e.dlv.Open(token)
	if err != nil || g.FileID != f.ID || g.Part != PartFile || g.Person != owner || !g.Inline {
		t.Fatalf("open: %+v %v", g, err)
	}

	// 改ざん: 本文を変えても、MAC を付け替えても合わない
	parts := strings.SplitN(token, ".", 2)
	payload, _ := base64.RawURLEncoding.DecodeString(parts[0])
	forged := strings.Replace(string(payload), ".a.", ".i.", 1) // 表示を変える（attachment → inline）
	if forged == string(payload) {
		forged = strings.Replace(string(payload), ".i.", ".a.", 1)
	}
	tamperedPayload := base64.RawURLEncoding.EncodeToString([]byte(forged))
	if _, err := e.dlv.Open(tamperedPayload + "." + parts[1]); !errors.Is(err, domain.ErrLinkInvalid) {
		t.Fatalf("tampered payload accepted: %v", err)
	}
	if _, err := e.dlv.Open(parts[0] + ".AAAA"); !errors.Is(err, domain.ErrLinkInvalid) {
		t.Fatalf("bad mac accepted: %v", err)
	}
	if _, err := e.dlv.Open("garbage"); !errors.Is(err, domain.ErrLinkInvalid) {
		t.Fatalf("garbage accepted: %v", err)
	}
	// 別の鍵では合わない（KOS だけが発行できる）
	other := NewDelivery("https://files.nara-kosensai.com", bytes.Repeat([]byte{1}, 32), func() time.Time { return e.now })
	if _, err := other.Open(token); !errors.Is(err, domain.ErrLinkInvalid) {
		t.Fatalf("other key accepted: %v", err)
	}

	// 人を変えて（ほかの人の URL に）作り直すと、署名が合わない
	otherPerson := uuid.New()
	url2, _ := e.dlv.Issue(Grant{FileID: f.ID, Part: PartFile, Person: otherPerson})
	if g2, err := e.dlv.Open(strings.TrimPrefix(url2, "https://files.nara-kosensai.com/f/")); err != nil || g2.Person != otherPerson || g2.Person == owner {
		t.Fatalf("person binding: %+v %v", g2, err)
	}

	// 期限: 5分を過ぎると切れる。直前までは通る
	e.now = e.now.Add(5*time.Minute - time.Second)
	if _, err := e.dlv.Open(token); err != nil {
		t.Fatalf("should still be valid just before expiry: %v", err)
	}
	e.now = e.now.Add(2 * time.Second)
	if _, err := e.dlv.Open(token); !errors.Is(err, domain.ErrLinkExpired) {
		t.Fatalf("expired link accepted: %v", err)
	}
}

// 配信の口は、発行の時の認可（閲覧・検査・見本・サムネイル）を越えない（Link の段で断る）。
func TestLinkRefusesUnreadyParts(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner, other := uuid.New(), uuid.New()
	f, _ := e.svc.Upload(ctx, owner, "a.pdf", []byte("%PDF-1.4 x"))
	if _, _, err := e.svc.Link(ctx, other, false, f.ID, PartFile, false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other person got a link: %v", err)
	}
	if _, _, err := e.svc.Link(ctx, owner, false, f.ID, PartPreview, false); !errors.Is(err, domain.ErrPreviewNotReady) {
		t.Fatalf("preview link for a PDF: %v", err)
	}
	if _, _, err := e.svc.Link(ctx, owner, false, f.ID, PartThumb, false); !errors.Is(err, domain.ErrThumbnailNotReady) {
		t.Fatalf("thumb link for a PDF: %v", err)
	}
	none := &Service{Store: e.st, Blobs: e.st, Scanner: PassScanner{}, Now: func() time.Time { return e.now }}
	if _, _, err := none.Link(ctx, owner, false, f.ID, PartFile, false); err == nil {
		t.Fatal("without the delivery origin no link is issued")
	}
}

// 配信（Serve）: 署名が認可。検査を通ったものだけ、要配慮は開いて返す。削除の印は返さない。
func TestServeReturnsCleanPartsOnly(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	plain := []byte("%PDF-1.4 secret medical")
	sealed := insertSealedFile(t, e.st, e.obj, e.svc.Sealer, owner, "診断書.pdf", "pdf", BackendR2, plain, e.now)
	g := Grant{FileID: sealed.ID, Part: PartFile, Person: owner, Inline: true}
	d, err := e.svc.Serve(ctx, g)
	if err != nil || !bytes.Equal(d.Data, plain) || d.ContentType != "application/pdf" || !d.Inline || d.Filename != "診断書.pdf" {
		t.Fatalf("serve sensitive: %+v %v", d, err)
	}
	att, _ := e.svc.Serve(ctx, Grant{FileID: sealed.ID, Part: PartFile, Person: owner})
	if att.Inline {
		t.Fatal("attachment requested, got inline")
	}

	rejected, _ := e.svc.Presign(ctx, owner, "b.pdf", 3, "")
	e.obj.objects[rejected.File.Key] = []byte("abc")
	if _, err := e.svc.Complete(ctx, owner, rejected.File.ID); err == nil {
		t.Fatal("expected rejection")
	}
	if _, err := e.svc.Serve(ctx, Grant{FileID: rejected.File.ID, Part: PartFile, Person: owner}); !errors.Is(err, domain.ErrNotClean) {
		t.Fatalf("rejected served: %v", err)
	}
	if _, err := e.svc.Serve(ctx, Grant{FileID: sealed.ID, Part: PartThumb, Person: owner}); !errors.Is(err, domain.ErrThumbnailNotReady) {
		t.Fatalf("thumb of a PDF: %v", err)
	}
	if _, err := e.svc.Serve(ctx, Grant{FileID: sealed.ID, Part: PartPreview, Person: owner}); !errors.Is(err, domain.ErrPreviewNotReady) {
		t.Fatalf("preview of a PDF: %v", err)
	}
	if _, err := e.svc.Serve(ctx, Grant{FileID: uuid.New(), Part: PartFile, Person: owner}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}
}

// 後始末（19-NFR-21）: 孤立の R2 の行は削除の印だけ付き、中身は30日後に消える。DB の行は即座に消える。
func TestOrphanPurgeAfterThirtyDays(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	png := pngOf(t, 300, 200)
	res, _ := e.svc.Presign(ctx, owner, "a.png", int64(len(png)), "image/png")
	e.obj.objects[res.File.Key] = png
	f, err := e.svc.Complete(ctx, owner, res.File.ID)
	if err != nil || !f.HasThumbnail() {
		t.Fatalf("setup: %+v %v", f, err)
	}
	// 25時間たつ。提出に参照されていない → 削除の印
	e.now = e.now.Add(25 * time.Hour)
	if err := e.svc.CleanupOrphans(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := e.st.FileByID(ctx, f.ID)
	if got.DeletedAt == nil {
		t.Fatal("orphan R2 row should be marked deleted")
	}
	if _, err := e.svc.Get(ctx, owner, false, f.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted file still visible: %v", err)
	}
	if e.obj.objects[f.Key] == nil {
		t.Fatal("the R2 object must still exist during the 30-day grace")
	}
	// 29日後: まだ
	e.now = e.now.Add(29 * 24 * time.Hour)
	if n, err := e.svc.PurgeDeleted(ctx); err != nil || n != 0 {
		t.Fatalf("purged too early: %d %v", n, err)
	}
	// 31日目以降: 中身（原本とサムネイル）と行が消える
	e.now = e.now.Add(2 * 24 * time.Hour)
	n, err := e.svc.PurgeDeleted(ctx)
	if err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if e.obj.objects[f.Key] != nil || e.obj.objects[thumbKeyOf(f.Key)] != nil {
		t.Fatal("objects should be gone after the purge")
	}
	if _, err := e.st.FileByID(ctx, f.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("row should be gone: %v", err)
	}
}

// 移行（hr files migrate-to-r2）: DB の中身を R2 にコピーし、読み直した sha256 が合った行だけ切り替える。
// 封じた中身はそのままコピー。合わない行は切り替えず、報告する。もう一度動かしても、終わった行は触らない。
func TestMigrateToR2IsVerifiedAndResumable(t *testing.T) {
	ctx := context.Background()
	e := newR2Env(t)
	owner := uuid.New()
	// DB の行を作る（R2 なしの Service で）
	dbSvc := &Service{Store: e.st, Blobs: e.st, Scanner: PassScanner{}, Sealer: testKeyring(t, true), Now: func() time.Time { return e.now }}
	plain, _ := dbSvc.Upload(ctx, owner, "a.pdf", []byte("%PDF-1.4 one"))
	sealed := insertSealedFile(t, e.st, e.st, e.svc.Sealer, owner, "b.pdf", "pdf", BackendDB, []byte("%PDF-1.4 two"), e.now)
	broken, _ := dbSvc.Upload(ctx, owner, "c.pdf", []byte("%PDF-1.4 three"))
	// c の中身を壊す（記録の sha256 と合わない）
	e.st.blobs[broken.Key] = []byte("%PDF-1.4 THREE")

	res, err := e.svc.MigrateToR2(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Migrated != 2 || len(res.Failures) != 1 || res.Failures[0].ID != broken.ID {
		t.Fatalf("result: %+v", res)
	}
	p, _ := e.st.FileByID(ctx, plain.ID)
	if p.Backend != BackendR2 || string(e.obj.objects[p.Key]) != "%PDF-1.4 one" || e.st.blobs[plain.ID.String()] != nil {
		t.Fatalf("plain not switched/copied: %+v", p)
	}
	s, _ := e.st.FileByID(ctx, sealed.ID)
	if s.Backend != BackendR2 || !s.Encrypted {
		t.Fatalf("sealed row: %+v", s)
	}
	if got, _, err := e.svc.Download(ctx, owner, false, sealed.ID); err != nil || string(got) != "%PDF-1.4 two" {
		t.Fatalf("sealed file after migration: %q %v", got, err)
	}
	if b, _ := e.st.FileByID(ctx, broken.ID); b.Backend != BackendDB {
		t.Fatalf("the broken row must stay in the DB: %+v", b)
	}
	// もう一度: 切り替えた行は対象外。壊れた行だけがまた失敗として出る
	again, err := e.svc.MigrateToR2(ctx)
	if err != nil || again.Migrated != 0 || len(again.Failures) != 1 {
		t.Fatalf("rerun: %+v %v", again, err)
	}
}

// R2 がなければ移行は動かない。
func TestMigrateNeedsR2(t *testing.T) {
	bare := &Service{Store: newMemFiles(), Blobs: newMemFiles(), Scanner: PassScanner{}, Now: time.Now}
	if _, err := bare.MigrateToR2(context.Background()); !errors.Is(err, domain.ErrStorageUnavailable) {
		t.Fatalf("%v", err)
	}
	if _, err := bare.PurgeDeleted(context.Background()); !errors.Is(err, domain.ErrStorageUnavailable) {
		t.Fatalf("purge without R2: %v", err)
	}
}

func TestMIMEOfKnownKinds(t *testing.T) {
	if MIMEOf("docx") == "application/octet-stream" || MIMEOf("zip") != "application/octet-stream" {
		t.Fatal("MIMEOf")
	}
}
