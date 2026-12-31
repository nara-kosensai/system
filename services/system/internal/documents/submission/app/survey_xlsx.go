package app

import (
	"bytes"
	"context"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// surveySheet は回答の XLSX のシート名（11-FR-76）。
const surveySheet = "回答"

// SurveyResponsesXLSX はアンケートの回答を XLSX にする（11-FR-76・77）。表は SurveyTable と同じ。
// セルは文字列のまま入れる（数式として解釈されないので、CSV の先頭の記号の対策はいらない）。
func (s *Service) SurveyResponsesXLSX(ctx context.Context, requirementID uuid.UUID, f ResponseFilter) ([]byte, error) {
	table, err := s.SurveyTable(ctx, requirementID, f)
	if err != nil {
		return nil, err
	}
	book := excelize.NewFile()
	defer func() { _ = book.Close() }()
	if err := book.SetSheetName("Sheet1", surveySheet); err != nil {
		return nil, err
	}
	for r, line := range table {
		for c, v := range line {
			cell, err := excelize.CoordinatesToCellName(c+1, r+1)
			if err != nil {
				return nil, err
			}
			if err := book.SetCellStr(surveySheet, cell, v); err != nil {
				return nil, err
			}
		}
	}
	if len(table) > 0 {
		// 見出しは太字にして、列幅を揃える（読みやすさのため。内容は変えない）
		style, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
		if err != nil {
			return nil, err
		}
		last, err := excelize.CoordinatesToCellName(len(table[0]), 1)
		if err != nil {
			return nil, err
		}
		if err := book.SetCellStyle(surveySheet, "A1", last, style); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	if err := book.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
