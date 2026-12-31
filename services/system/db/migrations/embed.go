// Package migrations は goose の SQL マイグレーションを埋め込む。
//
// 00001_baseline.sql は、移行前の Drizzle のマイグレーション（0000〜0017）を順につないだもの（SPEC-02 §5-1）。
// 以降の変更はすべてここに goose の形式で書く。
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
