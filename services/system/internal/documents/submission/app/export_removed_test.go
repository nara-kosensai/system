package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 廃止した保健所向けの名簿（health-roster）: 依頼はできず、既にある行は取り出せず、待ちの行は failed になる（13 の廃止の決定）。
type legacyExports struct {
	ExportStore
	row     Export
	created []Export
	marked  bool
	finish  *Export
}

func (x *legacyExports) CreateExport(_ context.Context, e Export) error {
	x.created = append(x.created, e)
	return nil
}

func (x *legacyExports) Export(_ context.Context, id uuid.UUID, _ bool) (Export, error) {
	if x.row.ID != id {
		return Export{}, domain.ErrNotFound
	}
	return x.row, nil
}

func (x *legacyExports) MarkExportDownloaded(context.Context, uuid.UUID, time.Time) error {
	x.marked = true
	return nil
}

func (x *legacyExports) ClaimExport(context.Context) (Export, bool, error) {
	if x.row.State != ExportQueued {
		return Export{}, false, nil
	}
	x.row.State = ExportRunning
	return x.row, true, nil
}

func (x *legacyExports) FinishExport(_ context.Context, e Export) error {
	x.finish = &e
	return nil
}

var legacyNow = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func TestRemovedHealthRosterExportCannotBeRequested(t *testing.T) {
	x := &legacyExports{}
	s := &Service{Exports: x, Now: func() time.Time { return legacyNow }}
	admin := Viewer{PersonID: uuid.New(), IsAdmin: true}
	_, err := s.RequestExport(context.Background(), admin, ExportRequest{Kind: "health-roster", FiscalYearID: uuid.New()})
	if !errors.Is(err, ErrExportRequest) {
		t.Fatalf("err = %v, want ErrExportRequest", err)
	}
	if len(x.created) != 0 {
		t.Fatalf("a removed export was queued")
	}
}

func TestExistingHealthRosterRowsAreExpiredAndFailed(t *testing.T) {
	ctx := context.Background()
	owner := uuid.New()
	finished := legacyNow.Add(-time.Hour)
	done := Export{ID: uuid.New(), PersonID: owner, Kind: "health-roster", State: ExportDone, FinishedAt: &finished,
		Data: []byte("x"), ExpiresAt: legacyNow.Add(time.Hour)}
	x := &legacyExports{row: done}
	s := &Service{Exports: x, Now: func() time.Time { return legacyNow }}

	// 状態の読み出しは壊れない（一覧・状態の画面）
	got, err := s.ExportOf(ctx, Viewer{PersonID: owner}, done.ID)
	if err != nil || got.Kind != "health-roster" {
		t.Fatalf("status of a removed export: %+v %v", got, err)
	}
	// 取り出しは期限切れ扱い（410）。取り出した記録は残さない
	if _, err := s.ExportContent(ctx, Viewer{PersonID: owner}, done.ID); !errors.Is(err, ErrExportExpired) {
		t.Fatalf("content of a removed export: %v, want ErrExportExpired", err)
	}
	if x.marked {
		t.Fatal("a removed export was marked as downloaded")
	}

	// 待ちの行は作られず failed になる
	x = &legacyExports{row: Export{ID: uuid.New(), PersonID: owner, Kind: "health-roster", State: ExportQueued, ExpiresAt: legacyNow.Add(time.Hour)}}
	s = &Service{Exports: x, Now: func() time.Time { return legacyNow }}
	e, did, _ := s.WorkExport(ctx)
	if !did || e.State != ExportFailed || x.finish == nil || x.finish.State != ExportFailed || x.finish.Data != nil {
		t.Fatalf("queued removed export: %+v did=%v finish=%+v", e, did, x.finish)
	}
}
