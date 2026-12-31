package piiclass

import (
	"bufio"
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// piiName は名前からの推定。分類のない列が、個人情報らしい名前なら台帳で落とす
var piiName = regexp.MustCompile(`(email|display_name|display_handle|affiliation|phone|birth|address|student|login_id|nickname|person_id|user_id|actor|author|invited_by|requested_by|approved_by|sent_by|started_by|created_by|drawn_by|owner_id|body)`)

// Check は、データベースの全部の列が台帳（registry のファイル）に分類されているかを確かめる（19-FR-60）。
// 台帳の書式は `表.列 none|pii|sensitive`。サービスごとに自分の台帳のパスを渡す。
func Check(t *testing.T, pool *pgxpool.Pool, registry string) {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT table_name || '.' || column_name FROM information_schema.columns
WHERE table_schema = 'public' AND table_name NOT LIKE 'goose%' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	reg := loadRegistry(t, registry)
	exists := map[string]bool{}
	var missing, stale, suspicious []string
	for _, c := range cols {
		exists[c] = true
		class, ok := reg[c]
		if !ok {
			missing = append(missing, c)
			continue
		}
		col := c[strings.Index(c, ".")+1:]
		if class == "none" && piiName.MatchString(col) {
			suspicious = append(suspicious, c)
		}
	}
	for k := range reg {
		if !exists[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	sort.Strings(suspicious)
	if len(missing) > 0 {
		t.Errorf("columns not classified in %s (add `table.column none|pii|sensitive`):\n  %s", registry, strings.Join(missing, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("%s lists columns that do not exist:\n  %s", registry, strings.Join(stale, "\n  "))
	}
	if len(suspicious) > 0 {
		t.Errorf("columns with a personal-looking name must not be none (use pii or sensitive, or rename): %s", strings.Join(suspicious, ", "))
	}
}

func loadRegistry(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path) // #nosec G304 -- テストの補助。台帳のパスはテストのコードが渡す
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("%s: bad line %q", path, line)
		}
		switch fields[1] {
		case "none", "pii", "sensitive":
		default:
			t.Fatalf("%s: unknown class %q on %q", path, fields[1], line)
		}
		out[fields[0]] = fields[1]
	}
	return out
}
