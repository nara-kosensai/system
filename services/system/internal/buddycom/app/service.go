package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/buddycom/domain"
)

// 旧 Hono と同じ操作履歴の名前（audit_event の action）
const (
	actImport    = "buddycom.import"
	actAccount   = "buddycom.account"
	actView      = "buddycom.view"
	actPeriod    = "buddycom.period"
	actReencrypt = "buddycom.reencrypt"
)

var (
	// ErrNotFound は対象がないか、本人に見せてよくない（配布期間外など）
	ErrNotFound = errors.New("buddycom: not found")
	// ErrLoginIDRequired は学籍番号から決められない人に、ログインIDが要るとき
	ErrLoginIDRequired = errors.New("buddycom: login id required")
)

// Actor は操作している人（操作履歴用）。
type Actor struct {
	Person    uuid.UUID
	Session   uuid.UUID
	RequestID string
}

// Service は Buddycom の配布のユースケース。Env が nil なら機能は無効（鍵がない）。
// KOS は Buddycom のアカウントを管理しない。Buddycom 側で作った CSV を取り込み、パスワードを本人に配る。
type Service struct {
	Store  Store
	Runner tx.Runner
	Audit  auditport.Recorder
	// Env は PurposeBuddycom の主鍵。新しく書く暗号文はこれで封じる
	Env crypto.Envelope
	// Legacy は旧い環境変数の鍵（BUDDYCOM_ENC_KEY）。旧い形の暗号文を読むときだけ使う。nil なら読めない
	Legacy []byte
	Now    func() time.Time
}

// ErrDisabled は鍵がなく、機能を使えないとき（旧 Hono では経路がないのと同じ 404 になる）
var ErrDisabled = errors.New("buddycom: disabled")

// Enabled は機能が有効か（新しい鍵か旧い鍵のどちらかがあるか）。
func (s *Service) Enabled() bool { return s.Env != nil || s.Legacy != nil }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// packPassword は暗号文の平文。学籍番号を先頭に入れ、別の人の行に差し替えても開けないようにする
// （crypto.Envelope には追加認証データを渡せないため。学籍番号に NUL は入らない）。
func packPassword(studentNo, password string) []byte {
	return []byte(studentNo + "\x00" + password)
}

// sealPassword はパスワードを封じる。新しい鍵がなければ旧い形で書く
// （本番に ENC_KEYS_BUDDYCOM を入れる前でも配布を止めず、Hono に戻しても読めるようにするため）。
func (s *Service) sealPassword(ctx context.Context, studentNo, password string) ([]byte, error) {
	if s.Env == nil {
		return domain.EncryptLegacy(s.Legacy, studentNo, password, nil)
	}
	return s.Env.Seal(ctx, crypto.PurposeBuddycom, packPassword(studentNo, password))
}

// openPassword はパスワードを開く。空の暗号文は「パスワードなし」。新しい形を先に試し、開けなければ旧い形を試す。
func (s *Service) openPassword(ctx context.Context, studentNo string, enc []byte) (string, error) {
	if len(enc) == 0 {
		return "", nil
	}
	if s.Env == nil {
		return domain.DecryptLegacy(s.Legacy, studentNo, enc)
	}
	plain, err := s.Env.Open(ctx, crypto.PurposeBuddycom, enc)
	if err != nil {
		if s.Legacy == nil {
			return "", err
		}
		pw, lerr := domain.DecryptLegacy(s.Legacy, studentNo, enc)
		if lerr != nil {
			return "", err
		}
		return pw, nil
	}
	no, pw, ok := bytes.Cut(plain, []byte{0})
	if !ok || string(no) != studentNo {
		return "", errors.New("buddycom: password belongs to another account")
	}
	return string(pw), nil
}

