package pg

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
)

// Channel は通知を配る LISTEN/NOTIFY のチャンネル。
const Channel = "pos_events"

// wire は NOTIFY に載せる形（Hub が読む）。
type wire struct {
	ID   int64          `json:"id"`
	Shop uuid.UUID      `json:"shop"`
	Kind string         `json:"kind"`
	Data map[string]any `json:"data,omitempty"`
	At   time.Time      `json:"at"`
}

// Events は app.EventSink の実装。
type Events struct{ R *tx.PgxRunner }

var _ app.EventSink = (*Events)(nil)

func (e *Events) Publish(ctx context.Context, ev app.Event) error {
	q := e.R.Querier(ctx)
	data := ev.Data
	if data == nil {
		data = map[string]any{}
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `INSERT INTO pos_event (shop_id, kind, payload, at) VALUES ($1, $2, $3, $4) RETURNING id`,
		ev.ShopID, ev.Kind, payload, ev.At).Scan(&ev.ID); err != nil {
		return err
	}
	msg, err := json.Marshal(wire{ID: ev.ID, Shop: ev.ShopID, Kind: ev.Kind, Data: ev.Data, At: ev.At})
	if err != nil {
		return err
	}
	// トランザクションの中なら、コミットのときに届く
	_, err = q.Exec(ctx, `SELECT pg_notify($1, $2)`, Channel, string(msg))
	return err
}

func (e *Events) Since(ctx context.Context, shop uuid.UUID, after int64, limit int) ([]app.Event, error) {
	rows, err := e.R.Querier(ctx).Query(ctx, `SELECT id, shop_id, kind, payload, at FROM pos_event
WHERE shop_id = $1 AND id > $2 ORDER BY id LIMIT $3`, shop, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Event, error) {
		var ev app.Event
		var payload []byte
		if err := r.Scan(&ev.ID, &ev.ShopID, &ev.Kind, &payload, &ev.At); err != nil {
			return ev, err
		}
		return ev, json.Unmarshal(payload, &ev.Data)
	})
}

func (e *Events) Cleanup(ctx context.Context, before time.Time) error {
	_, err := e.R.Querier(ctx).Exec(ctx, `DELETE FROM pos_event WHERE at < $1`, before)
	return err
}

// Decode は NOTIFY の中身を通知に戻す。
func Decode(payload string) (app.Event, error) {
	var w wire
	if err := json.Unmarshal([]byte(payload), &w); err != nil {
		return app.Event{}, err
	}
	return app.Event{ID: w.ID, ShopID: w.Shop, Kind: w.Kind, Data: w.Data, At: w.At}, nil
}
