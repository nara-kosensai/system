package app_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/shortcode"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	dirdomain "github.com/fumikun/hr/services/system/internal/directory/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/invite/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/invite/app"
	"github.com/fumikun/hr/services/system/internal/invite/domain"
)

// fakeInviters は、代表者（membership の representative）だけを、その参加のリンクを作れるとする。DB を見る。
type fakeInviters struct{ pool *pgxpool.Pool }

func (f fakeInviters) CheckInviteRole(context.Context, uuid.UUID, string) error { return nil }

func (f fakeInviters) CanInviteTo(ctx context.Context, person uuid.UUID, isAdmin bool, participation uuid.UUID) (bool, error) {
	if isAdmin {
		return true, nil
	}
	var ok bool
	err := f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM membership WHERE person_id = $1 AND participation_id = $2 AND role = 'representative')`, person, participation).Scan(&ok)
	return ok, err
}

// fakeMemberships は、登録の人の所属を、本物の membership に書く（directory の GrantFromInvitation の代わり）。
// 登録と同じ取引の中で書く（directory の GrantFromInvitation と同じ）。
type fakeMemberships struct{ r *tx.PgxRunner }

func (f fakeMemberships) GrantFromInvitation(ctx context.Context, participation, person uuid.UUID, role string) error {
	_, err := f.r.Querier(ctx).Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, $4)`, uuid.New(), participation, person, role)
	return err
}

// fakeTickets は登録チケットの代わり（中身は invite の id をそのまま返す）。
type fakeTickets struct{}

func (fakeTickets) SignupTicket(invite string, _ time.Time) (string, error) {
	return "ticket:" + invite, nil
}

type fixture struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	clk   *clock.Fake
	svc   *app.Service
	admin *port.Principal
	rep   *port.Principal // 参加 part の代表者
	other *port.Principal // どの参加の代表者でもない
	part  uuid.UUID
	part2 uuid.UUID
	m     port.Meta
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := testdb.New(t, true)
	r := tx.NewRunner(pool)
	clk := clock.NewFake(time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	env, err := crypto.ParseKeyring(map[string]string{"sensitive": "k1:" + base64.StdEncoding.EncodeToString(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	svc := &app.Service{
		Store: pg.NewStore(r), Memberships: fakeMemberships{r}, Inviters: fakeInviters{pool}, Tickets: fakeTickets{},
		Runner: r, Clock: clk, IDs: idgen.V7{}, Env: env, Audit: auditpg.NewRecorder(r, clk, idgen.V7{}), Log: log,
	}
	f := &fixture{t: t, ctx: context.Background(), pool: pool, clk: clk, svc: svc, m: port.Meta{IP: "192.0.2.10", RequestID: "req-1"}}
	fy, org := uuid.New(), uuid.New()
	f.part, f.part2 = uuid.New(), uuid.New()
	f.exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 7, '年度')`, fy)
	f.exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '3年C組', 'club')`, org)
	f.exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '展示A'), ($4, $2, $3, 'shop', '店B')`, f.part, org, fy, f.part2)
	adminID, repID, otherID := f.person("admin@example.test", true), f.person("rep@example.test", false), f.person("other@example.test", false)
	f.exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), f.part, repID)
	f.admin = &port.Principal{PersonID: adminID, IsAdmin: true}
	f.rep = &port.Principal{PersonID: repID}
	f.other = &port.Principal{PersonID: otherID}
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("exec: %v\n%s", err, sql)
	}
}

func (f *fixture) person(email string, admin bool) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.exec(`INSERT INTO person (id, email, display_name, affiliation, is_admin) VALUES ($1, $2, '人', 'student', $3)`, id, email, admin)
	return id
}

func (f *fixture) newLink(mod func(*domain.NewLink)) app.View {
	f.t.Helper()
	in := domain.NewLink{Affiliation: "student", ExpiresAt: f.clk.Now().Add(domain.DefaultTTL), Label: "夏の店"}
	if mod != nil {
		mod(&in)
	}
	c, err := f.svc.Create(f.ctx, f.admin, in, f.m)
	if err != nil {
		f.t.Fatalf("Create: %v", err)
	}
	return c
}

// strp は UUID の文字列を指す（参加の ID は NewLink では文字列）。
func strp(u uuid.UUID) *string { s := u.String(); return &s }

// 作る: 管理者は、参加なしの所属だけのリンクも、どの参加のリンクも作れる。コードは一度だけ返し、保存はハッシュだけ。
func TestCreateLinkStoresHashOnly(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(nil)
	if len(c.Code) != domain.CodeLength {
		t.Fatalf("招待コード = %q", c.Code)
	}
	tok := c.Code
	var stored []byte
	if err := f.pool.QueryRow(f.ctx, `SELECT token_hash FROM invite_link WHERE id = $1`, c.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == tok || string(stored) != string(shortcode.Hash(tok)) {
		t.Fatal("保存するのはコードのハッシュだけ")
	}
	v, err := f.svc.Lookup(f.ctx, tok)
	if err != nil || v.ID != c.ID || v.Affiliation != "student" {
		t.Fatalf("Lookup = %+v %v", v, err)
	}
	// 入力の揺れ（小文字・空白・ハイフン）は同じコードとして扱う
	if v, err := f.svc.Lookup(f.ctx, " "+strings.ToLower(tok[:4])+"-"+tok[4:]); err != nil || v.ID != c.ID {
		t.Fatalf("Lookup（揺れのある入力） = %+v %v", v, err)
	}
	// 監査に残る
	var n int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_event WHERE action = 'invite.link.create' AND resource_id = $1`, c.ID.String()).Scan(&n); err != nil || n != 1 {
		t.Fatalf("監査: %d %v", n, err)
	}
}

