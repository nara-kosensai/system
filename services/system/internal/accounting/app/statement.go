package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/pdf"
	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// HTMLRenderer は HTML を PDF にし、PDF を結合する（pdf.Client が満たす）
type HTMLRenderer interface {
	HTMLToPDF(ctx context.Context, html []byte, opt pdf.Options) ([]byte, error)
	Merge(ctx context.Context, files []pdf.File) ([]byte, error)
}

// StatementPDF は提出の明細書（領収書ごとの明細と合計）の PDF
func (s *Service) StatementPDF(ctx context.Context, a Actor, fy, id uuid.UUID) ([]byte, string, error) {
	doc, err := s.Submission(ctx, a, fy, id)
	if err != nil {
		return nil, "", err
	}
	page, err := renderStatement(doc)
	if err != nil {
		return nil, "", err
	}
	out, err := s.render(ctx, page, pdf.Options{})
	return out, "statement-" + id.String() + ".pdf", err
}

// PayeeAmountPDF は提出の立替者ごとの金額の PDF（A4 縦）
func (s *Service) PayeeAmountPDF(ctx context.Context, a Actor, fy, id uuid.UUID) ([]byte, string, error) {
	doc, err := s.Submission(ctx, a, fy, id)
	if err != nil {
		return nil, "", err
	}
	page, err := renderPayeeAmounts(doc)
	if err != nil {
		return nil, "", err
	}
	out, err := s.render(ctx, page, pdf.Options{})
	return out, "payee-amounts-" + id.String() + ".pdf", err
}

func (s *Service) render(ctx context.Context, html []byte, opt pdf.Options) ([]byte, error) {
	if s.PDF == nil {
		return nil, ErrPDFUnavailable
	}
	out, err := s.PDF.HTMLToPDF(ctx, html, opt)
	if errors.Is(err, pdf.ErrUnavailable) {
		return nil, ErrPDFUnavailable
	}
	return out, err
}

// ErrPDFUnavailable は PDF の変換サービスが設定されていないとき
var ErrPDFUnavailable = pdf.ErrUnavailable