func (s *Service) record(ctx context.Context, actor Actor, action, kind, id string, changes map[string]any) error {
	return s.Audit.Record(ctx, auditport.Event{
		ActorPersonID:  actor.Person,
		ActorSessionID: actor.Session,
		Action:         action,
		ResourceKind:   kind,
		ResourceID:     id,
		Result:         "success",
		RequestID:      actor.RequestID,
		Changes:        changes,
	})
}

func (s *Service) personByID(ctx context.Context, id int) (*domain.Person, error) {
	ps, err := s.Store.Persons(ctx)
	if err != nil {
		return nil, err
	}
	for i := range ps {
		if ps[i].ID == id {
			return &ps[i], nil
		}
	}
	return nil, ErrNotFound
}

func deptIDsOf(p domain.Person) []int {
	ids := make([]int, 0, len(p.Roles))
	for _, r := range p.Roles {
		ids = append(ids, r.DepartmentID)
	}
	return ids
}

// CardView は本人のカード（配布中の分だけ）。
type CardView struct {
	LoginID   string
	Password  string
	ClosesAt  *time.Time
	ViewedAt  *time.Time
	StudentNo string
}

// visibleAccount は本人に見せてよいアカウントと、配布の締切を返す。期間外・未登録は ErrNotFound。
func (s *Service) visibleAccount(ctx context.Context, userID int) (*StoredAccount, *time.Time, error) {
	me, err := s.personByID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	acc, err := s.Store.Account(ctx, domain.AccountKey(me.ID, me.Email))
	if err != nil {
		return nil, nil, err
	}
	if acc == nil {
		return nil, nil, ErrNotFound
	}
	global, err := s.Store.GlobalPeriod(ctx)
	if err != nil {
		return nil, nil, err
	}
	depts, err := s.Store.DeptPeriods(ctx)
	if err != nil {
		return nil, nil, err
	}
	open, closes := domain.Distribution(global, depts, deptIDsOf(*me), s.now())
	// 管理者と幹部は、配布期間に関係なく常に自分の分を見られる
	if !open && !me.IsAdmin && !me.IsManager() {
		return nil, nil, ErrNotFound
	}
	return acc, closes, nil
}

// MyCard は本人のカード（GET /api/app/buddycom）。
func (s *Service) MyCard(ctx context.Context, userID int) (CardView, error) {
	acc, closes, err := s.visibleAccount(ctx, userID)
	if err != nil {
		return CardView{}, err
	}
	key := acc.StudentNo
	v := CardView{LoginID: domain.LoginID(key, deref(acc.LoginID)), ClosesAt: closes, ViewedAt: acc.FirstViewedAt, StudentNo: key}
	v.Password, err = s.openPassword(ctx, key, acc.PasswordEnc)
	return v, err
}

