// Package app は招待コードのユースケース（作る・一覧・取り消し・確認・登録の開始・登録）。
package app

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/shortcode"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/invite/domain"
)

// Target は、リンクを作れる参加（画面の選択肢）。
type Target struct {
	ParticipationID   uuid.UUID
	ParticipationName string
	OrganizationName  string
	Kind              string // 参加の種類（選べる役割が変わる。10-FR-81）
}

// Targets は、リンクを作れる参加の一覧（管理者だけ。代表者は自分の団体の画面から作るので、一覧は要らない）。
func (s *Service) Targets(ctx context.Context, pr *port.Principal) ([]Target, error) {
	if pr == nil || !pr.IsAdmin {
		return nil, domain.ErrNotAllowed
	}
	return s.Store.Targets(ctx, nil, true)
}

// Link は保存された招待のリンク（コードは暗号化した控えだけを持つ）。使えるかの規則は domain.Life。
type Link struct {
	domain.Life
	ID              uuid.UUID
	Label           string
	Affiliation     string
	ParticipationID *uuid.UUID
	Role            string
	// 組の属性（執行部・放送部）。役職は組と一緒に付く（年度はない。2026-12-22 の決定）
	LicenseGroup string
	LicenseTitle string
	CreatedBy    uuid.UUID
	CreatedAt    time.Time
	RevokedBy    *uuid.UUID
	// CodeSealed はコードの控え（暗号化）。古いコードと取り消したコードにはない
	CodeSealed []byte
}

// View は表示に要るリンク。参加と団体の名前と、登録した人を持つ。
type View struct {
	Link
	ParticipationName string
	OrganizationName  string
	Users             []Use
	// Code は招待コード（平文）。作ったときと一覧（List）で、使えるものだけに入る。控えがなければ空
	Code string
}

// Use は、そのリンクで登録した人（誰が・いつ）。
type Use struct {
	PersonID    uuid.UUID
	DisplayName string
	UsedAt      time.Time
}

// Store はリンクの永続化（adapter/out/pg が満たす）。
type Store interface {
	Insert(ctx context.Context, l Link, tokenHash []byte) error
	// Targets は、リンクを作れる参加の一覧（all なら全部。そうでなければ participations だけ）
	Targets(ctx context.Context, participations []uuid.UUID, all bool) ([]Target, error)
	ByID(ctx context.Context, id uuid.UUID) (View, error)    // domain.ErrNotFound
	ByTokenHash(ctx context.Context, h []byte) (View, error) // domain.ErrNotFound
	// List は、参加の一覧（all が真なら全部）の新しい順に200件まで。登録した人を含む。
	List(ctx context.Context, participations []uuid.UUID, all bool) ([]View, error)
	// Revoke は取り消しの印を付ける。もう取り消していれば false。
	Revoke(ctx context.Context, id, by uuid.UUID, now time.Time) (bool, error)
	// Consume は使用を一回数える。使えない（期限・取り消し・上限）なら false。
	Consume(ctx context.Context, id uuid.UUID, now time.Time) (bool, error)
	// RecordUse は、誰が登録したかを残す。
	RecordUse(ctx context.Context, link, person uuid.UUID, now time.Time) error
	// MarkCodeUsed は、人が招待コードを使ったことを残す（最初の一回の時刻。10-FR-54）。
	MarkCodeUsed(ctx context.Context, person uuid.UUID, now time.Time) error
	// Unused は、招待コードを一度も使っていない人（管理者・退会した人・except を除く）。
	Unused(ctx context.Context, except uuid.UUID) ([]UnusedPerson, error)
	// DeleteUnused は、その人がまだ一度もコードを使っていないことを確かめて消す（1人ずつの取引で呼ぶ）。
	// 消せないときは、理由のあるエラー（ErrNotUnused・ErrSoleRepresentative・ErrHasRecords）を返す。
	DeleteUnused(ctx context.Context, person uuid.UUID) (UnusedPerson, error)
	// PersonExists は、KOS に人があるか。
	PersonExists(ctx context.Context, person uuid.UUID) (bool, error)
	// CreatePerson は、登録の人を作る（有効・指定の id・メールは小文字）。メールが別の人にあれば ErrEmailTaken。
	CreatePerson(ctx context.Context, id uuid.UUID, email, displayName, affiliation string, now time.Time) error
	// RegisterPerson は、招待なしで登録した人を作る（所属の種類はメールのドメインで決める）。メールが別の人にあれば ErrEmailTaken。
	RegisterPerson(ctx context.Context, id uuid.UUID, email, displayName string, now time.Time) error
	// UsedBy は、その人がそのリンクをもう使ったか。
	UsedBy(ctx context.Context, link, person uuid.UUID) (bool, error)
	// SetAffiliation は、所属の種類をリンクの値にする（教員と、学籍番号のある学生は変えない）。
	SetAffiliation(ctx context.Context, person uuid.UUID, affiliation string, now time.Time) error
	// RepresentedParticipations は、その人が代表者の参加（リンクの権限の範囲）。
	RepresentedParticipations(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error)
}

