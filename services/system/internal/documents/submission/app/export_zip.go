package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/pdf"
)

// PDFMaker は HTML を PDF にする（platform/pdf の Client が満たす。13-FR-25）。
type PDFMaker interface {
	HTMLToPDF(ctx context.Context, html []byte, opt pdf.Options) ([]byte, error)
}

// fullWidthNames は file 名に使えない文字と、代わりに使う全角の文字（13-FR-26）。
var fullWidthNames = map[rune]rune{
	'\\': '＼', '/': '／', ':': '：', '*': '＊', '?': '？', '"': '＂', '<': '＜', '>': '＞', '|': '｜',
}

// safeFileName は ZIP の中の名前から、使えない文字を全角に置き換える（13-FR-26）。
// 制御文字には全角の対応がないので、全角の下線にする。
func safeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if w, ok := fullWidthNames[r]; ok {
			b.WriteRune(w)
			continue
		}
		if r < 0x20 || r == 0x7f {
			b.WriteRune('＿')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// uniqueName は使われていない名前を返す。同じ名前があれば、拡張子の前に _2・_3 と付ける。
func uniqueName(used map[string]bool, name string) string {
	if !used[name] {
		used[name] = true
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s_%d%s", stem, i, ext)
		if !used[cand] {
			used[cand] = true
			return cand
		}
	}
}

// zipWriter は ZIP に名前つきで書く（名前は UTF-8 の旗つき。13-FR-26）。
type zipWriter struct {
	w    *zip.Writer
	used map[string]bool
	now  time.Time
}

func (z *zipWriter) add(name string, data []byte) error {
	name = uniqueName(z.used, safeFileName(name))
	h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: z.now}
	h.Flags |= 0x800 // 名前は UTF-8
	h.NonUTF8 = false
	f, err := z.w.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}

// buildDocumentsZip は承認済みの提出の書類を ZIP にする（13-FR-23）。
// 添付はそのまま入れる。入力フォームの提出は PDF（13-FR-25）にし、PDF を作れないときは JSON のまま入れる。
// 要配慮の項目は改訂の中身（JSON）に入らない。どの添付がどの項目のものかは改訂に残らないので、添付は除かず入れる。
// ただし要配慮の添付（暗号化したもの）は一括の書き出しに入れない（13-FR-23）。
func (s *Service) buildDocumentsZip(ctx context.Context, p ExportParams) (string, string, []byte, error) {
	if p.RequirementID == nil {
		return "", "", nil, ErrExportRequest
	}
	n, err := s.Exports.FiscalYearNumber(ctx, p.FiscalYearID)
	if err != nil {
		return "", "", nil, err
	}
	reqName, err := s.Exports.RequirementName(ctx, *p.RequirementID)
	if err != nil {
		return "", "", nil, err
	}
	rules, err := s.Store.Rules(ctx, *p.RequirementID)
	if err != nil {
		return "", "", nil, err
	}
	revs, err := s.Exports.ApprovedRevisions(ctx, *p.RequirementID, p.ParticipationKind)
	if err != nil {
		return "", "", nil, err
	}
	var fileIDs []uuid.UUID
	for _, r := range revs {
		fileIDs = append(fileIDs, r.FileIDs...)
	}
	files, err := s.Exports.FileContents(ctx, fileIDs)
	if err != nil {
		return "", "", nil, err
	}

	var buf bytes.Buffer
	zw := &zipWriter{w: zip.NewWriter(&buf), used: map[string]bool{}, now: s.Now()}
	for _, r := range revs {
		base := fmt.Sprintf("%d年度_%s_%s_第%d版", n, reqName, r.OrganizationName, r.RevisionNumber)
		// 添付は同じ提出の中で順番を付ける（二つ以上のとき）
		k := 0
		for _, id := range r.FileIDs {
			f, ok := files[id]
			if !ok || f.Encrypted {
				continue
			}
			k++
			name := base
			if len(r.FileIDs) > 1 {
				name = fmt.Sprintf("%s_%d", base, k)
			}
			if err := zw.add(name+filepath.Ext(f.Name), f.Data); err != nil {
				return "", "", nil, err
			}
		}
		// 書類の中身。入力フォームの提出は、提出したときの様式で PDF にし、作れなければ JSON
		rules, err := s.rulesAsOf(ctx, rules, r.FormVersionID)
		if err != nil {
			return "", "", nil, err
		}
		if pdfBody, ok := s.formPDF(ctx, rules, r, n, reqName, files); ok {
			if err := zw.add(base+".pdf", pdfBody); err != nil {
				return "", "", nil, err
			}
			continue
		}
		body, err := json.MarshalIndent(r.Data, "", "  ")
		if err != nil {
			return "", "", nil, err
		}
		if err := zw.add(base+".json", body); err != nil {
			return "", "", nil, err
		}
	}
	if err := zw.w.Close(); err != nil {
		return "", "", nil, err
	}
	return fmt.Sprintf("%d年度_%s_書類.zip", n, safeFileName(reqName)), "application/zip", buf.Bytes(), nil
}

// rulesAsOf は要件の設定の様式を、指定した版のものにする（同じ版・版の記録がないときは、そのまま）。
func (s *Service) rulesAsOf(ctx context.Context, rules Rules, versionID uuid.UUID) (Rules, error) {
	if versionID == uuid.Nil || versionID == rules.FormVersionID {
		return rules, nil
	}
	schema, ui, err := s.Store.FormDefinition(ctx, versionID)
	if err != nil {
		return Rules{}, err
	}
	rules.Schema, rules.UISchema, rules.FormVersionID = schema, ui, versionID
	return rules, nil
}

// formPDF は入力フォームの提出を PDF にする（13-FR-25・27）。
// PDF の変換がなく、様式に項目がなく、または変換に失敗したときは false を返し、呼び出し側が JSON を入れる。
// 失敗は書くが、利用者には出さない（出力の全体は失敗にせず、JSON で届ける）。
func (s *Service) formPDF(ctx context.Context, rules Rules, r ExportRevision, n int, reqName string, files map[uuid.UUID]FileContent) ([]byte, bool) {
	if s.PDF == nil || !printable(rules) {
		return nil, false
	}
	html, err := s.submissionHTML(ctx, rules, r, PrintMeta{
		FiscalYear:    fmt.Sprintf("%d年度", n),
		Requirement:   reqName,
		Organization:  r.OrganizationName,
		Participation: r.ParticipationName,
		Revision:      r.RevisionNumber,
		SubmittedAt:   r.SubmittedAt,
	}, func(_ context.Context, id uuid.UUID) (FileContent, bool) {
		f, ok := files[id]
		return f, ok
	})
	if err != nil {
		s.logger().WarnContext(ctx, "export: render the form as HTML; falling back to JSON", "err", err)
		return nil, false
	}
	out, err := s.PDF.HTMLToPDF(ctx, html, pdf.Options{})
	if err != nil {
		s.logger().WarnContext(ctx, "export: make the PDF; falling back to JSON", "err", err)
		return nil, false
	}
	return out, true
}

func (s *Service) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}
