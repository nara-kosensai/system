package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// MaxDeliveryAttempts は送信を諦めるまでの回数（12-FR-11）。
const MaxDeliveryAttempts = 5

// 配信の経路。
const (
	ChannelEmail = "email"
	ChannelPush  = "push"
)

// MailHoldWindow は、通常のメールを送るまでに待つ時間。この間に同じ人・同じ出どころの通知が来れば、まとめて1通にする（12-FR-14）。
const MailHoldWindow = 15 * time.Minute

// ErrPushGone は購読が無効になった（410・404）。その購読は消す。
var ErrPushGone = errors.New("notify: push subscription is gone")

// Mailer はメールを送る口。本番の送信（SMTP など）は差し替える（接続先は未決）。
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Pusher は Web Push を一件の購読に送る口。VAPID の鍵がなければ nil（Push は使えない）。
type Pusher interface {
	Push(ctx context.Context, sub Subscription, payload []byte) error
}

// Subscription は端末の Web Push の購読。
type Subscription struct {
	ID       uuid.UUID
	Endpoint string
	P256dh   string
	Auth     string
}

// Pending は送るべき配信と、その宛先・本文の元になる項目。
type Pending struct {
	ID       uuid.UUID
	Channel  string
	PersonID uuid.UUID
	Attempts int
	Priority int // 1 は緊急（夜間にも送る）
	Source   string
	Email    string
	Title    string
	Body     string
	Link     string
	// ItemID は受信箱の項目の ID（お知らせの「アプリで確認」の行き先に使う）
	ItemID uuid.UUID
	// AttachmentNames はお知らせの添付の名前（順番どおり。お知らせでなければ空）
	AttachmentNames []string
}

// DeliveryStore は配信の保存先。Lock は行を取り、トランザクションの中で呼ぶ。
type DeliveryStore interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// DueIDs は、送る時刻が来ている保留中の配信の ID を、古い順に返す
	DueIDs(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error)
	// Lock はまだ保留中で時刻が来ている一件を行ロック付きで取る（ほかで取られていれば ok は false）
	Lock(ctx context.Context, id uuid.UUID, now time.Time) (Pending, bool, error)
	// Siblings は、同じ人・同じ出どころの、送る時刻が来ている保留中のメールを行ロック付きで取る（p 以外）
	Siblings(ctx context.Context, p Pending, now time.Time) ([]Pending, error)
	// Mark は結果を書く。status は sent / pending（次の試み）/ failed（諦める）
	Mark(ctx context.Context, id uuid.UUID, status string, attempts int, next time.Time, lastErr string, at time.Time) error
	// Subscriptions は人の Web Push の購読
	Subscriptions(ctx context.Context, personID uuid.UUID) ([]Subscription, error)
	// DeleteSubscription は無効になった購読を消す
	DeleteSubscription(ctx context.Context, id uuid.UUID) error
}

// Sender は保留中の配信（メール・Push）を送る。
type Sender struct {
	Store DeliveryStore
	Mail  Mailer
	Push  Pusher // nil なら Push の配信は失敗として諦める
	Now   func() time.Time
}

// DeliverDue は期限の来た配信を、一件ずつ別のトランザクションで送る。送った件数を返す。
func (s *Sender) DeliverDue(ctx context.Context, limit int) (int, error) {
	ids, err := s.Store.DueIDs(ctx, s.Now(), limit)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		var took bool
		err := s.Store.InTx(ctx, func(ctx context.Context) error {
			p, ok, err := s.Store.Lock(ctx, id, s.Now())
			if err != nil || !ok {
				return err
			}
			took = true
			return s.deliverOne(ctx, p)
		})
		if err != nil {
			return n, err
		}
		if took {
			n++
		}
	}
	return n, nil
}

func (s *Sender) deliverOne(ctx context.Context, p Pending) error {
	now := s.Now()
	// 夜間（22時〜7時）は、緊急でなければ送らず、朝まで待つ（12-FR-15）
	if p.Priority == 0 {
		if until, ok := quietUntil(now); ok {
			return s.Store.Mark(ctx, p.ID, "pending", p.Attempts, until, "", now)
		}
	}
	if p.Channel == ChannelEmail {
		return s.deliverMail(ctx, p, now)
	}
	attempts := p.Attempts + 1
	var err error
	switch p.Channel {
	case ChannelEmail:
		err = s.Mail.Send(ctx, p.Email, mailSubject(p.Title, 1), mailBody(p))
	case ChannelPush:
		err = s.pushAll(ctx, p)
	default:
		err = fmt.Errorf("notify: unknown channel %q", p.Channel)
	}
	if err != nil {
		if attempts >= MaxDeliveryAttempts {
			return s.Store.Mark(ctx, p.ID, "failed", attempts, now, err.Error(), now)
		}
		return s.Store.Mark(ctx, p.ID, "pending", attempts, now.Add(backoff(attempts)), err.Error(), now)
	}
	return s.Store.Mark(ctx, p.ID, "sent", attempts, now, "", now)
}

