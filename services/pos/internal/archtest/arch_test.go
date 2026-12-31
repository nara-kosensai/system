// Package archtest はモジュールの境界を検査する（01-FR-01, 01-FR-02）。
//
//   - internal/pos/domain は標準ライブラリだけを import できる
//   - internal/pos は、組み立て役（internal/app・internal/api）と設定を import しない
//   - services/pos は、ほかのサービス（services/system・services/accounts）を import しない（つなぎは DB とイベント）
package archtest

import (
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
)

const (
	root   = "github.com/fumikun/hr/services/"
	module = root + "pos/"
)

type pkg struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

// violation は from が imp を import してよくない理由を返す（よければ空）。
func violation(from, imp string) string {
	if strings.HasPrefix(imp, root) && !strings.HasPrefix(imp, module) {
		return "ほかのサービスは import できません（DB とイベントでつなぐ）"
	}
	rest, ok := strings.CutPrefix(from, module+"internal/pos/")
	if !ok {
		return ""
	}
	if rest == "domain" && strings.Contains(strings.SplitN(imp, "/", 2)[0], ".") {
		return "domain は標準ライブラリだけに依存する"
	}
	if strings.HasPrefix(imp, module) && !strings.HasPrefix(imp, module+"internal/pos/") {
		return "組み立て役と設定は import できません"
	}
	return ""
}

func TestBoundaries(t *testing.T) {
	out, err := exec.Command("go", "list", "-json", module+"...").Output()
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	n := 0
	for {
		var p pkg
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		n++
		for _, imp := range p.Imports {
			if v := violation(p.ImportPath, imp); v != "" {
				t.Errorf("%s → %s: %s", p.ImportPath, imp, v)
			}
		}
		for _, imp := range append(p.TestImports, p.XTestImports...) {
			if strings.HasPrefix(imp, root) && !strings.HasPrefix(imp, module) {
				t.Errorf("%s の試験 → %s: ほかのサービスは import できません", p.ImportPath, imp)
			}
		}
	}
	if n < 5 {
		t.Fatalf("パッケージが少なすぎる: %d", n)
	}
}

// 規則そのものの検査
func TestRules(t *testing.T) {
	for _, tc := range []struct {
		from, imp string
		ng        bool
	}{
		{module + "internal/app", root + "system/internal/identity/port", true},
		{module + "internal/pos/domain", "time", false},
		{module + "internal/pos/domain", "github.com/google/uuid", true},
		{module + "internal/pos/app", module + "internal/app", true},
		{module + "internal/pos/app", module + "internal/pos/domain", false},
		{module + "internal/pos/app", "github.com/fumikun/hr/libs/go/platform/tx", false},
	} {
		if got := violation(tc.from, tc.imp) != ""; got != tc.ng {
			t.Errorf("%s → %s: %v", tc.from, tc.imp, got)
		}
	}
}
