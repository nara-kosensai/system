// Package app は OpenID Connect の Provider の業務（SPEC-06）。
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// Service は OpenID Connect の Provider の業務をまとめる。
type Service struct {
	Store     Store
	Runner    *tx.PgxRunner
	Audit     auditport.Recorder
	Env       crypto.Envelope // 署名鍵と一度だけの秘密を封じる（ENC_KEYS_OIDC）。nil なら使えない（503）
	Dual      port.Dual
	Sessions  port.Sessions
	Directory port.Directory
	Ender     port.SessionEnder // RP 起点のログアウトで、人のセッションを終える（06-FR-40）
	// HTTP は Back-Channel Logout の送信に使う。nil なら、短いタイムアウトの既定の口（06-FR-41）
	HTTP   *http.Client
	Origin string // 発行者（iss）
	Now    func() time.Time
	Log    *slog.Logger
}

// Ready は署名鍵の封じ鍵があるか（なければ入口は 503 になる）。
func (s *Service) Ready() bool { return s.Env != nil }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// record は操作の記録を書く（トランザクションの中なら同じトランザクションで書く）。
func (s *Service) record(ctx context.Context, c port.Caller, action, result, reason, kind, id string, changes map[string]any) error {
	return s.Audit.Record(ctx, auditport.Event{
		ActorPersonID: c.PersonID, ActorSessionID: c.SessionID, Action: action, ResourceKind: kind,
		ResourceID: id, Result: result, Reason: reason, RequestID: c.RequestID, Changes: changes,
	})
}

// randomBytes は暗号学的に強い乱数を返す。
func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// codeHash は認可コードの保存用の SHA-256（06-FR-06。コードそのものは保存しない）。
func codeHash(code []byte) []byte {
	h := sha256.Sum256(code)
	return h[:]
}

// newID は新しい id（時刻順の UUID）。
func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// b64 は URL で安全な base64（パディングなし）。
func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// Cleanup は期限の切れた認可要求・認可コード・一度だけの秘密・古いトークンの記録を消す。
func (s *Service) Cleanup(ctx context.Context) error {
	return s.Store.Cleanup(ctx, s.now())
}

// IsNotFound は見つからないエラーかを返す（store の ErrNotFound）。
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
