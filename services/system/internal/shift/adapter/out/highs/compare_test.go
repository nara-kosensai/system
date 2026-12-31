package highs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// nodeRow は Node 版（旧 solver.ts）の結果（testdata/node-results.json。scratchpad の run.ts が書く）
type nodeRow struct {
	Name           string  `json:"name"`
	Kind           string  `json:"kind"`
	Seed           int     `json:"seed"`
	Scoped         bool    `json:"scoped"`
	BalanceHours   bool    `json:"balanceHours"`
	Users          int     `json:"users"`
	Slots          int     `json:"slots"`
	FixedSlots     int     `json:"fixedSlots"`
	Vars           int     `json:"vars"`
	LPSha256       string  `json:"lpSha256"`
	LPBytes        int     `json:"lpBytes"`
	LP             *string `json:"lp"`
	Status         string  `json:"status"`
	Objective      float64 `json:"objective"`
	Assigned       int     `json:"assigned"`
	ShortagePeople int     `json:"shortagePeople"`
	Violations     int     `json:"violations"`
	NodeMs         int     `json:"nodeMs"`
}

// TestAgainstNode は Node 版と比べる。LP の文字列は完全に同じ。目的関数は相対 0.01 の範囲で同じ。
// 割り当ては制約を守っていること。HIGHS_PATH が無いときは解くところだけ飛ばす。
func TestAgainstNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/node-results.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []nodeRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		c, ok := findGenCase(row.Name)
		if !ok {
			t.Fatalf("%s: no generator case", row.Name)
		}
		g := generateCase(c)
		lp, vars := BuildLP(g.input, g.options)
		t.Run(row.Name, func(t *testing.T) {
			sum := sha256.Sum256([]byte(lp))
			if got := hex.EncodeToString(sum[:]); got != row.LPSha256 {
				t.Fatalf("LP sha256 = %s, want %s (%d bytes, want %d)", got, row.LPSha256, len(lp), row.LPBytes)
			}
			if row.LP != nil && lp != *row.LP {
				t.Fatalf("LP text differs from Node")
			}
			if len(vars) != row.Vars {
				t.Fatalf("vars = %d, want %d", len(vars), row.Vars)
			}
			if testing.Short() && row.Kind == "big" {
				t.Skip("-short では本番規模の計算を飛ばす")
			}
			res, err := solverFor(t).Solve(t.Context(), g.input, g.options)
			if err != nil {
				t.Fatalf("solve: %v", err)
			}
			if v := domain.FindViolations(g.input, res.Assignments); len(v) != 0 {
				t.Fatalf("violations: %v", v)
			}
			t.Logf("go: status=%s objective=%.6f assigned=%d; node: status=%s objective=%.6f assigned=%d",
				res.Status, res.Objective, len(res.Assignments), row.Status, row.Objective, row.Assigned)
			if res.Status == "Optimal" && row.Status == "Optimal" {
				// 両方とも相対ギャップ 0.01 の範囲の解。差は、どちらか大きいほうの 1% 以内
				if d := math.Abs(res.Objective - row.Objective); d > 0.01*math.Max(math.Abs(res.Objective), math.Abs(row.Objective))+1e-6 {
					t.Fatalf("objective go=%v node=%v differ by %v", res.Objective, row.Objective, d)
				}
				return
			}
			// 制限時間で止まった場合は最適が確かめられていない。Go の目的関数が Node より 1% を超えて悪くないことだけ確かめる
			if res.Objective > row.Objective*1.01+1e-6 {
				t.Fatalf("time-limited objective go=%v is worse than node=%v by more than 1%%", res.Objective, row.Objective)
			}
		})
	}
}

func findGenCase(name string) (genCase, bool) {
	for _, c := range genCases {
		if c.Name == name {
			return c, true
		}
	}
	return genCase{}, false
}
