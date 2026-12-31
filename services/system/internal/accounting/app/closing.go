package app

import (
	"bytes"
	"context"
	"html/template"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/fumikun/hr/libs/go/platform/pdf"
	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// ClosingLine は部署（または未配当）の予算・実績・差。
type ClosingLine struct {
	DeptID, Name         string
	Budget, Actual, Diff int64
}

// ClosingSource は財源の予算・実績・差と、その中の部署ごとの行。
type ClosingSource struct {
	Source               domain.Source
	Label                string
	Budget, Actual, Diff int64
	Depts                []ClosingLine
}

// ClosingWarnings は、まだ終わっていない会計の数（決算の画面の注意）。
type ClosingWarnings struct {
	Pending         int // 確認待ち（提出された領収書）
	Returned        int // 差し戻し
	UnsettledPayers int // 精算前: 確定した立替のうち、記録ずみの提出に入っていない人の数
}

// ClosingView は決算の表示。
type ClosingView struct {
	Warnings       ClosingWarnings
	Sources        []ClosingSource
	ConfirmedCount int
	Confirmed      []Receipt // 確定した領収書（番号順）
}

// Closing は決算（財源と部署ごとの予算・実績・差、確定した領収書の一覧）。会計の担当・管理者だけ。
// 予算: 部署は配当と融通の純額、未配当は財源の額から配当を引いた残り。実績: 確定した支出。
func (s *Service) Closing(ctx context.Context, a Actor, fy uuid.UUID) (ClosingView, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return ClosingView{}, err
	}
	l, err := s.Store.Ledger(ctx, fy)
	if err != nil {
		return ClosingView{}, err
	}
	names, err := s.Store.DepartmentNames(ctx)
	if err != nil {
		return ClosingView{}, err
	}
	srcs, err := s.SourceList(ctx, fy)
	if err != nil {
		return ClosingView{}, err
	}
	rs, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return ClosingView{}, err
	}
	srows, err := s.Store.SubmissionRows(ctx, fy)
	if err != nil {
		return ClosingView{}, err
	}
	inRecorded := map[uuid.UUID]bool{}
	for _, r := range srows {
		if !r.Recorded {
			continue
		}
		ids, err := s.Store.SubmissionReceiptIDs(ctx, fy, r.ID)
		if err != nil {
			return ClosingView{}, err
		}
		for _, id := range ids {
			inRecorded[id] = true
		}
	}

	var v ClosingView
	payers := map[uuid.UUID]bool{}
	for _, r := range rs {
		switch r.Status {
		case "submitted":
			v.Warnings.Pending++
		case "returned":
			v.Warnings.Returned++
		case "confirmed":
			v.Confirmed = append(v.Confirmed, r)
			if r.PaymentKind == "advance" && !inRecorded[r.ID] {
				payers[r.PayerID] = true
			}
		}
	}
	v.Warnings.UnsettledPayers = len(payers)
	v.ConfirmedCount = len(v.Confirmed)
	sort.SliceStable(v.Confirmed, func(i, j int) bool { return v.Confirmed[i].ReceiptNo < v.Confirmed[j].ReceiptNo })

	// 部署は名前順。展示のように配当がない部署も 0 で出す
	deptIDs := make([]string, 0, len(names))
	for id := range names {
		deptIDs = append(deptIDs, id)
	}
	sort.Slice(deptIDs, func(i, j int) bool { return names[deptIDs[i]] < names[deptIDs[j]] })

	for _, cs := range srcs {
		total := l.Total[cs.Source]
		src := ClosingSource{Source: cs.Source, Label: cs.Name, Budget: total}
		var allocated int64
		for _, id := range deptIDs {
			alloc := l.Allocated(cs.Source, id)
			allocated += alloc
			b := alloc + l.Transferred(cs.Source, id)
			act := l.Spent(cs.Source, id)
			src.Depts = append(src.Depts, ClosingLine{DeptID: id, Name: names[id], Budget: b, Actual: act, Diff: b - act})
		}
		unB := total - allocated
		unAct := l.Spent(cs.Source, domain.UnallocatedDept)
		src.Depts = append(src.Depts, ClosingLine{DeptID: "", Name: "未配当", Budget: unB, Actual: unAct, Diff: unB - unAct})
		for _, sp := range l.Spends {
			if sp.Source == cs.Source && sp.Confirmed {
				src.Actual += sp.Amount
			}
		}
		src.Diff = src.Budget - src.Actual
		v.Sources = append(v.Sources, src)
	}
	return v, nil
}

// ClosingSpendsXLSX は確定した領収書の一覧（番号・日付・購入先・品名・金額）の Excel。
func (s *Service) ClosingSpendsXLSX(ctx context.Context, a Actor, fy uuid.UUID) ([]byte, string, error) {
	v, err := s.Closing(ctx, a, fy)
	if err != nil {
		return nil, "", err
	}
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "支出の一覧"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, "", err
	}
	header := []any{"番号", "日付", "購入先", "品名", "金額"}
	if err := f.SetSheetRow(sheet, "A1", &header); err != nil {
		return nil, "", err
	}
	var total int64
	for i, r := range v.Confirmed {
		var names []string
		for _, ln := range r.Lines {
			if ln.Name != "" {
				names = append(names, ln.Name)
			}
		}
		row := []any{r.ReceiptNo, r.PurchasedOn, r.Payee, strings.Join(names, "、"), r.Amount}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := f.SetSheetRow(sheet, cell, &row); err != nil {
			return nil, "", err
		}
		total += r.Amount
	}
	last := len(v.Confirmed) + 2
	sum := []any{"合計", "", "", "", total}
	cell, _ := excelize.CoordinatesToCellName(1, last)
	if err := f.SetSheetRow(sheet, cell, &sum); err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "closing-spends.xlsx", nil
}

var closingTmpl = template.Must(template.New("closing").Funcs(template.FuncMap{"yen": yenStr}).Parse(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<style>
body{font-family:"Noto Sans JP",sans-serif;font-size:10pt;color:#111}
h1{font-size:13pt}h2{font-size:11pt;margin:12px 0 4px;border-bottom:1px solid #111}
table{width:100%;border-collapse:collapse}th,td{border-bottom:1px solid #999;padding:3px 4px;text-align:left}
th.n,td.n{text-align:right}tr.t td{font-weight:bold}
</style></head><body>
<h1>決算</h1>
{{range .Sources}}
<h2>{{.Label}}</h2>
<table><thead><tr><th>部署</th><th class="n">予算</th><th class="n">実績</th><th class="n">差</th></tr></thead><tbody>
{{range .Depts}}<tr><td>{{.Name}}</td><td class="n">{{yen .Budget}}</td><td class="n">{{yen .Actual}}</td><td class="n">{{yen .Diff}}</td></tr>
{{end}}<tr class="t"><td>{{.Label}}の合計</td><td class="n">{{yen .Budget}}</td><td class="n">{{yen .Actual}}</td><td class="n">{{yen .Diff}}</td></tr>
</tbody></table>
{{end}}
</body></html>`))

// ClosingPDF は決算の要約（財源と部署ごとの予算・実績・差）の PDF
func (s *Service) ClosingPDF(ctx context.Context, a Actor, fy uuid.UUID) ([]byte, string, error) {
	v, err := s.Closing(ctx, a, fy)
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	if err := closingTmpl.Execute(&buf, v); err != nil {
		return nil, "", err
	}
	out, err := s.render(ctx, buf.Bytes(), pdf.Options{})
	return out, "closing.pdf", err
}
