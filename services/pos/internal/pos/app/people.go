package app

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// CandidateLimit は担当者の候補の上限（SPEC-21 段1の検索。21-FR-02）。
const CandidateLimit = 20

// Me は自分の画面（ヘッダーの名前・委員会の入口・担当の店舗の一覧）に出す値（21-FR-05）。
type Me struct {
	PersonID  uuid.UUID
	Name      string
	Committee bool
	Shops     []MyShop // 担当の店舗（委員会だからといって全店舗は入らない）
}

// MyShop は担当の店舗と、自分の役割。
type MyShop struct {
	ID   uuid.UUID
	Name string
	Role domain.Role
}

// Candidate は担当者の候補（店舗の参加の所属の人）。学籍番号は返さない（10-FR-12。管理者だけが見る）。
type Candidate struct {
	PersonID uuid.UUID
	Name     string
	Email    string
	Member   bool // 担当にすでに入っている
}

// Me は a 自身の情報を返す。端末の Cookie では使えない（人でない）。
func (s *Service) Me(ctx context.Context, a Actor) (*Me, error) {
	if a.Device != nil || a.Person == uuid.Nil {
		return nil, domain.ErrForbidden
	}
	name, err := s.Store.PersonName(ctx, a.Person)
	if err != nil {
		return nil, err
	}
	shops, err := s.Store.Shops(ctx, a.Person, false)
	if err != nil {
		return nil, err
	}
	m := &Me{PersonID: a.Person, Name: name, Committee: a.Committee, Shops: make([]MyShop, 0, len(shops))}
	for _, sh := range shops {
		m.Shops = append(m.Shops, MyShop{ID: sh.ID, Name: sh.Name, Role: sh.MyRole})
	}
	return m, nil
}

// MemberCandidates は店舗の担当者の候補を返す（店長・委員会。21-FR-02）。q が空なら候補はない。
// 参加のない店舗（participation が null）は、参加の所属がないので候補もない。
func (s *Service) MemberCandidates(ctx context.Context, a Actor, shop uuid.UUID, q string) ([]Candidate, error) {
	if _, err := s.need(ctx, a, shop, canManage); err != nil {
		return nil, err
	}
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) > 40 {
		return nil, domain.ErrInvalid
	}
	if q == "" {
		return []Candidate{}, nil
	}
	return s.Store.MemberCandidates(ctx, shop, q, CandidateLimit)
}

// NoticeStore はお知らせの保存（21-FR-74）。
type NoticeStore interface {
	InsertNotice(ctx context.Context, n Notice) error
	// Notices は店舗のお知らせ（新しい順）と、person の未読の件数を返す
	Notices(ctx context.Context, shop, person uuid.UUID) ([]Notice, int, error)
	// MarkNoticeRead は person が読んだ印をつける。店舗のお知らせでなければ ErrNotFound
	MarkNoticeRead(ctx context.Context, shop, notice, person uuid.UUID, at time.Time) error
}

// NoticeInbox は、お知らせを店舗の担当の受信箱に入れる（SPEC-12 の受信箱。PostgreSQL 実装は HTTP の口が持つ）。
type NoticeInbox interface {
	Deliver(ctx context.Context, shop uuid.UUID, people []uuid.UUID, title, body string) error
}

// Notice は店舗のお知らせ（委員会から店舗の担当へ）。
type Notice struct {
	ID        uuid.UUID
	ShopID    uuid.UUID
	Title     string
	Body      string
	SentBy    uuid.UUID
	CreatedAt time.Time
	Read      bool // 見た人が読んだ
}

// maxNoticeTitle と maxNoticeBody は、お知らせの文字数の上限（受信箱の項目と同じ大きさに収める）。
const (
	maxNoticeTitle = 60
	maxNoticeBody  = 500
)

// SendNotice は委員会から店舗の担当へお知らせを送る（21-FR-74）。担当（名簿の全員）の受信箱に入り、店舗の画面に未読の印が出る。
func (s *Service) SendNotice(ctx context.Context, a Actor, shop uuid.UUID, title, body string) (*Notice, error) {
	if !a.Committee {
		return nil, domain.ErrForbidden
	}
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" || body == "" || utf8.RuneCountInString(title) > maxNoticeTitle || utf8.RuneCountInString(body) > maxNoticeBody {
		return nil, domain.ErrInvalid
	}
	if s.Inbox == nil {
		return nil, domain.ErrInvalid
	}
	var out *Notice
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.Store.Shop(ctx, shop); err != nil {
			return err
		}
		n := Notice{ID: s.IDs.New(), ShopID: shop, Title: title, Body: body, SentBy: a.Person, CreatedAt: s.Clock.Now()}
		if err := s.Store.InsertNotice(ctx, n); err != nil {
			return err
		}
		ms, err := s.Store.Members(ctx, shop)
		if err != nil {
			return err
		}
		people := make([]uuid.UUID, 0, len(ms))
		for _, m := range ms {
			people = append(people, m.PersonID)
		}
		if len(people) > 0 {
			if err := s.Inbox.Deliver(ctx, shop, people, title, body); err != nil {
				return err
			}
		}
		if err := s.record(ctx, a, "pos.notice.send", "pos_shop", shop.String(),
			map[string]any{"notice": n.ID.String(), "recipients": len(people)}); err != nil {
			return err
		}
		out = &n
		return nil
	})
	return out, err
}

// Notices は店舗のお知らせを返す（担当・委員会。端末は見られない）と、自分の未読の件数。
func (s *Service) Notices(ctx context.Context, a Actor, shop uuid.UUID) ([]Notice, int, error) {
	if a.Device != nil {
		return nil, 0, domain.ErrForbidden
	}
	if _, err := s.access(ctx, a, shop); err != nil {
		return nil, 0, err
	}
	return s.Store.Notices(ctx, shop, a.Person)
}

// MarkNoticeRead は自分の分の「読んだ」印をつける。
func (s *Service) MarkNoticeRead(ctx context.Context, a Actor, shop, notice uuid.UUID) error {
	if a.Device != nil {
		return domain.ErrForbidden
	}
	if _, err := s.access(ctx, a, shop); err != nil {
		return err
	}
	return s.Store.MarkNoticeRead(ctx, shop, notice, a.Person, s.Clock.Now())
}
