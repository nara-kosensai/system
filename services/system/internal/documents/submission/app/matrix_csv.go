package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// cellLabels はセルの状態の表示（13-FR-02 の文字の部分。CSV でも使う）。
var cellLabels = map[string]string{
	domain.CellNotApplicable: "対象外",
	domain.StatusNotStarted:  "未着手",
	domain.StatusDraft:       "下書き",
	domain.StatusSubmitted:   "提出済",
	domain.StatusReviewing:   "審査中",
	domain.StatusReturned:    "差し戻し",
	domain.StatusApproved:    "承認済",
	domain.StatusRejected:    "却下",
}

// SubmissionMatrixCSV は表示している状態の提出状況を CSV にする（13-FR-06）。
// 見出しは 団体・参加・種類・状態 と要件名。セルは状態の文字と、遅延なら「（遅延）」。UTF-8 の BOM つき。
func (s *Service) SubmissionMatrixCSV(ctx context.Context, v Viewer, fiscalYearID uuid.UUID, f MatrixFilter) ([]byte, error) {
	m, err := s.SubmissionMatrix(ctx, v, fiscalYearID, f)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	header := []string{"団体", "参加", "種類", "状態"}
	for _, c := range m.Requirements {
		header = append(header, csvSafe(c.Name))
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, row := range m.Rows {
		line := []string{csvSafe(row.Participation.OrganizationName), csvSafe(row.Participation.Name),
			csvSafe(row.Participation.Kind), csvSafe(row.Participation.Status)}
		for _, cell := range row.Cells {
			text := cellLabels[cell.Status]
			if cell.Late {
				text += "（遅延）"
			}
			line = append(line, csvSafe(text))
		}
		if err := w.Write(line); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// csvSafe は、表計算で式として解釈されうる先頭の文字（= + - @ タブ 改行）に ' を付ける（CSV インジェクション対策）。
// directory の csvSafe と同じ決まり（別のモジュールは import しない）。
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
