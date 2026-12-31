package app

import (
	"bytes"
	"context"
	_ "embed" // 模擬店販売願の様式
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// hr dev-seed は、開発用の決まったテストデータ（テストアカウント・人・団体・様式・提出の状態）を作る。
//   - --accounts は、テストアカウントと部門だけを作る（devseed_accounts.go）
//   - 安全のため、開発用ログインが有効で、DATABASE_URL も localhost のときだけ動く。ステージング（APP_ENV=staging）は localhost でなくてよい
//   - 何度動かしても安全。あるものは作らず、作りかけは続きから作る
//   - 様式と提出は SQL で書かず、サーバーの HTTP の口を開発用ログインした人として呼んで作る（本物の処理を通す）
//   - --reset は、このコマンドが作った「開発用:」の様式・要件と「開発用」の団体だけを消して作り直す

// devSeedNamespace は開発用の団体・参加・所属の ID を決める名前空間（同じ名前なら同じ ID）
var devSeedNamespace = uuid.NewSHA1(uuid.NameSpaceOID, []byte("kosensai-hr-dev-seed"))

func devSeedID(key string) uuid.UUID { return uuid.NewSHA1(devSeedNamespace, []byte(key)) }

// devSeedGuard は、開発用のデータを作ってよい環境かを確かめる。違えば何も書かない。
func devSeedGuard(cfg *config.Config) error {
	if !cfg.DevLoginEnabled() {
		return errors.New("dev-seed: development login is off (needs AUTH_DEV_LOGIN=true, and APP_ENV=development with a localhost AUTH_URL or APP_ENV=staging)")
	}
	if cfg.IsStaging() {
		return nil
	}
	u, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("dev-seed: DATABASE_URL: %w", err)
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return nil
	}
	return fmt.Errorf("dev-seed: refused, DATABASE_URL host is %q (only localhost is allowed)", u.Hostname())
}

// devSeedPerson は作る人。管理者（admin1）は既にあるものを使う。
type devSeedPerson struct {
	Email       string
	Name        string
	Affiliation string
	Admin       bool
	Role        string // 画面の表で見せる役割
}

var devSeedPeople = []devSeedPerson{
	{"admin1@example.test", "開発 管理者", "teacher", true, "管理者"},
	{"dev-rep@example.test", "開発 代表者", "student", false, "模擬店1の代表者"},
	{"dev-lead@example.test", "開発 二人目の代表者", "student", false, "模擬店1の二人目の代表者"},
	{"dev-cook@example.test", "開発 調理従事者", "student", false, "模擬店1の調理従事者"},
	{"dev-member@example.test", "開発 一般の構成員", "student", false, "模擬店1の一般の構成員"},
	{"dev-teacher@example.test", "開発 担当教員", "teacher", false, "模擬店1の担当教員（確認する人）"},
	{"dev-rep2@example.test", "開発 模擬店2の代表者", "student", false, "模擬店2の代表者"},
	{"dev-other@example.test", "開発 別の団体の代表者", "student", false, "展示1の代表者"},
	{"dev-stage@example.test", "開発 ステージ代表者", "student", false, "ステージ1の代表者"},
	{"dev-reviewer@example.test", "開発 審査担当", "teacher", false, "審査する人（実行委員会の部門の担当）"},
}

// devSeedOrg は作る団体（参加）。名前は「開発用…」。
type devSeedOrg struct {
	Name, Kind, PartKind string
}

var devSeedOrgs = []devSeedOrg{
	{"開発用 模擬店1", "club", "shop"},
	{"開発用 模擬店2", "club", "shop"},
	{"開発用 ステージ1", "club", "stage"},
	{"開発用 展示1", "club", "exhibit"},
}

// devSeedMember は団体の所属（役割）と、担当教員。
type devSeedMember struct{ Org, Email, Role string }

var devSeedMembers = []devSeedMember{
	{"開発用 模擬店1", "dev-rep@example.test", "representative"},
	{"開発用 模擬店1", "dev-lead@example.test", "representative"},
	{"開発用 模擬店1", "dev-cook@example.test", "cook"},
	{"開発用 模擬店1", "dev-member@example.test", "member"},
	{"開発用 模擬店2", "dev-rep2@example.test", "representative"},
	{"開発用 ステージ1", "dev-stage@example.test", "representative"},
	{"開発用 展示1", "dev-other@example.test", "representative"},
}

var devSeedAdvisors = []devSeedMember{{"開発用 模擬店1", "dev-teacher@example.test", ""}}

// devSeedShop は POS の店舗（参加に1つ）。店長と担当は、団体の所属の役割で決まる（21-FR-02）。
type devSeedShop struct {
	Org, Code, Name, Place string
	Products               []devSeedProduct
}

