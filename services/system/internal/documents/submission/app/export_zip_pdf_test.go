package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/pdf"
)

// 材料だけを返す出力の保存先（ZIP を作る部分の検査用）
type zipExports struct {
	ExportStore
	revs []ExportRevision
}

func (zipExports) FiscalYearNumber(context.Context, uuid.UUID) (int, error) { return 2026, nil }
func (zipExports) RequirementName(context.Context, uuid.UUID) (string, error) {
	return "販売届", nil
}
func (z zipExports) ApprovedRevisions(context.Context, uuid.UUID, string) ([]ExportRevision, error) {
	return z.revs, nil
}
func (zipExports) FileContents(context.Context, []uuid.UUID) (map[uuid.UUID]FileContent, error) {
	return map[uuid.UUID]FileContent{}, nil
}

// 様式の定義だけを返す保存先
type zipRules struct {
	Store
	rules Rules
}

func (z zipRules) Rules(context.Context, uuid.UUID) (Rules, error) { return z.rules, nil }

// 呼ばれた回数を数えて、決まった結果を返す PDF の変換
type fakePDF struct {
	calls int
	err   error
}

func (f *fakePDF) HTMLToPDF(_ context.Context, html []byte, _ pdf.Options) ([]byte, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if !strings.Contains(string(html), "A団体") {
		return nil, errors.New("the HTML does not have the organization")
	}
	return []byte("%PDF-1.7 fake"), nil
}

func zipNames(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = b
	}
	return out
}

func docsZipService(pdfMaker PDFMaker) (*Service, ExportParams) {
	reqID := uuid.New()
	schema := `{"type":"object","properties":{"name":{"type":"string","title":"品名"}}}`
	s := &Service{
		Store: zipRules{rules: Rules{RequirementID: reqID, Schema: json.RawMessage(schema), UISchema: json.RawMessage(`{}`)}},
		Exports: zipExports{revs: []ExportRevision{{
			SubmissionID: uuid.New(), OrganizationName: "A団体", ParticipationName: "模擬店A", RevisionNumber: 3,
			SubmittedAt: time.Date(2027, 1, 2, 6, 4, 0, 0, time.UTC), Data: json.RawMessage(`{"name":"たこ焼き"}`),
		}}},
		PDF: pdfMaker,
		Now: time.Now,
	}
	return s, ExportParams{FiscalYearID: uuid.New(), RequirementID: &reqID}
}

func TestDocumentsZipWritesPDFForFormData(t *testing.T) {
	fp := &fakePDF{}
	s, p := docsZipService(fp)
	_, ctype, data, err := s.buildDocumentsZip(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "application/zip" {
		t.Errorf("ctype = %q", ctype)
	}
	files := zipNames(t, data)
	pdfBody, ok := files["2026年度_販売届_A団体_第3版.pdf"]
	if !ok {
		t.Fatalf("no PDF entry: %v", keys(files))
	}
	if string(pdfBody) != "%PDF-1.7 fake" {
		t.Errorf("PDF body = %q", pdfBody)
	}
	for name := range files {
		if strings.HasSuffix(name, ".json") {
			t.Errorf("JSON entry %q is written with a PDF", name)
		}
	}
	if fp.calls != 1 {
		t.Errorf("PDF calls = %d", fp.calls)
	}
}

func TestDocumentsZipFallsBackToJSON(t *testing.T) {
	cases := map[string]PDFMaker{
		"変換なし":  nil,
		"変換の失敗": &fakePDF{err: errors.New("pdf: the PDF service returned status 500")},
	}
	for name, maker := range cases {
		t.Run(name, func(t *testing.T) {
			s, p := docsZipService(maker)
			_, _, data, err := s.buildDocumentsZip(context.Background(), p)
			if err != nil {
				t.Fatal(err)
			}
			files := zipNames(t, data)
			if _, ok := files["2026年度_販売届_A団体_第3版.json"]; !ok {
				t.Fatalf("no JSON entry: %v", keys(files))
			}
			if _, ok := files["2026年度_販売届_A団体_第3版.pdf"]; ok {
				t.Errorf("PDF entry exists without a PDF")
			}
		})
	}
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
