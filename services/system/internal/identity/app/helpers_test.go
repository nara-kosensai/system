package app_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

var testLogOut io.Writer = os.Stderr

type env struct {
	svc  *app.Service
	pool *pgxpool.Pool
	clk  *clock.Fake
	m    app.Meta
	ctx  context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t, true)
	r := tx.NewRunner(pool)
	clk := clock.NewFake(time.Now())
	svc := &app.Service{
		Store: idpg.NewStore(r), Runner: r, Clock: clk, IDs: idgen.V7{}, Audit: auditpg.NewRecorder(r, clk, idgen.V7{}),
		Log: slog.New(slog.NewTextHandler(testLogOut, nil)), DevLogin: true,
	}
	return &env{svc: svc, pool: pool, clk: clk, m: app.Meta{IP: "192.0.2.10", UserAgent: "Mozilla/5.0 (Macintosh; Mac OS X) Chrome/130 Safari/537"}, ctx: context.Background()}
}

// user は旧 users に人を作る（トリガーで person ができる）。
func (e *env) user(t *testing.T, email string, admin bool, activated bool) {
	t.Helper()
	var at *time.Time
	if activated {
		v := e.clk.Now().Add(-time.Hour)
		at = &v
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO users (email, name, is_admin, activated_at) VALUES ($1, $2, $3, $4)`, email, "名前 "+email, admin, at); err != nil {
		t.Fatal(err)
	}
}

func (e *env) dev(t *testing.T, email string) *app.Login {
	t.Helper()
	l, err := e.svc.DevLoginAs(e.ctx, email, e.m)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// adminOf は、メールの人を管理者の主体として返す。
func adminOf(t *testing.T, e *env, email string) *port.Principal {
	t.Helper()
	p, err := e.svc.Store.PersonByEmail(e.ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	return &port.Principal{PersonID: p.ID, IsAdmin: true, Email: email}
}
