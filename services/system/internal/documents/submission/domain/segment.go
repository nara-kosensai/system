package domain

import (
	"github.com/google/uuid"
)

// Segment は文の一部と、その部分を書いた人（11-FR-38）。並べてつなぐと全体になる。
type Segment struct {
	PersonID uuid.UUID `json:"personId"`
	Text     string    `json:"text"`
}

// maxLCSProduct は LCS の表の大きさの上限（残りの部分の長さの積）。超えたら残りは全部書いた人の部分にする。
const maxLCSProduct = 4_000_000

// Attribute は前の本文の部分ごとの書いた人（prev）と、新しい本文（next）から、新しい本文の部分ごとの書いた人を作る。
// 先頭と末尾の共通部分は前の人のまま残す。残りは LCS で、残った文字は元の人、足した文字は author にする。
// 隣り合う同じ人は一つにまとめ、空の部分は作らない。つなぐと必ず next になる。rune の途中では切らない。
func Attribute(prev []Segment, next string, author uuid.UUID) []Segment {
	var oldRunes []rune
	var oldOwner []uuid.UUID
	for _, s := range prev {
		for _, r := range s.Text {
			oldRunes = append(oldRunes, r)
			oldOwner = append(oldOwner, s.PersonID)
		}
	}
	newRunes := []rune(next)

	// 先頭と末尾の共通部分（重ならないように）
	head := 0
	for head < len(oldRunes) && head < len(newRunes) && oldRunes[head] == newRunes[head] {
		head++
	}
	tail := 0
	for tail < len(oldRunes)-head && tail < len(newRunes)-head &&
		oldRunes[len(oldRunes)-1-tail] == newRunes[len(newRunes)-1-tail] {
		tail++
	}

	owners := make([]uuid.UUID, len(newRunes))
	for i := 0; i < head; i++ {
		owners[i] = oldOwner[i]
	}
	for i := 0; i < tail; i++ {
		owners[len(newRunes)-1-i] = oldOwner[len(oldRunes)-1-i]
	}

	oldMid := oldRunes[head : len(oldRunes)-tail]
	newMid := newRunes[head : len(newRunes)-tail]
	midOwners := owners[head : len(newRunes)-tail]
	if len(oldMid) == 0 || len(newMid) == 0 {
		for i := range midOwners {
			midOwners[i] = author
		}
	} else if len(oldMid)*len(newMid) > maxLCSProduct {
		for i := range midOwners {
			midOwners[i] = author
		}
	} else {
		kept := lcsPairs(oldMid, newMid)
		for j := range newMid {
			midOwners[j] = author
		}
		for _, p := range kept {
			midOwners[p[1]] = oldOwner[head+p[0]]
		}
	}

	var out []Segment
	for i, r := range newRunes {
		if n := len(out); n > 0 && out[n-1].PersonID == owners[i] {
			out[n-1].Text += string(r)
			continue
		}
		out = append(out, Segment{PersonID: owners[i], Text: string(r)})
	}
	return out
}

// lcsPairs は a と b の最長共通部分列の組（a の添字, b の添字）を、添字の昇順で返す。
func lcsPairs(a, b []rune) [][2]int {
	n, m := len(a), len(b)
	// dp[i][j] は a[i:] と b[j:] の LCS の長さ
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out [][2]int
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j] && dp[i][j] == dp[i+1][j+1]+1:
			out = append(out, [2]int{i, j})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}
