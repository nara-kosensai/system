package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"
	privacyapp "github.com/fumikun/hr/services/system/internal/privacy/app"
)

// accountWithdrawer は退会の呼び出しを accounts に送る。人が Kosensai ID になければ、退会済みとして nil。
type accountWithdrawer struct{ C *accountsclient.Client }

var _ privacyapp.AccountWithdrawer = accountWithdrawer{}

// WithdrawAccount は Kosensai ID で人を退会させる（冪等）。
func (a accountWithdrawer) WithdrawAccount(ctx context.Context, person uuid.UUID) error {
	err := a.C.WithdrawAccount(ctx, person)
	if errors.Is(err, accountsclient.ErrNotFound) {
		return nil
	}
	return err
}