var statementTmpl = template.Must(template.New("statement").Funcs(template.FuncMap{
	"yen": yenStr,
	"qty": func(s string) string { return s },
	"unit": func(p *int64) string {
		if p == nil {
			return ""
		}
		return yenStr(*p)
	},
}).Parse(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<style>
body{font-family:"Noto Sans JP",sans-serif;font-size:10pt;color:#111}
h1{font-size:14pt;margin:0 0 4px}
table{width:100%;border-collapse:collapse;margin-top:6px}
th,td{border-bottom:1px solid #999;padding:3px 4px;text-align:left;vertical-align:top}
th.n,td.n{text-align:right;white-space:nowrap}
.rc{margin-top:10px;font-weight:bold}
.total{margin-top:14px;text-align:right;font-size:12pt;font-weight:bold}
</style></head><body>
<h1>明細書{{if .Row.Title}}　{{.Row.Title}}{{end}}</h1>
<div>提出日 {{.Row.CreatedOn}}　領収書 {{len .Receipts}} 枚</div>
{{range .Receipts}}
<div class="rc">領収書番号 {{if .ReceiptNo}}{{.ReceiptNo}}{{else}}—{{end}}　購入先 {{.Payee}}　購入日 {{if .PurchasedOn}}{{.PurchasedOn}}{{else}}—{{end}}</div>
<table><thead><tr><th>品名</th><th class="n">数量</th><th class="n">単価</th><th class="n">金額</th></tr></thead><tbody>
{{range .Lines}}<tr><td>{{.Name}}</td><td class="n">{{.Quantity}}</td><td class="n">{{unit .UnitPrice}}</td><td class="n">{{yen .Amount}}</td></tr>
{{end}}</tbody>
<tfoot><tr><td colspan="3" class="n">小計</td><td class="n">{{yen .Amount}}</td></tr></tfoot></table>
{{end}}
<div class="total">合計 {{yen .Row.AmountYen}} 円</div>
</body></html>`))

var payeeTmpl = template.Must(template.New("payee").Funcs(template.FuncMap{"yen": yenStr}).Parse(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<style>
body{font-family:"Noto Sans JP",sans-serif;font-size:11pt;color:#111}
h1{font-size:14pt}
table{width:100%;border-collapse:collapse}
th,td{border-bottom:1px solid #999;padding:6px;text-align:left}
th.n,td.n{text-align:right}
.total{margin-top:14px;text-align:right;font-weight:bold}
</style></head><body>
<h1>立替者ごとの金額{{if .Row.Title}}　{{.Row.Title}}{{end}}</h1>
<table><thead><tr><th>立替えた人</th><th class="n">件数</th><th class="n">金額</th></tr></thead><tbody>
{{range .Totals}}<tr><td>{{.PayerName}}</td><td class="n">{{.Count}}</td><td class="n">{{yen .AmountYen}}</td></tr>
{{end}}</tbody></table>
<div class="total">合計 {{yen .Row.AmountYen}} 円</div>
</body></html>`))

// yenStr は 1234 を "1,234" にする（負の数も正しく）
func yenStr(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if neg {
		out = "-" + out
	}
	return out
}

func renderStatement(doc SubmissionDoc) ([]byte, error) {
	var buf bytes.Buffer
	if err := statementTmpl.Execute(&buf, doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderPayeeAmounts(doc SubmissionDoc) ([]byte, error) {
	var buf bytes.Buffer
	data := struct {
		Row    SubmissionRow
		Totals []PayeeTotal
	}{doc.Row, doc.PayeeTotals()}
	if err := payeeTmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ReceiptFileReader は領収書の PDF の中身を読む（ファイルの保管は app 層）
type ReceiptFileReader func(ctx context.Context, fileID uuid.UUID) ([]byte, error)

// NumberedReceiptsPDF は提出の領収書を番号順に一つの PDF にまとめる。
// 紙の原本の領収書は、その後ろに「原本を貼る」紙を1枚入れる。番号のないもの（未確定）は最後。
func (s *Service) NumberedReceiptsPDF(ctx context.Context, a Actor, fy, id uuid.UUID, read ReceiptFileReader) ([]byte, string, error) {
	doc, err := s.Submission(ctx, a, fy, id)
	if err != nil {
		return nil, "", err
	}
	recs := append([]Receipt(nil), doc.Receipts...)
	sort.SliceStable(recs, func(i, j int) bool {
		ni, nj := recs[i].ReceiptNo, recs[j].ReceiptNo
		if (ni == 0) != (nj == 0) {
			return nj == 0
		}
		return ni < nj
	})
	if s.PDF == nil {
		return nil, "", ErrPDFUnavailable
	}
	var files []pdf.File
	for _, r := range recs {
		if r.FileID == uuid.Nil {
			return nil, "", ErrNotEligible
		}
		data, err := read(ctx, r.FileID)
		if err != nil {
			return nil, "", err
		}
		files = append(files, pdf.File{Name: fmt.Sprintf("receipt-%d.pdf", r.ReceiptNo), Data: data})
		if r.OriginalKind == OriginalPaper {
			sheet, err := renderPasteSheet(r)
			if err != nil {
				return nil, "", err
			}
			page, err := s.render(ctx, sheet, pdf.Options{})
			if err != nil {
				return nil, "", err
			}
			files = append(files, pdf.File{Name: fmt.Sprintf("paste-%d.pdf", r.ReceiptNo), Data: page})
		}
	}
	out, err := s.PDF.Merge(ctx, files)
	if errors.Is(err, pdf.ErrUnavailable) {
		return nil, "", ErrPDFUnavailable
	}
	return out, "receipts-" + id.String() + ".pdf", err
}

var pasteTmpl = template.Must(template.New("paste").Funcs(template.FuncMap{"yen": yenStr}).Parse(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<style>
body{font-family:"Noto Sans JP",sans-serif;font-size:11pt;color:#111}
.box{border:1px dashed #999;height:150mm;margin-top:10mm;padding:6mm}
</style></head><body>
<div>領収書番号 {{.ReceiptNo}}　購入先 {{.Payee}}　金額 {{yen .Amount}} 円</div>
<div class="box">紙の原本を、ここに貼ってください</div>
</body></html>`))

func renderPasteSheet(r Receipt) ([]byte, error) {
	var buf bytes.Buffer
	if err := pasteTmpl.Execute(&buf, r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ErrSlipCopyNotForSource は、支出伝票を使わない財源の提出に伝票を出そうとしたとき（後援会援助金だけ使う）。
var ErrSlipCopyNotForSource = errors.New("slip copy is only for sponsor aid submissions")

// slipCopyFor は、財源ごとに支出伝票を出すかどうか。支出伝票は後援会費（後援会援助金）を使うときだけ使う。
// 財源による出し分けはここ1か所にまとめる（web の表示も、この結果を Submission の財源で決める）。
func slipCopyFor(src domain.Source) bool {
	return src == domain.SourceSponsorAid
}

// SlipCopyAllowed は、この提出に支出伝票を出すか（API の応答と web の表示が同じ判定を使う）。
func SlipCopyAllowed(doc SubmissionDoc) bool {
	return slipCopyFor(submissionSource(doc))
}

// submissionSource は提出の財源（領収書の財源。1回の提出は1つの財源）。
func submissionSource(doc SubmissionDoc) domain.Source {
	if len(doc.Receipts) == 0 {
		return ""
	}
	return doc.Receipts[0].Source
}

// SlipCopyPDF は支出伝票の書き写し用。伝票には「明細参照」と書き、立て替えた人ごとに、明細書の題・件数・金額だけを出す。
// 欄の順は領収書番号・日付・購入先・金額。伝票の実物の欄の順は資料で確かめられていないため、PR に書く。
func (s *Service) SlipCopyPDF(ctx context.Context, a Actor, fy, id uuid.UUID) ([]byte, string, error) {
	doc, err := s.Submission(ctx, a, fy, id)
	if err != nil {
		return nil, "", err
	}
	if !SlipCopyAllowed(doc) {
		return nil, "", ErrSlipCopyNotForSource
	}
	html, err := renderSlipCopy(doc)
	if err != nil {
		return nil, "", err
	}
	out, err := s.render(ctx, html, pdf.Options{})
	return out, "slip-copy-" + id.String() + ".pdf", err
}

var slipTmpl = template.Must(template.New("slip").Funcs(template.FuncMap{"yen": yenStr}).Parse(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<style>
body{font-family:"Noto Sans JP",sans-serif;font-size:10pt;color:#111}
h1{font-size:13pt}
table{width:100%;border-collapse:collapse}
th,td{border-bottom:1px solid #999;padding:4px;text-align:left}
th.n,td.n{text-align:right}
.note{margin-top:10px;font-size:9pt;color:#444}
</style></head><body>
<h1>支出伝票の書き写し用{{if .Row.Title}}　{{.Row.Title}}{{end}}</h1>
<table><thead><tr><th>立て替えた人</th><th class="n">件数</th><th class="n">金額</th><th>伝票の内容</th><th>明細書</th></tr></thead><tbody>
{{range .Groups}}<tr><td>{{.PayerName}}</td><td class="n">{{.Count}}</td><td class="n">{{yen .Amount}} 円</td><td>明細参照</td><td>{{$.Title}}</td></tr>
{{end}}</tbody></table>
<div class="note">合計 {{yen .Row.AmountYen}} 円。伝票には「明細参照」と書き、明細書（領収書の一覧）を付けます。</div>
</body></html>`))

type slipGroup struct {
	PayerName string
	Count     int
	Amount    int64
}

type slipData struct {
	Row    SubmissionRow
	Title  string
	Groups []slipGroup
}

// renderSlipCopy は、伝票に書く値だけを立て替えた人ごとに出す。領収書は1件ずつ並べない（明細書に載せる）。
func renderSlipCopy(doc SubmissionDoc) ([]byte, error) {
	byName := map[string]*slipGroup{}
	var order []string
	for _, r := range doc.Receipts {
		g := byName[r.PayerName]
		if g == nil {
			g = &slipGroup{PayerName: r.PayerName}
			byName[r.PayerName] = g
			order = append(order, r.PayerName)
		}
		g.Count++
		g.Amount += r.Amount
	}
	sort.Strings(order)
	data := slipData{Row: doc.Row, Title: doc.Row.Title}
	if data.Title == "" {
		data.Title = "（明細書）"
	}
	for _, n := range order {
		data.Groups = append(data.Groups, *byName[n])
	}
	var buf bytes.Buffer
	if err := slipTmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
