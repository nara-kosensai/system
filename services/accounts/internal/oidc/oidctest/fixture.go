// Package oidctest は OpenID Connect の Provider の結合試験の土台（使い捨ての DB・時計・ログイン・二者承認の代役）。
// 本番の配線は internal/app の glue が作る。ここは試験でだけ使う。
package oidctest

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	pg "github.com/fumikun/hr/services/accounts/internal/oidc/adapter/out/pg"
	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// Clock は試験の時計。
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// Now は今の時刻。
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance は時計を進める。
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Sessions は今のログインを返す試験の口（nil ならログインなし）。
type Sessions struct {
	mu    sync.Mutex
	Login *port.Login
}

// Current は今のログインを返す。
func (s *Sessions) Current(context.Context) (*port.Login, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Login, nil
}

// Set はログインを置く（nil でログアウト）。
func (s *Sessions) Set(l *port.Login) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Login = l
}

// Directory は人の情報の試験の口。
type Directory struct {
	mu     sync.Mutex
	People map[uuid.UUID]port.Person
	// Pool があれば、連携している提供元（kosensai:federations）を DB から読む（本番の directory と同じ問い合わせ）
	Pool *pgxpool.Pool
}

// Person は人の情報。
func (d *Directory) Person(ctx context.Context, id uuid.UUID) (port.Person, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.People[id]
	if !ok {
		return port.Person{}, app.ErrNotFound
	}
	if d.Pool != nil {
		rows, err := d.Pool.Query(ctx, `SELECT DISTINCT provider FROM federated_identity WHERE person_id = $1 ORDER BY provider`, id)
		if err != nil {
			return port.Person{}, err
		}
		defer rows.Close()
		p.Federations = []string{}
		for rows.Next() {
			var prov string
			if err := rows.Scan(&prov); err != nil {
				return port.Person{}, err
			}
			p.Federations = append(p.Federations, prov)
		}
		if err := rows.Err(); err != nil {
			return port.Person{}, err
		}
	}
	return p, nil
}

// Audit は操作の記録を集める（秘密が入っていないかを試験で見る）。
type Audit struct {
	mu     sync.Mutex
	Events []auditport.Event
}

// Record は記録を足す。
func (a *Audit) Record(_ context.Context, e auditport.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Events = append(a.Events, e)
	return nil
}

// Dual は二者承認の申請を作る試験の口。申請の行を実際に作り（dual_control_request）、承認は Approve で行う。
type Dual struct {
	f       *Fixture
	mu      sync.Mutex
	Pending map[uuid.UUID]DualCall
}

// DualCall は申請1件（承認のときに操作を行うため）。
type DualCall struct {
	ID          uuid.UUID
	Action      string
	Data        []byte
	RequestedBy uuid.UUID
}

// Request は申請を作る。
func (d *Dual) Request(ctx context.Context, c port.Caller, action, note string, data []byte) (port.DualRequest, error) {
	id := uuid.New()
	now := d.f.Clock.Now()
	if _, err := d.f.Pool.Exec(ctx, `INSERT INTO dual_control_request (id, action, payload, requested_by, requested_at, status)
		VALUES ($1, $2, '{}', $3, $4, 'pending')`, id, action, c.PersonID, now); err != nil {
		return port.DualRequest{}, err
	}
	d.mu.Lock()
	d.Pending[id] = DualCall{ID: id, Action: action, Data: append([]byte(nil), data...), RequestedBy: c.PersonID}
	d.mu.Unlock()
	return port.DualRequest{ID: id, Action: action, Status: "pending", RequestedBy: c.PersonID, RequestedAt: now}, nil
}

// Ender はログアウトでセッションを終える試験の口（終えたものを記録する）。
type Ender struct {
	mu    sync.Mutex
	Ended []EndCall
}

// EndCall は終えたセッション1件。
type EndCall struct{ Person, Session uuid.UUID }

// EndSession は記録する。
func (e *Ender) EndSession(_ context.Context, person, session uuid.UUID) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Ended = append(e.Ended, EndCall{Person: person, Session: session})
	return nil
}

// Fixture は試験の土台（DB・サービス・ログインの代役）。
type Fixture struct {
	T       *testing.T
	Pool    *pgxpool.Pool
	Svc     *app.Service
	Clock   *Clock
	Session *Sessions
	Dir     *Directory
	Dual    *Dual
	Audit   *Audit
	Ender   *Ender
	Admin   uuid.UUID // 管理者（申請する側）
	Admin2  uuid.UUID // 別の管理者（承認する側）
	Member  uuid.UUID // 一般の人
	Keys    *crypto.Keyring
}

