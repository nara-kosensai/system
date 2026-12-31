// Package migrations は goose の SQL マイグレーションを埋め込む（Kosensai ID の DB）。
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
