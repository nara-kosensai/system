// Package tx はユースケースを1つのトランザクションで実行する（01-FR-08）。
//
// トランザクションは context に入れて運ぶ。リポジトリは Querier(ctx) で、
// トランザクションの中ならそれを、外ならプールを使う。
// トランザクションの始めに、行レベルセキュリティ（SPEC-09）のための
// app.person_id・app.is_staff・app.is_admin・app.worker を SET LOCAL 相当で設定する。
// 接続ごとの設定（db.Open の PrepareConn）も同じ ctx から作る。
package tx

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Runner は fn を1つのトランザクションで実行する。fn がエラーを返すとロールバックする。
type Runner interface {
	Run(ctx context.Context, fn func(ctx context.Context) error) error
}

// Querier は pgx のプールとトランザクションに共通の操作。
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Actor は RLS に渡す、操作している主体。
type Actor struct {
	PersonID uuid.UUID
	IsStaff  bool
	IsAdmin  bool
	// Impersonator は代理操作の元の管理者（uuid.Nil なら本人の操作）。RLS には使わない（監査が使う）
	Impersonator uuid.UUID
}

type actorKey struct{}
type systemKey struct{}
type txKey struct{}

// WithActor は ctx に主体を入れる（セッションの読み込みで設定する）。
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom は ctx の主体を返す。
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

// WithSystem は ctx を、人の操作ではないシステムの仕事（ワーカー・消去・移行）の印にする。
// RLS を迂回する（09-FR-23）。使う場所では理由をコメントに書く。
func WithSystem(ctx context.Context) context.Context {
	return context.WithValue(ctx, systemKey{}, true)
}

// IsSystem は ctx がシステムの仕事かを返す。
func IsSystem(ctx context.Context) bool {
	v, _ := ctx.Value(systemKey{}).(bool)
	return v
}

// ErrNoTx はトランザクションの外で、トランザクションが必要な操作を呼んだ。
var ErrNoTx = errors.New("tx: called outside a transaction")

// From は ctx のトランザクションを返す。
func From(ctx context.Context) (pgx.Tx, bool) {
	t, ok := ctx.Value(txKey{}).(pgx.Tx)
	return t, ok
}

// PgxRunner は pgxpool の上の Runner。
type PgxRunner struct{ Pool *pgxpool.Pool }

func NewRunner(p *pgxpool.Pool) *PgxRunner { return &PgxRunner{Pool: p} }

// Querier は ctx のトランザクションか、なければプールを返す。
func (r *PgxRunner) Querier(ctx context.Context) Querier {
	if t, ok := From(ctx); ok {
		return t
	}
	return r.Pool
}

func (r *PgxRunner) Run(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	if _, ok := From(ctx); ok {
		// 入れ子は外側のトランザクションに参加する
		return fn(ctx)
	}
	t, err := r.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("tx: begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = t.Rollback(context.WithoutCancel(ctx))
			panic(p)
		}
		if err != nil {
			_ = t.Rollback(context.WithoutCancel(ctx))
		}
	}()
	if err = setLocals(ctx, t); err != nil {
		return err
	}
	if err = fn(context.WithValue(ctx, txKey{}, t)); err != nil {
		return err
	}
	if err = t.Commit(ctx); err != nil {
		return fmt.Errorf("tx: commit: %w", err)
	}
	return nil
}

func setLocals(ctx context.Context, t pgx.Tx) error {
	_, err := t.Exec(ctx, `SELECT set_config('app.person_id', $1, true),
	                              set_config('app.is_staff', $2, true),
	                              set_config('app.is_admin', $3, true),
	                              set_config('app.worker', $4, true)`,
		PersonIDValue(ctx), StaffValue(ctx), AdminValue(ctx), WorkerValue(ctx))
	if err != nil {
		return fmt.Errorf("tx: set locals: %w", err)
	}
	return nil
}

// PersonIDValue は app.person_id に入れる値（主体がなければ空）。
func PersonIDValue(ctx context.Context) string {
	a, ok := ActorFrom(ctx)
	if !ok || a.PersonID == uuid.Nil {
		return ""
	}
	return a.PersonID.String()
}

// StaffValue は app.is_staff に入れる値。
func StaffValue(ctx context.Context) string {
	a, ok := ActorFrom(ctx)
	return strconv.FormatBool(ok && a.IsStaff)
}

// AdminValue は app.is_admin に入れる値。
func AdminValue(ctx context.Context) string {
	a, ok := ActorFrom(ctx)
	return strconv.FormatBool(ok && a.IsAdmin)
}

// WorkerValue は app.worker に入れる値（システムの仕事なら on）。
func WorkerValue(ctx context.Context) string {
	if IsSystem(ctx) {
		return "on"
	}
	return ""
}

// Bypass は fn の中だけ、行レベルセキュリティを迂回して読む（app.worker を on にする）。
// 人の認可は呼ぶ側で済んでいること。内部の確かめ（所属の重複・人数・名簿の範囲）にだけ使い、
// 返す中身は呼ぶ側の認可の範囲に絞る。
// トランザクションの中では、fn の前に on にして、終わったら戻す（SET LOCAL 相当。終わりまで残さない）。
// トランザクションの外では、システムの印を付けた ctx で fn を呼ぶ（接続は借りるときの ctx で決まる）。
func Bypass(ctx context.Context, fn func(ctx context.Context) error) error {
	if IsSystem(ctx) {
		return fn(ctx)
	}
	t, ok := From(ctx)
	if !ok {
		return fn(WithSystem(ctx))
	}
	// 入れ子の迂回（迂回の中でほかの迂回を呼ぶ）では、内側の終わりで外側の迂回を消さないように、前の値に戻す
	var prev string
	if err := t.QueryRow(ctx, `SELECT coalesce(current_setting('app.worker', true), '')`).Scan(&prev); err != nil {
		return fmt.Errorf("tx: bypass: %w", err)
	}
	if _, err := t.Exec(ctx, `SELECT set_config('app.worker', 'on', true)`); err != nil {
		return fmt.Errorf("tx: bypass: %w", err)
	}
	defer func() {
		// 壊れたトランザクションでは戻せないが、そのときは外側で閉じられるので無視する
		_, _ = t.Exec(context.WithoutCancel(ctx), `SELECT set_config('app.worker', $1, true)`, prev)
	}()
	return fn(ctx)
}
