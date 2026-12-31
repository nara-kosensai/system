// Package app はステージング環境に入れる人（SPEC-26）のユースケース。KOS の一覧を Cloudflare Access の Rule group に写す。
package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/services/system/internal/stagingaccess/domain"
)

// Group は設定にあるグループ（id は Cloudflare の Rule group の id）。
type Group struct {
	ID   uuid.UUID
	Name string
}

// Member はグループの人。Active が偽の人（停止・休眠）は、Cloudflare に写さない。
type Member struct {
	PersonID uuid.UUID
	Name     string
	Email    string
	Active   bool
	AddedAt  time.Time
}

// Guest は KOS に登録のない人（メールで入れる。26-FR-08）。Active が偽なら、同じメールの停止・休眠・退会の人が KOS にいる（写さない）。
type Guest struct {
	ID      uuid.UUID
	Name    string
	Email   string
	Active  bool
	AddedAt time.Time
}

// GroupView は画面に出すグループ。
type GroupView struct {
	Group
	Members []Member
	Guests  []Guest
	State   domain.State
}

// Store は永続化（adapter/out/pg が満たす）。
type Store interface {
	// Lock は、グループの変更と写しを一つずつにする（トランザクションの終わりまで）
	Lock(ctx context.Context, group uuid.UUID) error
	Members(ctx context.Context, group uuid.UUID) ([]Member, error)
	Guests(ctx context.Context, group uuid.UUID) ([]Guest, error)
	// GuestExists は、同じグループに同じメールの外部の人がいるか（大文字小文字を区別しない）
	GuestExists(ctx context.Context, group uuid.UUID, email string) (bool, error)
	// PersonEmailExists は、KOS に同じメールの人がいるか（状態を問わない。大文字小文字を区別しない）
	PersonEmailExists(ctx context.Context, email string) (bool, error)
	// AddGuest・RemoveGuest は、変わったかを返す
	AddGuest(ctx context.Context, group uuid.UUID, g Guest) (bool, error)
	RemoveGuest(ctx context.Context, group, guest uuid.UUID) (bool, error)
	// PersonActive は人が有効か。いなければ domain.ErrNotFound
	PersonActive(ctx context.Context, person uuid.UUID) (bool, error)
	// Add・Remove は、変わったかを返す
	Add(ctx context.Context, group, person uuid.UUID, now time.Time) (bool, error)
	Remove(ctx context.Context, group, person uuid.UUID) (bool, error)
	State(ctx context.Context, group uuid.UUID) (domain.State, error)
	SaveState(ctx context.Context, group uuid.UUID, s domain.State) error
}

// AccessList は Cloudflare Access の Rule group（adapter/out/cloudflare が満たす）。
type AccessList interface {
	// Replace は、グループに入れる人を emails だけにする
	Replace(ctx context.Context, group uuid.UUID, emails []string) error
}

// SyncError は写せなかった理由の区分を持つ誤り。
type SyncError struct {
	Kind string // domain.FailAuth など
	Err  error
}

func (e *SyncError) Error() string { return e.Err.Error() }
func (e *SyncError) Unwrap() error { return e.Err }

// Service はユースケース。Groups が空なら、この機能は使わない。
type Service struct {
	Groups []Group
	Store  Store
	Access AccessList
	Runner tx.Runner
	Clock  clock.Clock
	IDs    idgen.Generator
	Audit  auditport.Recorder
	Log    *slog.Logger
}

func (s *Service) group(id uuid.UUID) (Group, error) {
	for _, g := range s.Groups {
		if g.ID == id {
			return g, nil
		}
	}
	return Group{}, domain.ErrNotFound
}

// List は全部のグループを返す。
func (s *Service) List(ctx context.Context) ([]GroupView, error) {
	out := make([]GroupView, 0, len(s.Groups))
	for _, g := range s.Groups {
		v, err := s.view(ctx, g)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) view(ctx context.Context, g Group) (GroupView, error) {
	v := GroupView{Group: g}
	err := s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		var err error
		if v.Members, err = s.Store.Members(ctx, g.ID); err != nil {
			return err
		}
		if v.Guests, err = s.Store.Guests(ctx, g.ID); err != nil {
			return err
		}
		v.State, err = s.Store.State(ctx, g.ID)
		return err
	})
	return v, err
}

