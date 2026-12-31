package highs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// deadlineMargin は制限時間のあとに待つ余裕（LP の読み込みと解の書き出しの分）。
// 旧 workerSolver.ts には締切が無かったため、ここで決める。
const deadlineMargin = 30 * time.Second

// Solver は HiGHS の実行ファイルを子プロセスとして呼んで、割り当ての整数計画を解く。
type Solver struct {
	// Path は HiGHS の実行ファイル（HIGHS_PATH）
	Path string
}

// Solve は割り当てを求める。状態は 'Optimal' か 'Time limit reached' のときだけ成功で、
// それ以外と、時間切れで解がない場合は error になる。
func (s *Solver) Solve(ctx context.Context, in domain.SolveInput, o domain.SolveOptions) (domain.SolveResult, error) {
	if s.Path == "" {
		return domain.SolveResult{}, errors.New("solver is not configured")
	}
	lp, vars := BuildLP(in, o)
	if len(vars) == 0 {
		return domain.SolveResult{Assignments: []domain.Pair{}, Status: "Optimal", Objective: 0}, nil
	}
	limit := o.TimeLimitSeconds
	if limit <= 0 {
		limit = defaultLimit
	}

	// LP・オプション・結果は一時ディレクトリに置き、終わったら消す。/tmp が書けない環境では、ここで止まる
	dir, err := os.MkdirTemp("", "highs-")
	if err != nil {
		return domain.SolveResult{}, fmt.Errorf("highs: cannot create a temp dir (is /tmp writable?): %w", err)
	}
	defer os.RemoveAll(dir)
	modelPath := filepath.Join(dir, "model.lp")
	optionsPath := filepath.Join(dir, "options.txt")
	solutionPath := filepath.Join(dir, "solution.txt")
	if err := os.WriteFile(modelPath, []byte(lp), 0o600); err != nil {
		return domain.SolveResult{}, fmt.Errorf("highs: write model: %w", err)
	}
	options := fmt.Sprintf("time_limit = %d\nmip_rel_gap = 0.01\nthreads = 1\noutput_flag = false\n", limit)
	if err := os.WriteFile(optionsPath, []byte(options), 0o600); err != nil {
		return domain.SolveResult{}, fmt.Errorf("highs: write options: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(limit)*time.Second+deadlineMargin)
	defer cancel()
	// 引数は固定の形（シェルは通さない）。環境変数は渡さない（秘密を子に渡さないため）
	args := []string{"--model_file", modelPath, "--options_file", optionsPath, "--solution_file", solutionPath}
	cmd := exec.CommandContext(ctx, s.Path, args...) // #nosec G204 -- 実行ファイルは設定（HIGHS_PATH）、引数は上で作った一時ディレクトリの中だけ。要求の値は入らない
	cmd.Dir = dir
	cmd.Env = []string{}
	cmd.WaitDelay = 5 * time.Second
	var output tail
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return domain.SolveResult{}, errors.New("ソルバーが制限時間内に終わりませんでした")
		}
		return domain.SolveResult{}, fmt.Errorf("highs: run failed: %w: %s", err, output.String())
	}
	data, err := os.ReadFile(solutionPath) // #nosec G304 -- 上で作った一時ディレクトリの中の固定の名前
	if err != nil {
		return domain.SolveResult{}, fmt.Errorf("highs: no solution file: %w", err)
	}
	return parseSolution(data, vars)
}

// parseSolution は HiGHS の解のファイル（--solution_file の既定の形）を読む
func parseSolution(data []byte, vars []Var) (domain.SolveResult, error) {
	var status, objectiveText string
	feasible := false
	values := map[string]float64{}
	columns := 0 // 「# Columns N」の後に続く列の数（残り）
	lines := strings.Split(string(data), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if columns > 0 {
			columns--
			f := strings.Fields(line)
			if len(f) < 2 {
				return domain.SolveResult{}, fmt.Errorf("highs: bad solution line %q", line)
			}
			val, err := strconv.ParseFloat(f[1], 64)
			if err != nil {
				return domain.SolveResult{}, fmt.Errorf("highs: bad solution value %q: %w", line, err)
			}
			values[f[0]] = val
			continue
		}
		switch {
		case line == "Model status":
			for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "" {
				i++
			}
			if i+1 < len(lines) {
				i++
				status = strings.TrimSpace(lines[i])
			}
		case line == "Feasible":
			feasible = true
		case objectiveText == "" && strings.HasPrefix(line, "Objective "):
			objectiveText = strings.TrimSpace(strings.TrimPrefix(line, "Objective "))
		case strings.HasPrefix(line, "# Columns "):
			n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "# Columns ")))
			if err != nil {
				return domain.SolveResult{}, fmt.Errorf("highs: bad solution header %q: %w", line, err)
			}
			columns = n
		}
	}

	// 失敗（解なし・不能など）と時間切れで解がない場合は、旧と同じ文面の error（解なしを「割り当てなし」と見せない）
	if (status != "Optimal" && status != "Time limit reached") || !feasible {
		return domain.SolveResult{}, fmt.Errorf("ソルバーが解を得られませんでした: %s", status)
	}
	objective, err := strconv.ParseFloat(objectiveText, 64)
	if err != nil {
		return domain.SolveResult{}, fmt.Errorf("highs: bad objective %q: %w", objectiveText, err)
	}
	assignments := []domain.Pair{}
	for _, v := range vars {
		if values[v.Name] > 0.5 {
			assignments = append(assignments, domain.Pair{UserID: v.UserID, SlotID: v.SlotID})
		}
	}
	return domain.SolveResult{Assignments: assignments, Status: status, Objective: objective}, nil
}

// tail は出力の末尾だけを残す（エラーの説明に使う。大きくしない）
type tail struct{ b []byte }

const tailMax = 4096

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > tailMax {
		t.b = t.b[len(t.b)-tailMax:]
	}
	return len(p), nil
}

func (t *tail) String() string { return strings.TrimSpace(string(t.b)) }
