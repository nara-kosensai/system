package app

import (
	"context"
	"errors"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/system/internal/buddycom/domain"
)

// ReencryptBatch は再暗号化の1回の件数（1トランザクションの行数）。
const ReencryptBatch = 200

// ReencryptResult は再暗号化の結果の件数。Failed が残っていれば、鍵が足りないか、壊れた行がある。
type ReencryptResult struct {
	Rewritten int
	Skipped   int // すでに新しい形、またはパスワードなし
	Failed    int // どちらの形でも開けなかった行（中身は記録しない）
}

// Reencrypt は旧い形（AES-256-GCM の IV|タグ|本文）の暗号文を、crypto.Envelope（用途 buddycom）に書き直す。
//
// 呼ばれたときだけ動く（サーバーの起動や定期の仕事では動かさない。`hr buddycom reencrypt`）。
// 何度動かしても安全（新しい形の行は触らない）。1回の実行は操作履歴に1件だけ残す。
// Hono がまだ buddycom の表を読んでいる間は、新しい形を読めないので、この処理を動かさない。
func (s *Service) Reencrypt(ctx context.Context, actor Actor) (ReencryptResult, error) {
	if s.Env == nil {
		return ReencryptResult{}, errors.New("buddycom: ENC_KEYS_BUDDYCOM is not set")
	}
	var res ReencryptResult
	after := ""
	for {
		var rows []StoredAccount
		err := s.Runner.Run(ctx, func(ctx context.Context) error {
			var err error
			rows, err = s.Store.LegacyPasswords(ctx, after, ReencryptBatch)
			if err != nil {
				return err
			}
			for _, r := range rows {
				if err := s.reencryptOne(ctx, r, &res); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return res, err
		}
		if len(rows) == 0 {
			break
		}
		after = rows[len(rows)-1].StudentNo
		if len(rows) < ReencryptBatch {
			break
		}
	}
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.record(ctx, actor, actReencrypt, "buddycom", "", map[string]any{
			"before": nil,
			"after":  map[string]any{"rewritten": res.Rewritten, "skipped": res.Skipped, "failed": res.Failed},
		})
	})
	return res, err
}

func (s *Service) reencryptOne(ctx context.Context, r StoredAccount, res *ReencryptResult) error {
	if len(r.PasswordEnc) == 0 {
		res.Skipped++
		return nil
	}
	if _, err := s.Env.Open(ctx, crypto.PurposeBuddycom, r.PasswordEnc); err == nil {
		res.Skipped++ // すでに新しい形
		return nil
	}
	if s.Legacy == nil {
		res.Failed++
		return nil
	}
	pw, err := domain.DecryptLegacy(s.Legacy, r.StudentNo, r.PasswordEnc)
	if err != nil {
		res.Failed++
		return nil
	}
	enc, err := s.sealPassword(ctx, r.StudentNo, pw)
	if err != nil {
		return err
	}
	ok, err := s.Store.ReplacePassword(ctx, r.StudentNo, r.PasswordEnc, enc)
	if err != nil {
		return err
	}
	if ok {
		res.Rewritten++
	} else {
		res.Skipped++ // 読んでいる間に変わった行は、そのままにする
	}
	return nil
}
