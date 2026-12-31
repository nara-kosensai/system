package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// UsersService は利用者（管理者の画面の「ユーザー」）・有効化・Entra の本人確認の解除・操作履歴・初回確認の
// ユースケース。旧 Hono の admin の routes.ts（users・identity・audit）・store.ts・activation の写し（16-FR-20）。
// 規則（自分の管理者の外し・自分の削除・メールと学籍番号の重複・課班の所属）と操作履歴の形は旧と同じ。

// AdminState は利用者の管理者の状態（旧 users の is_admin と admin_since）。
type AdminState struct {
	ID         int
	Email      string
	IsAdmin    bool
	AdminSince *time.Time
}

// UserActivation は利用者の有効になる日時（旧 users.activated_at）。
type UserActivation struct {
	UserID      int
	ActivatedAt *time.Time
}

// AuditLog は旧 audit_logs の1行（操作した人の名前つき）。
type AuditLog struct {
	ID        int
	ActorID   *int
	Action    string
	Target    *string
	Before    map[string]any
	After     map[string]any
	CreatedAt time.Time
	ActorName *string
}

// LegacyUser は旧 users の本人（ログイン中の人の情報）。
type LegacyUser struct {
	Email       string
	Name        string
	IsAdmin     bool
	ConfirmedAt *time.Time
}

// OnboardingRole は初回確認で見せる、希望の入力が要る役職。
type OnboardingRole struct {
	DepartmentID         int
	Name                 string
	RequiresAvailability bool
}

// UsersStore は利用者・有効化・操作履歴・初回確認の永続化。実装は adapter/out/pg（旧 Drizzle の表をそのまま読み書きする）。
// 削除や役職の変更の連鎖（編成の台帳・Buddycom の利用の許可の計算）は、DB のトリガーが書く（00099 など）。
type UsersStore interface {
	Departments(ctx context.Context) ([]Department, error)
	Units(ctx context.Context) ([]Unit, error)
	// Users は利用者の一覧（id の順。役職つき）。ids を渡すと、その人だけ
	Users(ctx context.Context, ids []int) ([]domain.User, error)
	AdminStateByID(ctx context.Context, id int) (*AdminState, error)
	AdminStatesByEmail(ctx context.Context, emails []string) ([]AdminState, error)
	// EmailTaken は except 以外の人が同じメールを使っているか（except が 0 なら全員）
	EmailTaken(ctx context.Context, email string, except int) (bool, error)
	StudentNoTaken(ctx context.Context, studentNo string, except int) (bool, error)
	// InsertUser は利用者を作る。登録した人は、最初から有効（activatedAt）
	InsertUser(ctx context.Context, in domain.UserInput, studentNo *string, adminSince *time.Time, activatedAt time.Time) (int, error)
	UpdateUser(ctx context.Context, id int, in domain.UserInput, studentNo *string, adminSince *time.Time) error
	// DeleteIdentity は Entra の本人確認の固定を外す（メールが変わったとき）
	DeleteIdentity(ctx context.Context, userID int) error
	DeleteUser(ctx context.Context, id int) error
	// SetRoles は役職を差分で置き換える。外れた部門の持ち場のメンバーからも外す（残る役職の確認日時は保つ）
	SetRoles(ctx context.Context, userID int, roles []domain.UserRole) error
	// SetUserGroups は執行部・放送部の所属を置き換える（同じ人の高実の所属は変えない。同じ tx の中で呼ぶ）
	SetUserGroups(ctx context.Context, userID int, groups []domain.UserGroup) error
	// ClearIdentity は Entra の固定を消す。消したら、その tid・oid を返す。固定がなければ ok=false
	ClearIdentity(ctx context.Context, userID int) (tid, oid string, ok bool, err error)
	UserActivations(ctx context.Context) ([]UserActivation, error)
	// SetActivation は個人の有効になる日時を設定する（nil で停止）。管理者・幹部は対象外。変えた ID を返す
	SetActivation(ctx context.Context, ids []int, at *time.Time) ([]int, error)
	// InactiveUsers は ids のうち、今（now）ログインできない人
	InactiveUsers(ctx context.Context, ids []int, now time.Time) ([]int, error)
	// RevokeSessions は旧 users の人の全セッションを失効させる（有効化の停止などで、次の要求から効かせる）
	RevokeSessions(ctx context.Context, legacyIDs []int, now time.Time) error
	// AdminSince は管理者になった日時。管理者でない（または登録のない）人は nil
	AdminSince(ctx context.Context, id int) (*time.Time, error)
	AuditLogs(ctx context.Context, limit int, before *int, since time.Time) ([]AuditLog, error)
	LegacyUser(ctx context.Context, id int) (LegacyUser, bool, error)
	// Active はログインできるか（旧 findUser の有効化の検査と同じ）。登録のない人は false
	Active(ctx context.Context, id int, now time.Time) (bool, error)
	OnboardingRoles(ctx context.Context, id int) ([]OnboardingRole, error)
	ConfirmOnboarding(ctx context.Context, id int, now time.Time) error
}