// MarkViewed は本人の初めての表示を記録する（2回目以降は何もしない）。
func (s *Service) MarkViewed(ctx context.Context, userID int) error {
	acc, _, err := s.visibleAccount(ctx, userID)
	if err != nil {
		return err
	}
	return s.Store.MarkViewed(ctx, acc.StudentNo, s.now())
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Summary は CSV と、ユーザーとの突き合わせの結果（保存しない）。
type Summary struct {
	Accounts        int
	Matched         int
	Others          int // 数字でない ID の行（教員・共用）。保存する
	Ignored         int
	Unmatched       []Unmatched
	EmailMismatches []EmailMismatch
	WithoutAccount  []PersonRef
	Errors          []domain.CSVError
}

// Unmatched は CSV にあって、ユーザーのいない行。
type Unmatched struct{ StudentNo, DisplayName string }

// EmailMismatch は CSV と登録のメールアドレスが違う行。
type EmailMismatch struct{ StudentNo, CSVEmail, AppEmail string }

// PersonRef は学籍番号のない人か、CSV にない人。
type PersonRef struct {
	UserID int
	Name   string
}

// Analyze は CSV を読んで突き合わせる（保存しない）。
func (s *Service) Analyze(ctx context.Context, csv string) (domain.ParseResult, Summary, error) {
	parsed := domain.ParseBuddycomCSV(csv)
	people, err := s.Store.Persons(ctx)
	if err != nil {
		return parsed, Summary{}, err
	}
	byNo := map[string]domain.Person{}
	for _, p := range people {
		if no, ok := domain.StudentNoFromEmail(p.Email); ok {
			byNo[no] = p
		}
	}
	csvNos := map[string]bool{}
	for _, a := range parsed.Accounts {
		csvNos[a.StudentNo] = true
	}
	sum := Summary{Accounts: len(parsed.Accounts), Others: parsed.Others, Ignored: parsed.Ignored, Errors: parsed.Errors}
	for _, a := range parsed.Accounts {
		u, ok := byNo[a.StudentNo]
		if !ok {
			sum.Unmatched = append(sum.Unmatched, Unmatched{StudentNo: a.StudentNo, DisplayName: a.DisplayName})
			continue
		}
		sum.Matched++
		if a.Email != nil && !strings.EqualFold(*a.Email, u.Email) {
			sum.EmailMismatches = append(sum.EmailMismatches, EmailMismatch{StudentNo: a.StudentNo, CSVEmail: *a.Email, AppEmail: u.Email})
		}
	}
	for _, p := range people {
		no, ok := domain.StudentNoFromEmail(p.Email)
		if !ok || !csvNos[no] {
			sum.WithoutAccount = append(sum.WithoutAccount, PersonRef{UserID: p.ID, Name: p.Name})
		}
	}
	return parsed, sum, nil
}

// Import は CSV を取り込む（保存は暗号化して、1トランザクション）。検査の失敗は errs に返し、何も保存しない。
func (s *Service) Import(ctx context.Context, actor Actor, csv string) (Summary, []domain.CSVError, error) {
	parsed, sum, err := s.Analyze(ctx, csv)
	if err != nil {
		return sum, nil, err
	}
	if len(parsed.Errors) > 0 {
		return sum, parsed.Errors, nil
	}
	now := s.now()
	rows := make([]StoredAccount, 0, len(parsed.Accounts))
	for _, a := range parsed.Accounts {
		row := StoredAccount{Account: domain.Account{StudentNo: a.StudentNo, DisplayName: a.DisplayName, OrgName: a.OrgName, RoleName: a.RoleName, Email: a.Email, ImportedAt: now}}
		enc, err := s.sealPassword(ctx, a.StudentNo, a.Password)
		if err != nil {
			return sum, nil, err
		}
		row.PasswordEnc = enc
		rows = append(rows, row)
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		before, err := s.Store.Accounts(ctx)
		if err != nil {
			return err
		}
		if err := s.Store.MergeImported(ctx, rows, now); err != nil {
			return err
		}
		after, err := s.Store.Accounts(ctx)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, actImport, "buddycom", "", map[string]any{
			"before": map[string]any{"count": len(before)}, "after": map[string]any{"count": len(after)},
		})
	})
	return sum, nil, err
}

// AdminView は管理者が1人分のログインIDとパスワードを表示する（操作履歴に残す。パスワードは残さない）。
func (s *Service) AdminView(ctx context.Context, actor Actor, userID int) (string, string, error) {
	p, err := s.personByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	key := domain.AccountKey(p.ID, p.Email)
	acc, err := s.Store.Account(ctx, key)
	if err != nil {
		return "", "", err
	}
	if acc == nil {
		return "", "", ErrNotFound
	}
	pw, err := s.openPassword(ctx, key, acc.PasswordEnc)
	if err != nil {
		return "", "", err
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.record(ctx, actor, actView, "user", fmt.Sprint(userID), nil)
	})
	return domain.LoginID(key, deref(acc.LoginID)), pw, err
}

// AccountInput は1人分の登録（管理者）。LoginID が nil なら今のまま、空文字なら学籍番号から決める形に戻す。
type AccountInput struct {
	LoginID     *string
	Password    string
	DisplayName *string
}

