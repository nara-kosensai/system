package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// surveyJST は表示の時刻（回答日時の CSV）。
var surveyJST = time.FixedZone("JST", 9*60*60)

// surveyColumn は回答の CSV の一つの列（様式の項目）。
type surveyColumn struct {
	Key     string
	Title   string
	FileRef bool
}

// surveyColumns は様式の定義の項目を、定義の順に列にする。審査者だけが書く項目（x-editableBy: reviewer）は、回答の本文にないので外す（11-FR-34）。
func surveyColumns(schema json.RawMessage) ([]surveyColumn, error) {
	if len(schema) == 0 {
		return nil, nil
	}
	var root struct {
		Properties json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schema, &root); err != nil {
		return nil, err
	}
	if len(root.Properties) == 0 {
		return nil, nil
	}
	keys, err := keysInOrder(root.Properties)
	if err != nil {
		return nil, err
	}
	var props map[string]struct {
		Title  string `json:"title"`
		Format string `json:"format"`
		Items  *struct {
			Format string `json:"format"`
		} `json:"items"`
		XEditableBy string `json:"x-editableBy"`
	}
	if err := json.Unmarshal(root.Properties, &props); err != nil {
		return nil, err
	}
	var out []surveyColumn
	for _, k := range keys {
		p := props[k]
		if p.XEditableBy == "reviewer" {
			continue
		}
		title := p.Title
		if title == "" {
			title = k
		}
		fileRef := p.Format == "file-ref" || (p.Items != nil && p.Items.Format == "file-ref")
		out = append(out, surveyColumn{Key: k, Title: title, FileRef: fileRef})
	}
	return out, nil
}

// surveyValueText は回答の値を CSV の文字にする。添付は件数ではなく「添付あり」にする（ファイルの ID は出さない）。
func surveyValueText(v any, fileRef bool) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if fileRef {
			if x == "" {
				return ""
			}
			return "添付あり"
		}
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "はい"
		}
		return "いいえ"
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if t := surveyValueText(e, fileRef); t != "" {
				parts = append(parts, t)
			}
		}
		if fileRef && len(parts) > 1 {
			return "添付あり"
		}
		return strings.Join(parts, "、")
	default:
		raw, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(raw)
	}
}

// SurveyTable はアンケートの回答の表（見出しと行）を返す（11-FR-76・77）。CSV と XLSX で同じ中身を出す。
// 列は 状態・回答日時 と様式の項目で、先頭に 団体・企画・種類・回答者 を必ず出す。
// 絞り込みは集計と同じ。未回答の行は項目が空になる。値は素のまま（CSV の数式対策は呼ぶ側）。
func (s *Service) SurveyTable(ctx context.Context, requirementID uuid.UUID, f ResponseFilter) ([][]string, error) {
	rules, err := s.Store.Rules(ctx, requirementID)
	if err != nil {
		return nil, err
	}
	cols, err := surveyColumns(rules.Schema)
	if err != nil {
		return nil, err
	}
	rows, err := s.Store.Responses(ctx, requirementID, f)
	if err != nil {
		return nil, err
	}
	header := []string{"団体", "企画・店名", "種類", "回答者", "状態", "回答日時"}
	for _, c := range cols {
		header = append(header, c.Title)
	}
	table := [][]string{header}
	for _, r := range rows {
		at := ""
		if r.SubmittedAt != nil {
			at = r.SubmittedAt.In(surveyJST).Format("2006-01-02 15:04")
		}
		line := []string{r.OrganizationName, r.ParticipationName, kindLabel(r.ParticipationKind), r.RespondentName, cellLabels[r.Status], at}
		var data map[string]any
		if r.Data != nil {
			if err := json.Unmarshal(r.Data, &data); err != nil {
				return nil, err
			}
		}
		for _, c := range cols {
			line = append(line, surveyValueText(data[c.Key], c.FileRef))
		}
		table = append(table, line)
	}
	return table, nil
}

// SurveyResponsesCSV はアンケートの回答を一人ずつ CSV にする（11-FR-76・77）。UTF-8 の BOM つき。
// 表は SurveyTable と同じ。値の先頭の = + - @ は csvSafe で守る。
func (s *Service) SurveyResponsesCSV(ctx context.Context, requirementID uuid.UUID, f ResponseFilter) ([]byte, error) {
	table, err := s.SurveyTable(ctx, requirementID, f)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	for _, line := range table {
		out := make([]string, len(line))
		for i, v := range line {
			out[i] = csvSafe(v)
		}
		if err := w.Write(out); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}
