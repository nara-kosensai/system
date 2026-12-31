package app

import (
	"context"
	"time"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 設定の一覧から探す・重なりを調べる・操作履歴の形を作る補助（structure.go から使う）。

func deptByID(list []Department, id int) (Department, bool) {
	for _, d := range list {
		if d.ID == id {
			return d, true
		}
	}
	return Department{}, false
}

// deptNamed は同じ名前の部門を返す（部門の名前は全体で一意）。
func deptNamed(list []Department, name string) (Department, bool) {
	for _, d := range list {
		if d.Name == name {
			return d, true
		}
	}
	return Department{}, false
}

func unitByID(list []Unit, id int) (Unit, bool) {
	for _, u := range list {
		if u.ID == id {
			return u, true
		}
	}
	return Unit{}, false
}

// unitNamed は同じ部門の同じ名前の課・班を返す。
func unitNamed(list []Unit, departmentID int, name string) (Unit, bool) {
	for _, u := range list {
		if u.DepartmentID == departmentID && u.Name == name {
			return u, true
		}
	}
	return Unit{}, false
}

func postByID(list []Post, id int) (Post, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return Post{}, false
}

// postNamed は同じ部門の同じ名前の持ち場を返す。except の持ち場は数えない（更新のとき自分を除く）。
func postNamed(list []Post, departmentID int, name string, except int) (Post, bool) {
	for _, p := range list {
		if p.DepartmentID == departmentID && p.Name == name && p.ID != except {
			return p, true
		}
	}
	return Post{}, false
}

func slotByID(list []SlotRecord, id int) (SlotRecord, bool) {
	for _, r := range list {
		if r.ID == id {
			return r, true
		}
	}
	return SlotRecord{}, false
}

// sharedOf は合同の部門を検める。存在しない部門があれば ErrUnknownDepartment。持ち場自身の部門は除いて返す。
func sharedOf(depts []Department, departmentID int, shared []int) ([]int, error) {
	for _, id := range shared {
		if _, ok := deptByID(depts, id); !ok {
			return nil, domain.ErrUnknownDepartment
		}
	}
	out := []int{}
	for _, id := range shared {
		if id != departmentID {
			out = append(out, id)
		}
	}
	return out, nil
}

// hasOverlap は既存の枠と追加する枠のどこかが、同じ持ち場で重なるかを返す。
func hasOverlap(existing []SlotRecord, add []SlotInput) bool {
	items := make([]domain.Interval, 0, len(existing)+len(add))
	for _, r := range existing {
		items = append(items, domain.Interval{PostID: r.PostID, StartsAt: r.StartsAt, EndsAt: r.EndsAt})
	}
	for _, in := range add {
		items = append(items, domain.Interval{PostID: in.PostID, StartsAt: in.StartsAt, EndsAt: in.EndsAt})
	}
	return len(domain.FindOverlaps(items)) > 0
}

func uniqueInts(xs []int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// recordEvent は操作履歴に1件残す（ActorPersonID などは呼び出し元の Actor から）。
func recordEvent(ctx context.Context, rec auditport.Recorder, actor Actor, action, kind, id string, changes map[string]any) error {
	return rec.Record(ctx, auditport.Event{
		ActorPersonID:  actor.Person,
		ActorSessionID: actor.Session,
		Action:         action,
		ResourceKind:   kind,
		ResourceID:     id,
		Result:         "success",
		RequestID:      actor.RequestID,
		Changes:        changes,
	})
}

// 操作履歴の before・after の形（旧 audit_logs の行と同じキー）
func deptMap(d Department) map[string]any {
	return map[string]any{"id": d.ID, "name": d.Name, "activatedAt": d.ActivatedAt}
}

func unitMap(u Unit) map[string]any {
	return map[string]any{"id": u.ID, "departmentId": u.DepartmentID, "name": u.Name}
}

func postMap(p Post) map[string]any {
	return map[string]any{"id": p.ID, "departmentId": p.DepartmentID, "name": p.Name, "restricted": p.Restricted,
		"memberIds": p.MemberIDs, "sharedDepartmentIds": p.SharedDepartmentIDs}
}

func slotMap(r SlotRecord) map[string]any {
	return map[string]any{"id": r.ID, "departmentId": r.DepartmentID, "postId": r.PostID,
		"startsAt": r.StartsAt.Format(time.RFC3339Nano), "endsAt": r.EndsAt.Format(time.RFC3339Nano),
		"minPeople": r.MinPeople, "maxPeople": r.MaxPeople}
}