// UpsertUser は1人分を追加・上書きする（上書きしたときは初回表示を消す）。戻り値はログインID。
func (s *Service) UpsertUser(ctx context.Context, actor Actor, userID int, in AccountInput) (string, error) {
	p, err := s.personByID(ctx, userID)
	if err != nil {
		return "", err
	}
	key := domain.AccountKey(p.ID, p.Email)
	existing, err := s.Store.Account(ctx, key)
	if err != nil {
		return "", err
	}
	_, hasNo := domain.StudentNoFromEmail(p.Email)
	manual := in.LoginID != nil && *in.LoginID != ""
	existingLogin := existing != nil && deref(existing.LoginID) != ""
	// 学籍番号から決められない人は、ログインIDを手動で決めてもらう
	if !hasNo && !manual && !existingLogin {
		return "", ErrLoginIDRequired
	}
	row := StoredAccount{Account: domain.Account{StudentNo: key, ImportedAt: s.now()}}
	row.DisplayName = p.Name
	row.Email = &p.Email
	if existing != nil {
		row.OrgName, row.RoleName = existing.OrgName, existing.RoleName
		row.DisplayName = existing.DisplayName
		row.Email = existing.Email
		if row.Email == nil {
			row.Email = &p.Email
		}
	}
	if in.DisplayName != nil {
		row.DisplayName = *in.DisplayName
	}
	switch {
	case in.LoginID == nil:
		if existing != nil {
			row.LoginID = existing.LoginID
		}
	case *in.LoginID == "":
		row.LoginID = nil
	default:
		v := *in.LoginID
		row.LoginID = &v
	}
	enc, err := s.sealPassword(ctx, key, in.Password)
	if err != nil {
		return "", err
	}
	row.PasswordEnc = enc
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SaveAccount(ctx, row, s.now()); err != nil {
			return err
		}
		return s.record(ctx, actor, actAccount, "buddycom", "user:"+key, map[string]any{
			"before": map[string]any{"exists": existing != nil}, "after": map[string]any{"exists": true},
		})
	})
	if err != nil {
		return "", err
	}
	return domain.LoginID(key, deref(row.LoginID)), nil
}

// Status は管理者の配布状況（パスワードは含まない）。
type Status struct {
	Accounts int
	Matched  int
	Viewed   int
	Unviewed int
	Users    []StatusUser
}

// StatusUser は人ごとの状態（none・viewed・unviewed）。
type StatusUser struct {
	UserID        int
	Name          string
	StudentNo     *string
	DepartmentIDs []int
	State         string
	FirstViewedAt *time.Time
}

// Status は配布状況を返す。
func (s *Service) Status(ctx context.Context) (Status, error) {
	people, err := s.Store.Persons(ctx)
	if err != nil {
		return Status{}, err
	}
	accounts, err := s.Store.Accounts(ctx)
	if err != nil {
		return Status{}, err
	}
	byNo := map[string]domain.Account{}
	for _, a := range accounts {
		byNo[a.StudentNo] = a
	}
	out := Status{Accounts: len(accounts), Users: []StatusUser{}}
	for _, p := range people {
		no, ok := domain.StudentNoFromEmail(p.Email)
		u := StatusUser{UserID: p.ID, Name: p.Name, DepartmentIDs: deptIDsOf(p), State: "none"}
		if ok {
			u.StudentNo = &no
		}
		if a, has := byNo[domain.AccountKey(p.ID, p.Email)]; has {
			u.State = "unviewed"
			if a.FirstViewedAt != nil {
				u.State = "viewed"
				u.FirstViewedAt = a.FirstViewedAt
				out.Viewed++
			} else {
				out.Unviewed++
			}
			out.Matched++
		}
		out.Users = append(out.Users, u)
	}
	return out, nil
}

// PeriodsView は配布期間の設定と、部門ごとの状況。
type PeriodsView struct {
	Global      domain.Period
	GlobalState domain.State
	Departments []DeptPeriodView
}

