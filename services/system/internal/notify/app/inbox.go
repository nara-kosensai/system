// Package app は受信箱のユースケース（SPEC-12）。
package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/webpush"
	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// Item は受信箱の項目（12-FR-03）。
type Item struct {
	ID        uuid.UUID
	PersonID  uuid.UUID
	Kind      string
	Title     string
	Body      string
	Link      string
	DueAt     *time.Time
	Priority  int
	Source    string
	CreatedAt time.Time
	ReadAt    *time.Time
	DoneAt    *time.Time
	// AnnouncementID は、一斉配信（お知らせ）で入った項目の配信の ID（既読の集計に使う）
	AnnouncementID *uuid.UUID
	// Attachments はお知らせの添付（順番どおり）。お知らせでなければ空
	Attachments []Attachment
}

// Attachment はお知らせの添付の一つ（12-FR-36）。中身は files の口で読む。
type Attachment struct {
	ID   uuid.UUID
	Name string
	Kind string
	Size int64
}

// Open は、やることが未完了か（お知らせは含まない）。
func (i Item) Open() bool { return i.Kind == domain.KindTodo && i.DoneAt == nil }

// NewItem は項目を作るときの入力。
type NewItem struct {
	ID       uuid.UUID // 空なら作る（審査の「やること」は対応表と同じ ID で作る）
	PersonID uuid.UUID
	Kind     string
	Title    string
	Body     string
	Link     string
	DueAt    *time.Time
	Priority int
	Source   string // 作成元のモジュール（例: documents）
	// AnnouncementID は一斉配信で入れるときの配信の ID（12-FR-33）
	AnnouncementID *uuid.UUID
}

// Filter は一覧の絞り込み（12-FR-04）。
type Filter struct {
	Kind       string // 空なら両方
	UnreadOnly bool
}

// Counts は受信箱の数（12-FR-05）。
type Counts struct {
	Unread    int
	OpenTodos int
}

// Store は受信箱の保存先。
type Store interface {
	// InsertItem は項目を作る
	InsertItem(ctx context.Context, it Item) error
	// ListItems は人の項目を、期限の近い順（期限切れが上・期限なしは後）、次に作成の新しい順で返す
	ListItems(ctx context.Context, personID uuid.UUID, f Filter) ([]Item, error)
	// MarkItemRead は既読にする。その人の項目でなければ domain.ErrNotFound
	MarkItemRead(ctx context.Context, personID, id uuid.UUID, at time.Time) error
	// CompleteItem はやることを完了にする（条件を満たしたときに、作成元が呼ぶ）
	CompleteItem(ctx context.Context, id uuid.UUID, at time.Time) error
	// CountItems は人の未読と未完了のやることの数を返す
	CountItems(ctx context.Context, personID uuid.UUID) (Counts, error)
	// Queue は項目の配信（メール・Push）を保留にする（12-FR-10。今はすべての項目をメールと Push で送る）
	Queue(ctx context.Context, itemID uuid.UUID, channel string, at time.Time) error
	// Prefs は人の経路の設定。設定がなければ両方とも true
	Prefs(ctx context.Context, personID uuid.UUID) (Prefs, error)
	// SetPrefs は人の経路の設定を書く
	SetPrefs(ctx context.Context, personID uuid.UUID, p Prefs) error
	// SaveSubscription は端末の Web Push の購読を書く（同じ endpoint は上書き）
	SaveSubscription(ctx context.Context, personID uuid.UUID, sub Subscription, at time.Time) error
	// RemoveSubscription は人の購読を endpoint で消す
	RemoveSubscription(ctx context.Context, personID uuid.UUID, endpoint string) error
}

// Service は受信箱のユースケース。
type Service struct {
	Store Store
	Now   func() time.Time
}

