package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// SessionAuthTime はセッションの本人確認の時刻（最初の要素の時刻）。SAML の AuthnInstant に使う（08-FR-08）。
func (s *Service) SessionAuthTime(ctx context.Context, sessionID uuid.UUID) (time.Time, error) {
	row, err := s.Store.SessionByID(ctx, sessionID)
	if err != nil {
		return time.Time{}, err
	}
	return row.AuthTime, nil
}

// RaiseSession は、本人が今しがた登録した2つ目の要素（パスキー・認証アプリ）を、今のログインのセッションに足す。
// 登録の要素の持ち主であることは登録のときに確かめてあるので、ログイン中（完全なセッション）の本人の要求だけで使う。
// トークンは作り直し、新しいトークンを返す（呼び出し側は Cookie を入れ替える。03-FR-52）。
func (s *Service) RaiseSession(ctx context.Context, pr *port.Principal, f domain.Factor, m Meta) (string, error) {
	if pr == nil || (f != domain.FactorPasskey && f != domain.FactorTOTP) {
		return "", domain.ErrLoginFailed
	}
	return s.addFactor(ctx, pr, f, m)
}
