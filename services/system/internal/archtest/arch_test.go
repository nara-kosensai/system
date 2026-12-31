// Package archtest はモジュールの境界を検査する（01-FR-01, 01-FR-02）。
//
//   - internal/<module>/domain は標準ライブラリと、同じモジュールの domain と、sharedDomain（POS と共通の純粋な決まり）だけを import できる
//   - internal/<module>/... が別のモジュールを使うときは、相手の internal/<other>/port だけを import できる
//   - Kosensai ID（services/accounts）に移した機能（movedToAccounts）は、KOS に置けず、import もできない（ID の表と鍵を KOS が持たないように）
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

const modPrefix = "github.com/fumikun/hr/services/system/internal/"

// 境界の検査の対象外（組み立て役）
var exempt = map[string]bool{"app": true, "api": true, "migration": true, "archtest": true}

// shared は横断の基盤（どのモジュールからも使える。以前の platform と同じ扱い）。retention は各モジュールの消去口（Purger）の型を持つ
var shared = map[string]bool{"retention": true}

// movedToAccounts は Kosensai ID に移した機能（TOTP・OIDC の Provider・SAML の IdP。KOSENSAI_ID_PLAN.md §5 の 2）。
// KOS が RP として使うのは OIDC の API（認可・トークン・ログアウト）だけで、Provider や鍵は持たない
var movedToAccounts = map[string]bool{"totp": true, "oidc": true, "saml": true}

// sharedDomain は domain が使える共通の部品。標準ライブラリだけに依存する、POS（services/pos）と共通のセッションの決まりだけ
const sharedDomain = "github.com/fumikun/hr/libs/go/rp/session"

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
		if movedToAccounts[mod] {
			out = append(out, fmt.Sprintf("%s: Kosensai ID に移した機能は KOS に置けません（services/accounts にある）", p.ImportPath))
			continue
		}
		isDomain := rest == "domain" || strings.HasPrefix(rest, "domain/")
		for _, imp := range p.Imports {
			if isDomain {
				if std(imp) || imp == sharedDomain {
					continue
				}
				if m, r, ok := moduleOf(imp); ok && m == mod && (r == "domain" || strings.HasPrefix(r, "domain/")) {
					continue
				}
				out = append(out, fmt.Sprintf("%s: domain は %s を import できません", p.ImportPath, imp))
				continue
			}
			m, r, ok := moduleOf(imp)
			if ok && movedToAccounts[m] {
				out = append(out, fmt.Sprintf("%s: Kosensai ID に移した %s は import できません（使うときは、その API を呼ぶ）", p.ImportPath, imp))
				continue
			}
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
	out, err := exec.Command("go", "list", "-json", "github.com/fumikun/hr/services/system/...").Output()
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
		p("documents/domain", "time", modPrefix+"documents/domain/rules"),  // OK
		p("documents/domain/x", "github.com/jackc/pgx/v5"),                 // NG: 外部
		p("documents/domain/y", modPrefix+"documents/adapter/out"),         // NG: 外側の層
		p("documents/domain/w", libs+"platform/tx"),                        // NG: domain は共通の部品も使えない
		p("documents/app", modPrefix+"directory/port", libs+"platform/tx"), // OK
		p("documents/adapter/out/pg", modPrefix+"retention"),               // OK: 横断の基盤
		p("documents/app/z", modPrefix+"directory/app"),                    // NG: port 以外
		p("documents/adapter/in", modPrefix+"app"),                         // NG: 組み立て役
		p("identity/domain", libs+"rp/session"),                            // OK: 共通のセッションの決まり
		p("app", modPrefix+"documents/app"),                                // OK: 対象外
		p("identity/app", modPrefix+"identity/port", libs+"audit/port"),    // OK: identity の中と共通の部品の audit
		p("oidc/app"),                            // NG: 移した機能を KOS に戻す（パッケージ）
		p("identity/app", modPrefix+"saml/port"), // NG: 移した機能を import する
	}
	if v := Violations(pkgs, std); len(v) != 7 {
		t.Fatalf("%d 件: %v", len(v), v)
	}
}