type devSeedProduct struct {
	Name    string
	Price   int
	Kitchen bool // 調理が要る（キッチンの画面に出る）
}

var devSeedShops = []devSeedShop{
	{"開発用 模擬店1", "dev-shop1", "開発用 たこ焼き店", "1号館前", []devSeedProduct{{"たこ焼き", 500, true}, {"焼きそば", 400, true}, {"お茶", 100, false}}},
	{"開発用 模擬店2", "dev-shop2", "開発用 フランクフルト店", "2号館前", []devSeedProduct{{"フランクフルト", 200, true}, {"ジュース", 150, false}}},
}

const devSeedDepartment = "開発用 実行委員会"

// devSeedStep は、一つの提出（団体・構成員）の進み方。順に、下書き・確認・提出・審査を行う。
type devSeedStep struct {
	Org        string // 団体の名前
	Email      string // 操作する人（下書き・提出・確認）
	Respondent bool   // 構成員ごとのアンケートの回答（その人の回答）
	Data       map[string]any
	Confirm    []string // 確認する人（Email の人が確認を始める。宣誓があれば、すべてに同意する）
	Submit     bool
	Review     string // "start"（審査を開く）、"approve"・"return"（審査して判断する）、空は何もしない
}

// devSeedForm は作る様式と要件。名前は --reset の印（「開発用:」で始まり、この一覧の名前）。
type devSeedForm struct {
	Name   string
	Schema map[string]any
	UI     map[string]any // 画面と印刷の並び（空なら付けない）
	Req    map[string]any // 要件の設定（名前と様式の版は後で入れる）
	Stages []map[string]any
	Steps  []devSeedStep
}

func devSeedText(title string) map[string]any {
	return map[string]any{"type": "string", "title": title}
}

func devSeedObject(props map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": props}
}

func devSeedDays(n int) time.Time { return time.Now().AddDate(0, 0, n).Truncate(time.Second) }

// devSeedRoleNames は開発用の審査の担当の名前（審査の担当は自由に作れる。key は名前から決まる uuid）。
var devSeedRoleNames = []string{"開発用: 模擬店担当者", "開発用: 展示担当者"}

// devSeedRoleKey は開発用の審査の担当の key（名前から決まるので、作り直しても同じ）。
func devSeedRoleKey(name string) string { return devSeedID("reviewer-role:" + name).String() }

// devSeedStage は模擬店の要件の段（模擬店担当者が審査する）。
var devSeedStage = []map[string]any{{"role": devSeedRoleKey("開発用: 模擬店担当者"), "passRule": "one", "deadlineBusinessDays": 3}}

// devSeedPledges は確認する役割ごとの宣誓（11-FR-85）。
var devSeedPledges = []map[string]any{
	{"role": "representative", "statements": []string{
		"この届について、担当教員に十分な説明をし、確認を得ています。",
		"私（代表学生）は、教員への説明が十分でなく、確認を得られていないことが発覚した場合、出店取り消し等の指示に従います。また、消費者庁の「加工食品の食物アレルギー表示ハンドブック」を熟読し、理解しました。",
	}},
	{"role": "supervising_teacher", "statements": []string{"代表学生から説明を受け、内容を確認しました。"}},
}

// 模擬店販売願（食品・物品）。documents/submission/app/testdata の sales_*.json と同じ様式（試験で確かめる）。
// 回答の "$file" は、上げた画像の ID に置き換える。
var (
	//go:embed devseed/sales_schema.json
	devSeedSalesSchema []byte
	//go:embed devseed/sales_ui.json
	devSeedSalesUI []byte
	//go:embed devseed/sales_data.json
	devSeedSalesData []byte
)

// devSeedJSON は埋め込んだ JSON を読む（中身は決まっているので、壊れていれば作り手の誤り）。
func devSeedJSON(b []byte) map[string]any {
	out := map[string]any{}
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}