// UsersService は利用者・有効化などの操作をまとめる。
type UsersService struct {
	Store  UsersStore
	Runner tx.Runner
	Audit  auditport.Recorder
	Clock  clock.Clock
}

// ImportResult は CSV の取り込みの結果。Errors があれば何も登録していない。DryRun なら登録せず Preview を返す。
type ImportResult struct {
	Errors  []domain.CSVError
	DryRun  bool
	Preview []domain.UserInput
	Created int
	Updated int
}

// ActivationView は有効化の一覧（旧 GET /api/admin/activation の応答）。
type ActivationView struct {
	Now         time.Time
	Departments []ActivationDepartment
	Users       []ActivationUser
}

// ActivationDepartment は部門の有効化の状態。
type ActivationDepartment struct {
	DepartmentID int
	Name         string
	Members      int
	ActivatedAt  *time.Time
	Status       string
}

// ActivationUser は利用者の有効化の状態。Via は空なら null。
type ActivationUser struct {
	UserID      int
	ActivatedAt *time.Time
	Status      string
	Via         string
	At          *time.Time
}

// LegacyMe は旧 Hono の /api/me の応答（ログイン中の人）。
type LegacyMe struct {
	ID        int
	Email     string
	Name      string
	IsAdmin   bool
	Confirmed bool
}

// OnboardingView は初回確認の状態（旧 /api/me/onboarding）。
type OnboardingView struct {
	Confirmed bool
	Roles     []OnboardingRole
}

// ListUsers は利用者の一覧。
func (s *UsersService) ListUsers(ctx context.Context) ([]domain.User, error) {
	return s.Store.Users(ctx, nil)
}

// CreateUser は利用者を作る。課・班が部門のものでなければ ErrUnknownUnit、メールか学籍番号が重ならなければ作る。
func (s *UsersService) CreateUser(ctx context.Context, actor Actor, in domain.UserInput) (domain.User, error) {
	var out domain.User
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.checkUnits(ctx, in.Roles); err != nil {
			return err
		}
		taken, err := s.Store.EmailTaken(ctx, in.Email, 0)
		if err != nil {
			return err
		}
		if taken {
			return domain.ErrEmailTaken
		}
		sn, err := s.studentNoFree(ctx, in, 0)
		if err != nil {
			return err
		}
		now := s.Clock.Now()
		id, err := s.Store.InsertUser(ctx, in, sn, adminSinceOf(now, in.IsAdmin, nil), now)
		if err != nil {
			return err
		}
		if err := s.Store.SetRoles(ctx, id, in.Roles); err != nil {
			return err
		}
		if in.GroupsSet {
			if err := s.Store.SetUserGroups(ctx, id, in.Groups); err != nil {
				return err
			}
		}
		out, err = s.userByID(ctx, id)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "user.create", "user", strconv.Itoa(id),
			map[string]any{"before": nil, "after": userMap(out)})
	})
	return out, err
}

