// Package pg は操作履歴を PostgreSQL に、ハッシュの連鎖つきで書く（09-FR-42）。
package pg

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// 連鎖の書き込みを1本に並べるアドバイザリーロックの鍵
const chainLock = 0x61756469 // "audi"

var genesis = make([]byte, 32)

// Recorder は port.Recorder の実装。
type Recorder struct {
	Runner tx.Runner
	Clock  clock.Clock
	IDs    idgen.Generator
}

func NewRecorder(r tx.Runner, c clock.Clock, ids idgen.Generator) *Recorder {
	return &Recorder{Runner: r, Clock: c, IDs: ids}
}

var _ port.Recorder = (*Recorder)(nil)

// canonical はハッシュに入る1件の本文。書く側（Record）と検証（Verifier）が同じ関数を通す。
type canonical struct {
	ID       string         `json:"id"`
	At       string         `json:"at"`
	Actor    string         `json:"actor"`
	Session  string         `json:"session"`
	Action   string         `json:"action"`
	Kind     string         `json:"kind"`
	Resource string         `json:"resource"`
	Result   string         `json:"result"`
	Reason   string         `json:"reason"`
	Request  string         `json:"request"`
	IP       string         `json:"ip"`
	Changes  map[string]any `json:"changes"`
}

// entry は DB の1行（または書こうとしている1件）の中身。空の主体は nil の id として扱う。
type entry struct {
	ID, Actor, Session, Action, Kind, Resource, Result, Reason, Request, IP string
	At                                                                      time.Time
	Changes                                                                 map[string]any
}

// hashOf は1件の本文からハッシュを作る。書く側と検証する側で、この関数だけを使う。
func hashOf(prev []byte, e entry) []byte {
	c := canonical{ID: e.ID, At: e.At.UTC().Format(time.RFC3339Nano), Actor: e.Actor, Session: e.Session, Action: e.Action, Kind: e.Kind,
		Resource: e.Resource, Result: e.Result, Reason: e.Reason, Request: e.Request, IP: e.IP, Changes: e.Changes}
	if c.Actor == "" {
		c.Actor = nilID
	}
	if c.Session == "" {
		c.Session = nilID
	}
	b, _ := json.Marshal(c) // map のキーは並べ替えられるので、同じ内容なら同じ JSON になる
	h := sha256.New()
	h.Write(prev)
	h.Write(b)
	return h.Sum(nil)
}

const nilID = "00000000-0000-0000-0000-000000000000"

func (r *Recorder) Record(ctx context.Context, e port.Event) error {
	return r.Runner.Run(ctx, func(ctx context.Context) error {
		t, _ := tx.From(ctx)
		if _, err := t.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, chainLock); err != nil {
			return err
		}
		prev := genesis
		if err := t.QueryRow(ctx, `SELECT hash FROM audit_event ORDER BY seq DESC LIMIT 1`).Scan(&prev); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		id := r.IDs.New()
		at := r.Clock.Now().UTC().Truncate(time.Microsecond)
		ip := prefix(e.IP)
		if e.Result == "" {
			e.Result = "success"
		}
		// 代理操作の中で、代理される人として起きた操作には、元の管理者を残す（管理者本人の操作には付けない）
		changes := e.Changes
		if a, ok := tx.ActorFrom(ctx); ok && a.Impersonator != uuid.Nil && e.ActorPersonID != a.Impersonator {
			changes = withImpersonator(e.Changes, a.Impersonator)
		}
		h := hashOf(prev, entry{ID: id.String(), At: at, Actor: e.ActorPersonID.String(), Session: e.ActorSessionID.String(),
			Action: e.Action, Kind: e.ResourceKind, Resource: e.ResourceID, Result: e.Result, Reason: e.Reason, Request: e.RequestID, IP: ip, Changes: changes})
		var changesJSON []byte
		if changes != nil {
			changesJSON, _ = json.Marshal(changes)
		}
		_, err := t.Exec(ctx, `INSERT INTO audit_event (id, at, actor_person_id, actor_session_id, action, resource_kind, resource_id,
		  result, reason, request_id, ip_prefix, changes, prev_hash, hash)
		  VALUES ($1, $2, nullif($3, '00000000-0000-0000-0000-000000000000')::uuid, nullif($4, '00000000-0000-0000-0000-000000000000')::uuid,
		  $5, nullif($6, ''), nullif($7, ''), $8, nullif($9, ''), nullif($10, ''), nullif($11, '')::inet, $12, $13, $14)`,
			id, at, e.ActorPersonID.String(), e.ActorSessionID.String(), e.Action, e.ResourceKind, e.ResourceID, e.Result, e.Reason, e.RequestID, ip, changesJSON, prev, h)
		return err
	})
}

// withImpersonator は、代理操作の元の管理者を Changes に足したコピーを返す（元の map は書き換えない）。
func withImpersonator(m map[string]any, by uuid.UUID) map[string]any {
	out := make(map[string]any, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	out["impersonated_by"] = by.String()
	return out
}

// prefix は IP を /24（IPv6 は /48）に丸める（個人情報を減らす）。
func prefix(s string) string {
	ip := net.ParseIP(s)
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%s/24", v4.Mask(net.CIDRMask(24, 32)))
	}
	return fmt.Sprintf("%s/48", ip.Mask(net.CIDRMask(48, 128)))
}
