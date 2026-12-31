package domain

import (
	"encoding/json"
	"slices"
	"sort"
	"time"
)

// 公開版（本人に見せているシフト）と、編集中の割り当ての差（SPEC-22 §4-4）。旧 Hono の assign/publication.ts の写し。

// TopicShiftPublished は公開を Go（受信箱）に伝えるイベントのトピック（22-FR-42）。
const TopicShiftPublished = "shift.published"

// IsoMillis は UTC のミリ秒つき ISO（旧 Hono の Date を JSON にしたときの形。例: 2026-11-07T00:00:00.000Z）。
func IsoMillis(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// ShiftAt は予定（持ち場と時間）。JSON は旧と同じ postId・post・startsAt・endsAt（時刻はミリ秒つき UTC）。
type ShiftAt struct {
	PostID   int
	Post     string
	StartsAt time.Time
	EndsAt   time.Time
}

// MarshalJSON は旧と同じ形（時刻はミリ秒つき UTC の文字列）で書く。
func (a ShiftAt) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		PostID   int    `json:"postId"`
		Post     string `json:"post"`
		StartsAt string `json:"startsAt"`
		EndsAt   string `json:"endsAt"`
	}{a.PostID, a.Post, IsoMillis(a.StartsAt), IsoMillis(a.EndsAt)})
}

// UnmarshalJSON は MarshalJSON の形を読む（shift_changes の before・after の jsonb）。
func (a *ShiftAt) UnmarshalJSON(b []byte) error {
	var v struct {
		PostID   int       `json:"postId"`
		Post     string    `json:"post"`
		StartsAt time.Time `json:"startsAt"`
		EndsAt   time.Time `json:"endsAt"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*a = ShiftAt{PostID: v.PostID, Post: v.Post, StartsAt: v.StartsAt, EndsAt: v.EndsAt}
	return nil
}

// PublishedShift は公開版の1行（人 × 枠）。持ち場の名前は、持ち場が消えていれば公開した時点の名前。
type PublishedShift struct {
	UserID, SlotID, DepartmentID int
	ShiftAt
}

// ShiftChange は公開後に変わった予定。Before が nil なら追加、After が nil なら取り消し。
type ShiftChange struct {
	UserID, SlotID, DepartmentID int
	Before, After                *ShiftAt
}

// SameShift は同じ予定か。持ち場の名前だけの変更は、予定の変更に数えない。
func SameShift(a, b ShiftAt) bool {
	return a.PostID == b.PostID && a.StartsAt.UnixMilli() == b.StartsAt.UnixMilli() && a.EndsAt.UnixMilli() == b.EndsAt.UnixMilli()
}

// DiffPublication は公開版（published）から今の割り当て（current）への変更。current の順に追加・変更を並べ、
// 公開版にしかないものを最後に取り消しとして並べる。
func DiffPublication(published, current []PublishedShift) []ShiftChange {
	type key struct{ user, slot int }
	old := make(map[key]int, len(published))
	for i, s := range published {
		old[key{s.UserID, s.SlotID}] = i
	}
	used := make([]bool, len(published))
	out := []ShiftChange{}
	for _, s := range current {
		k := key{s.UserID, s.SlotID}
		var before *ShiftAt
		if i, ok := old[k]; ok {
			used[i] = true
			delete(old, k)
			b := published[i].ShiftAt
			before = &b
			if SameShift(b, s.ShiftAt) {
				continue
			}
		}
		after := s.ShiftAt
		out = append(out, ShiftChange{UserID: s.UserID, SlotID: s.SlotID, DepartmentID: s.DepartmentID, Before: before, After: &after})
	}
	for i, s := range published {
		if used[i] {
			continue
		}
		before := s.ShiftAt
		out = append(out, ShiftChange{UserID: s.UserID, SlotID: s.SlotID, DepartmentID: s.DepartmentID, Before: &before})
	}
	return out
}

// PeopleOf は変わった人（出てきた順・重なりなし）。
func PeopleOf(changes []ShiftChange) []int {
	out := []int{}
	for _, c := range changes {
		if !slices.Contains(out, c.UserID) {
			out = append(out, c.UserID)
		}
	}
	return out
}

// ShiftPublishedEvent は公開のイベントの中身（旧 publishedEvent と同じ JSON）。
type ShiftPublishedEvent struct {
	// Initial は部門の初めての公開
	Initial    bool            `json:"initial"`
	Department string          `json:"department"`
	People     []PersonChanges `json:"people"`
}

// PersonChanges は1人の変更（予定の時間順）。
type PersonChanges struct {
	UserID  int          `json:"userId"`
	Changes []ChangePair `json:"changes"`
}

// ChangePair は1件の前後。Before が nil なら追加、After が nil なら取り消し。
type ChangePair struct {
	Before *ShiftAt `json:"before"`
	After  *ShiftAt `json:"after"`
}

// PublishedEvent は公開のイベントを作る。人の順は変わった順、それぞれの変更は予定の開始の早い順（同じなら安定）。
func PublishedEvent(initial bool, department string, changes []ShiftChange) ShiftPublishedEvent {
	ev := ShiftPublishedEvent{Initial: initial, Department: department, People: []PersonChanges{}}
	for _, userID := range PeopleOf(changes) {
		pc := PersonChanges{UserID: userID, Changes: []ChangePair{}}
		for _, c := range changes {
			if c.UserID == userID {
				pc.Changes = append(pc.Changes, ChangePair{Before: c.Before, After: c.After})
			}
		}
		sort.SliceStable(pc.Changes, func(i, j int) bool {
			return firstShift(pc.Changes[i]).StartsAt.Before(firstShift(pc.Changes[j]).StartsAt)
		})
		ev.People = append(ev.People, pc)
	}
	return ev
}

// firstShift は並べるときの予定（after があれば after、なければ before）。
func firstShift(c ChangePair) ShiftAt {
	if c.After != nil {
		return *c.After
	}
	return *c.Before
}