// UpdateUser は利用者を変える。自分の管理者を外すのは ErrCannotDemoteSelf。利用者がいなければ ErrNotFound。
func (s *UsersService) UpdateUser(ctx context.Context, actor Actor, id int, in domain.UserInput) (domain.User, error) {
	if id == actor.LegacyID && !in.IsAdmin {
		return domain.User{}, domain.ErrCannotDemoteSelf
	}
	var out domain.User
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.checkUnits(ctx, in.Roles); err != nil {
			return err
		}
		before, err := s.userByID(ctx, id)
		if err != nil {
			return err
		}
		taken, err := s.Store.EmailTaken(ctx, in.Email, id)
		if err != nil {
			return err
		}
		if taken {
			return domain.ErrEmailTaken
		}
		sn, err := s.studentNoFree(ctx, in, id)
		if err != nil {
			return err
		}
		// メールが変わる＝別の人の可能性があるので、固定した Entra の本人確認は解く
		if strings.ToLower(before.Email) != strings.ToLower(in.Email) {
			if err := s.Store.DeleteIdentity(ctx, id); err != nil {
				return err
			}
		}
		cur, err := s.Store.AdminStateByID(ctx, id)
		if err != nil {
			return err
		}
		if err := s.Store.UpdateUser(ctx, id, in, sn, adminSinceOf(s.Clock.Now(), in.IsAdmin, cur)); err != nil {
			return err
		}
		if err := s.Store.SetRoles(ctx, id, in.Roles); err != nil {
			return err
		}
		if in.GroupsSet {
			if err := s.Store.SetUserGroups(ctx, id, in.Groups); err != nil {
				return err
			}
		}
		// 所属や幹部でなくなって有効でなくなったら、ログインも切る
		if err := s.revokeInactive(ctx, []int{id}, s.Clock.Now()); err != nil {
			return err
		}
		out, err = s.userByID(ctx, id)
		if err != nil {
			return err
		}
		return s.record(ctx, actor, "user.update", "user", strconv.Itoa(id),
			map[string]any{"before": userMap(before), "after": userMap(out)})
	})
	return out, err
}

// DeleteUser は利用者を消す。自分は消せない（ErrCannotDeleteSelf）。いなければ ErrNotFound。
func (s *UsersService) DeleteUser(ctx context.Context, actor Actor, id int) error {
	if id == actor.LegacyID {
		return domain.ErrCannotDeleteSelf
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		before, err := s.userByID(ctx, id)
		if err != nil {
			return err
		}
		if err := s.Store.DeleteUser(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, actor, "user.delete", "user", strconv.Itoa(id),
			map[string]any{"before": userMap(before), "after": nil})
	})
}

// ImportUsers は利用者の CSV を読んで登録する（メールが同じ人は更新）。1行でも誤りがあれば何もしない。
// 自分の管理者を外す内容なら ErrCannotDemoteSelf。学籍番号が他の人と重なれば ErrStudentNoTaken（全部取り消す）。
func (s *UsersService) ImportUsers(ctx context.Context, actor Actor, text string, dryRun bool) (ImportResult, error) {
	depts, err := s.Store.Departments(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	units, err := s.Store.Units(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	refs := make([]domain.DeptRef, 0, len(depts))
	for _, d := range depts {
		refs = append(refs, domain.DeptRef{ID: d.ID, Name: d.Name})
	}
	urefs := make([]domain.UnitRef, 0, len(units))
	for _, u := range units {
		urefs = append(urefs, domain.UnitRef{ID: u.ID, DepartmentID: u.DepartmentID, Name: u.Name})
	}
	users, errs := domain.ParseUserCSV(text, refs, urefs)
	if len(errs) > 0 {
		return ImportResult{Errors: errs}, nil
	}
	// 自分自身から管理者権限を外してロックアウトするのを防ぐ（ユーザー編集と同じ）
	all, err := s.Store.Users(ctx, nil)
	if err != nil {
		return ImportResult{}, err
	}
	for _, self := range all {
		if self.ID != actor.LegacyID {
			continue
		}
		for _, u := range users {
			if u.Email == self.Email && !u.IsAdmin {
				return ImportResult{}, domain.ErrCannotDemoteSelf
			}
		}
	}
	if dryRun {
		return ImportResult{DryRun: true, Preview: users}, nil
	}
	var res ImportResult
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		emails := make([]string, 0, len(users))
		for _, u := range users {
			emails = append(emails, u.Email)
		}
		existing := map[string]AdminState{}
		if len(emails) > 0 {
			rows, err := s.Store.AdminStatesByEmail(ctx, emails)
			if err != nil {
				return err
			}
			for _, r := range rows {
				existing[r.Email] = r
			}
		}
		now := s.Clock.Now()
		created, updated := 0, 0
		changed := []int{}
		for _, in := range users {
			prev, found := existing[in.Email]
			except := 0
			var cur *AdminState
			if found {
				except = prev.ID
				cur = &prev
			}
			sn, err := s.studentNoFree(ctx, in, except)
			if err != nil {
				return err
			}
			if !found {
				id, err := s.Store.InsertUser(ctx, in, sn, adminSinceOf(now, in.IsAdmin, nil), now)
				if err != nil {
					return err
				}
				if err := s.Store.SetRoles(ctx, id, in.Roles); err != nil {
					return err
				}
				created++
				continue
			}
			if err := s.Store.UpdateUser(ctx, prev.ID, in, sn, adminSinceOf(now, in.IsAdmin, cur)); err != nil {
				return err
			}
			if err := s.Store.SetRoles(ctx, prev.ID, in.Roles); err != nil {
				return err
			}
			updated++
			changed = append(changed, prev.ID)
		}
		if err := s.revokeInactive(ctx, changed, now); err != nil {
			return err
		}
		res = ImportResult{Created: created, Updated: updated}
		return s.record(ctx, actor, "user.import", "users", "",
			map[string]any{"before": nil, "after": map[string]any{"created": created, "updated": updated}})
	})
	return res, err
}

