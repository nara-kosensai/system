package retention

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
)

type fakePurger struct {
	name string
	err  error
	seen []bool
}

func (f *fakePurger) Name() string { return f.name }
func (f *fakePurger) Purge(_ context.Context, _ time.Time, dryRun bool) (map[string]int64, error) {
	f.seen = append(f.seen, dryRun)
	if f.err != nil {
		return nil, f.err
	}
	return map[string]int64{"files": 2}, nil
}

type recorder struct{ events []auditport.Event }

func (r *recorder) Record(_ context.Context, e auditport.Event) error {
	r.events = append(r.events, e)
	return nil
}

// 消去（19-FR-61・62）: 期限を過ぎた年度だけ消す。一つが失敗しても他は動く。dry-run は消さず、操作履歴に dry-run と残す。
func TestRunOnceAndDryRun(t *testing.T) {
	ok, bad := &fakePurger{name: "documents"}, &fakePurger{name: "files", err: errors.New("db")}
	rec := &recorder{}
	j := &Job{Purgers: []Purger{bad, ok}, Audit: rec, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now, DryRun: true}
	if err := j.RunOnce(context.Background()); err == nil {
		t.Error("the first failure should be returned")
	}
	if len(ok.seen) != 1 || !ok.seen[0] {
		t.Errorf("the other purger should run as dry-run: %v", ok.seen)
	}
	if len(rec.events) != 1 || rec.events[0].Action != "retention.dry_run" || rec.events[0].ResourceID != "documents" {
		t.Errorf("audit = %+v", rec.events)
	}
}

// 期限（19-FR-61）: 期限の日は残し、翌日から過ぎたとする。期限がなければ消さない。
func TestExpired(t *testing.T) {
	until := time.Date(2027, 3, 31, 0, 0, 0, 0, jst)
	if Expired(nil, until) {
		t.Error("no deadline should never expire")
	}
	if Expired(&until, time.Date(2027, 3, 31, 12, 0, 0, 0, jst)) {
		t.Error("the deadline day itself should be kept")
	}
	if !Expired(&until, time.Date(2027, 4, 1, 3, 0, 0, 0, jst)) {
		t.Error("the day after the deadline should expire")
	}
}
