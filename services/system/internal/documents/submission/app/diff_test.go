package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 改訂 1 と 2 の差分（11-FR-42）。
func TestDiffRevisionsBetweenSubmissions(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	sub := uuid.New()
	f.store.revs[f.sub] = []Revision{
		{ID: uuid.New(), SubmissionID: f.sub, Number: 1, Data: json.RawMessage(`{"name":"A"}`), SubmittedAt: time.Now()},
		{ID: uuid.New(), SubmissionID: f.sub, Number: 2, Data: json.RawMessage(`{"name":"B"}`), SubmittedAt: time.Now()},
	}
	_ = sub
	got, err := f.svc.DiffRevisions(ctx, f.sub, 1, 2)
	if err != nil || len(got) != 1 || got[0].Kind != domain.ChangeChanged || got[0].Pointer != "/name" {
		t.Fatalf("改訂の差分: %+v %v", got, err)
	}
	if _, err := f.svc.DiffRevisions(ctx, f.sub, 1, 9); err == nil {
		t.Fatal("ない改訂の差分を返した")
	}
}