// ClearIdentity は Entra の本人確認の固定を解く（アカウントを作り直した人が、次のログインで固定し直せるように）。
// 解いたら true。固定がなければ false。
func (s *UsersService) ClearIdentity(ctx context.Context, actor Actor, id int) (bool, error) {
	var ok bool
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		tid, oid, found, err := s.Store.ClearIdentity(ctx, id)
		if err != nil || !found {
			ok = false
			return err
		}
		ok = true
		return s.record(ctx, actor, "user.identity.clear", "user", strconv.Itoa(id),
			map[string]any{"before": map[string]any{"tid": tid, "oid": oid}, "after": nil})
	})
	return ok, err
}

// Activation は有効化の一覧を返す（今の時刻で、個人と部門の状態を決める）。
func (s *UsersService) Activation(ctx context.Context) (ActivationView, error) {
	now := s.Clock.Now()
	acts, err := s.Store.UserActivations(ctx)
	if err != nil {
		return ActivationView{}, err
	}
	depts, err := s.Store.Departments(ctx)
	if err != nil {
		return ActivationView{}, err
	}
	users, err := s.Store.Users(ctx, nil)
	if err != nil {
		return ActivationView{}, err
	}
	userAt := map[int]*time.Time{}
	for _, a := range acts {
		userAt[a.UserID] = a.ActivatedAt
	}
	deptAt := map[int]*time.Time{}
	for _, d := range depts {
		deptAt[d.ID] = d.ActivatedAt
	}
	view := ActivationView{Now: now, Departments: []ActivationDepartment{}, Users: []ActivationUser{}}
	for _, d := range depts {
		own := deptAt[d.ID]
		st := domain.ActivationOf(false, false, nil, []*time.Time{own}, now)
		members := 0
		for _, u := range users {
			for _, r := range u.Roles {
				if r.DepartmentID == d.ID {
					members++
					break
				}
			}
		}
		view.Departments = append(view.Departments, ActivationDepartment{DepartmentID: d.ID, Name: d.Name,
			Members: members, ActivatedAt: own, Status: st.Status})
	}
	for _, u := range users {
		own := userAt[u.ID]
		isManager := false
		var roleDepts []*time.Time
		for _, r := range u.Roles {
			if r.Kind == "manager" {
				isManager = true
			}
			roleDepts = append(roleDepts, deptAt[r.DepartmentID])
		}
		st := domain.ActivationOf(u.IsAdmin, isManager, own, roleDepts, now)
		view.Users = append(view.Users, ActivationUser{UserID: u.ID, ActivatedAt: own, Status: st.Status,
			Via: st.Via, At: st.At})
	}
	return view, nil
}

