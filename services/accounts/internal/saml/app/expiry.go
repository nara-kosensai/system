package app

import (
	"context"
	"fmt"

	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
)

// NotifyExpiry は現役の署名鍵の期限を、管理者へ知らせる（08-FR-41）。
// 期限の CertNoticeDays 日前に、鍵ごと・日数ごとに一度だけ送る（記録を先に取るので、何度動いても重複しない）。
// 送った件数を返す。宛先と通知の口が入っていなければ何もしない。
func (s *Service) NotifyExpiry(ctx context.Context) (int, error) {
	if s.Admins == nil || s.Notify == nil {
		return 0, nil
	}
	row, err := s.Store.ActiveKey(ctx)
	if err != nil || row == nil {
		return 0, err
	}
	now := s.now()
	sent := 0
	for _, days := range domain.CertNoticeDays {
		if now.Before(row.NotAfter.AddDate(0, 0, -days)) {
			continue
		}
		err := s.Runner.Run(ctx, func(ctx context.Context) error {
			ok, err := s.Store.ClaimCertNotice(ctx, row.ID, days, now)
			if err != nil || !ok {
				return err
			}
			admins, err := s.Admins.ActiveAdmins(ctx)
			if err != nil {
				return err
			}
			title := fmt.Sprintf("SAML の署名証明書の期限まで %d 日です", days)
			body := fmt.Sprintf("Buddycom の SSO 用の署名証明書の期限は %s です。管理画面の SAML 欄で鍵を更新してください（準備 → メタデータのダウンロード → コンソールへの反映 → 切り替え）。",
				row.NotAfter.In(domain.JST).Format("2006年1月2日"))
			for _, a := range admins {
				if err := s.Notify.Notify(ctx, a, title, body); err != nil {
					return err
				}
			}
			sent++
			return nil
		})
		if err != nil {
			return sent, err
		}
	}
	return sent, nil
}
