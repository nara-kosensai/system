package app

import (
	"context"
	"errors"
	"time"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// BootstrapClient は登録を二者承認を通さずに作る（運用者の CLI。`accounts oidc client add`）。
// 最初のクライアント（KOS の login と内部 API の service）だけに使う。秘密を持つ方式は作らず、private_key_jwt だけ受ける。
func (s *Service) BootstrapClient(ctx context.Context, in ClientInput) error {
	if err := validateClientInput(in); err != nil {
		return err
	}
	if in.Kind != domain.KindConfidential || in.AuthMethod != domain.AuthMethodJWT {
		return errors.New("bootstrap: only confidential clients with private_key_jwt are supported")
	}
	cl := toClient(in, time.Now())
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.Store.InsertClient(ctx, cl, "")
	})
}
