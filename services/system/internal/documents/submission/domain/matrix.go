package domain

import "slices"

// CellNotApplicable は、要件の対象の種類が参加の種類と違うセルの状態（13-FR-01）。
const CellNotApplicable = "not_applicable"

// progressRank は提出の進みの順（小さいほど遅い）。却下は別に扱う（AggregateCellStatus）。
var progressRank = map[string]int{
	StatusNotStarted: 0,
	StatusDraft:      1,
	StatusReturned:   2,
	StatusSubmitted:  3,
	StatusReviewing:  4,
	StatusApproved:   5,
}

// AggregateCellStatus は、member の要件の複数の提出を一つのセルの状態にまとめる（13-FR-01）。
// 進みの遅い順（未着手 < 下書き < 差し戻し < 提出済 < 審査中 < 承認済）で最も遅いものを選ぶ。
// 却下は別の扱いで、一つでも却下があれば全体は却下になる（一人でも却下されたら、その要件は止まったままのため）。
// 行がなければ未着手。
func AggregateCellStatus(statuses []string) string {
	if len(statuses) == 0 {
		return StatusNotStarted
	}
	least, leastRank := StatusNotStarted, -1
	for _, s := range statuses {
		if s == StatusRejected {
			return StatusRejected
		}
		// 知らない状態は未着手と同じ扱い（閉じた側に倒す）
		r, ok := progressRank[s]
		if !ok {
			r = 0
		}
		if leastRank < 0 || r < leastRank {
			least, leastRank = s, r
		}
	}
	return least
}

// ApplicableTo は、要件の対象の種類（空なら対象は問わない）が参加の種類に当たるかを返す。
func ApplicableTo(targetKinds []string, participationKind string) bool {
	return len(targetKinds) == 0 || slices.Contains(targetKinds, participationKind)
}
