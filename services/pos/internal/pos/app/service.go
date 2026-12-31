// Package app は模擬店のレジ（SPEC-21）のユースケース。段1: 店舗・担当者・カテゴリ・商品・在庫・品切れ。
//
// 認可: SPEC-09 の ReBAC ができるまでは、OpenAPI の x-authz はログイン済みだけを確かめ、
// 店舗の担当・店長かどうかはここで確かめる（委員会は管理者。SPEC-21 §6）。
package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// Actor は操作している人。
type Actor struct {
	Person    uuid.UUID
	Session   uuid.UUID
	Committee bool // 委員会（いまは管理者）
	RequestID string
	IP        string
	// Device は共用端末で来た要求（ログインなし。21-FR-03）。そのときは Person は空
	Device *DeviceRef
	// StepUp は、いまの人が直近に再認証を済ませたか（21-FR-92）。重い操作（受け渡し済みの取り消し・設定の固定）の前に見る。
	// 呼び出し側（HTTP の口）が Kosensai ID のセッションで決めて入れる。
	StepUp bool
}

func (a Actor) ref() string {
	if a.Device != nil {
		return "device:" + a.Device.ID.String()
	}
	return "person:" + a.Person.String()
}

// Settings は店舗の運用の設定（pos_shop.settings）。支払いはアプリの外で扱うので、支払いの設定は持たない。
type Settings struct {
	AutoServeNoKitchen bool `json:"autoServeNoKitchen"` // 調理の要らない注文は確定と同時に受け渡し済み（21-FR-23）
}

// DefaultSettings は新しい店舗の設定。
var DefaultSettings = Settings{}

// Shop は店舗。
type Shop struct {
	ID               uuid.UUID
	ParticipationID  *uuid.UUID
	Code             string
	Name             string
	Place            *string
	Status           domain.ShopStatus
	MobileEnabled    bool
	MobileQueueLimit *int
	Settings         Settings
	Locked           domain.Locks
	Version          int
	CreatedAt        time.Time
	UpdatedAt        time.Time
	// MyRole は一覧・詳細を見た人の役割（委員会で担当でなければ RoleNone）
	MyRole domain.Role
}

// Member は店舗の担当者。
type Member struct {
	PersonID uuid.UUID
	Name     string
	Email    string
	Role     domain.Role
	Source   string
}

// Category は商品のカテゴリ。
type Category struct {
	ID     uuid.UUID
	ShopID uuid.UUID
	Name   string
	Sort   int
}

// Product は商品。
type Product struct {
	ID           uuid.UUID
	ShopID       uuid.UUID
	CategoryID   *uuid.UUID
	Name         string
	Price        int
	Sort         int
	NeedsKitchen bool
	Mobile       bool
	Visible      bool
	SoldOut      bool
	Stock        *int
	Allergens    []string // nil は未登録、空は該当なし（21-FR-10）
	Version      int
	UpdatedAt    time.Time
}

// StockLog は在庫の増減の記録。
type StockLog struct {
	ID        uuid.UUID
	ProductID uuid.UUID
	Delta     int
	Stock     int
	Reason    domain.StockReason
	OrderID   *uuid.UUID
	Actor     string
	At        time.Time
}

