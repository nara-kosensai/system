package app

import (
	"context"
	"fmt"

	"github.com/fumikun/hr/libs/go/platform/pdf"
)

// buildExhibitorListPDF は出展者リストの PDF を作る（13-FR-20）。PDF の変換がなければ失敗にする（フォールバックしない）。
func (s *Service) buildExhibitorListPDF(ctx context.Context, p ExportParams) (string, string, []byte, error) {
	if s.PDF == nil {
		return "", "", nil, ErrPDFNotConfigured
	}
	n, err := s.Exports.FiscalYearNumber(ctx, p.FiscalYearID)
	if err != nil {
		return "", "", nil, err
	}
	rows, err := s.Exports.ExhibitorRows(ctx, p.FiscalYearID, p.ParticipationKind)
	if err != nil {
		return "", "", nil, err
	}
	html, err := exhibitorListHTML(n, rows, s.Now())
	if err != nil {
		return "", "", nil, err
	}
	data, err := s.PDF.HTMLToPDF(ctx, html, pdf.Options{Landscape: true})
	if err != nil {
		return "", "", nil, err
	}
	return fmt.Sprintf("%d年度_出展者リスト.pdf", n), "application/pdf", data, nil
}

// buildNameTags は名札の PDF を作る（13-FR-21）。ready の参加の、五つの役割の所属だけ。
func (s *Service) buildNameTags(ctx context.Context, p ExportParams) (string, string, []byte, error) {
	if s.PDF == nil {
		return "", "", nil, ErrPDFNotConfigured
	}
	n, err := s.Exports.FiscalYearNumber(ctx, p.FiscalYearID)
	if err != nil {
		return "", "", nil, err
	}
	rows, err := s.Exports.NameTagRows(ctx, p.FiscalYearID, p.ParticipationKind)
	if err != nil {
		return "", "", nil, err
	}
	html, err := nameTagsHTML(rows)
	if err != nil {
		return "", "", nil, err
	}
	data, err := s.PDF.HTMLToPDF(ctx, html, pdf.Options{})
	if err != nil {
		return "", "", nil, err
	}
	return fmt.Sprintf("%d年度_名札.pdf", n), "application/pdf", data, nil
}

// buildShopSigns は店札の PDF を作る（13-FR-21）。種類の指定がなければ模擬店だけ。
func (s *Service) buildShopSigns(ctx context.Context, p ExportParams) (string, string, []byte, error) {
	if s.PDF == nil {
		return "", "", nil, ErrPDFNotConfigured
	}
	n, err := s.Exports.FiscalYearNumber(ctx, p.FiscalYearID)
	if err != nil {
		return "", "", nil, err
	}
	kind := "shop"
	if p.ParticipationKind != "" {
		kind = p.ParticipationKind
	}
	rows, err := s.Exports.ExhibitorRows(ctx, p.FiscalYearID, kind)
	if err != nil {
		return "", "", nil, err
	}
	html, err := shopSignsHTML(rows)
	if err != nil {
		return "", "", nil, err
	}
	data, err := s.PDF.HTMLToPDF(ctx, html, pdf.Options{})
	if err != nil {
		return "", "", nil, err
	}
	return fmt.Sprintf("%d年度_店札.pdf", n), "application/pdf", data, nil
}
