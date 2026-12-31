// Package listen は PostgreSQL の LISTEN を、プールとは別の専用の接続で待つ（16-FR-31）。
// 切れたらつなぎ直す。複数台のサーバーで、ほかの台の変更を各台の画面に届けるために使う。
package listen

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Run は channel を LISTEN し、通知を受けるたびに onNotify を呼ぶ。ctx が終わるまで続ける。
// LISTEN が始まるたびに onConnect を呼ぶ（切れている間の通知を取りこぼしたかもしれないので、画面は取り直す）。
// つなぎ直しは 0.5 秒から倍にして、最大 10 秒。
func Run(ctx context.Context, pool *pgxpool.Pool, channel string, log *slog.Logger, onConnect func(), onNotify func(payload string)) {
	backoff := 500 * time.Millisecond
	for ctx.Err() == nil {
		connected, err := once(ctx, pool, channel, onConnect, onNotify)
		if ctx.Err() != nil {
			return
		}
		if connected {
			backoff = 500 * time.Millisecond
		}
		if log != nil {
			log.Warn("listen: LISTEN が切れました。つなぎ直します", "channel", channel, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 10*time.Second {
			backoff *= 2
		}
	}
}

// once は一度つないで通知を待つ。LISTEN が始まったかと、切れた理由を返す。
func once(ctx context.Context, pool *pgxpool.Pool, channel string, onConnect func(), onNotify func(string)) (bool, error) {
	pc, err := pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	// LISTEN したつなぎはプールに戻さない（ほかの要求に LISTEN が残らないように）
	conn := pc.Hijack()
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		return false, err
	}
	onConnect()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return true, err
		}
		onNotify(n.Payload)
	}
}
