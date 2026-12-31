package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strings"
)

// kindLabels は参加の種類の表示（出展者リスト）。
var kindLabels = map[string]string{"exhibit": "展示", "shop": "模擬店", "stage": "企画"}

// exhibitorHeader は出展者リストの見出し（13-FR-20）。
var exhibitorHeader = []string{"団体名", "企画名", "種類", "場所", "代表者", "担当教員", "顧客コード"}

// buildExhibitorList は出展者リストの CSV を作る（13-FR-20）。出展可の参加だけ。UTF-8 の BOM つき。
func (s *Service) buildExhibitorList(ctx context.Context, p ExportParams) (string, string, []byte, error) {
	n, err := s.Exports.FiscalYearNumber(ctx, p.FiscalYearID)
	if err != nil {
		return "", "", nil, err
	}
	rows, err := s.Exports.ExhibitorRows(ctx, p.FiscalYearID, p.ParticipationKind)
	if err != nil {
		return "", "", nil, err
	}
	data, err := exhibitorCSV(rows)
	if err != nil {
		return "", "", nil, err
	}
	return fmt.Sprintf("%d年度_出展者リスト.csv", n), "text/csv; charset=utf-8", data, nil
}

// exhibitorCSV は出展者の行を CSV にする。値の先頭の = + - @ は csvSafe で守る。
func exhibitorCSV(rows []ExhibitorRow) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	if err := w.Write(exhibitorHeader); err != nil {
		return nil, err
	}
	for _, r := range rows {
		line := []string{
			csvSafe(r.OrganizationName),
			csvSafe(r.Name),
			csvSafe(kindLabel(r.Kind)),
			csvSafe(r.Location),
			csvSafe(strings.Join(r.Representatives, "、")),
			csvSafe(strings.Join(r.Teachers, "、")),
			csvSafe(r.CustomerCode),
		}
		if err := w.Write(line); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// kindLabel は参加の種類の表示。知らない値はそのまま出す。
func kindLabel(kind string) string {
	if l, ok := kindLabels[kind]; ok {
		return l
	}
	return kind
}
