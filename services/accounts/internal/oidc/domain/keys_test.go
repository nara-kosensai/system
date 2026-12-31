package domain

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// 鍵の状態機械（06-FR-53）: 初回は現役を作る。90日たったら次を作り、7日後に切り替える。切り替えから30日で消す。
func TestRotationStateMachine(t *testing.T) {
	// 初回（鍵がない）
	p := PlanRotation(nil, t0)
	if !p.CreateActive || p.CreateNext {
		t.Fatalf("empty: %+v", p)
	}
	act := Key{KID: "a", State: KeyActive, CreatedAt: t0, ActivatedAt: &t0}

	// 89日目: まだ何もしない
	if p := PlanRotation([]Key{act}, t0.Add(89*24*time.Hour)); !p.Empty() {
		t.Fatalf("day 89: %+v", p)
	}
	// 90日目: 次の鍵を作る（JWKS に新旧が並ぶ）
	p = PlanRotation([]Key{act}, t0.Add(KeyRotateEvery))
	if !p.CreateNext || p.Promote != "" {
		t.Fatalf("day 90: %+v", p)
	}
	next := Key{KID: "b", State: KeyNext, CreatedAt: t0.Add(KeyRotateEvery)}
	// 準備中から6日: まだ切り替えない
	if p := PlanRotation([]Key{act, next}, next.CreatedAt.Add(6*24*time.Hour)); !p.Empty() {
		t.Fatalf("pre-publish 6 days: %+v", p)
	}
	// 準備中から7日: 切り替える（新しい鍵を現役、旧い鍵を retired に）
	p = PlanRotation([]Key{act, next}, next.CreatedAt.Add(KeyPrePublish))
	if p.Promote != "b" || p.Retire != "a" || p.CreateNext {
		t.Fatalf("switch: %+v", p)
	}
	// 切り替えの後: 旧い鍵は JWKS に30日残り、そのあと消える
	retired := Key{KID: "a", State: KeyRetired, CreatedAt: t0, RetiredAt: &t0}
	cut := t0.Add(KeyRotateEvery + KeyPrePublish)
	retired.RetiredAt = &cut
	newActive := Key{KID: "b", State: KeyActive, CreatedAt: next.CreatedAt, ActivatedAt: &cut}
	if p := PlanRotation([]Key{retired, newActive}, cut.Add(KeyRetention-time.Hour)); !p.Empty() {
		t.Fatalf("retired kept: %+v", p)
	}
	p = PlanRotation([]Key{retired, newActive}, cut.Add(KeyRetention))
	if len(p.Expire) != 1 || p.Expire[0] != "a" {
		t.Fatalf("expire after 30 days: %+v", p)
	}
}

// 現役がないのに準備中がある（起こらないはずの状態）は、準備中を現役にする。
func TestRotationPromotesOrphanNext(t *testing.T) {
	next := Key{KID: "b", State: KeyNext, CreatedAt: t0}
	if p := PlanRotation([]Key{next}, t0); p.Promote != "b" || p.CreateActive {
		t.Fatalf("orphan next: %+v", p)
	}
}

// JWKS に出すのは、現役・準備中・切り替えから30日以内の旧い鍵（06-FR-53）。
func TestPublishedKeys(t *testing.T) {
	cut := t0
	keys := []Key{
		{KID: "old", State: KeyRetired, CreatedAt: t0, RetiredAt: &cut},
		{KID: "cur", State: KeyActive, CreatedAt: t0},
		{KID: "nxt", State: KeyNext, CreatedAt: t0},
	}
	got := Published(keys, cut.Add(29*24*time.Hour))
	if len(got) != 3 {
		t.Fatalf("published at 29 days = %v", got)
	}
	got = Published(keys, cut.Add(KeyRetention))
	if len(got) != 2 || got[0] != "cur" || got[1] != "nxt" {
		t.Fatalf("published at 30 days = %v", got)
	}
}
