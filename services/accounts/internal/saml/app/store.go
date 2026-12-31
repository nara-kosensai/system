// Package app は SAML の IdP のユースケース（SPEC-08 08-FR-01〜11・20〜25・40）。
package app

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Store は永続化の口。実装は adapter/out/pg。
type Store interface {
	SPs(ctx context.Context) ([]SP, error)
	// SP は1件（なければ nil）
	SP(ctx context.Context, id uuid.UUID) (*SP, error)
	// SPByEntityID は1件（なければ nil。無効化したものも返す）
	SPByEntityID(ctx context.Context, entityID string) (*SP, error)
	InsertSP(ctx context.Context, sp SP) error
	UpdateSP(ctx context.Context, sp SP) error

	// MarkSeen は AuthnRequest の ID を記録する。新しければ true（同じ ID が見えていれば false）
	MarkSeen(ctx context.Context, spID uuid.UUID, requestID string, at time.Time) (bool, error)
	// MarkRequestAnswered は応答を返したことを記録する。まだ返していなければ true（08-FR-09）
	MarkRequestAnswered(ctx context.Context, spID uuid.UUID, requestID string, at time.Time) (bool, error)

	// ActiveKey は現役の署名鍵（なければ nil）
	ActiveKey(ctx context.Context) (*SigningKey, error)
	// NextKeys は次の署名鍵（ローテーションの準備中のもの）
	NextKeys(ctx context.Context) ([]SigningKey, error)
	// CreateActiveKey は現役の鍵がなければ作る。同時に作られないよう、トランザクションの中でロックする。
	// 既にあれば、その鍵を返して created は偽
	CreateActiveKey(ctx context.Context, k SigningKey) (active *SigningKey, created bool, err error)
	// Keys は全部の鍵（作った順）。秘密鍵は封じたまま
	Keys(ctx context.Context) ([]SigningKey, error)
	// InsertNextKey は準備中の鍵を作る。準備中の鍵が既にあれば ErrConflict（一度に一つ）
	InsertNextKey(ctx context.Context, k SigningKey) error
	// DeleteNextKey は準備中の鍵を捨てる。捨てたら true
	DeleteNextKey(ctx context.Context) (bool, error)
	// ActivateNextKey は現役の鍵を retired にし、準備中の鍵を現役にする。準備中の鍵がなければ false
	ActivateNextKey(ctx context.Context) (bool, error)
	// ClaimCertNotice は期限の通知を記録する。同じ鍵・同じ日数で既にあれば false（08-FR-41）
	ClaimCertNotice(ctx context.Context, keyID uuid.UUID, days int, at time.Time) (bool, error)

	InsertPending(ctx context.Context, p Pending) error
	// Pending は1件（なければ nil）
	Pending(ctx context.Context, id uuid.UUID) (*Pending, error)
	// BindPending は最初に開いた本人を入れる（まだ入っていなければ）
	BindPending(ctx context.Context, id, personID uuid.UUID) error
	// MarkPendingDenied は拒否の理由を入れる。最初の一回だけ true
	MarkPendingDenied(ctx context.Context, id uuid.UUID, reason string) (bool, error)
	MarkPendingAnswered(ctx context.Context, id uuid.UUID, at time.Time) error

	// Cleanup は期限の切れた AuthnRequest の ID（10分より前）と保留の要求を消す
	Cleanup(ctx context.Context, now time.Time) error
}
