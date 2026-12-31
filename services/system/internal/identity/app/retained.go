package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// ErrRetainedEmpty は、休眠の対象でない人が一人もいないとき（空の一覧は accounts が受けないので送らない）。
var ErrRetainedEmpty = errors.New("identity: no retained persons to send")

// RetainedPusher は、「まだ使う」人の一覧を accounts に送る（accounts の PUT /internal/accounts/retained）。
type RetainedPusher interface {
	PutRetained(ctx context.Context, generatedAt time.Time, personIDs []uuid.UUID) error
}

// RetainedPush は送った一覧の中身（次の年度の番号と人数）
type RetainedPush struct {
	FiscalYear uuid.UUID
	Number     int
	Count      int
}

// PushRetained は、次の年度（作成中の年度のうち番号の小さいもの）について、休眠の対象でない人の全体の一覧を作って、accounts に送る（03-FR-72）。
// 一覧の決め方は、年度末の休眠の決めた方の補集合（RetainedPersons）。次の年度が作成中でなければ送らない（ErrNotFound）。
// 人の表と所属の表を読むので、行レベルセキュリティを迂回して読む（システムの仕事。人の認可ではない）。
// 読んだあとに送る（送る間は tx を開いたままにしない）。
func (s *Service) PushRetained(ctx context.Context, p RetainedPusher) (RetainedPush, error) {
	now := s.Clock.Now()
	var out RetainedPush
	var ids []uuid.UUID
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		return tx.Bypass(ctx, func(ctx context.Context) error {
			var err error
			out.FiscalYear, out.Number, err = s.Store.NextPreparingFiscalYear(ctx)
			if err != nil {
				return err
			}
			ids, err = s.Store.RetainedPersons(ctx, out.FiscalYear, now)
			return err
		})
	})
	if err != nil {
		return RetainedPush{}, err
	}
	if len(ids) == 0 {
		return RetainedPush{}, ErrRetainedEmpty
	}
	if err := p.PutRetained(ctx, now, ids); err != nil {
		return RetainedPush{}, err
	}
	out.Count = len(ids)
	return out, nil
}
