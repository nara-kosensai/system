// Package piiclass は列の分類（SPEC-19 19-FR-60）を確かめる。
//
// 個人情報の列は、services/system/db/pii_columns.txt に「表.列 分類」で書く。分類は none（個人情報ではない）、
// pii（個人情報）、sensitive（要配慮個人情報）。古い migration は書き換えず、この台帳で分類する。
// 新しい列を足したら台帳にも足す。足し忘れ・消えた列の書き残しは、このテストが落ちる。
package piiclass

import (
	"path/filepath"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/testdb"
)

// TestEveryColumnIsClassified は services/system の台帳を確かめる（移行の間。Kosensai ID は services/accounts/db/pii_columns.txt で同じ検査をする）。
func TestEveryColumnIsClassified(t *testing.T) {
	pool := testdb.New(t, true)
	Check(t, pool, filepath.Join("..", "..", "..", "..", "services", "system", "db", "pii_columns.txt"))
}