// Memberships は、登録の人を参加の役割の所属にする（directory が実装する。10-FR-50。同じ tx の中で呼ぶ）。
type Memberships interface {
	GrantFromInvitation(ctx context.Context, participation, person uuid.UUID, role string) error
}

// LicenseRoster は、組（執行部・放送部）の所属を登録の人に足す（licensegroup が実装する。10-FR-56）。
type LicenseRoster interface {
	// AddFromInvite は登録の人を名簿に足す（同じ tx の中で呼ぶ。同じ人なら役職を変える）。利用者の行がなければ作る
	AddFromInvite(ctx context.Context, group string, person uuid.UUID, title string, now time.Time) error
}

// Inviters は、その参加へリンクを作れるか（代表者と管理者。directory が実装する。10-FR-50・51）。
type Inviters interface {
	CanInviteTo(ctx context.Context, person uuid.UUID, isAdmin bool, participation uuid.UUID) (bool, error)
	// CheckInviteRole は、役割が参加の種類で使えるか（10-FR-81）。合わなければ directory のルール違反
	CheckInviteRole(ctx context.Context, participation uuid.UUID, role string) error
}

// Tickets は登録チケット（Kosensai ID の PAR に付ける JWT）を作る（accounts の client が満たす。KOS との契約 4）。
type Tickets interface {
	SignupTicket(invite string, now time.Time) (string, error)
}

// Service は招待のリンクのユースケース。
type Service struct {
	Store       Store
	Memberships Memberships
	Inviters    Inviters
	// Licenses は組の名簿に足す（nil なら組の属性は使えない）
	Licenses LicenseRoster
	Tickets  Tickets
	Runner   tx.Runner
	Clock    clock.Clock
	IDs      idgen.Generator
	// Env はコードの控えを暗号化する鍵（用途 sensitive）。鍵がなければ控えを残さない（作ったときだけ見える）
	Env   crypto.Envelope
	Audit auditport.Recorder
	Log   *slog.Logger
}

// sealCode はコードの控えを作る。リンクの id を先頭に入れ、別の行に差し替えても開けないようにする。
func (s *Service) sealCode(ctx context.Context, id uuid.UUID, code string) ([]byte, error) {
	if s.Env == nil {
		return nil, nil
	}
	b, err := s.Env.Seal(ctx, crypto.PurposeSensitive, []byte(id.String()+code))
	if errors.Is(err, crypto.ErrNoKey) {
		return nil, nil
	}
	return b, err
}

// openCode は控えからコードを戻す。控えがない・開けないときは空（一覧は止めない）。
func (s *Service) openCode(ctx context.Context, l Link) string {
	if s.Env == nil || len(l.CodeSealed) == 0 {
		return ""
	}
	b, err := s.Env.Open(ctx, crypto.PurposeSensitive, l.CodeSealed)
	code, ok := strings.CutPrefix(string(b), l.ID.String())
	if err != nil || !ok {
		if s.Log != nil {
			s.Log.ErrorContext(ctx, "invite: open code", "link", l.ID, "err", err)
		}
		return ""
	}
	return code
}

// withCodes は、今使えるリンクに、コードの平文を付ける。
func (s *Service) withCodes(ctx context.Context, list []View, err error) ([]View, error) {
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	for i := range list {
		if list[i].Usable(now) {
			list[i].Code = s.openCode(ctx, list[i].Link)
		}
	}
	return list, nil
}