// pushAll は人の全部の購読に送る。無効な購読は消す。ほかの失敗があれば、後でやり直す。
func (s *Sender) pushAll(ctx context.Context, p Pending) error {
	if s.Push == nil {
		return errors.New("web push is not configured")
	}
	subs, err := s.Store.Subscriptions(ctx, p.PersonID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"title": p.Title, "link": p.link(true)})
	if err != nil {
		return err
	}
	var failed error
	for _, sub := range subs {
		err := s.Push.Push(ctx, sub, payload)
		switch {
		case errors.Is(err, ErrPushGone):
			if derr := s.Store.DeleteSubscription(ctx, sub.ID); derr != nil {
				return derr
			}
		case err != nil:
			failed = err
		}
	}
	return failed
}

// backoff は指数バックオフ（1分、2分、4分、8分）。
func backoff(attempts int) time.Duration {
	return time.Minute * time.Duration(1<<(attempts-1))
}

// 本文は題名とリンクだけ。個人情報は入れない（12-FR-12）。
func mailSubject(title string, n int) string {
	if n > 1 {
		return fmt.Sprintf("[お知らせ] %s ほか %d 件", title, n-1)
	}
	return "[お知らせ] " + title
}

func mailBody(p Pending) string {
	body := p.Title + "\n"
	text := p.Body
	if p.Source == "announcement" {
		text = domain.PlainText(text) // お知らせの本文は Markdown。メールには素の文で載せる（12-FR-36）
	}
	if text != "" {
		body += "\n" + text + "\n"
	}
	if len(p.AttachmentNames) > 0 {
		body += "\n添付: " + strings.Join(p.AttachmentNames, "、") + "\n"
	}
	if link := p.link(false); link != "" {
		body += fmt.Sprintf("\nアプリで確認: %s\n", link)
	}
	return body
}

// link は「アプリで確認」の行き先。お知らせは、Link が空か添付（withBody なら本文も）があるとき、受信箱の項目にする。
// 相対パスのまま載せる（既存の Link と同じ形）。
func (p Pending) link(withBody bool) string {
	if p.Source == "announcement" && (p.Link == "" || len(p.AttachmentNames) > 0 || (withBody && p.Body != "")) {
		return fmt.Sprintf("/inbox?item=%s", p.ItemID)
	}
	return p.Link
}

// jst は夜間の決まりの時刻（日本時間）。
var jst = time.FixedZone("JST", 9*60*60)

// quietUntil は、今が夜間（22時〜7時）なら、朝の7時を返す。
func quietUntil(now time.Time) (time.Time, bool) {
	t := now.In(jst)
	if h := t.Hour(); h < 7 || h >= 22 {
		end := time.Date(t.Year(), t.Month(), t.Day(), 7, 0, 0, 0, jst)
		if t.Hour() >= 22 {
			end = end.AddDate(0, 0, 1)
		}
		return end, true
	}
	return time.Time{}, false
}

// deliverMail は、同じ人・同じ出どころのメールを1通にまとめて送る（12-FR-14）。
// 送れたら全部を送った扱い。失敗したら全部を、それぞれの回数で後にやり直す。
func (s *Sender) deliverMail(ctx context.Context, p Pending, now time.Time) error {
	group := []Pending{p}
	if p.Priority == 0 {
		sibs, err := s.Store.Siblings(ctx, p, now)
		if err != nil {
			return err
		}
		group = append(group, sibs...)
	}
	titles := make([]string, 0, len(group))
	for _, g := range group {
		titles = append(titles, g.Title)
	}
	err := s.Mail.Send(ctx, p.Email, mailSubject(p.Title, len(group)), digestBody(group, titles))
	for _, g := range group {
		attempts := g.Attempts + 1
		var rerr error
		switch {
		case err == nil:
			rerr = s.Store.Mark(ctx, g.ID, "sent", attempts, now, "", now)
		case attempts >= MaxDeliveryAttempts:
			rerr = s.Store.Mark(ctx, g.ID, "failed", attempts, now, err.Error(), now)
		default:
			rerr = s.Store.Mark(ctx, g.ID, "pending", attempts, now.Add(backoff(attempts)), err.Error(), now)
		}
		if rerr != nil {
			return rerr
		}
	}
	return nil
}

// digestBody は、まとめたメールの本文。題名とリンクだけ（12-FR-12）。
func digestBody(group []Pending, titles []string) string {
	if len(group) == 1 {
		return mailBody(group[0])
	}
	body := fmt.Sprintf("お知らせが %d 件あります。\n\n", len(group))
	for _, t := range titles {
		body += "・" + t + "\n"
	}
	body += fmt.Sprintf("\nアプリで確認: %s\n", group[0].link(false))
	return body
}
