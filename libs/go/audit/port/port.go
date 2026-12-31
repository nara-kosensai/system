// Package port は操作履歴（SPEC-09 §4-5）を書くためのインターフェース。
package port

import (
	"context"

	"github.com/google/uuid"
)

// Event は操作履歴の1件。Changes には変更した項目の名前など、個人情報を含まない要約を入れる。
type Event struct {
	ActorPersonID  uuid.UUID // なければ uuid.Nil
	ActorSessionID uuid.UUID
	Action         string // 例: identity.passkey.register
	ResourceKind   string
	ResourceID     string
	Result         string // success | denied | error
	Reason         string
	RequestID      string
	IP             string // /24（IPv6 は /48）に丸めて保存する
	Changes        map[string]any
}

// Recorder は操作履歴を書く。トランザクションの中なら同じトランザクションで書く（09-FR-40）。
type Recorder interface {
	Record(ctx context.Context, e Event) error
}
