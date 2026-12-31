package pg

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// verifyBatch は検証で一度に読む件数（テストで小さくする）。
var verifyBatch = 5000

// Verifier は操作履歴の連鎖を検証する（09-FR-44）。
type Verifier struct{ R *tx.PgxRunner }

// NewVerifier は Verifier を作る。
func NewVerifier(r *tx.PgxRunner) *Verifier { return &Verifier{R: r} }

// Verify は upTo までに記録された分を seq の順に確かめる。保存期間の消去で古い行が消えていてもよい。
// 先頭の行の prev_hash を出発点にするので、消えた分は確かめない。最初に壊れた行で止まる。
func (v *Verifier) Verify(ctx context.Context, upTo time.Time) (port.VerifyResult, error) {
	q := v.R.Querier(ctx)
	res := port.VerifyResult{OK: true, LastHash: append([]byte(nil), genesis...)}
	var prev []byte
	var after int64
	started := false
	for {
		rows, err := q.Query(ctx, `SELECT seq, id::text, at, coalesce(actor_person_id::text, ''), coalesce(actor_session_id::text, ''), action,
		  coalesce(resource_kind, ''), coalesce(resource_id, ''), result, coalesce(reason, ''), coalesce(request_id, ''),
		  coalesce(host(ip_prefix) || '/' || masklen(ip_prefix), ''), changes, prev_hash, hash
		  FROM audit_event WHERE seq > $1 ORDER BY seq LIMIT $2`, after, verifyBatch)
		if err != nil {
			return res, err
		}
		n := 0
		done := false
		for rows.Next() {
			var seq int64
			var e entry
			var changes []byte
			var ph, h []byte
			if err := rows.Scan(&seq, &e.ID, &e.At, &e.Actor, &e.Session, &e.Action, &e.Kind, &e.Resource, &e.Result, &e.Reason, &e.Request, &e.IP, &changes, &ph, &h); err != nil {
				rows.Close()
				return res, err
			}
			if e.At.After(upTo) {
				done = true
				break
			}
			if changes != nil {
				// 数の表記を保つ（json.Number）。書いたときの JSON と同じ文字になる
				dec := json.NewDecoder(bytes.NewReader(changes))
				dec.UseNumber()
				if err := dec.Decode(&e.Changes); err != nil {
					rows.Close()
					return res, err
				}
			}
			if !started {
				// 先頭の行（消去で前が消えていることがある）の prev_hash を出発点にする
				prev = ph
				started = true
			}
			if !bytes.Equal(ph, prev) || !bytes.Equal(h, hashOf(prev, e)) {
				rows.Close()
				res.OK = false
				res.FirstBadSeq = seq
				return res, nil
			}
			prev = h
			res.Checked++
			res.LastSeq = seq
			res.LastHash = h
			after = seq
			n++
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return res, err
		}
		if done || n < verifyBatch {
			return res, nil
		}
	}
}
