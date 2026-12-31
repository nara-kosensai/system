// Package archtest はモジュールの境界を検査する（01-FR-01, 01-FR-02）。
//
//   - internal/<module>/domain は標準ライブラリと、同じモジュールの domain だけを import できる
//   - internal/<module>/... が別のモジュールを使うときは、相手の internal/<other>/port だけを import できる
//   - idSide（Kosensai ID のすべてのモジュール）は、このサービスの他の idSide と libs/go の部品だけを import できる。KOS のモジュールは持たない
//   - libs/go の部品（platform・audit など）は、domain 以外からはどこでも使える。internal/app・internal/api・internal/migration は組み立て役なので対象外
package archtest

import (
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
)

const modPrefix = "github.com/fumikun/hr/services/accounts/internal/"

// 境界の検査の対象外（組み立て役）
var exempt = map[string]bool{"app": true, "api": true, "migration": true, "archtest": true}

// shared は横断の基盤（どのモジュールからも使える）。Kosensai ID では空
var shared = map[string]bool{}

// idSide は Kosensai ID（services/accounts）のモジュールの全部。KOS の機能を import できない
// （KOS とのつなぎは、KOS 側が公開する API を使う。このサービスには KOS の機能がない）。
// 新しいモジュールを足したら、ここに入れる（入れないと、ID の側の境界の検査から外れる）
var idSide = map[string]bool{"identity": true, "totp": true, "oidc": true, "saml": true, "buddycom": true, "authz": true, "fedcm": true}

type pkg struct {
	ImportPath string
	Imports    []string
	Standard   bool
}

// Violations は規則に反する import を返す。std はその import が標準ライブラリかを返す。
func Violations(pkgs []pkg, std func(string) bool) []string {
	var out []string
	for _, p := range pkgs {
		mod, rest, ok := moduleOf(p.ImportPath)
		if !ok || exempt[mod] {
			continue
		}
		isDomain := rest == "domain" || strings.HasPrefix(rest, "domain/")
		for _, imp := range p.Imports {
			if isDomain {
				if std(imp) {
					continue
				}
				if m, r, ok := moduleOf(imp); ok && m == mod && (r == "domain" || strings.HasPrefix(r, "domain/")) {
					continue
				}
				out = append(out, fmt.Sprintf("%s: domain は %s を import できません", p.ImportPath, imp))
				continue
			}
			m, r, ok := moduleOf(imp)
			if !ok || m == mod || shared[m] {
				continue
			}
			if exempt[m] {
				out = append(out, fmt.Sprintf("%s: 組み立て役の %s を import できません", p.ImportPath, imp))
				continue
			}
			if r != "port" && !strings.HasPrefix(r, "port/") {
				out = append(out, fmt.Sprintf("%s: 別のモジュールは port 経由で使ってください（%s）", p.ImportPath, imp))
				continue
			}
			if idSide[mod] && !idSide[m] {
				out = append(out, fmt.Sprintf("%s: Kosensai ID 側のモジュールは KOS の %s を import できません（つなぎは internal/app に置く）", p.ImportPath, imp))
			}
		}
	}
	return out
}

func moduleOf(path string) (mod, rest string, ok bool) {
	if !strings.HasPrefix(path, modPrefix) {
		return "", "", false
	}
	mod, rest, _ = strings.Cut(strings.TrimPrefix(path, modPrefix), "/")
	return mod, rest, true
}

func TestModuleBoundaries(t *testing.T) {
	out, err := exec.Command("go", "list", "-json", "github.com/fumikun/hr/services/accounts/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	var pkgs []pkg
	for {
		var p pkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	stdOut, err := exec.Command("go", "list", "std").Output()
	if err != nil {
		t.Fatal(err)
	}
	std := map[string]bool{}
	for _, s := range strings.Fields(string(stdOut)) {
		std[s] = true
	}
	for _, v := range Violations(pkgs, func(s string) bool { return std[s] }) {
		t.Error(v)
	}
}

// 規則そのものの検査（モジュールがまだ少ないうちも、規則が効くことを確かめる）
func TestRules(t *testing.T) {
	std := func(s string) bool { return !strings.Contains(s, ".") }
	libs := "github.com/fumikun/hr/libs/go/"
	p := func(path string, imps ...string) pkg { return pkg{ImportPath: modPrefix + path, Imports: imps} }
	pkgs := []pkg{
		p("identity/domain", "time", modPrefix+"identity/domain"),    // OK
		p("identity/domain/x", "github.com/jackc/pgx/v5"),            // NG: 外部
		p("identity/domain/y", modPrefix+"identity/adapter/out"),     // NG: 外側の層
		p("identity/domain/w", libs+"platform/tx"),                   // NG: domain は共通の部品も使えない
		p("identity/app", modPrefix+"totp/port", libs+"platform/tx"), // OK
		p("identity/adapter/out/pg", libs+"platform/tx"),             // OK
		p("totp/app", modPrefix+"identity/app"),                      // NG: 相手の port 以外
		p("app", modPrefix+"identity/app"),                           // OK: 組み立て役は対象外
		p("identity/adapter/in", modPrefix+"app"),                    // NG: 組み立て役
		p("identity/app", modPrefix+"directory/port"),                // NG: idSide から KOS の機能（このサービスにない）
	}
	if v := Violations(pkgs, std); len(v) != 6 {
		t.Fatalf("%d 件: %v", len(v), v)
	}
}
