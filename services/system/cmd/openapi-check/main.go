// openapi-check は、OpenAPI のすべてのオペレーションが x-authz（認可の宣言）を持つことを確かめる（01-FR-06）。
// 宣言のないオペレーションがあれば、終了コード1で一覧を出す。go generate の最初に走る。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	relpolicy "github.com/fumikun/hr/services/system/internal/authz"
	authz "github.com/fumikun/hr/services/system/internal/authz/port"
)

var methods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true, "trace": true}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: openapi-check <openapi.yaml>")
		os.Exit(2)
	}
	// 仕様書は <モジュール>/api/openapi.yaml にある
	mod, err := os.ReadFile(filepath.Join(filepath.Dir(os.Args[1]), "..", "go.mod")) // #nosec G304 G703 -- 開発用の道具。運用者が渡す仕様書の隣の go.mod を読む
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := CheckToolchain(mod, runtime.Version()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b, err := os.ReadFile(os.Args[1]) // #nosec G304 G703 -- 開発用の道具。運用者が渡す仕様書を読む
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	probs, err := Check(b)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(probs) > 0 {
		fmt.Fprintln(os.Stderr, "x-authz のないオペレーションがあります（SPEC-09）:")
		for _, p := range probs {
			fmt.Fprintln(os.Stderr, "  -", p)
		}
		os.Exit(1)
	}
}

// Check は問題の一覧を返す。
func Check(spec []byte) ([]string, error) {
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		return nil, err
	}
	var probs []string
	for path, ops := range doc.Paths {
		for m, raw := range ops {
			if !methods[m] {
				continue
			}
			op, _ := raw.(map[string]any)
			v, ok := op["x-authz"]
			switch a := v.(type) {
			case string:
				if a != "public" {
					probs = append(probs, fmt.Sprintf("%s %s: x-authz の文字列は public だけです", m, path))
				}
			case map[string]any:
				if s, _ := a["action"].(string); s == "" {
					probs = append(probs, fmt.Sprintf("%s %s: x-authz.action がありません", m, path))
				} else if _, ok := authz.Actions[s]; ok {
					// 資源は書いていてもよい（資源を使うのは関係に基づく操作だけ）
				} else if _, ok := relpolicy.Policies[s]; ok {
					if res, _ := a["resource"].(string); res == "" || !strings.Contains(path, "{"+res+"}") {
						probs = append(probs, fmt.Sprintf("%s %s: 関係に基づく操作 %q は、パスにある resource が要ります", m, path, s))
					}
				} else {
					probs = append(probs, fmt.Sprintf("%s %s: x-authz.action %q は internal/authz/port も internal/authz にありません", m, path, s))
				}
			default:
				if !ok {
					probs = append(probs, fmt.Sprintf("%s %s: x-authz がありません", m, path))
				} else {
					probs = append(probs, fmt.Sprintf("%s %s: x-authz の形が不正です", m, path))
				}
			}
		}
	}
	sort.Strings(probs)
	return probs, nil
}