// Add は項目を人の受信箱に入れる。
func (s *Service) Add(ctx context.Context, in NewItem) (uuid.UUID, error) {
	// お知らせの本文は受信箱の項目より長い（5000 字まで）。ほかの通知は CheckItem のまま
	if in.AnnouncementID != nil {
		if err := domain.CheckAnnouncement(in.Title, in.Body); err != nil {
			return uuid.Nil, err
		}
	} else if err := domain.CheckItem(in.Kind, in.Title, in.Body, in.Priority); err != nil {
		return uuid.Nil, err
	}
	id := in.ID
	if id == uuid.Nil {
		id = uuid.New()
	}
	it := Item{ID: id, PersonID: in.PersonID, Kind: in.Kind, Title: in.Title, Body: in.Body, Link: in.Link,
		DueAt: in.DueAt, Priority: in.Priority, Source: in.Source, CreatedAt: s.Now(), AnnouncementID: in.AnnouncementID}
	if err := s.Store.InsertItem(ctx, it); err != nil {
		return uuid.Nil, err
	}
	prefs, err := s.Store.Prefs(ctx, in.PersonID)
	if err != nil {
		return uuid.Nil, err
	}
	for _, ch := range []string{ChannelEmail, ChannelPush} {
		// 大事な項目（優先度 1）は、メールを止められない（12-FR-10）
		if !prefs.On(ch) && !(ch == ChannelEmail && in.Priority == 1) {
			continue
		}
		due := it.CreatedAt
		if ch == ChannelEmail && in.Priority == 0 {
			due = due.Add(MailHoldWindow) // 同じ人・同じ出どころの続く通知をまとめる（12-FR-14）
		}
		if err := s.Store.Queue(ctx, it.ID, ch, due); err != nil {
			return uuid.Nil, err
		}
	}
	return it.ID, nil
}

// List は人の受信箱を返す（12-FR-04）。
func (s *Service) List(ctx context.Context, personID uuid.UUID, f Filter) ([]Item, error) {
	return s.Store.ListItems(ctx, personID, f)
}

// MarkRead は項目を既読にする。ほかの人の項目は見られない（404）。
func (s *Service) MarkRead(ctx context.Context, personID, id uuid.UUID) error {
	return s.Store.MarkItemRead(ctx, personID, id, s.Now())
}

// Complete はやることを完了にする（12-FR-01。条件を満たしたとき、作成元の処理から呼ぶ）。
func (s *Service) Complete(ctx context.Context, id uuid.UUID) error {
	return s.Store.CompleteItem(ctx, id, s.Now())
}

// Subscribe は端末の Web Push の購読を登録する（12-FR-13）。鍵の形を確かめてから書く。
func (s *Service) Subscribe(ctx context.Context, personID uuid.UUID, sub Subscription) error {
	if err := webpush.ValidateSubscription(webpush.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}); err != nil {
		return domain.ErrInvalidSubscription
	}
	sub.ID = uuid.New()
	return s.Store.SaveSubscription(ctx, personID, sub, s.Now())
}

// Unsubscribe は人の購読を消す。
func (s *Service) Unsubscribe(ctx context.Context, personID uuid.UUID, endpoint string) error {
	return s.Store.RemoveSubscription(ctx, personID, endpoint)
}

// Prefs は人の経路の設定（12-FR-10）。
type Prefs struct {
	Email bool
	Push  bool
}

// DefaultPrefs は設定がないときの値。
var DefaultPrefs = Prefs{Email: true, Push: true}

// On は経路が使われるか。
func (p Prefs) On(channel string) bool {
	if channel == ChannelEmail {
		return p.Email
	}
	return p.Push
}

// GetPrefs は人の経路の設定を返す。
func (s *Service) GetPrefs(ctx context.Context, personID uuid.UUID) (Prefs, error) {
	return s.Store.Prefs(ctx, personID)
}

// SetPrefs は人の経路の設定を変える。
func (s *Service) SetPrefs(ctx context.Context, personID uuid.UUID, p Prefs) error {
	return s.Store.SetPrefs(ctx, personID, p)
}

// Count は未読と未完了のやることの数を返す（12-FR-05）。
func (s *Service) Count(ctx context.Context, personID uuid.UUID) (Counts, error) {
	return s.Store.CountItems(ctx, personID)
}