// Create はリンクを作る。管理者は、どの参加にも（参加なしの所属だけのリンクも）作れる。
// 代表者は、自分が代表者の参加のリンクだけ作れる（その参加の役割を付けられる）。
func (s *Service) Create(ctx context.Context, pr *port.Principal, in domain.NewLink, m port.Meta) (View, error) {
	if pr == nil {
		return View{}, domain.ErrNotAllowed
	}
	now := s.Clock.Now()
	if err := in.Validate(now); err != nil {
		return View{}, err
	}
	var pid *uuid.UUID
	if in.ParticipationID != nil {
		p, err := uuid.Parse(*in.ParticipationID)
		if err != nil {
			return View{}, domain.ErrInvalid
		}
		pid = &p
	}
	if !pr.IsAdmin && in.Affiliation != "student" {
		return View{}, domain.ErrNotAllowed
	}
	if err := s.canManage(ctx, pr, pid, in.Role); err != nil {
		return View{}, err
	}
	if pid != nil && s.Inviters != nil {
		if err := s.Inviters.CheckInviteRole(ctx, *pid, in.Role); err != nil {
			return View{}, err
		}
	}
	code, err := shortcode.New(domain.CodeLength)
	if err != nil {
		return View{}, err
	}
	l := Link{
		ID: s.IDs.New(), Label: strings.TrimSpace(in.Label), Affiliation: in.Affiliation,
		ParticipationID: pid, Role: in.Role, CreatedBy: uuid.UUID(pr.PersonID), CreatedAt: now,
		LicenseGroup: in.LicenseGroup, LicenseTitle: strings.TrimSpace(in.LicenseTitle),
		Life: domain.Life{ExpiresAt: in.ExpiresAt, MaxUses: in.MaxUses},
	}
	if l.CodeSealed, err = s.sealCode(ctx, l.ID, code); err != nil {
		return View{}, err
	}
	var v View
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.Insert(ctx, l, shortcode.Hash(code)); err != nil {
			return err
		}
		v = View{Link: l, Code: code}
		return s.audit(ctx, pr, m, "invite.link.create", l.ID, "success", map[string]any{
			"affiliation": l.Affiliation, "role": l.Role, "expiresAt": l.ExpiresAt, "maxUses": l.MaxUses,
			"license_group": l.LicenseGroup, "license_title": l.LicenseTitle,
		})
	})
	if err != nil {
		return View{}, err
	}
	return v, nil
}

// canManage は、リンクを扱えるかを決める。管理者は全部。代表者は、自分が代表者の参加のリンクだけ（2026-12-29 の決定）。
// 代表者にするリンクは管理者だけが扱う（代表者に関わる変更は管理者だけ。10-FR-53）。
func (s *Service) canManage(ctx context.Context, pr *port.Principal, participation *uuid.UUID, role string) error {
	if pr == nil {
		return domain.ErrNotAllowed
	}
	if pr.IsAdmin {
		return nil
	}
	if participation == nil || role == roleRepresentative || s.Inviters == nil {
		return domain.ErrNotAllowed
	}
	ok, err := s.Inviters.CanInviteTo(ctx, uuid.UUID(pr.PersonID), false, *participation)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotAllowed
	}
	return nil
}

// roleRepresentative は代表者の役割（directory と同じ）。
const roleRepresentative = "representative"

// List はリンクの一覧（管理者は全部。代表者は、自分が代表者の参加の、自分で扱えるリンク）。
func (s *Service) List(ctx context.Context, pr *port.Principal) ([]View, error) {
	if pr == nil {
		return nil, domain.ErrNotAllowed
	}
	if pr.IsAdmin {
		list, err := s.Store.List(ctx, nil, true)
		return s.withCodes(ctx, list, err)
	}
	mine, err := s.Store.RepresentedParticipations(ctx, uuid.UUID(pr.PersonID))
	if err != nil {
		return nil, err
	}
	if len(mine) == 0 {
		return nil, domain.ErrNotAllowed
	}
	list, err := s.Store.List(ctx, mine, false)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(v View) bool { return v.Role == roleRepresentative })
	return s.withCodes(ctx, list, nil)
}