var devSeedForms = []devSeedForm{
	{
		Name:   "開発用: 高専祭模擬店販売願（食品・物品）",
		Schema: devSeedJSON(devSeedSalesSchema),
		UI:     devSeedJSON(devSeedSalesUI),
		Req:    map[string]any{"targetKinds": []string{"shop"}, "submitterRoles": []string{"representative"}, "dueAt": devSeedDays(30)},
		Stages: []map[string]any{
			{"role": "supervising_teacher", "passRule": "one", "deadlineBusinessDays": 3},
			{"role": devSeedRoleKey("開発用: 模擬店担当者"), "passRule": "one", "deadlineBusinessDays": 3},
		},
		Steps: []devSeedStep{
			{Org: "開発用 模擬店1", Email: "dev-rep@example.test", Data: devSeedJSON(devSeedSalesData), Submit: true},
			{Org: "開発用 模擬店2", Email: "dev-rep2@example.test", Data: map[string]any{"organization_name": "開発用 模擬店2", "shop_name": "フランクフルト", "sales_type": "食品再販売"}},
		},
	},
	{
		Name:   "開発用: アンケート（確認・審査なし）",
		Schema: devSeedObject(map[string]any{"impression": devSeedText("今年の模擬店で楽しみな料理"), "visitors": map[string]any{"type": "number", "title": "来場の予定人数"}}),
		Req:    map[string]any{"targetKinds": []string{"shop", "stage", "exhibit"}, "submitterRoles": []string{"representative"}},
		Steps: []devSeedStep{
			{Org: "開発用 模擬店1", Email: "dev-rep@example.test", Data: map[string]any{"impression": "焼きそば", "visitors": 120}},
			{Org: "開発用 展示1", Email: "dev-other@example.test", Data: map[string]any{"impression": "写真展", "visitors": 80}, Submit: true},
		},
	},
	{
		Name:   "開発用: 調理届（確認と審査）",
		Schema: devSeedObject(map[string]any{"name": devSeedText("店名"), "menu": devSeedText("メニュー"), "memo": devSeedText("備考")}),
		Req: map[string]any{"targetKinds": []string{"shop"}, "submitterRoles": []string{"representative", "cook"},
			"confirmRoles": []string{"representative", "supervising_teacher"}, "confirmPledges": devSeedPledges, "dueAt": devSeedDays(30)},
		Stages: devSeedStage,
		Steps: []devSeedStep{
			{Org: "開発用 模擬店1", Email: "dev-rep@example.test", Data: map[string]any{"name": "たこ焼き", "menu": "たこ焼き 6個入り", "memo": "火気あり"},
				Confirm: []string{"dev-rep@example.test", "dev-lead@example.test", "dev-teacher@example.test"}, Submit: true, Review: "start"},
		},
	},
	{
		Name:   "開発用: 企画書（審査だけ）",
		Schema: devSeedObject(map[string]any{"title": devSeedText("企画名"), "summary": devSeedText("概要")}),
		Req:    map[string]any{"targetKinds": []string{"stage", "exhibit"}, "submitterRoles": []string{"representative"}, "dueAt": devSeedDays(30)},
		Stages: devSeedStage,
		Steps: []devSeedStep{
			{Org: "開発用 ステージ1", Email: "dev-stage@example.test", Data: map[string]any{"title": "ダンス", "summary": "体育館で発表"}, Submit: true, Review: "approve"},
			{Org: "開発用 展示1", Email: "dev-other@example.test", Data: map[string]any{"title": "写真展", "summary": "校舎の写真"}, Submit: true, Review: "return"},
		},
	},
	{
		Name:   "開発用: 締切を過ぎた届",
		Schema: devSeedObject(map[string]any{"name": devSeedText("名前")}),
		// 締切は公開のあとに変えられないので、過去の締切で作る（公開の検査は過去の締切を拒まない）
		Req: map[string]any{"targetKinds": []string{"exhibit"}, "opensAt": devSeedDays(-30), "dueAt": devSeedDays(-1), "latePolicy": "reject"},
	},
	{
		Name:   "開発用: 構成員ごとのアンケート",
		Schema: devSeedObject(map[string]any{"impression": devSeedText("感想")}),
		Req: map[string]any{"targetKinds": []string{"shop"}, "submitterRoles": []string{"member", "cook"},
			"respondentScope": "member", "respondentRoles": []string{"member", "cook"}, "dueAt": devSeedDays(30)},
		Steps: []devSeedStep{
			{Org: "開発用 模擬店1", Email: "dev-member@example.test", Respondent: true, Data: map[string]any{"impression": "楽しみ"}},
			{Org: "開発用 模擬店1", Email: "dev-cook@example.test", Respondent: true, Data: map[string]any{"impression": "仕込みを頑張る"}, Submit: true},
		},
	},
	{
		Name:   "開発用: 確認の途中の届",
		Schema: devSeedObject(map[string]any{"name": devSeedText("店名"), "menu": devSeedText("メニュー")}),
		Req: map[string]any{"targetKinds": []string{"shop"}, "submitterRoles": []string{"representative"},
			"confirmRoles": []string{"representative", "supervising_teacher"}, "confirmPledges": devSeedPledges, "dueAt": devSeedDays(30)},
		Steps: []devSeedStep{
			{Org: "開発用 模擬店1", Email: "dev-rep@example.test", Data: map[string]any{"name": "たこ焼き", "menu": "たこ焼き"}, Confirm: []string{"dev-teacher@example.test"}},
		},
	},
}

// DevSeedResult は dev-seed の結果（標準出力に出す表）。
type DevSeedResult struct {
	BaseURL string
	People  []devSeedPerson
	Forms   []DevSeedForm
	Pages   []DevSeedPage
}

