// Package app は本人のデータの閲覧（SPEC-19 19-FR-64）。本人が書いた・本人が対象の記録だけを返す。
package app

import (
	"context"
	"encoding/json"
	"time"
)

// Store は本人のデータを集める口。PostgreSQL 実装は adapter/out/pg にある。
type Store interface {
	// Person は本人の基本情報を返す（メールと表示名を含む）。
	Person(ctx context.Context, personID string) (Person, error)
	// Terms は本人の年度ごとの情報（学年・組・所属）を返す。
	Terms(ctx context.Context, personID string) ([]Term, error)
	// Memberships は本人の参加・団体・役割を返す。
	Memberships(ctx context.Context, personID string) ([]Membership, error)
	// Submissions は本人が回答者の提出、または本人が改訂を出した提出を返す。改訂は本人が出したものだけ。
	Submissions(ctx context.Context, personID string) ([]Submission, error)
	// Inquiries は本人が書いたお問い合わせ（本人の書き込みだけ。委員会の返信は入らない）を返す（23-FR-10）。
	Inquiries(ctx context.Context, personID string) ([]Inquiry, error)
}

// Person は本人の基本情報。
type Person struct {
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Affiliation string `json:"affiliation"`
	Status      string `json:"status"`
}

// Term は年度ごとの情報。
type Term struct {
	FiscalYear string  `json:"fiscalYear"`
	Grade      *int    `json:"grade"`
	ClassName  *string `json:"className"`
	Department *string `json:"department"`
}

// Membership は参加の所属。
type Membership struct {
	Participation string `json:"participation"`
	Organization  string `json:"organization"`
	Role          string `json:"role"`
}

// Submission は本人に関わる提出。
type Submission struct {
	Requirement string     `json:"requirement"`
	Status      string     `json:"status"`
	SubmittedAt *time.Time `json:"submittedAt"`
	Revisions   []Revision `json:"revisions"`
}

// Revision は本人が出した改訂。中身（data）と、添付の名前と大きさだけを返す。
type Revision struct {
	Number      int             `json:"number"`
	SubmittedAt time.Time       `json:"submittedAt"`
	Data        json.RawMessage `json:"data"`
	Files       []FileInfo      `json:"files"`
}

// FileInfo は添付の名前と大きさ。中身は入れない。
type FileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Export は本人のデータ一式。
type Export struct {
	ExportedAt  time.Time    `json:"exportedAt"`
	Person      Person       `json:"person"`
	Terms       []Term       `json:"terms"`
	Memberships []Membership `json:"memberships"`
	Submissions []Submission `json:"submissions"`
	Inquiries   []Inquiry    `json:"inquiries"`
}

// Service は本人のデータを集めて返す。
type Service struct {
	Store Store
	Now   func() time.Time
}

// Export は personID の本人のデータを返す。他の人の記録は入らない。
func (s *Service) Export(ctx context.Context, personID string) (Export, error) {
	var out Export
	var err error
	out.ExportedAt = s.Now()
	if out.Person, err = s.Store.Person(ctx, personID); err != nil {
		return Export{}, err
	}
	if out.Terms, err = s.Store.Terms(ctx, personID); err != nil {
		return Export{}, err
	}
	if out.Memberships, err = s.Store.Memberships(ctx, personID); err != nil {
		return Export{}, err
	}
	if out.Submissions, err = s.Store.Submissions(ctx, personID); err != nil {
		return Export{}, err
	}
	if out.Inquiries, err = s.Store.Inquiries(ctx, personID); err != nil {
		return Export{}, err
	}
	return out, nil
}