// 期限: 既定は14日。今から90日を超える期限と、過去の期限は作れない。
func TestCreateLinkExpiryRules(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.Create(f.ctx, f.admin, domain.NewLink{Affiliation: "student", ExpiresAt: f.clk.Now().Add(domain.MaxTTL + time.Hour)}, f.m)
	if !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("90日を超える期限: %v", err)
	}
	_, err = f.svc.Create(f.ctx, f.admin, domain.NewLink{Affiliation: "student", ExpiresAt: f.clk.Now().Add(-time.Hour)}, f.m)
	if !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("過去の期限: %v", err)
	}
}

// 期限切れ: 期限を過ぎたリンクは使えない（確認も登録も）。
func TestLinkExpires(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(nil)
	tok := c.Code
	f.clk.Advance(domain.DefaultTTL - time.Minute)
	if _, err := f.svc.Lookup(f.ctx, tok); err != nil {
		t.Fatalf("期限の前は使える: %v", err)
	}
	f.clk.Advance(2 * time.Minute)
	if _, err := f.svc.Lookup(f.ctx, tok); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("期限切れ: %v", err)
	}
	if _, _, err := f.svc.StartSignup(f.ctx, tok); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("期限切れでは登録を始められない: %v", err)
	}
}

// 取り消し: 取り消したリンクは使えない。二度目の取り消しは何もしない。
func TestRevokeLink(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(nil)
	tok := c.Code
	if err := f.svc.Revoke(f.ctx, f.admin, c.ID, f.m); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Revoke(f.ctx, f.admin, c.ID, f.m); err != nil {
		t.Fatalf("二度目の取り消し: %v", err)
	}
	if _, err := f.svc.Lookup(f.ctx, tok); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("取り消したリンク: %v", err)
	}
	if _, err := f.svc.Join(f.ctx, c.ID.String(), uuid.New(), "new@example.test", "新しい人", f.m); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("取り消したリンクで登録: %v", err)
	}
	if err := f.svc.Revoke(f.ctx, f.admin, uuid.New(), f.m); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("無いリンク: %v", err)
	}
}