// DevSeedForm は作った要件（管理者の画面）。
type DevSeedForm struct{ Name, URL string }

// DevSeedPage は人の提出の状態（画面の URL）。審査の画面は、審査が始まっているものだけ付く。
type DevSeedPage struct {
	Form, Org, Who, Status, URL, ReviewURL string
}

// devSeedRun は一回の dev-seed の作業。HTTP は srv.Handler を、人ごとのセッションで呼ぶ。
type devSeedRun struct {
	ctx      context.Context
	sys      context.Context // SQL で直接読み書きするとき（行レベルセキュリティを、システムの仕事として通す）
	h        http.Handler
	origin   string
	pool     *pgxpool.Pool
	dispatch *outbox.Dispatcher
	fy       uuid.UUID
	ids      map[string]uuid.UUID
	sessions map[string]*devSeedSession
}

type devSeedSession struct{ cookie *http.Cookie }

// call は要求を送る。ヘッダーの If-Match は版（0 なら付けない）。
func (r *devSeedRun) call(s *devSeedSession, method, path string, ifMatch int, body any) (int, []byte, *http.Response) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequestWithContext(r.ctx, method, "/api/v1"+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", r.origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	if ifMatch > 0 {
		req.Header.Set("If-Match", fmt.Sprintf("%q", fmt.Sprint(ifMatch)))
	}
	if s != nil && s.cookie != nil {
		req.AddCookie(s.cookie)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	res := rec.Result()
	return res.StatusCode, rec.Body.Bytes(), res
}

// must は要求を送り、期待の状態でなければ、本文を添えてエラーにする。
func (r *devSeedRun) must(what string, s *devSeedSession, method, path string, ifMatch int, body any, want int) ([]byte, error) {
	code, raw, _ := r.call(s, method, path, ifMatch, body)
	if code != want {
		return nil, fmt.Errorf("dev-seed: %s: %s %s returned %d (want %d): %s", what, method, path, code, want, bytes.TrimSpace(raw))
	}
	return raw, nil
}

// session は人として開発用ログインする（一度だけ。以後は同じ Cookie を使う）。
func (r *devSeedRun) session(email string) (*devSeedSession, error) {
	if s := r.sessions[email]; s != nil {
		return s, nil
	}
	code, raw, res := r.call(nil, http.MethodPost, "/auth/dev-login", 0, map[string]any{"email": email})
	if code != http.StatusOK || len(res.Cookies()) == 0 {
		return nil, fmt.Errorf("dev-seed: dev-login %s returned %d: %s", email, code, bytes.TrimSpace(raw))
	}
	s := &devSeedSession{cookie: res.Cookies()[0]}
	r.sessions[email] = s
	return s, nil
}

// admin は管理者のセッション（admin1@example.test）
func (r *devSeedRun) admin() (*devSeedSession, error) { return r.session("admin1@example.test") }

