package domain

import "time"

// 自動割り当ての実行と案（旧 Hono の assign/types.ts・store.ts の写し）。

// 実行の制限時間（秒）の既定・下限・上限（旧 runBody）
const (
	DefaultTimeLimitSeconds = 60
	MinTimeLimitSeconds     = 5
	MaxTimeLimitSeconds     = 300
)

// StaleRunAge は、running のまま残っている実行を、再起動で中断されたとみなす年齢。
// 制限時間の最大（300 秒）に余裕を足す。切り替えの間は旧 Hono と新しい Go が同じ DB を使うので、動いている実行を巻き込まないため。
const StaleRunAge = 10 * time.Minute

// RunMode は実行の方式。fill は今いる人を動かさず空きを埋める。rebuild は公開済みと手で入れた人だけを残して作り直す。
const (
	RunModeFill    = "fill"
	RunModeRebuild = "rebuild"
)

// RunOptions は実行の条件（assignment_runs.options の JSON。旧と同じキー）。
type RunOptions struct {
	TimeLimitSeconds int    `json:"timeLimitSeconds"`
	DepartmentID     int    `json:"departmentId"`
	BalanceHours     bool   `json:"balanceHours"`
	Mode             string `json:"mode"`
}

// RunSummary は実行の結果（assignment_runs.result の JSON。API の result と同じ形）。
type RunSummary struct {
	DepartmentID   int    `json:"departmentId"`
	Assigned       int    `json:"assigned"`
	Removed        int    `json:"removed"`
	ShortageSlots  int    `json:"shortageSlots"`
	ShortagePeople int    `json:"shortagePeople"`
	SolverStatus   string `json:"solverStatus"`
	BalanceHours   bool   `json:"balanceHours"`
	Mode           string `json:"mode"`
}

// Proposal は自動割り当ての案。適用するまで、割り当ては変わらない（assignment_runs.proposal の JSON）。
type Proposal struct {
	// Version は作ったときの部門の版。適用のときに照合する
	Version string `json:"version"`
	Add     []Pair `json:"add"`
	Remove  []Pair `json:"remove"`
}

// Run は自動割り当ての1回分（旧 assignment_runs の行）。
type Run struct {
	ID         int
	Status     string // running・done・failed
	Phase      string
	StartedAt  time.Time
	FinishedAt *time.Time
	Result     *RunSummary
	Error      *string
	// DepartmentID は対象の部門（options の departmentId）
	DepartmentID *int
	// Proposal は適用を待つ案。適用・破棄のあとは nil
	Proposal *Proposal
}