// 上限: 上限まで登録できる。上限に達したら使えず、使用の数と誰が登録したかが残る。
func TestMaxUsesAndWhoRegistered(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(func(n *domain.NewLink) { n.MaxUses = new(int); *n.MaxUses = 2 })
	tok := c.Code
	a, b, third := uuid.New(), uuid.New(), uuid.New()
	for i, p := range []uuid.UUID{a, b} {
		created, err := f.svc.Join(f.ctx, c.ID.String(), p, []string{"a@example.test", "b@example.test"}[i], "人"+string(rune('A'+i)), f.m)
		if err != nil || !created {
			t.Fatalf("上限の中の登録 %d: created=%v err=%v", i, created, err)
		}
	}
	if _, err := f.svc.Lookup(f.ctx, tok); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("使い切ったリンク: %v", err)
	}
	if _, err := f.svc.Join(f.ctx, c.ID.String(), third, "c@example.test", "人C", f.m); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("上限を超えた登録: %v", err)
	}
	views, err := f.svc.List(f.ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	var got app.View
	for _, v := range views {
		if v.ID == c.ID {
			got = v
		}
	}
	if got.Uses != 2 || got.Status(f.clk.Now()) != domain.StatusExhausted || len(got.Users) != 2 {
		t.Fatalf("一覧: uses=%d status=%s users=%+v", got.Uses, got.Status(f.clk.Now()), got.Users)
	}
	// 登録の人は KOS にいて、参加の所属（この参加ではないので所属なし）
	var n int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM person WHERE id = $1 AND status = 'active' AND affiliation = 'student'`, a).Scan(&n); err != nil || n != 1 {
		t.Fatalf("登録した人: %d %v", n, err)
	}
}

// 登録: 参加と役割つきのリンクは、新しい人を、その参加の役割の所属にする（ID は Kosensai ID の sub と同じ）。
// 同じ人の二度目は、何も変えない。メールが別の人のものなら、何も作らない。
func TestJoinCreatesThenKeepsExisting(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(func(n *domain.NewLink) {
		n.ParticipationID, n.Role = strp(f.part2), "performer"
	})
	newID := uuid.New()
	created, err := f.svc.Join(f.ctx, c.ID.String(), newID, " New@Example.Test ", "新しい人", f.m)
	if err != nil || !created {
		t.Fatalf("新しい人: created=%v err=%v", created, err)
	}
	var email, aff, role string
	if err := f.pool.QueryRow(f.ctx, `SELECT p.email, p.affiliation, m.role FROM person p JOIN membership m ON m.person_id = p.id WHERE p.id = $1 AND m.participation_id = $2`, newID, f.part2).Scan(&email, &aff, &role); err != nil {
		t.Fatal(err)
	}
	if email != "new@example.test" || aff != "student" || role != "performer" {
		t.Fatalf("作られた人: %s %s %s", email, aff, role)
	}

	// 同じ人が同じリンクをもう一度: 何も変えず、使用も増やさない
	created, err = f.svc.Join(f.ctx, c.ID.String(), newID, "new@example.test", "変えない", f.m)
	if err != nil || created {
		t.Fatalf("既にいる人: created=%v err=%v", created, err)
	}
	if n := f.count(`SELECT uses FROM invite_link WHERE id = $1`, c.ID); n != 1 {
		t.Fatalf("使用の数 = %d（同じ人の二度目は数えない）", n)
	}
	var name string
	if err := f.pool.QueryRow(f.ctx, `SELECT display_name FROM person WHERE id = $1`, newID).Scan(&name); err != nil || name != "新しい人" {
		t.Fatalf("既にいる人の名前は変えない: %q %v", name, err)
	}
}

// 招待なしの登録は所属なしの人を作り、あとから招待コードで所属を足せる（10-FR-77）。
// 種類の違う参加と、放送部などの所属は同時に持てる（団体は種類ごとに一つまで、は TestRedeemInviteCodeHTTP）。
func TestRegisterThenRedeemCodes(t *testing.T) {
	f := newFixture(t)
	ros := &fakeRoster{}
	f.svc.Licenses = ros
	id := uuid.New()
	if err := f.svc.Register(f.ctx, id, " Me@Nara.Kosen-ac.jp", "本人", f.m); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM person WHERE id = $1 AND email = 'me@nara.kosen-ac.jp' AND affiliation = 'student' AND status = 'active' AND invite_code_used_at IS NULL AND NOT is_admin`, id); n != 1 {
		t.Fatal("登録した人が違う")
	}
	if err := f.svc.Register(f.ctx, uuid.New(), "me@nara.kosen-ac.jp", "別人", f.m); !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("同じメールの二人目: %v", err)
	}
	me := &port.Principal{PersonID: id}
	memberships := func() int { return f.count(`SELECT count(*) FROM membership WHERE person_id = $1`, id) }

	link := func(p uuid.UUID) inviteCode {
		c := f.newLink(func(n *domain.NewLink) { n.ParticipationID, n.Role = strp(p), "member" })
		return inviteCode{c.ID, c.Code}
	}
	exhibit, shop := link(f.part), link(f.part2)
	for _, c := range []inviteCode{exhibit, shop, shop} { // 同じコードの二度目は何もしない
		if err := f.svc.Redeem(f.ctx, me, c.code, f.m); err != nil {
			t.Fatal(err)
		}
	}
	if memberships() != 2 || f.count(`SELECT uses FROM invite_link WHERE id = $1`, shop.id) != 1 {
		t.Fatalf("展示と模擬店の所属: %d", memberships())
	}
	broadcast := f.newLink(func(n *domain.NewLink) {
		n.Affiliation, n.LicenseGroup, n.LicenseTitle = "teacher", "broadcast", "部員"
	})
	if err := f.svc.Redeem(f.ctx, me, broadcast.Code, f.m); err != nil || len(ros.added) != 1 {
		t.Fatalf("放送部: %v %v", err, ros.added)
	}
	if f.count(`SELECT count(*) FROM person WHERE id = $1 AND affiliation = 'teacher' AND invite_code_used_at IS NOT NULL`, id) != 1 {
		t.Fatal("コードの所属の種類と、使った記録")
	}
	// 教員を学生には戻さない
	if err := f.svc.Redeem(f.ctx, me, f.newLink(nil).Code, f.m); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM person WHERE id = $1 AND affiliation = 'teacher'`, id) != 1 {
		t.Fatal("教員が学生に変わった")
	}
	if err := f.svc.Redeem(f.ctx, me, "ZZZZZZZZ", f.m); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("ないコード: %v", err)
	}
	dead := f.newLink(nil)
	if err := f.svc.Revoke(f.ctx, f.admin, dead.ID, f.m); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Redeem(f.ctx, me, dead.Code, f.m); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("取り消したコード: %v", err)
	}
}

type inviteCode struct {
	id   uuid.UUID
	code string
}

// メールが別の人（別の id）のものなら、リンクの使用は数えず、人も作らない。
func TestJoinEmailTakenByAnotherPersonConsumesNothing(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(nil)
	_ = f.person("taken@example.test", false)
	_, err := f.svc.Join(f.ctx, c.ID.String(), uuid.New(), "taken@example.test", "別の人", f.m)
	if !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("メールが重なる: %v", err)
	}
	var uses int
	if err := f.pool.QueryRow(f.ctx, `SELECT uses FROM invite_link WHERE id = $1`, c.ID).Scan(&uses); err != nil || uses != 0 {
		t.Fatalf("使用の数 = %d（取り消されているはず） %v", uses, err)
	}
}

// 権限: 管理者は全部。代表者は、自分が代表者の参加のリンクだけ作る・見る・取り消す。ほかの人は作れない。
func TestWhoManagesLinks(t *testing.T) {
	f := newFixture(t)
	in := func(mod func(*domain.NewLink)) domain.NewLink {
		n := domain.NewLink{Affiliation: "student", ExpiresAt: f.clk.Now().Add(time.Hour), ParticipationID: strp(f.part), Role: "member"}
		if mod != nil {
			mod(&n)
		}
		return n
	}
	mine, err := f.svc.Create(f.ctx, f.rep, in(nil), f.m)
	if err != nil {
		t.Fatalf("代表者が自分の参加のコードを作る: %v", err)
	}
	for name, c := range map[string]struct {
		pr *port.Principal
		in domain.NewLink
	}{
		"ほかの人":         {f.other, in(nil)},
		"代表者がほかの参加":    {f.rep, in(func(n *domain.NewLink) { n.ParticipationID = strp(f.part2) })},
		"代表者が代表者のコード":  {f.rep, in(func(n *domain.NewLink) { n.Role = "representative" })},
		"代表者が教員のコード":   {f.rep, in(func(n *domain.NewLink) { n.Affiliation = "teacher" })},
		"代表者が参加なしのコード": {f.rep, in(func(n *domain.NewLink) { n.ParticipationID, n.Role = nil, "" })},
		"代表者が放送部のコード": {f.rep, in(func(n *domain.NewLink) {
			n.ParticipationID, n.Role, n.LicenseGroup, n.LicenseTitle = nil, "", "broadcast", "部員"
		})},
	} {
		if _, err := f.svc.Create(f.ctx, c.pr, c.in, f.m); !errors.Is(err, domain.ErrNotAllowed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 一覧と取り消しも、自分の参加の、代表者でないコードだけ
	other := f.newLink(func(n *domain.NewLink) { n.ParticipationID, n.Role = strp(f.part2), "member" })
	repLink := f.newLink(func(n *domain.NewLink) { n.ParticipationID, n.Role = strp(f.part), "representative" })
	list, err := f.svc.List(f.ctx, f.rep)
	if err != nil || len(list) != 1 || list[0].ID != mine.ID {
		t.Fatalf("代表者の一覧: %+v %v", list, err)
	}
	if _, err := f.svc.List(f.ctx, f.other); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("ほかの人の一覧: %v", err)
	}
	for _, id := range []uuid.UUID{other.ID, repLink.ID} {
		if err := f.svc.Revoke(f.ctx, f.rep, id, f.m); !errors.Is(err, domain.ErrNotAllowed) {
			t.Fatalf("代表者が扱えないコードの取り消し: %v", err)
		}
	}
	if err := f.svc.Revoke(f.ctx, f.other, mine.ID, f.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("ほかの人が取り消す: %v", err)
	}
	if err := f.svc.Revoke(f.ctx, f.rep, mine.ID, f.m); err != nil {
		t.Fatalf("代表者が取り消す: %v", err)
	}
	if all, err := f.svc.List(f.ctx, f.admin); err != nil || len(all) != 3 {
		t.Fatalf("管理者の一覧: %d %v", len(all), err)
	}
}

// 発行したコードは、使える間は一覧で見られる。控えは暗号化し、別の行に差し替えても読めない。取り消すと控えも消す。
func TestCodesStayViewable(t *testing.T) {
	f := newFixture(t)
	a, b := f.newLink(nil), f.newLink(nil)
	codes := func() map[uuid.UUID]string {
		t.Helper()
		list, err := f.svc.List(f.ctx, f.admin)
		if err != nil {
			t.Fatal(err)
		}
		m := map[uuid.UUID]string{}
		for _, v := range list {
			m[v.ID] = v.Code
		}
		return m
	}
	if m := codes(); m[a.ID] != a.Code || m[b.ID] != b.Code || a.Code == "" {
		t.Fatalf("一覧のコード: %v", m)
	}
	var plain int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM invite_link WHERE position(convert_to($1, 'UTF8') in code_sealed) > 0`, a.Code).Scan(&plain); err != nil || plain != 0 {
		t.Fatalf("平文で残っている: %d %v", plain, err)
	}
	f.exec(`UPDATE invite_link SET code_sealed = (SELECT code_sealed FROM invite_link WHERE id = $1) WHERE id = $2`, a.ID, b.ID)
	if m := codes(); m[b.ID] != "" {
		t.Fatalf("差し替えた控えが読めた: %v", m)
	}
	if err := f.svc.Revoke(f.ctx, f.admin, a.ID, f.m); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM invite_link WHERE id = $1 AND code_sealed IS NOT NULL`, a.ID).Scan(&left); err != nil || left != 0 || codes()[a.ID] != "" {
		t.Fatalf("取り消したコードの控え: %d %v", left, err)
	}
	// 期限が過ぎたコードは出さない
	c := f.newLink(nil)
	f.clk.Advance(domain.DefaultTTL + time.Hour)
	if m := codes(); m[c.ID] != "" {
		t.Fatalf("期限切れのコードが出た: %v", m)
	}
	// 鍵のない環境では、作ったときだけ返す
	f.svc.Env = nil
	d := f.newLink(nil)
	if m := codes(); d.Code == "" || m[d.ID] != "" {
		t.Fatalf("鍵がないとき: %q %v", d.Code, m)
	}
}

// 登録チケット: 有効なリンクには、リンクの id を招待として持つチケットを作る（Kosensai ID が検査する）。
func TestStartSignupMintsTicketForLinkID(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(nil)
	id, ticket, err := f.svc.StartSignup(f.ctx, c.Code)
	if err != nil || id != c.ID.String() || ticket != "ticket:"+c.ID.String() {
		t.Fatalf("StartSignup = %s %s %v", id, ticket, err)
	}
	if _, _, err := f.svc.StartSignup(f.ctx, "no-such-token"); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("無いトークン: %v", err)
	}
}

// 参加の選択肢: 管理者は全部。代表者は自分の団体の画面から作るので、使わない。
func TestTargetsAdminOnly(t *testing.T) {
	f := newFixture(t)
	all, err := f.svc.Targets(f.ctx, f.admin)
	if err != nil || len(all) != 2 {
		t.Fatalf("管理者: %d %v", len(all), err)
	}
	if _, err := f.svc.Targets(f.ctx, f.rep); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("代表者: %v", err)
	}
}

// 役割の一覧は directory と同じ（invite の domain は directory を import できないので、ここで照合する）。
func TestRolesMatchDirectory(t *testing.T) {
	for _, r := range []string{"representative", "cook", "seller", "ingredient_manager", "performer", "member"} {
		if !domain.ValidRole(r) || !dirdomain.ValidRole(r) {
			t.Fatalf("役割 %s が一致しない", r)
		}
	}
	for _, r := range []string{"owner", "", "admin"} {
		if domain.ValidRole(r) != dirdomain.ValidRole(r) {
			t.Fatalf("役割 %q の扱いが違う", r)
		}
	}
}

// 一括削除（10-FR-54）: 一度もコードを使っていない人だけを消す。管理者・使った人・ただ一人の代表者・記録のある人は消さない。
func TestDeleteUnusedPeople(t *testing.T) {
	f := newFixture(t)
	c := f.newLink(nil)
	joined := uuid.New()
	if _, err := f.svc.Join(f.ctx, c.ID.String(), joined, "joined@example.test", "使った人", f.m); err != nil {
		t.Fatal(err)
	}
	plain, withRecord := f.person("plain@example.test", false), f.person("record@example.test", false)
	// 旧 users の行がある人（管理画面・CSV で登録した人）は、users ごと消える
	f.exec(`INSERT INTO users (email, name) VALUES ('legacy@example.test', '旧')`)
	var legacy uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT id FROM person WHERE email = 'legacy@example.test'`).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	f.exec(`INSERT INTO invite_link (id, token_hash, affiliation, created_by, expires_at) VALUES ($1, 'x', 'student', $2, now() + interval '1 day')`, uuid.New(), withRecord)

	list, err := f.svc.ListUnused(f.ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]app.UnusedPerson{}
	for _, p := range list {
		got[p.ID] = p
	}
	if len(got) != 5 || got[f.admin.PersonID].ID != uuid.Nil || got[joined].ID != uuid.Nil {
		t.Fatalf("一覧: %+v", list)
	}
	if !got[f.rep.PersonID].SoleRepresentative || got[plain].SoleRepresentative {
		t.Fatalf("代表者の印: %+v", list)
	}
	for _, pr := range []*port.Principal{nil, f.rep} {
		if _, err := f.svc.ListUnused(f.ctx, pr); !errors.Is(err, domain.ErrNotAllowed) {
			t.Fatalf("管理者でない人の一覧: %v", err)
		}
		if _, _, err := f.svc.DeleteUnused(f.ctx, pr, []uuid.UUID{plain}, f.m); !errors.Is(err, domain.ErrNotAllowed) {
			t.Fatalf("管理者でない人の削除: %v", err)
		}
	}

	// 一覧にない id（管理者・使った人）を混ぜて送っても消えない
	n, skipped, err := f.svc.DeleteUnused(f.ctx, f.admin, []uuid.UUID{f.admin.PersonID, joined, f.rep.PersonID, withRecord, plain, legacy}, f.m)
	if err != nil || n != 2 {
		t.Fatalf("消した人数 = %d %v", n, err)
	}
	want := map[uuid.UUID]string{f.admin.PersonID: "not-unused", joined: "not-unused", f.rep.PersonID: "representative-required", withRecord: "has-records"}
	if len(skipped) != len(want) {
		t.Fatalf("飛ばした人: %+v", skipped)
	}
	for _, s := range skipped {
		if want[s.ID] != s.Reason {
			t.Errorf("%s: %s（期待 %s）", s.ID, s.Reason, want[s.ID])
		}
	}
	count := func(sql string) (n int) {
		if err := f.pool.QueryRow(f.ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM person`); n != 5 { // 管理者・使った人・代表者・other・記録のある人
		t.Fatalf("残った人 = %d", n)
	}
	if n := count(`SELECT count(*) FROM users`); n != 0 {
		t.Fatalf("旧 users が残った: %d", n)
	}
	if n := count(`SELECT count(*) FROM audit_event WHERE action = 'user.delete'`); n != 2 {
		t.Fatalf("監査 = %d", n)
	}
	// 別の代表者がいれば消せる
	f.exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), f.part, f.other.PersonID)
	if n, _, err := f.svc.DeleteUnused(f.ctx, f.admin, []uuid.UUID{f.rep.PersonID}, f.m); err != nil || n != 1 {
		t.Fatalf("後任のいる代表者: %d %v", n, err)
	}
}