// foundation は、土台（年度・人・部門・団体・参加・所属・担当教員・審査の役割）を SQL で作る。
// 既にあるもの（同じメール・同じ ID・同じ組み合わせ）は作らず、既存の行は書き換えない。
func (r *devSeedRun) foundation() error {
	tx, err := r.pool.Begin(r.sys)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(r.ctx) }()
	ex := func(sql string, args ...any) error {
		_, err := tx.Exec(r.ctx, sql, args...)
		return err
	}

	// 今の年度（なければ作る）
	err = tx.QueryRow(r.ctx, `SELECT id FROM fiscal_year WHERE is_current`).Scan(&r.fy)
	if err != nil {
		r.fy = devSeedID("fiscal-year")
		if err := ex(`INSERT INTO fiscal_year (id, number, name, status, is_current)
			SELECT $1, n, n || '年度', 'session', true FROM (SELECT GREATEST(
				extract(year from now() - interval '3 months')::int, (SELECT MAX(number) + 1 FROM fiscal_year WHERE number <= 2100)) AS n) y`, r.fy); err != nil {
			return err
		}
	}

	// 人（同じメールがあれば、それを使う）
	for _, p := range devSeedPeople {
		if err := ex(`INSERT INTO person (id, email, display_name, affiliation, status, is_admin, activated_at)
			VALUES ($1, $2, $3, $4, 'active', $5, now() - interval '1 hour') ON CONFLICT (email) DO NOTHING`,
			devSeedID("person:"+p.Email), p.Email, p.Name, p.Affiliation, p.Admin); err != nil {
			return err
		}
	}
	r.ids = map[string]uuid.UUID{}
	for _, p := range devSeedPeople {
		var id uuid.UUID
		var admin bool
		if err := tx.QueryRow(r.ctx, `SELECT id, is_admin FROM person WHERE email = $1`, p.Email).Scan(&id, &admin); err != nil {
			return err
		}
		if p.Admin && !admin {
			return fmt.Errorf("dev-seed: %s exists but is not an admin; make it an admin first", p.Email)
		}
		r.ids[p.Email] = id
	}

	// 審査する人の部門（実行委員会の担当）と、審査の役割（部門の担当）
	dept := devSeedID("department:" + devSeedDepartment)
	if err := ex(`INSERT INTO department (id, name) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`, dept, devSeedDepartment); err != nil {
		return err
	}
	reviewer := r.ids["dev-reviewer@example.test"]
	if err := ex(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
		VALUES ($1, $2, $3, $4, 'member') ON CONFLICT DO NOTHING`, devSeedID("staff:"+reviewer.String()), reviewer, r.fy, dept); err != nil {
		return err
	}
	// 審査の担当（名前は自由。年度をまたいで共通）を作り、審査する人を両方に割り当てる
	for _, name := range devSeedRoleNames {
		if err := ex(`INSERT INTO reviewer_role (key, name) VALUES ($1, $2) ON CONFLICT DO NOTHING`, devSeedRoleKey(name), name); err != nil {
			return err
		}
		if err := ex(`INSERT INTO role_assignment (fiscal_year_id, role, person_id)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, r.fy, devSeedRoleKey(name), reviewer); err != nil {
			return err
		}
	}

	// 団体と参加（同じ名前の団体の ID は決まっている）
	for _, o := range devSeedOrgs {
		if err := ex(`INSERT INTO organization (id, name, kind) VALUES ($1, $2, $3) ON CONFLICT (id) DO NOTHING`,
			devSeedID("organization:"+o.Name), o.Name, o.Kind); err != nil {
			return err
		}
		if err := ex(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status)
			VALUES ($1, $2, $3, $4, $5, 'confirmed') ON CONFLICT (id) DO NOTHING`,
			devSeedID("participation:"+o.Name), devSeedID("organization:"+o.Name), r.fy, o.PartKind, o.Name); err != nil {
			return err
		}
	}
	for _, m := range devSeedMembers {
		if err := ex(`INSERT INTO membership (id, participation_id, person_id, role)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
			devSeedID("membership:"+m.Org+m.Email+m.Role), devSeedID("participation:"+m.Org), r.ids[m.Email], m.Role); err != nil {
			return err
		}
	}
	// 模擬店の代表者には、学年の登録が要る（10-FR-43）
	for _, email := range []string{"dev-rep@example.test", "dev-lead@example.test", "dev-rep2@example.test"} {
		if err := ex(`INSERT INTO person_term (person_id, fiscal_year_id, grade) VALUES ($1, $2, 4)
			ON CONFLICT (person_id, fiscal_year_id) DO UPDATE SET grade = COALESCE(person_term.grade, EXCLUDED.grade)`, r.ids[email], r.fy); err != nil {
			return err
		}
	}
	for _, a := range devSeedAdvisors {
		if err := ex(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id)
			SELECT $1, $2, $3 WHERE NOT EXISTS (SELECT 1 FROM participation_advisor WHERE participation_id = $1 AND person_id = $2 AND fiscal_year_id = $3)`,
			devSeedID("participation:"+a.Org), r.ids[a.Email], r.fy); err != nil {
			return err
		}
	}
	// POS の店舗（営業中。モバイルオーダーも受ける）と商品。店舗の設定や商品を画面で変えても、書き換えない
	for _, s := range devSeedShops {
		shop := devSeedID("pos-shop:" + s.Org)
		if err := ex(`INSERT INTO pos_shop (id, participation_id, code, name, place, status, mobile_enabled)
			VALUES ($1, $2, $3, $4, $5, 'open', true) ON CONFLICT DO NOTHING`,
			shop, devSeedID("participation:"+s.Org), s.Code, s.Name, s.Place); err != nil {
			return err
		}
		for i, p := range s.Products {
			// 参加にほかの店舗が既にあれば、上の店舗は作られないので、商品も入れない
			if err := ex(`INSERT INTO pos_product (id, shop_id, name, price, sort, needs_kitchen, mobile, visible)
				SELECT $1, id, $3, $4, $5, $6, true, true FROM pos_shop WHERE id = $2 ON CONFLICT (id) DO NOTHING`,
				devSeedID("pos-product:"+s.Org+p.Name), shop, p.Name, p.Price, i+1, p.Kitchen); err != nil {
				return err
			}
		}
	}
	return tx.Commit(r.ctx)
}

// reset は、このコマンドが作った「開発用」のものだけを消す（様式・要件・POS の店舗・団体。提出は要件と団体に付いて消える）。
func (r *devSeedRun) reset() error {
	names := devSeedFormNames()
	shops := make([]string, 0, len(devSeedShops))
	for _, s := range devSeedShops {
		shops = append(shops, devSeedID("pos-shop:"+s.Org).String())
	}
	orgs := make([]string, 0, len(devSeedOrgs))
	for _, o := range devSeedOrgs {
		orgs = append(orgs, devSeedID("organization:"+o.Name).String())
	}
	// 今の年度の中だけを消す（年度がなければ消すものはない）
	err := r.pool.QueryRow(r.sys, `SELECT id FROM fiscal_year WHERE is_current`).Scan(&r.fy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(r.sys)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(r.ctx) }()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM requirement WHERE fiscal_year_id = $1 AND name = ANY($2)`, []any{r.fy, names}},
		{`DELETE FROM form_template WHERE name = ANY($1)`, []any{names}},
		{`DELETE FROM pos_shop WHERE id = ANY($1::uuid[])`, []any{shops}},
		{`DELETE FROM organization WHERE id = ANY($1::uuid[])`, []any{orgs}},
	} {
		if _, err := tx.Exec(r.ctx, q.sql, q.args...); err != nil {
			return err
		}
	}
	return tx.Commit(r.ctx)
}