// DeptPeriodView は部門ごとの期間（own は部門の設定。effective は使われる期間）。
type DeptPeriodView struct {
	DepartmentID int
	Name         string
	Own          domain.Period
	Effective    domain.Resolved
	EffState     domain.State
	Target       int
	Viewed       int
}

// Periods は配布期間の一覧を返す。
func (s *Service) Periods(ctx context.Context) (PeriodsView, error) {
	global, err := s.Store.GlobalPeriod(ctx)
	if err != nil {
		return PeriodsView{}, err
	}
	depts, err := s.Store.DeptPeriods(ctx)
	if err != nil {
		return PeriodsView{}, err
	}
	departments, err := s.Store.Departments(ctx)
	if err != nil {
		return PeriodsView{}, err
	}
	people, err := s.Store.Persons(ctx)
	if err != nil {
		return PeriodsView{}, err
	}
	accounts, err := s.Store.Accounts(ctx)
	if err != nil {
		return PeriodsView{}, err
	}
	byNo := map[string]domain.Account{}
	for _, a := range accounts {
		byNo[a.StudentNo] = a
	}
	at := s.now()
	out := PeriodsView{Global: global, GlobalState: domain.StateAt(global, at), Departments: []DeptPeriodView{}}
	for _, d := range departments {
		var own domain.Period
		if p, ok := depts[d.ID]; ok {
			own = p
		}
		eff := domain.ResolvePeriod(global, &own)
		v := DeptPeriodView{DepartmentID: d.ID, Name: d.Name, Own: own, Effective: eff, EffState: domain.StateAt(eff.Period, at)}
		for _, p := range people {
			isMember := false
			for _, r := range p.Roles {
				isMember = isMember || r.DepartmentID == d.ID
			}
			if !isMember {
				continue
			}
			if a, ok := byNo[domain.AccountKey(p.ID, p.Email)]; ok {
				v.Target++
				if a.FirstViewedAt != nil {
					v.Viewed++
				}
			}
		}
		out.Departments = append(out.Departments, v)
	}
	return out, nil
}

func periodJSON(p *domain.Period) map[string]any {
	if p == nil {
		return nil
	}
	out := map[string]any{"opensAt": nil, "closesAt": nil}
	if p.OpensAt != nil {
		out["opensAt"] = p.OpensAt.UTC().Format(time.RFC3339Nano)
	}
	if p.ClosesAt != nil {
		out["closesAt"] = p.ClosesAt.UTC().Format(time.RFC3339Nano)
	}
	return out
}

// SetGlobalPeriod は全体の配布期間を変える。
func (s *Service) SetGlobalPeriod(ctx context.Context, actor Actor, p domain.Period) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		before, err := s.Store.GlobalPeriod(ctx)
		if err != nil {
			return err
		}
		if err := s.Store.SetGlobalPeriod(ctx, p); err != nil {
			return err
		}
		return s.record(ctx, actor, actPeriod, "buddycom_period", "", map[string]any{
			"before": periodJSON(&before), "after": periodJSON(&p),
		})
	})
}

// SetDeptPeriod は部門の配布期間を変える（部門がなければ ErrNotFound）。両方空なら全体に戻す。
func (s *Service) SetDeptPeriod(ctx context.Context, actor Actor, departmentID int, p domain.Period) error {
	depts, err := s.Store.Departments(ctx)
	if err != nil {
		return err
	}
	known := false
	for _, d := range depts {
		known = known || d.ID == departmentID
	}
	if !known {
		return ErrNotFound
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		before, err := s.Store.DeptPeriod(ctx, departmentID)
		if err != nil {
			return err
		}
		if err := s.Store.SetDeptPeriod(ctx, departmentID, p); err != nil {
			return err
		}
		var after map[string]any
		if p.Has() {
			after = periodJSON(&p)
		}
		return s.record(ctx, actor, actPeriod, "department", fmt.Sprint(departmentID), map[string]any{
			"before": periodJSON(before), "after": after,
		})
	})
}
