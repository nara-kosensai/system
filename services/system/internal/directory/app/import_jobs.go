package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 取込ジョブの状態。
const (
	JobQueued  = "queued"
	JobRunning = "running"
	JobApplied = "applied"
	JobBlocked = "blocked"
	JobFailed  = "failed"
)

// ImportJob は名簿の取込ジョブ（10-FR-61）。CSV は待っているあいだだけ持つ。
type ImportJob struct {
	ID             uuid.UUID
	OrganizationID uuid.UUID
	FiscalYearID   uuid.UUID
	RequestedBy    uuid.UUID
	IsAdmin        bool
	CSV            string // PII。終わったら空にする
	Status         string
	Result         []ImportPreviewRow
	Error          string
	CreatedAt      time.Time
}

// EnqueueImport は取込を待ち行列に入れ、ジョブの ID を返す（10-FR-61）。
// 形・行数はここで確かめる。団体の代表者か管理者でなければ ErrForbidden。書き込みはワーカーが行う。
func (s *Service) EnqueueImport(ctx context.Context, actorID uuid.UUID, isAdmin bool, orgID, yearID uuid.UUID, csvText string) (uuid.UUID, error) {
	rows, err := ParseImportCSV(csvText)
	if err != nil {
		return uuid.Nil, err
	}
	if _, _, err := s.previewWithTargets(ctx, isAdmin, orgID, yearID, rows); err != nil {
		return uuid.Nil, err
	}
	j := ImportJob{ID: uuid.New(), OrganizationID: orgID, FiscalYearID: yearID, RequestedBy: actorID, IsAdmin: isAdmin,
		CSV: csvText, Status: JobQueued, CreatedAt: s.Now()}
	if err := s.Store.CreateImportJob(ctx, j); err != nil {
		return uuid.Nil, err
	}
	return j.ID, nil
}

// WorkImportQueue は待っている取込を一件処理する。処理したら true を返す（待っていなければ false）。
// 確認と同じ判定で、全部が追加か変わらないなら書く。一行でも違えば何も書かず「blocked」にする。
func (s *Service) WorkImportQueue(ctx context.Context) (bool, error) {
	j, err := s.Store.ClaimImportJob(ctx)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	status, msg := JobApplied, ""
	var result []ImportPreviewRow
	rows, perr := ParseImportCSV(j.CSV)
	if perr != nil {
		status, msg = JobFailed, perr.Error()
	} else {
		prev, applied, aerr := s.ApplyImport(ctx, j.IsAdmin, j.OrganizationID, j.FiscalYearID, rows)
		result = prev
		switch {
		case aerr != nil:
			status, msg = JobFailed, aerr.Error()
		case !applied:
			status = JobBlocked
		}
	}
	return true, s.Store.FinishImportJob(ctx, j.ID, status, result, msg)
}

// ImportJobFor は取込ジョブを返す。依頼した人と管理者だけ見られる。
func (s *Service) ImportJobFor(ctx context.Context, actorID uuid.UUID, isAdmin bool, id uuid.UUID) (ImportJob, error) {
	j, err := s.Store.ImportJobByID(ctx, id)
	if err != nil {
		return ImportJob{}, err
	}
	if !isAdmin && j.RequestedBy != actorID {
		return ImportJob{}, domain.ErrForbidden
	}
	return j, nil
}