// formVersion は様式の最新の版を返す（なければ作り、未公開なら公開する）。
func (r *devSeedRun) formVersion(admin *devSeedSession, f devSeedForm) (string, error) {
	var id uuid.UUID
	var published bool
	err := r.pool.QueryRow(r.sys, `SELECT v.id, v.published_at IS NOT NULL FROM form_version v
		JOIN form_template t ON t.id = v.template_id WHERE t.name = $1 ORDER BY v.number DESC LIMIT 1`, f.Name).Scan(&id, &published)
	if err != nil {
		body := map[string]any{"name": f.Name, "schema": f.Schema}
		raw, err := r.must("create form", admin, http.MethodPost, "/form-templates", 0, body, http.StatusCreated)
		if err != nil {
			return "", err
		}
		var out struct {
			VersionID string `json:"versionId"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return "", err
		}
		// 並びは作る口では受け取らない。下書きのうちに入れる（要件を公開すると、版も公開されて変えられない）
		if f.UI != nil {
			if _, err := r.must("form ui schema", admin, http.MethodPut, "/form-versions/"+out.VersionID, 0,
				map[string]any{"schema": f.Schema, "uiSchema": f.UI}, http.StatusNoContent); err != nil {
				return "", err
			}
		}
		return out.VersionID, nil
	}
	if !published {
		if _, err := r.must("publish form", admin, http.MethodPost, "/form-versions/"+id.String()+"/publish", 0, nil, http.StatusNoContent); err != nil {
			return "", err
		}
	}
	return id.String(), nil
}

// requirement は要件を作って公開する（既にあれば、作りかけ（下書き）だけ続きをする）。
func (r *devSeedRun) requirement(admin *devSeedSession, f devSeedForm) (string, error) {
	versionID, err := r.formVersion(admin, f)
	if err != nil {
		return "", err
	}
	var id uuid.UUID
	var status string
	err = r.pool.QueryRow(r.sys, `SELECT id, status FROM requirement WHERE fiscal_year_id = $1 AND name = $2`, r.fy, f.Name).Scan(&id, &status)
	if err != nil {
		body := map[string]any{"name": f.Name, "formVersionId": versionID}
		for k, v := range f.Req {
			body[k] = v
		}
		raw, err := r.must("create requirement", admin, http.MethodPost, "/fiscal-years/"+r.fy.String()+"/requirements", 0, body, http.StatusCreated)
		if err != nil {
			return "", err
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return "", err
		}
		id, status = uuid.MustParse(out.ID), "draft"
	}
	if status == "draft" {
		if len(f.Stages) > 0 {
			if _, err := r.must("stages", admin, http.MethodPut, "/requirements/"+id.String()+"/stages", 0, map[string]any{"stages": f.Stages}, http.StatusNoContent); err != nil {
				return "", err
			}
		}
		if _, err := r.must("publish", admin, http.MethodPost, "/requirements/"+id.String()+"/publish", 0, nil, http.StatusNoContent); err != nil {
			return "", err
		}
	}
	return id.String(), nil
}

type devSeedSub struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Version    int    `json:"version"`
	Confirming bool   `json:"confirming"`
}

type devSeedConfirmation struct {
	Version    int  `json:"version"`
	Complete   bool `json:"complete"`
	Confirmers []struct {
		PersonID    string   `json:"personId"`
		ConfirmedAt *string  `json:"confirmedAt"`
		Pledges     []string `json:"pledges"`
	} `json:"confirmers"`
}

// subID は、団体（構成員ごとのときは回答者）の提出の ID を、今の要件から読む
func (r *devSeedRun) subID(reqID string, st devSeedStep) (string, error) {
	var resp *uuid.UUID
	if st.Respondent {
		id := r.ids[st.Email]
		resp = &id
	}
	var id uuid.UUID
	err := r.pool.QueryRow(r.sys, `SELECT id FROM submission WHERE requirement_id = $1 AND participation_id = $2
		AND respondent_person_id IS NOT DISTINCT FROM $3`, reqID, devSeedID("participation:"+st.Org), resp).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("dev-seed: no submission for %s (%s): %w", st.Org, st.Email, err)
	}
	return id.String(), nil
}

func (r *devSeedRun) sub(admin *devSeedSession, id string) (devSeedSub, error) {
	raw, err := r.must("read submission", admin, http.MethodGet, "/submissions/"+id, 0, nil, http.StatusOK)
	var s devSeedSub
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(raw, &s)
}

// step は一つの提出を、決まった状態まで進める（済んでいる分は飛ばす）。
func (r *devSeedRun) step(admin *devSeedSession, reqID string, st devSeedStep) error {
	id, err := r.subID(reqID, st)
	if err != nil {
		return err
	}
	actor, err := r.session(st.Email)
	if err != nil {
		return err
	}
	s, err := r.sub(admin, id)
	if err != nil {
		return err
	}
	if st.Data != nil && (s.Status == "not_started" || s.Status == "draft") && !s.Confirming {
		data, files, err := r.withFiles(actor, st.Data)
		if err != nil {
			return err
		}
		if _, err := r.must("draft", actor, http.MethodPut, "/submissions/"+id+"/draft", s.Version, map[string]any{"data": data, "fileIds": files}, http.StatusOK); err != nil {
			return err
		}
		if s, err = r.sub(admin, id); err != nil {
			return err
		}
	}
	if len(st.Confirm) > 0 && s.Status == "draft" {
		if !s.Confirming {
			if _, err := r.must("start confirmation", actor, http.MethodPost, "/submissions/"+id+"/confirmation/start", s.Version, nil, http.StatusOK); err != nil {
				return err
			}
			if s, err = r.sub(admin, id); err != nil {
				return err
			}
		}
		for _, email := range st.Confirm {
			raw, err := r.must("read confirmation", admin, http.MethodGet, "/submissions/"+id+"/confirmation", 0, nil, http.StatusOK)
			if err != nil {
				return err
			}
			var c devSeedConfirmation
			if err := json.Unmarshal(raw, &c); err != nil {
				return err
			}
			done, pledges := devSeedConfirmerOf(c, r.ids[email])
			if done {
				continue
			}
			who, err := r.session(email)
			if err != nil {
				return err
			}
			if _, err := r.must("confirm", who, http.MethodPost, "/submissions/"+id+"/confirmation/confirm", s.Version, map[string]any{"pledges": pledges}, http.StatusOK); err != nil {
				return err
			}
		}
		if s, err = r.sub(admin, id); err != nil {
			return err
		}
	}
	if st.Submit && s.Status == "draft" {
		if _, err := r.must("submit", actor, http.MethodPost, "/submissions/"+id+"/submit", s.Version, nil, http.StatusOK); err != nil {
			return err
		}
		if s, err = r.sub(admin, id); err != nil {
			return err
		}
	}
	if st.Review == "" {
		return nil
	}
	reviewer, err := r.session("dev-reviewer@example.test")
	if err != nil {
		return err
	}
	if s.Status == "submitted" {
		if _, err := r.must("start review", reviewer, http.MethodPost, "/submissions/"+id+"/review", s.Version, nil, http.StatusOK); err != nil {
			return err
		}
		if s, err = r.sub(admin, id); err != nil {
			return err
		}
	}
	if (st.Review == "approve" || st.Review == "return") && s.Status == "reviewing" {
		body := map[string]any{"decision": "approve"}
		if st.Review == "return" {
			body = map[string]any{"decision": "return", "reason": "金額の根拠を書き加えてください"}
		}
		if _, err := r.must("decide", reviewer, http.MethodPost, "/submissions/"+id+"/reviews", s.Version, body, http.StatusOK); err != nil {
			return err
		}
	}
	return nil
}

// withFiles は回答の中の "$file" を、上げた画像の ID に置き換えた写しと、添付の ID の一覧を返す（なければ、そのまま）。
// 一覧も送らないと、本人のほかは添付を読めない（画面は fileIdsOf で作る）。
func (r *devSeedRun) withFiles(actor *devSeedSession, data map[string]any) (map[string]any, []string, error) {
	raw, err := json.Marshal(data)
	if err != nil || !bytes.Contains(raw, []byte(`"$file"`)) {
		return data, []string{}, err
	}
	img := image.NewGray(image.Rect(0, 0, 320, 200))
	for i := range img.Pix {
		img.Pix[i] = uint8(200 + i%320/16%2*40) // 縞の見本
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, nil, err
	}
	res, err := r.must("upload", actor, http.MethodPost, "/files", 0,
		map[string]any{"name": "原材料表記の見本.png", "contentBase64": base64.StdEncoding.EncodeToString(buf.Bytes())}, http.StatusCreated)
	if err != nil {
		return nil, nil, err
	}
	var f struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(res, &f); err != nil {
		return nil, nil, err
	}
	return devSeedJSON(bytes.ReplaceAll(raw, []byte(`"$file"`), []byte(`"`+f.ID+`"`))), []string{f.ID}, nil
}

// devSeedConfirmerOf は、その人が確認済みかと、確認するときの宣誓を返す。
func devSeedConfirmerOf(c devSeedConfirmation, id uuid.UUID) (done bool, pledges []string) {
	for _, f := range c.Confirmers {
		if f.PersonID == id.String() {
			return f.ConfirmedAt != nil, f.Pledges
		}
	}
	return false, []string{}
}

// form は様式と要件を作り、その提出を進める。
func (r *devSeedRun) form(admin *devSeedSession, f devSeedForm) (string, error) {
	reqID, err := r.requirement(admin, f)
	if err != nil {
		return "", err
	}
	for _, st := range f.Steps {
		if err := r.step(admin, reqID, st); err != nil {
			return "", err
		}
	}
	return reqID, nil
}

// deliver は溜まった配信（受信箱の知らせ・審査の依頼）を済ませる。
func (r *devSeedRun) deliver() error {
	for {
		n, err := r.dispatch.DispatchBatch(tx.WithSystem(r.ctx), 100)
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
	}
}

// RunDevSeed は開発用のテストデータを作る（reset が真なら、作ったものを消してから作る）。
func RunDevSeed(ctx context.Context, cfg *config.Config, log *slog.Logger, version Version, reset bool) (*DevSeedResult, error) {
	if err := RunDevSeedAccounts(ctx, cfg); err != nil {
		return nil, err
	}
	srv, cleanup, err := InitializeServer(ctx, cfg, log, version)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	r := &devSeedRun{ctx: ctx, sys: tx.WithSystem(ctx), h: srv.Handler, origin: config.OriginOf(cfg.AuthURL), pool: srv.Pool,
		dispatch: srv.Dispatcher, sessions: map[string]*devSeedSession{}}
	if reset {
		if err := r.reset(); err != nil {
			return nil, err
		}
	}
	if err := r.foundation(); err != nil {
		return nil, err
	}
	admin, err := r.admin()
	if err != nil {
		return nil, err
	}
	res := &DevSeedResult{BaseURL: config.OriginOf(cfg.AuthURL), People: devSeedPeople}
	for _, f := range devSeedForms {
		reqID, err := r.form(admin, f)
		if err != nil {
			return nil, err
		}
		res.Forms = append(res.Forms, DevSeedForm{Name: f.Name, URL: "/admin/forms/" + reqID})
	}
	if err := r.deliver(); err != nil {
		return nil, err
	}
	if err := r.report(res); err != nil {
		return nil, err
	}
	return res, nil
}

// report は、作った提出の状態と、その画面の URL を集める。
func (r *devSeedRun) report(res *DevSeedResult) error {
	rows, err := r.pool.Query(r.sys, `SELECT f.name, r.id, o.name, p.id, s.id, s.status, COALESCE(pe.display_name, '')
		FROM submission s
		JOIN requirement r ON r.id = s.requirement_id
		JOIN participation p ON p.id = s.participation_id
		JOIN organization o ON o.id = p.organization_id
		LEFT JOIN person pe ON pe.id = s.respondent_person_id
		JOIN form_version v ON v.id = r.form_version_id
		JOIN form_template f ON f.id = v.template_id
		WHERE r.fiscal_year_id = $1 AND r.name = ANY($2)
		ORDER BY r.name, o.name, pe.display_name`, r.fy, devSeedFormNames())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var form, org, status, who string
		var reqID, partID, subID uuid.UUID
		if err := rows.Scan(&form, &reqID, &org, &partID, &subID, &status, &who); err != nil {
			return err
		}
		pg := DevSeedPage{Form: form, Org: org, Who: who, Status: status,
			URL: fmt.Sprintf("/orgs/%s/submissions/%s", partID, reqID)}
		if status == "submitted" || status == "reviewing" || status == "approved" || status == "returned" {
			pg.ReviewURL = fmt.Sprintf("/review/submissions/%s", subID)
		}
		res.Pages = append(res.Pages, pg)
	}
	return rows.Err()
}

func devSeedFormNames() []string {
	out := make([]string, 0, len(devSeedForms))
	for _, f := range devSeedForms {
		out = append(out, f.Name)
	}
	return out
}
