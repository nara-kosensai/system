package app

import (
	"os"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/fumikun/hr/services/accounts/internal/authz/port"
)

// 認可の表（01-FR-06）: 仕様のすべてのオペレーションに x-authz があり、その操作が port.Actions にあり、
// 組み立ての規則（OpRules）にも入っていること。仕様から外れた規則や、規則のない操作を見つける。
func TestAuthzMatrixCoversEveryOperation(t *testing.T) {
	raw, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	rules, err := ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for a := range port.Actions {
		known[a] = true
	}
	var ops []string
	for path, methods := range doc.Paths {
		for method, v := range methods {
			op, isOp := v.(map[string]any)
			if !isOp {
				continue // parameters など、オペレーションでないもの
			}
			id, _ := op["operationId"].(string)
			if id == "" {
				t.Errorf("%s %s: operationId がない", method, path)
				continue
			}
			// oapi-codegen は操作名の先頭を大文字にした名前で規則を引く（厳格な応答の関数の名前）
			name := strings.ToUpper(id[:1]) + id[1:]
			ops = append(ops, name)
			if _, ok := op["x-authz"]; !ok {
				t.Errorf("%s: x-authz がない（%s %s）", name, method, path)
				continue
			}
			if _, ok := rules[name]; !ok {
				t.Errorf("%s: 組み立ての規則がない", name)
			}
		}
	}
	sort.Strings(ops)
	if len(ops) == 0 {
		t.Fatal("仕様にオペレーションがない")
	}
	for id, r := range rules {
		if !r.Public && !known[r.Action] {
			t.Errorf("%s: 未知の操作 %q", id, r.Action)
		}
	}
}