// Add は人を足し、すぐに Cloudflare に写す。写せなくても足したままにする（State.Error に出し、あとで写し直す）。
func (s *Service) Add(ctx context.Context, actor *principal.Principal, group, person uuid.UUID, m principal.Meta) (GroupView, error) {
	return s.change(ctx, actor, group, person, m, "staging_access.add", func(ctx context.Context) (bool, error) {
		active, err := s.Store.PersonActive(ctx, person)
		if err != nil {
			return false, err
		}
		if !active {
			return false, domain.ErrPersonInactive
		}
		cur, err := s.Store.Members(ctx, group)
		if err != nil {
			return false, err
		}
		guests, err := s.Store.Guests(ctx, group)
		if err != nil {
			return false, err
		}
		if len(cur)+len(guests) >= domain.MaxMembers {
			return false, domain.ErrFull
		}
		return s.Store.Add(ctx, group, person, s.Clock.Now())
	})
}

// Remove は人を外し、すぐに Cloudflare に写す。いない人を外しても誤りにしない。
func (s *Service) Remove(ctx context.Context, actor *principal.Principal, group, person uuid.UUID, m principal.Meta) (GroupView, error) {
	return s.change(ctx, actor, group, person, m, "staging_access.remove", func(ctx context.Context) (bool, error) {
		return s.Store.Remove(ctx, group, person)
	})
}

func (s *Service) change(ctx context.Context, actor *principal.Principal, group, person uuid.UUID, m principal.Meta, action string,
	fn func(context.Context) (bool, error)) (GroupView, error) {
	g, err := s.group(group)
	if err != nil {
		return GroupView{}, err
	}
	err = s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, group); err != nil {
			return err
		}
		changed, err := fn(ctx)
		if err != nil || !changed {
			return err
		}
		return s.Audit.Record(ctx, auditport.Event{ActorPersonID: actor.PersonID, ActorSessionID: actor.SessionID, Action: action, ResourceKind: "person",
			ResourceID: person.String(), RequestID: m.RequestID, IP: m.IP, Changes: map[string]any{"group": g.Name}})
	})
	if err != nil {
		return GroupView{}, err
	}
	return s.syncAndView(ctx, g, false)
}

// AddGuest は KOS に登録のない人を、メールで足し、すぐに Cloudflare に写す（26-FR-08）。
// 同じメールの外部の人がいれば変えない。KOS に同じメールの人がいれば 409（足さない）。
func (s *Service) AddGuest(ctx context.Context, actor *principal.Principal, group uuid.UUID, name, email string, m principal.Meta) (GroupView, error) {
	g, err := s.group(group)
	if err != nil {
		return GroupView{}, err
	}
	name, email, err = domain.ValidGuest(name, email)
	if err != nil {
		return GroupView{}, err
	}
	err = s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, group); err != nil {
			return err
		}
		exists, err := s.Store.GuestExists(ctx, group, email)
		if err != nil || exists {
			return err
		}
		taken, err := s.Store.PersonEmailExists(ctx, email)
		if err != nil {
			return err
		}
		if taken {
			return domain.ErrPersonExists
		}
		members, err := s.Store.Members(ctx, group)
		if err != nil {
			return err
		}
		guests, err := s.Store.Guests(ctx, group)
		if err != nil {
			return err
		}
		if len(members)+len(guests) >= domain.MaxMembers {
			return domain.ErrFull
		}
		id := s.IDs.New()
		changed, err := s.Store.AddGuest(ctx, group, Guest{ID: id, Name: name, Email: email, AddedAt: s.Clock.Now()})
		if err != nil || !changed {
			return err
		}
		// 名前とメールは操作履歴にもログにも入れない（資源の id だけ）
		return s.Audit.Record(ctx, auditport.Event{ActorPersonID: actor.PersonID, ActorSessionID: actor.SessionID, Action: "staging_access.guest_add",
			ResourceKind: "staging_access_guest", ResourceID: id.String(), RequestID: m.RequestID, IP: m.IP, Changes: map[string]any{"group": g.Name}})
	})
	if err != nil {
		return GroupView{}, err
	}
	return s.syncAndView(ctx, g, false)
}