// SetActivation は個人の有効になる日時を設定する。mode は now（今）・at（at の日時）・off（停止）。
// 知らない ID があれば ErrNotFound。有効でなくなった人のセッションは、ここで失効させる（旧 Hono は次の要求から 401 になっていた）。
func (s *UsersService) SetActivation(ctx context.Context, actor Actor, ids []int, mode string, at *time.Time) (int, *time.Time, error) {
	now := s.Clock.Now()
	var activatedAt *time.Time
	switch mode {
	case "now":
		activatedAt = &now
	case "at":
		activatedAt = at
	}
	users, err := s.Store.Users(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	known := map[int]bool{}
	for _, u := range users {
		known[u.ID] = true
	}
	for _, id := range ids {
		if !known[id] {
			return 0, nil, domain.ErrNotFound
		}
	}
	var updated int
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		rows, err := s.Store.SetActivation(ctx, ids, activatedAt)
		if err != nil {
			return err
		}
		updated = len(rows)
		var logged any
		if activatedAt != nil {
			// 旧 Hono の toISOString と同じ形（ミリ秒まで）
			logged = activatedAt.UTC().Format("2006-01-02T15:04:05.000Z")
		}
		if err := s.record(ctx, actor, "activation.set", "activation", "",
			map[string]any{"before": nil, "after": map[string]any{"target": "users", "ids": rows, "activatedAt": logged}}); err != nil {
			return err
		}
		return s.revokeInactive(ctx, ids, now)
	})
	return updated, activatedAt, err
}

// revokeInactive は ids のうち、今ログインできなくなった人のセッションを失効させる（呼び出し元のトランザクションに入る）。
func (s *UsersService) revokeInactive(ctx context.Context, ids []int, now time.Time) error {
	inactive, err := s.Store.InactiveUsers(ctx, ids, now)
	if err != nil || len(inactive) == 0 {
		return err
	}
	return s.Store.RevokeSessions(ctx, inactive, now)
}

// AuditLogs は操作履歴の一覧（新しい順）。自分が管理者になる前の履歴は見せない（管理者になった日時が分からなければ、空）。
func (s *UsersService) AuditLogs(ctx context.Context, actor Actor, limit int, before *int) ([]AuditLog, error) {
	since, err := s.Store.AdminSince(ctx, actor.LegacyID)
	if err != nil {
		return nil, err
	}
	if since == nil {
		return []AuditLog{}, nil
	}
	return s.Store.AuditLogs(ctx, limit, before, *since)
}

// Active はログインできる人か（旧 Hono が利用者ごとに確かめていたもの）。
func (s *UsersService) Active(ctx context.Context, legacyID int) (bool, error) {
	return s.Store.Active(ctx, legacyID, s.Clock.Now())
}

// LegacyMe は旧 /api/me の応答を作る。ログインできない人・旧 users の行がない人は ok=false。
// 管理者は、旧の管理者であり、かつ Go の判定（principalAdmin）でも管理者のときだけ true。
func (s *UsersService) LegacyMe(ctx context.Context, legacyID int, principalAdmin bool) (LegacyMe, bool, error) {
	active, err := s.Active(ctx, legacyID)
	if err != nil || !active {
		return LegacyMe{}, false, err
	}
	u, found, err := s.Store.LegacyUser(ctx, legacyID)
	if err != nil || !found {
		return LegacyMe{}, false, err
	}
	return LegacyMe{ID: legacyID, Email: u.Email, Name: u.Name, IsAdmin: u.IsAdmin && principalAdmin,
		Confirmed: u.ConfirmedAt != nil}, true, nil
}

// Confirmed は初回確認が済んでいるか（管理者の API は、これがないと 403 onboarding_required）。
func (s *UsersService) Confirmed(ctx context.Context, legacyID int) (bool, error) {
	u, found, err := s.Store.LegacyUser(ctx, legacyID)
	return found && u.ConfirmedAt != nil, err
}

