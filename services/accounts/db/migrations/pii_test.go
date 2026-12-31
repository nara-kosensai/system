package migrations_test

import (
	"testing"

	"github.com/fumikun/hr/libs/go/platform/piiclass"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/services/accounts/db/migrations"
)

// すべての列が個人情報の分類（pii_columns.txt）に載っている（01-FR-20）。
func TestEveryColumnIsClassified(t *testing.T) {
	pool := testdb.NewWith(t, migrations.FS)
	piiclass.Check(t, pool, "../pii_columns.txt")
}