// New は使い捨ての DB と、時計を固定したサービスを作る。realClock が真なら、時計は実時刻（HTTP の試験で使う）。
func New(t *testing.T, realClock bool) *Fixture {
	t.Helper()
	pool := testdb.NewWith(t, migrations.FS)
	keys, err := crypto.ParseKeyring(map[string]string{"oidc": "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 32))})
	if err != nil {
		t.Fatal(err)
	}
	f := &Fixture{T: t, Pool: pool, Clock: &Clock{now: time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)},
		Session: &Sessions{}, Dir: &Directory{People: map[uuid.UUID]port.Person{}, Pool: pool}, Audit: &Audit{}, Keys: keys}
	f.Dual = &Dual{f: f, Pending: map[uuid.UUID]DualCall{}}
	f.Ender = &Ender{}
	runner := tx.NewRunner(pool)
	s := &app.Service{Store: pg.NewStore(runner), Runner: runner, Audit: f.Audit, Env: keys, Dual: f.Dual,
		Sessions: f.Session, Directory: f.Dir, Origin: "https://hr.example.test", Ender: f.Ender}
	if !realClock {
		s.Now = f.Clock.Now
	}
	f.Svc = s
	f.Admin = f.AddPerson("admin@example.test", "管理者", true)
	f.Admin2 = f.AddPerson("admin2@example.test", "管理者2", true)
	f.Member = f.AddPerson("member@example.test", "山田 太郎", false)
	return f
}

// AddPerson は人を1人作る（DB と、Directory の両方）。
func (f *Fixture) AddPerson(email, name string, admin bool) uuid.UUID {
	f.T.Helper()
	id := uuid.New()
	if _, err := f.Pool.Exec(context.Background(), `INSERT INTO account (id, email, display_name, status, is_admin)
		VALUES ($1, $2, $3, 'active', $4)`, id, email, name, admin); err != nil {
		f.T.Fatal(err)
	}
	f.Dir.mu.Lock()
	f.Dir.People[id] = port.Person{ID: id, Email: email, DisplayName: name, IsAdmin: admin, Active: true}
	f.Dir.mu.Unlock()
	return id
}

// Login は人のログインを置く（認証時刻は今の1分前、aal1）。
func (f *Fixture) Login(person uuid.UUID) *port.Login {
	l := &port.Login{PersonID: person, SessionID: uuid.New(), AAL: "aal1", AMR: []string{"pwd"},
		AuthTime: f.Clock.Now().Add(-time.Minute)}
	f.Session.Set(l)
	return l
}

// LoginAAL2 は2つ目の要素を済ませた人のログイン（aal2）を置く。
func (f *Fixture) LoginAAL2(person uuid.UUID) *port.Login {
	l := f.Login(person)
	l.AAL, l.AMR = "aal2", []string{"totp"}
	return l
}

// Approve は申請を、承認する人の名前で承認して操作を行う（二者承認の承認の代役）。
func (f *Fixture) Approve(dual uuid.UUID, approver uuid.UUID) error {
	f.Dual.mu.Lock()
	c, ok := f.Dual.Pending[dual]
	f.Dual.mu.Unlock()
	if !ok {
		f.T.Fatalf("no pending dual %s", dual)
	}
	if _, err := f.Pool.Exec(context.Background(), `UPDATE dual_control_request SET status = 'approved', approved_by = $2 WHERE id = $1`,
		dual, approver); err != nil {
		return err
	}
	return f.Svc.ApplyDual(context.Background(), port.Caller{PersonID: approver, RequestID: "test"},
		app.DualAction{ID: dual, Action: c.Action, Data: c.Data, RequestedBy: c.RequestedBy})
}

// CreateClient は登録を申請し、別の管理者が承認して作る。申請の id と、機密なら秘密を返す（秘密は一度だけ取り出す）。
func (f *Fixture) CreateClient(in app.ClientInput) (dual uuid.UUID) {
	f.T.Helper()
	dr, err := f.Svc.RequestCreateClient(context.Background(), port.Caller{PersonID: f.Admin, RequestID: "test"}, in, "試験")
	if err != nil {
		f.T.Fatalf("request create %s: %v", in.ID, err)
	}
	if err := f.Approve(dr.ID, f.Admin2); err != nil {
		f.T.Fatalf("approve create %s: %v", in.ID, err)
	}
	return dr.ID
}