// Revoke はリンクを取り消す（使えなくする。二度目は何もしない）。
func (s *Service) Revoke(ctx context.Context, pr *port.Principal, id uuid.UUID, m port.Meta) error {
	if pr == nil {
		return domain.ErrNotAllowed
	}
	v, err := s.Store.ByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.canManage(ctx, pr, v.ParticipationID, v.Role); err != nil {
		return err
	}
	if v.RevokedAt != nil {
		return nil
	}
	now := s.Clock.Now()
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		ok, err := s.Store.Revoke(ctx, id, uuid.UUID(pr.PersonID), now)
		if err != nil {
			return err
		}
		if !ok {
			return nil // 同時に取り消された
		}
		return s.audit(ctx, pr, m, "invite.link.revoke", id, "success", nil)
	})
}

// Lookup は、招待コードを引く（登録の画面の確認。使えなければ ErrUnusable）。
func (s *Service) Lookup(ctx context.Context, code string) (View, error) {
	var v View
	// ログインの前の人が来るので、行レベルセキュリティではリンクが見えない。システムの仕事として、ハッシュの一致する1件だけを読む
	err := s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		var err error
		v, err = s.Store.ByTokenHash(ctx, shortcode.Hash(code))
		return err
	})
	if errors.Is(err, domain.ErrNotFound) {
		return View{}, domain.ErrUnusable
	}
	if err != nil {
		return View{}, err
	}
	if !v.Usable(s.Clock.Now()) {
		return View{}, domain.ErrUnusable
	}
	return v, nil
}

// StartSignup は、登録を始めるための登録チケット（KOS の招待 = リンクの id）を作る。使えないリンクなら ErrUnusable。
// チケットは PAR の要求に付ける（Kosensai ID が検査する）。使用は、登録が済んだときに数える。
func (s *Service) StartSignup(ctx context.Context, code string) (inviteID, ticket string, err error) {
	v, err := s.Lookup(ctx, code)
	if err != nil {
		return "", "", err
	}
	now := s.Clock.Now()
	ticket, err = s.Tickets.SignupTicket(v.ID.String(), now)
	if err != nil {
		return "", "", err
	}
	return v.ID.String(), ticket, nil
}

// Join は、登録チケットつきで Microsoft の登録が済んだ人を、リンクの属性で KOS の人にする（ID トークンの kosensai_signup）。
// 既にいる人（同じ id）には、コードの所属を足して false を返す（apply）。新しく作ったら true。
// 使えないリンク・メールが別の人のもの・メールのない場合は、人を作らずエラーを返す（全体を取り消す）。
func (s *Service) Join(ctx context.Context, inviteID string, person uuid.UUID, email, displayName string, m port.Meta) (bool, error) {
	id, err := uuid.Parse(inviteID)
	if err != nil {
		return false, domain.ErrUnusable
	}
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	var created bool
	// 登録の人はまだ KOS に主体がない（公開の流れ）。リンクと人の表を書くので、システムの接続で行う
	err = s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		v, err := s.Store.ByID(ctx, id)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrUnusable
		}
		if err != nil {
			return err
		}
		exists, err := s.Store.PersonExists(ctx, person)
		if err != nil {
			return err
		}
		now := s.Clock.Now()
		if exists {
			return s.apply(ctx, v, &port.Principal{PersonID: person, Email: email}, now, m)
		}
		if !v.Usable(now) || email == "" || displayName == "" || len([]rune(displayName)) > 100 {
			return domain.ErrUnusable
		}
		ok, err := s.Store.Consume(ctx, id, now)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrUnusable // 同時に使い切られた
		}
		if err := s.Store.CreatePerson(ctx, person, email, displayName, v.Affiliation, now); err != nil {
			return err
		}
		if v.ParticipationID != nil {
			if s.Memberships == nil {
				return domain.ErrUnusable
			}
			if err := s.Memberships.GrantFromInvitation(ctx, *v.ParticipationID, person, v.Role); err != nil {
				return err
			}
		}
		if v.LicenseGroup != "" {
			if s.Licenses == nil {
				return domain.ErrUnusable
			}
			if err := s.Licenses.AddFromInvite(ctx, v.LicenseGroup, person, v.LicenseTitle, now); err != nil {
				return err
			}
		}
		if err := s.Store.RecordUse(ctx, id, person, now); err != nil {
			return err
		}
		if err := s.Store.MarkCodeUsed(ctx, person, now); err != nil {
			return err
		}
		created = true
		return s.audit(ctx, &port.Principal{PersonID: person, Email: email}, m, "invite.link.join", id, "success",
			map[string]any{"affiliation": v.Affiliation, "participation": v.ParticipationID, "role": v.Role,
				"license_group": v.LicenseGroup, "license_title": v.LicenseTitle})
	})
	if err != nil && s.Log != nil && !errors.Is(err, domain.ErrUnusable) {
		s.Log.ErrorContext(ctx, "invite: join", "link", inviteID, "err", err)
	}
	return created, err
}