// Store は永続化。見つからないときは domain.ErrNotFound を返す。
type Store interface {
	Shops(ctx context.Context, person uuid.UUID, all bool) ([]Shop, error)
	Shop(ctx context.Context, id uuid.UUID) (*Shop, error)
	// ShopForUpdate は行をロックして読む（トランザクションの中で使う）。
	ShopForUpdate(ctx context.Context, id uuid.UUID) (*Shop, error)
	// ShopByParticipationForUpdate は参加の店舗を行をロックして読む（参加の停止・21-FR-75）。なければ ErrNotFound
	ShopByParticipationForUpdate(ctx context.Context, participation uuid.UUID) (*Shop, error)
	InsertShop(ctx context.Context, s Shop) error // コードの重複は domain.ErrCodeTaken
	UpdateShop(ctx context.Context, s Shop) error // s.Version は新しい版
	Role(ctx context.Context, shop, person uuid.UUID) (domain.Role, error)
	// DirectoryRole は参加の所属（SPEC-10）から決まる役割。名簿の割り当ては見ない（21-FR-02）
	DirectoryRole(ctx context.Context, shop, person uuid.UUID) (domain.Role, error)
	// PersonName は人の表示名（見つからなければ ErrNotFound）
	PersonName(ctx context.Context, person uuid.UUID) (string, error)
	// MemberCandidates は店舗の参加の所属の人を、名前・ふりがな・学籍番号で探す（最大 limit 件。21-FR-02）
	MemberCandidates(ctx context.Context, shop uuid.UUID, q string, limit int) ([]Candidate, error)

	Members(ctx context.Context, shop uuid.UUID) ([]Member, error)
	PutMember(ctx context.Context, shop, person uuid.UUID, role domain.Role) error // 人がいなければ ErrNotFound
	DeleteMember(ctx context.Context, shop, person uuid.UUID) (bool, error)

	NoticeStore

	Categories(ctx context.Context, shop uuid.UUID) ([]Category, error)
	Category(ctx context.Context, shop, id uuid.UUID) (*Category, error)
	InsertCategory(ctx context.Context, c Category) error
	UpdateCategory(ctx context.Context, c Category) error
	DeleteCategory(ctx context.Context, shop, id uuid.UUID) (bool, error)

	Products(ctx context.Context, shop uuid.UUID) ([]Product, error)
	ProductForUpdate(ctx context.Context, shop, id uuid.UUID) (*Product, error)
	InsertProduct(ctx context.Context, p Product) error
	UpdateProduct(ctx context.Context, p Product) error // p.Version は新しい版
	// SortProducts は ids の順に並び順を1から振る。店舗の商品とちょうど同じ集まりでなければ ErrConflict
	SortProducts(ctx context.Context, shop uuid.UUID, ids []uuid.UUID) error
	DeleteProduct(ctx context.Context, shop, id uuid.UUID) (bool, error)
	InsertStockLog(ctx context.Context, l StockLog) error
	StockLogs(ctx context.Context, product uuid.UUID, limit int) ([]StockLog, error)

	OrderStore
	SalesStore
	DeviceStore
}

// Service は店舗と商品のユースケース。
type Service struct {
	Store  Store
	Runner tx.Runner
	Clock  clock.Clock
	IDs    idgen.Generator
	Audit  auditport.Recorder
	// Events はリアルタイムの通知（nil なら送らない）
	Events EventSink
	// Mobile はモバイルオーダーの永続化（段4）
	Mobile MobileStore
	// Push はできあがりの Web Push（nil なら Push は使えない）。Outbox は送る予約に使う
	Push   PushSender
	Outbox OutboxPublisher
	// Notice は承認済みの販売届を読む（21-FR-76）。nil なら取り込みは使えない
	Notice SalesNotice
	// Inbox は委員会のお知らせを、店舗の担当の受信箱に入れる（SPEC-12。21-FR-74）
	Inbox NoticeInbox
	// Participations は模擬店の参加の候補を一覧で出す（店舗を参加に結びつけるとき。21-FR-75）
	Participations ShopParticipations
}

func (s *Service) record(ctx context.Context, a Actor, action, kind, id string, changes map[string]any) error {
	return s.Audit.Record(ctx, auditport.Event{
		ActorPersonID: a.Person, ActorSessionID: a.Session, RequestID: a.RequestID, IP: a.IP,
		Action: action, ResourceKind: kind, ResourceID: id, Result: "success", Changes: changes,
	})
}

// access は店舗に対する a の立場を返す。担当でも委員会でもなければ ErrForbidden（担当でない店舗の画面・API は 403。21-FR-05・受け入れ基準）。
func (s *Service) access(ctx context.Context, a Actor, shop uuid.UUID) (domain.Access, error) {
	if a.Device != nil {
		// 端末は登録した店舗だけ
		if a.Device.ShopID != shop {
			return domain.Access{}, domain.ErrForbidden
		}
		return domain.Access{Device: a.Device.Purpose}, nil
	}
	role, err := s.Store.Role(ctx, shop, a.Person)
	if err != nil {
		return domain.Access{}, err
	}
	acc := domain.Access{Role: role, Committee: a.Committee}
	if !acc.CanRead() {
		return acc, domain.ErrForbidden
	}
	return acc, nil
}

func (s *Service) need(ctx context.Context, a Actor, shop uuid.UUID, ok func(domain.Access) bool) (domain.Access, error) {
	acc, err := s.access(ctx, a, shop)
	if err != nil {
		return acc, err
	}
	if !ok(acc) {
		return acc, domain.ErrForbidden
	}
	return acc, nil
}

func canManage(a domain.Access) bool  { return a.CanManage() }
func canOperate(a domain.Access) bool { return a.CanOperate() }