// RemoveGuest は外部の人を外し、すぐに Cloudflare に写す。いない人を外しても誤りにしない。
func (s *Service) RemoveGuest(ctx context.Context, actor *principal.Principal, group, guest uuid.UUID, m principal.Meta) (GroupView, error) {
	g, err := s.group(group)
	if err != nil {
		return GroupView{}, err
	}
	err = s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, group); err != nil {
			return err
		}
		changed, err := s.Store.RemoveGuest(ctx, group, guest)
		if err != nil || !changed {
			return err
		}
		return s.Audit.Record(ctx, auditport.Event{ActorPersonID: actor.PersonID, ActorSessionID: actor.SessionID, Action: "staging_access.guest_remove",
			ResourceKind: "staging_access_guest", ResourceID: guest.String(), RequestID: m.RequestID, IP: m.IP, Changes: map[string]any{"group": g.Name}})
	})
	if err != nil {
		return GroupView{}, err
	}
	return s.syncAndView(ctx, g, false)
}

// Resync は今すぐ写し直す（画面の「もう一度反映する」）。
func (s *Service) Resync(ctx context.Context, group uuid.UUID) (GroupView, error) {
	g, err := s.group(group)
	if err != nil {
		return GroupView{}, err
	}
	return s.syncAndView(ctx, g, true)
}

func (s *Service) syncAndView(ctx context.Context, g Group, force bool) (GroupView, error) {
	// 変更は済んでいるので、画面が閉じられても写し終える（Cloudflare の側の待ちには上限がある）
	ctx = context.WithoutCancel(ctx)
	if err := s.sync(ctx, g, force); err != nil {
		return GroupView{}, err
	}
	return s.view(ctx, g)
}

// SyncAll は、変わったグループを写す（定期の仕事）。停止・退会・メールの変更もここで反映する。
func (s *Service) SyncAll(ctx context.Context) error {
	var errs []error
	for _, g := range s.Groups {
		errs = append(errs, s.sync(ctx, g, false))
	}
	return errors.Join(errs...)
}

// sync は一つのグループを写す。Cloudflare の失敗は State に残し、誤りとして返すのは DB の失敗だけ。
// 鍵を持ったまま送るので、古い一覧で新しい一覧を上書きしない。
func (s *Service) sync(ctx context.Context, g Group, force bool) error {
	return s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if err := s.Store.Lock(ctx, g.ID); err != nil {
			return err
		}
		members, err := s.Store.Members(ctx, g.ID)
		if err != nil {
			return err
		}
		guests, err := s.Store.Guests(ctx, g.ID)
		if err != nil {
			return err
		}
		emails := activeEmails(members, guests)
		st, err := s.Store.State(ctx, g.ID)
		if err != nil {
			return err
		}
		now := s.Clock.Now()
		never := st.SyncedAt == nil && st.Error == "" && len(emails) == 0
		if never || (!force && !st.NeedsSync(emails, now)) {
			return nil
		}
		if err := s.Access.Replace(ctx, g.ID, emails); err != nil {
			st.Error = domain.FailUnavailable
			var se *SyncError
			if errors.As(err, &se) {
				st.Error = se.Kind
			}
			s.Log.WarnContext(ctx, "stagingaccess: Cloudflare に反映できません", "group", g.Name, "kind", st.Error, "err", err)
			return s.Store.SaveState(ctx, g.ID, st)
		}
		return s.Store.SaveState(ctx, g.ID, domain.State{Hash: domain.Hash(emails), SyncedAt: &now})
	})
}

// activeEmails は写す人のメール（KOS の人と外部の人のうち有効な人。大文字小文字を区別せず重複を除く）
func activeEmails(members []Member, guests []Guest) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(email string, active bool) {
		k := strings.ToLower(email)
		if !active || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, email)
	}
	for _, m := range members {
		add(m.Email, m.Active)
	}
	for _, g := range guests {
		add(g.Email, g.Active)
	}
	return out
}