// Register は、招待なしで初めてログインした学校の人を、所属なしで登録する。学生・教員はメールのドメインで決める。
func (s *Service) Register(ctx context.Context, person uuid.UUID, email, displayName string, m port.Meta) error {
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	if r := []rune(displayName); len(r) > 100 {
		displayName = string(r[:100])
	}
	if email == "" || displayName == "" {
		return domain.ErrInvalid
	}
	return s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if err := s.Store.RegisterPerson(ctx, person, email, displayName, s.Clock.Now()); err != nil {
			return err
		}
		if s.Audit == nil {
			return nil
		}
		return s.Audit.Record(ctx, auditport.Event{Action: "person.self-register", ResourceKind: "person", ResourceID: person.String(),
			ActorPersonID: person, Result: "success", RequestID: m.RequestID, IP: m.IP})
	})
}

// Redeem は、ログイン中の人が招待コードを使う。コードの所属を足す（いまの所属は残る）。
func (s *Service) Redeem(ctx context.Context, pr *port.Principal, code string, m port.Meta) error {
	if pr == nil {
		return domain.ErrNotAllowed
	}
	// リンクも名簿も本人には見えない行なので、システムの仕事として行う
	return s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		v, err := s.Store.ByTokenHash(ctx, shortcode.Hash(code))
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrUnusable
		}
		if err != nil {
			return err
		}
		return s.apply(ctx, v, pr, s.Clock.Now(), m)
	})
}

// apply は、既にいる人にリンクの所属を足す（トランザクションの中で呼ぶ）。同じリンクの二度目は何もしない。
// 登録の決まり（団体は種類ごとに一つ、など）に合わなければ、使用も数えずに全部を取り消す。
func (s *Service) apply(ctx context.Context, v View, pr *port.Principal, now time.Time, m port.Meta) error {
	person := pr.PersonID
	used, err := s.Store.UsedBy(ctx, v.ID, person)
	if err != nil || used {
		return err
	}
	if !v.Usable(now) {
		return domain.ErrUnusable
	}
	ok, err := s.Store.Consume(ctx, v.ID, now)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrUnusable // 同時に使い切られた
	}
	if err := s.Store.SetAffiliation(ctx, person, v.Affiliation, now); err != nil {
		return err
	}
	if v.ParticipationID != nil {
		if s.Memberships == nil {
			return domain.ErrUnusable
		}
		if err := s.Memberships.GrantFromInvitation(ctx, *v.ParticipationID, person, v.Role); err != nil {
			return err
		}
	}
	if v.LicenseGroup != "" {
		if s.Licenses == nil {
			return domain.ErrUnusable
		}
		if err := s.Licenses.AddFromInvite(ctx, v.LicenseGroup, person, v.LicenseTitle, now); err != nil {
			return err
		}
	}
	if err := s.Store.RecordUse(ctx, v.ID, person, now); err != nil {
		return err
	}
	if err := s.Store.MarkCodeUsed(ctx, person, now); err != nil {
		return err
	}
	return s.audit(ctx, pr, m, "invite.link.join", v.ID, "success",
		map[string]any{"existing": true, "affiliation": v.Affiliation, "participation": v.ParticipationID, "role": v.Role,
			"license_group": v.LicenseGroup, "license_title": v.LicenseTitle})
}

// audit は、招待のリンクの操作を監査に残す（人の操作は pr を、登録は登録した人を主体にする）。
func (s *Service) audit(ctx context.Context, pr *port.Principal, m port.Meta, action string, id uuid.UUID, result string, changes map[string]any) error {
	if s.Audit == nil {
		return nil
	}
	e := auditport.Event{Action: action, ResourceKind: "invite_link", ResourceID: id.String(), Result: result,
		RequestID: m.RequestID, IP: m.IP, Changes: changes}
	if pr != nil {
		e.ActorPersonID = uuid.UUID(pr.PersonID)
	}
	return s.Audit.Record(ctx, e)
}
