package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/pdf"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// 試験用の鍵束。files の用途だけ鍵がある。
func testKeyring(t *testing.T, withFilesKey bool) *crypto.Keyring {
	t.Helper()
	spec := map[string]string{}
	if withFilesKey {
		spec["files"] = "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	}
	kr, err := crypto.ParseKeyring(spec)
	if err != nil {
		t.Fatal(err)
	}
	return kr
}

// 最小の docx（zip の中に本文だけ。マクロなし）。
func minimalDocx(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("<w:document/>")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var previewNow = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

// 封じてある添付（11-FR-55）: 封じた行は閲覧で元に戻す。鍵束がなければ開かない。新しく封じる経路はない。
func TestSealedFileStillOpens(t *testing.T) {
	ctx := context.Background()
	st := newMemFiles()
	owner := uuid.New()
	sealer := testKeyring(t, true)
	svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Sealer: sealer, Now: func() time.Time { return previewNow }}
	plain := []byte("%PDF-1.4 secret medical note")

	f := insertSealedFile(t, st, st, sealer, owner, "診断書.pdf", "pdf", BackendDB, plain, previewNow)
	if bytes.Contains(st.blobs[f.ID.String()], []byte("secret")) {
		t.Fatal("封じた添付の中身が平文のまま保存された")
	}
	data, _, err := svc.Download(ctx, owner, false, f.ID)
	if err != nil || !bytes.Equal(data, plain) {
		t.Fatalf("開いた中身が元と違う: %q %v", data, err)
	}

	// 鍵束がないときは開けない
	none := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Now: func() time.Time { return previewNow }}
	if _, _, err := none.Download(ctx, owner, false, f.ID); !errors.Is(err, domain.ErrEncryptionUnavailable) {
		t.Fatalf("鍵束がないのに開いた: %v", err)
	}
	// 普通の添付は鍵がなくても受ける
	if _, err := none.Upload(ctx, owner, "a.pdf", plain); err != nil {
		t.Fatalf("普通の添付: %v", err)
	}
}

// 見本（11-FR-52）: docx・xlsx だけ待たせ、変換の結果で done・failed・skipped を決める。
func TestPreviewQueueAndWorker(t *testing.T) {
	ctx := context.Background()
	owner, other := uuid.New(), uuid.New()
	docx := minimalDocx(t)
	pdfOut := []byte("%PDF-1.7 preview")

	t.Run("変換できた", func(t *testing.T) {
		st := newMemFiles()
		office := &fakeOffice{out: pdfOut}
		svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Office: office, Now: func() time.Time { return previewNow }}
		f, err := svc.Upload(ctx, owner, "予算.docx", docx)
		if err != nil || f.PreviewStatus != PreviewQueued {
			t.Fatalf("待ちになっていない: %+v %v", f, err)
		}
		if _, _, err := svc.Preview(ctx, owner, false, f.ID); !errors.Is(err, domain.ErrPreviewNotReady) {
			t.Fatalf("作る前に見えた: %v", err)
		}
		did, err := svc.WorkPreview(ctx)
		if err != nil || !did || len(office.names) != 1 || office.names[0] != "予算.docx" {
			t.Fatalf("作業: %v %v %v", did, office.names, err)
		}
		if did, _ := svc.WorkPreview(ctx); did {
			t.Fatal("待ちがないのに作業した")
		}
		got, info, err := svc.Preview(ctx, owner, false, f.ID)
		if err != nil || !bytes.Equal(got, pdfOut) || info.Name != "予算.docx" {
			t.Fatalf("見本: %q %v", got, err)
		}
		if _, _, err := svc.Preview(ctx, other, false, f.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("ほかの人が見本を見た: %v", err)
		}
	})

	t.Run("変換が失敗した", func(t *testing.T) {
		st := newMemFiles()
		svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Office: &fakeOffice{err: errors.New("pdf: the PDF service returned status 500")}, Now: func() time.Time { return previewNow }}
		f, err := svc.Upload(ctx, owner, "表.xlsx", docx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.WorkPreview(ctx); err != nil {
			t.Fatal(err)
		}
		if st.previews[f.ID].status != PreviewFailed || st.previews[f.ID].err == "" {
			t.Fatalf("失敗が残らない: %+v", st.previews[f.ID])
		}
		if _, _, err := svc.Preview(ctx, owner, false, f.ID); !errors.Is(err, domain.ErrPreviewNotReady) {
			t.Fatalf("失敗した見本が見えた: %v", err)
		}
	})

	t.Run("変換が使えない", func(t *testing.T) {
		st := newMemFiles()
		// GOTENBERG_URL が空のとき、pdf.Client は ErrUnavailable を返す
		svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Office: &fakeOffice{err: pdf.ErrUnavailable}, Now: func() time.Time { return previewNow }}
		f, _ := svc.Upload(ctx, owner, "表.xlsx", docx)
		if _, err := svc.WorkPreview(ctx); err != nil {
			t.Fatal(err)
		}
		if st.previews[f.ID].status != PreviewSkipped {
			t.Fatalf("skipped にならない: %+v", st.previews[f.ID])
		}
		// Office が nil（変換の口がない）のときも skipped
		st2 := newMemFiles()
		svc2 := &Service{Store: st2, Blobs: st2, Scanner: PassScanner{}, Now: func() time.Time { return previewNow }}
		f2, _ := svc2.Upload(ctx, owner, "表.xlsx", docx)
		if _, err := svc2.WorkPreview(ctx); err != nil {
			t.Fatal(err)
		}
		if st2.previews[f2.ID].status != PreviewSkipped {
			t.Fatalf("Office なしで skipped にならない: %+v", st2.previews[f2.ID])
		}
	})
}

// 見本の対象ではないもの: PDF・画像、要配慮の添付、検査で止まったもの（11-FR-52・55）。
func TestNoPreviewForOtherFiles(t *testing.T) {
	ctx := context.Background()
	st := newMemFiles()
	owner := uuid.New()
	svc := &Service{Store: st, Blobs: st, Scanner: PassScanner{}, Sealer: testKeyring(t, true), Office: &fakeOffice{out: []byte("%PDF")}, Now: func() time.Time { return previewNow }}
	docx := minimalDocx(t)

	pdfF, err := svc.Upload(ctx, owner, "a.pdf", []byte("%PDF-1.4 x"))
	if err != nil || pdfF.PreviewStatus != PreviewNone {
		t.Fatalf("PDF に見本: %+v %v", pdfF, err)
	}
	secF := insertSealedFile(t, st, st, svc.Sealer, owner, "b.docx", "docx", BackendDB, docx, previewNow)
	if secF.PreviewStatus != PreviewNone || !secF.Encrypted {
		t.Fatalf("封じた docx に見本: %+v", secF)
	}
	if _, _, err := svc.Preview(ctx, owner, false, secF.ID); !errors.Is(err, domain.ErrPreviewNotReady) {
		t.Fatalf("封じた見本が見えた: %v", err)
	}
	if did, _ := svc.WorkPreview(ctx); did {
		t.Fatal("見本の待ちがないのに作業した")
	}
}
