package domain

import "testing"

// 一覧の状態: 審査待ち・直し待ち・終わった。下書きは一覧に出さない。
func TestStateOf(t *testing.T) {
	cases := map[string]QueueState{
		StatusSubmitted: QueueWaiting, StatusReviewing: QueueWaiting,
		StatusReturned: QueueFixing,
		StatusApproved: QueueDone, StatusRejected: QueueDone,
	}
	for status, want := range cases {
		got, ok := StateOf(status)
		if !ok || got != want {
			t.Errorf("%s: want %s, got %s (ok=%v)", status, want, got, ok)
		}
	}
	for _, status := range []string{StatusDraft, StatusNotStarted} {
		if _, ok := StateOf(status); ok {
			t.Errorf("%s は一覧に出さない", status)
		}
	}
}