// Onboarding は初回確認の状態と、希望の入力が要る役職を返す。ログインできない人は ok=false。
func (s *UsersService) Onboarding(ctx context.Context, legacyID int) (OnboardingView, bool, error) {
	active, err := s.Active(ctx, legacyID)
	if err != nil || !active {
		return OnboardingView{}, false, err
	}
	u, found, err := s.Store.LegacyUser(ctx, legacyID)
	if err != nil || !found {
		return OnboardingView{}, false, err
	}
	roles, err := s.Store.OnboardingRoles(ctx, legacyID)
	if err != nil {
		return OnboardingView{}, false, err
	}
	return OnboardingView{Confirmed: u.ConfirmedAt != nil, Roles: roles}, true, nil
}

// ConfirmOnboarding は初回確認を済ませる（利用者と、その役職の確認日時）。ログインできない人は ok=false。
func (s *UsersService) ConfirmOnboarding(ctx context.Context, legacyID int) (bool, error) {
	active, err := s.Active(ctx, legacyID)
	if err != nil || !active {
		return false, err
	}
	return true, s.Runner.Run(ctx, func(ctx context.Context) error {
		return s.Store.ConfirmOnboarding(ctx, legacyID, s.Clock.Now())
	})
}

// checkUnits は役職の課・班が、その役職の部門のものかを確かめる（旧 unitsBelong）。
func (s *UsersService) checkUnits(ctx context.Context, roles []domain.UserRole) error {
	need := false
	for _, r := range roles {
		if r.UnitID != nil {
			need = true
		}
	}
	if !need {
		return nil
	}
	units, err := s.Store.Units(ctx)
	if err != nil {
		return err
	}
	for _, r := range roles {
		if r.UnitID == nil {
			continue
		}
		ok := false
		for _, u := range units {
			if u.ID == *r.UnitID && u.DepartmentID == r.DepartmentID {
				ok = true
				break
			}
		}
		if !ok {
			return domain.ErrUnknownUnit
		}
	}
	return nil
}

// studentNoFree は学籍番号（メールから取り出せれば）が、except 以外の人と重ならないかを確かめる。取り出せなければ nil。
func (s *UsersService) studentNoFree(ctx context.Context, in domain.UserInput, except int) (*string, error) {
	no, ok := domain.StudentNoFromEmail(in.Email)
	if !ok {
		return nil, nil
	}
	taken, err := s.Store.StudentNoTaken(ctx, no, except)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, domain.ErrStudentNoTaken
	}
	return &no, nil
}

func (s *UsersService) userByID(ctx context.Context, id int) (domain.User, error) {
	us, err := s.Store.Users(ctx, []int{id})
	if err != nil {
		return domain.User{}, err
	}
	if len(us) == 0 {
		return domain.User{}, domain.ErrNotFound
	}
	return us[0], nil
}

// record は操作履歴に残す。呼び出し元のトランザクションに入る。
func (s *UsersService) record(ctx context.Context, actor Actor, action, kind, id string, changes map[string]any) error {
	return recordEvent(ctx, s.Audit, actor, action, kind, id, changes)
}

// adminSinceOf は管理者になった日時（旧 adminSinceOf）。管理者のままなら変えず、管理者でなくなれば消す。
func adminSinceOf(now time.Time, isAdmin bool, prev *AdminState) *time.Time {
	if !isAdmin {
		return nil
	}
	if prev != nil && prev.IsAdmin && prev.AdminSince != nil {
		return prev.AdminSince
	}
	return &now
}

// userMap は操作履歴の before・after の形（旧 audit_logs に書いていた AdminUser と同じキー）
func userMap(u domain.User) map[string]any {
	roles := make([]map[string]any, 0, len(u.Roles))
	for _, r := range u.Roles {
		roles = append(roles, map[string]any{"departmentId": r.DepartmentID, "requiresAvailability": r.RequiresAvailability,
			"kind": r.Kind, "position": r.Position, "unitId": r.UnitID})
	}
	groups := make([]map[string]any, 0, len(u.Groups))
	for _, g := range u.Groups {
		groups = append(groups, map[string]any{"code": g.Code, "title": g.Title})
	}
	return map[string]any{"id": u.ID, "email": u.Email, "name": u.Name, "isAdmin": u.IsAdmin,
		"targetMinutes": u.TargetMinutes, "maxMinutes": u.MaxMinutes, "roles": roles, "groups": groups}
}
