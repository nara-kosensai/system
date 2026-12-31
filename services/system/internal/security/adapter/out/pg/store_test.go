package pg

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/services/system/internal/security/domain"
)

func TestRecordAndPurge(t *testing.T) {
	ctx := context.Background()
	s := NewStore(testdb.New(t, true))
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := old.Add(100 * 24 * time.Hour)
	a := domain.Violation{Disposition: "report", Directive: "script-src", BlockedURL: "inline", DocumentURL: "https://hr.example/"}
	b := a
	b.Directive = "img-src"
	if err := s.Record(ctx, []domain.Violation{a, b}, old); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, []domain.Violation{a}, now); err != nil {
		t.Fatal(err)
	}
	// 90日より前に最後に報告された b だけが消える
	if err := s.Purge(ctx, now.Add(-90*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	top, err := s.Top(ctx, old, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 1 || top[0].Directive != "script-src" || top[0].Count != 2 || !top[0].LastSeenAt.Equal(now) {
		t.Fatalf("%+v", top)
	}
}
