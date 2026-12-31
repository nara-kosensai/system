// Package idgen は識別子（UUID v7）を作る（01-FR-17）。
package idgen

import "github.com/google/uuid"

// Generator は新しい ID を返す。
type Generator interface{ New() uuid.UUID }

// V7 は時刻順に並ぶ UUID v7 を返す。
type V7 struct{}

func (V7) New() uuid.UUID { return uuid.Must(uuid.NewV7()) }
