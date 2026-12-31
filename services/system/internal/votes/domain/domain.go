// Package domain は来場者アプリの投票・カタログの値と、順位の規則を持つ（標準ライブラリとの境界だけ）。
package domain

import (
	"sort"
	"time"
)

// Candidate は投票の候補（模擬店・展示）。
type Candidate struct {
	ID       string
	Name     string
	Org      *string
	Location string
}

// Count は候補ごとの得票数。
type Count struct {
	ID    string
	Votes float64
}

// VoteRow は順位つきの1行。Rank は0票なら nil。
type VoteRow struct {
	Candidate
	Votes float64
	Rank  *int
}

// VoteResults は管理者に見せる得票数。
type VoteResults struct {
	FetchedAt        time.Time
	Shops            []VoteRow
	Exhibitions      []VoteRow
	ShopVoters       float64
	ExhibitionVoters float64
}

type MenuItem struct {
	ID          string
	Name        string
	Price       float64
	Description string
}

type Shop struct {
	ID          string
	Name        string
	Org         string
	Location    string
	Description string
	Menu        []MenuItem
}

type Exhibition struct {
	ID       string
	Name     string
	Location string
	Summary  string
}

// Catalog は模擬店・展示・メニューの一覧。
type Catalog struct {
	FetchedAt   time.Time
	Shops       []Shop
	Exhibitions []Exhibition
}

// Compare は文字列の順序（Hono の localeCompare に合わせた照合）。負・0・正を返す。
type Compare func(a, b string) int

// RankRows は得票数の多い順に並べ、同票は同順位にする。票が無い候補は順位なし。
// 候補一覧に無い ID でも、票が数えられていれば「不明な候補」として落とさず出す。
func RankRows(candidates []Candidate, counts []Count, cmp Compare) []VoteRow {
	votes := make(map[string]float64, len(counts))
	for _, c := range counts {
		votes[c.ID] = c.Votes
	}
	known := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		known[c.ID] = true
	}
	all := append([]Candidate(nil), candidates...)
	for _, c := range counts {
		if !known[c.ID] {
			all = append(all, Candidate{ID: c.ID, Name: "不明な候補 (" + c.ID + ")"})
		}
	}
	rows := make([]VoteRow, len(all))
	for i, c := range all {
		rows[i] = VoteRow{Candidate: c, Votes: votes[c.ID]}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Votes != b.Votes {
			return a.Votes > b.Votes
		}
		if n := cmp(a.Location, b.Location); n != 0 {
			return n < 0
		}
		return cmp(a.ID, b.ID) < 0
	})
	rank, prev := 0, -1.0
	for i := range rows {
		if rows[i].Votes != prev {
			rank, prev = i+1, rows[i].Votes
		}
		if rows[i].Votes > 0 {
			r := rank
			rows[i].Rank = &r
		}
	}
	return rows
}
