package pg

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// TestVerifyBatches は、読み込みの区切りをまたいでも連鎖を確かめられることを確かめる
func TestVerifyBatches(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t, true)
	old := verifyBatch
	verifyBatch = 2
	t.Cleanup(func() { verifyBatch = old })
	r := NewRecorder(tx.NewRunner(pool), clock.NewFake(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)), idgen.V7{})
	for range 5 {
		if err := r.Record(ctx, port.Event{Action: "x.y"}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := NewVerifier(tx.NewRunner(pool)).Verify(ctx, time.Now().AddDate(1, 0, 0))
	if err != nil || !res.OK || res.Checked != 5 || res.LastSeq != 5 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}
