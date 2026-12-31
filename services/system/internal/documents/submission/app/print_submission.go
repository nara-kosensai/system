package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/pdf"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/printlayout"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// ErrNotPrintable は PDF にする回答がないとき（まだ提出していない、または様式に入力の項目がない）。
var ErrNotPrintable = errors.New("submission: there is no submitted answer to print")

// printable は様式に、PDF にできる入力の項目があるかを返す。
func printable(rules Rules) bool {
	props, _ := members(nodeOf(rules.Schema).Properties)
	return len(props) > 0
}

// PrintSubmission は提出の最新の版を PDF にし、ファイル名と中身を返す（13-FR-28）。
// 読める人だけ（読めなければ domain.ErrNotFound）。直しかけの下書きは出さない。
func (s *Service) PrintSubmission(ctx context.Context, v Viewer, id uuid.UUID, load LoadAttachment) (string, []byte, error) {
	sub, err := s.ReadableSubmission(ctx, v, id)
	if err != nil {
		return "", nil, err
	}
	if s.PDF == nil {
		return "", nil, ErrPDFNotConfigured
	}
	var rules Rules
	var part ParticipationInfo
	var rev Revision
	var number int
	// 閲覧の認可は上で済んでいる。ここから読むのは、この提出の様式・団体名・版だけ
	err = tx.Bypass(ctx, func(ctx context.Context) error {
		var err error
		if rules, err = s.Store.Rules(ctx, sub.RequirementID); err != nil {
			return err
		}
		if !rules.Published {
			return domain.ErrNotFound
		}
		revs, err := s.Store.Revisions(ctx, sub.ID)
		if err != nil {
			return err
		}
		if len(revs) == 0 {
			return ErrNotPrintable
		}
		rev = revs[len(revs)-1]
		// 公開後に様式が変わっていても、提出したときの様式で出す（11-FR-82）
		if rules, err = s.rulesAsOf(ctx, rules, rev.FormVersionID); err != nil {
			return err
		}
		if !printable(rules) {
			return ErrNotPrintable
		}
		if part, err = s.Store.ParticipationInfo(ctx, sub.ParticipationID); err != nil {
			return err
		}
		number, err = s.Exports.FiscalYearNumber(ctx, rules.FiscalYearID)
		return err
	})
	if err != nil {
		return "", nil, err
	}
	html, err := s.submissionHTML(ctx, rules, ExportRevision{SubmissionID: sub.ID, RevisionNumber: rev.Number, Data: rev.Data}, PrintMeta{
		FiscalYear:    fmt.Sprintf("%d年度", number),
		Requirement:   rules.Name,
		Organization:  part.OrganizationName,
		Participation: part.Name,
		Revision:      rev.Number,
		SubmittedAt:   rev.SubmittedAt,
	}, load)
	if err != nil {
		return "", nil, err
	}
	out, err := s.PDF.HTMLToPDF(ctx, html, pdf.Options{})
	if err != nil {
		return "", nil, err
	}
	name := fmt.Sprintf("%d年度_%s_%s_第%d版.pdf", number, rules.Name, part.OrganizationName, rev.Number)
	return safeFileName(name), out, nil
}

// submissionHTML は提出の一つの版を印刷用の HTML にする。様式に版面（ui:print）があればその形、なければ項目の一覧。
// 審査者だけが書く項目は、判断とともに残ったもの（11-FR-34）を入れる。書きかけは入れない。
func (s *Service) submissionHTML(ctx context.Context, rules Rules, r ExportRevision, meta PrintMeta, load LoadAttachment) ([]byte, error) {
	layout, err := printlayout.FromUISchema(rules.UISchema)
	if err != nil {
		// 保存のときに検査しているので起きないはず。起きても回答は出す
		s.logger().WarnContext(ctx, "print: the print layout is invalid; using the plain list", "err", err)
		layout = nil
	}
	reviewerKeys, err := ReviewerOnlyKeys(rules.Schema)
	if err != nil {
		return nil, err
	}
	data, hist := r.Data, PrintHistory{}
	if layout != nil || len(reviewerKeys) > 0 {
		var records []ReviewRecord
		err := tx.Bypass(ctx, func(ctx context.Context) (err error) {
			hist, records, err = s.printHistory(ctx, rules.RequirementID, r.SubmissionID)
			return err
		})
		if err != nil {
			return nil, err
		}
		if data, err = withReviewerData(r.Data, r.RevisionNumber, reviewerKeys, records); err != nil {
			return nil, err
		}
	}
	if layout == nil {
		return RenderSubmissionHTML(meta.Requirement, rules.Schema, rules.UISchema, data, meta)
	}
	return RenderLayoutHTML(ctx, layout, rules.Schema, rules.UISchema, data, meta, hist, load)
}

// printHistory は提出の版と判断の履歴を読む。
func (s *Service) printHistory(ctx context.Context, requirementID, submissionID uuid.UUID) (PrintHistory, []ReviewRecord, error) {
	var h PrintHistory
	sub, err := s.Store.Get(ctx, submissionID)
	if err != nil {
		return h, nil, err
	}
	stages, err := s.Store.Stages(ctx, requirementID)
	if err != nil {
		return h, nil, err
	}
	revs, err := s.Store.Revisions(ctx, submissionID)
	if err != nil {
		return h, nil, err
	}
	records, err := s.Store.ReviewRecords(ctx, submissionID)
	if err != nil {
		return h, nil, err
	}
	for _, r := range revs {
		h.Revisions = append(h.Revisions, PrintRevision{Number: r.Number, SubmittedAt: r.SubmittedAt})
	}
	for _, r := range slices.Backward(records) { // 古い順にする
		st, _ := StageOf(stages, r.StagePosition)
		h.Reviews = append(h.Reviews, PrintReview{RevisionNumber: r.RevisionNumber, Role: st.Role, RoleName: st.RoleName, Decision: r.Decision, Reason: r.Reason})
	}
	// 段のないフォームは提出で回答済みになるだけなので、許可とは出さない
	if sub.Status == domain.StatusApproved && len(stages) > 0 {
		h.ApprovedAt = sub.DecidedAt
	}
	return h, records, nil
}

// withReviewerData は版の中身に、その版への判断とともに残った審査者の項目を重ねる（記録は新しい順。新しい判断が勝つ）。
func withReviewerData(data json.RawMessage, revision int, keys []string, records []ReviewRecord) (json.RawMessage, error) {
	if len(keys) == 0 {
		return data, nil
	}
	m := map[string]json.RawMessage{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &m); err != nil || m == nil {
			return nil, ErrDraftInvalid
		}
	}
	for _, r := range slices.Backward(records) {
		if r.RevisionNumber != revision {
			continue
		}
		var add map[string]json.RawMessage
		if len(r.ReviewerData) == 0 || json.Unmarshal(r.ReviewerData, &add) != nil {
			continue
		}
		for _, k := range keys {
			if val, ok := add[k]; ok {
				m[k] = val
			}
		}
	}
	return json.Marshal(m)
}
