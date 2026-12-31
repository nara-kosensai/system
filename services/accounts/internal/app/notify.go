package app

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
)

// personMailer は、本人にメールで知らせる（KOS の受信箱は使わない。Kosensai ID は KOS に依存しない）。
// 宛先は人のメール。送れなかったときは、操作を失敗させず、記録だけ残す（重要な項目の通知は、操作の記録が正）。
type personMailer struct {
	people idapp.Store
	mail   idapp.Mailer
	log    *slog.Logger
}

// Notify は本人に項目を送る（05-FR-17）
func (n personMailer) Notify(ctx context.Context, person uuid.UUID, title, body string) error {
	p, err := n.people.PersonByID(ctx, person)
	if err != nil {
		return err
	}
	if p.Anonymised() || n.mail == nil {
		return nil
	}
	if err := n.mail.Send(ctx, p.Email, title, body); err != nil {
		n.log.ErrorContext(ctx, "identity: notify mail", "err", err)
	}
	return nil
}
