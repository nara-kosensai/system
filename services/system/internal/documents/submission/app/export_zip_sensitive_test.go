package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 添付の中身を持つ保存先（ZIP の検査用）。
type zipExportsWithFiles struct {
	zipExports
	files map[uuid.UUID]FileContent
}

func (z zipExportsWithFiles) FileContents(context.Context, []uuid.UUID) (map[uuid.UUID]FileContent, error) {
	return z.files, nil
}

// 要配慮の添付（暗号化したもの）は一括の書き出しに入れない。普通の添付は入る（13-FR-23）。
func TestDocumentsZipSkipsEncryptedAttachments(t *testing.T) {
	reqID := uuid.New()
	plainID, sealedID := uuid.New(), uuid.New()
	schema := `{"type":"object","properties":{"name":{"type":"string","title":"品名"}}}`
	s := &Service{
		Store: zipRules{rules: Rules{RequirementID: reqID, Schema: json.RawMessage(schema), UISchema: json.RawMessage(`{}`)}},
		Exports: zipExportsWithFiles{
			zipExports: zipExports{revs: []ExportRevision{{
				SubmissionID: uuid.New(), OrganizationName: "A団体", ParticipationName: "模擬店A", RevisionNumber: 1,
				SubmittedAt: time.Date(2027, 1, 2, 6, 4, 0, 0, time.UTC), Data: json.RawMessage(`{"name":"たこ焼き"}`),
				FileIDs: []uuid.UUID{plainID, sealedID},
			}}},
			files: map[uuid.UUID]FileContent{
				plainID:  {Name: "見積.pdf", Data: []byte("%PDF-1.7 plain")},
				sealedID: {Name: "診断書.pdf", Data: []byte("ciphertext"), Encrypted: true},
			},
		},
		PDF: nil,
		Now: time.Now,
	}
	_, _, data, err := s.buildDocumentsZip(context.Background(), ExportParams{FiscalYearID: uuid.New(), RequirementID: &reqID})
	if err != nil {
		t.Fatal(err)
	}
	files := zipNames(t, data)
	var plainFound bool
	for name, body := range files {
		if string(body) == "ciphertext" || strings.Contains(name, "診断書") {
			t.Fatalf("要配慮の添付が書き出された: %s", name)
		}
		if strings.HasSuffix(name, "_1.pdf") && string(body) == "%PDF-1.7 plain" {
			plainFound = true
		}
	}
	if !plainFound {
		t.Fatalf("普通の添付が入っていない: %v", keys(files))
	}
}
