package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// SystemEventTyp はアカウントのイベントの JWT の typ（KOS が受ける形。KOSENSAI_ID_PLAN.md §4）
const SystemEventTyp = "kosensai-event+jwt"

// systemEventTTL はイベントの JWT の期限。届くのが遅れたら outbox が作り直す（jti は毎回新しい）。
const systemEventTTL = 5 * time.Minute

// systemEventTimeout は KOS への送信の上限（outbox の中で待つので短くする）
const systemEventTimeout = 10 * time.Second

// accountEventNames は内部のイベント名を、KOS へ送る名前にする（JWT の events のキーは urn:kosensai:event:<名前>）
var accountEventNames = map[string]string{
	"created":   "account.updated", // 作られた人も、KOS から見れば写しの更新（メール・表示名）
	"updated":   "account.updated",
	"suspended": "account.suspended",
	"activated": "account.activated",
	"dormant":   "account.dormant",
	"withdrawn": "account.withdrawn",
}

// PersonReader は購読者が、配る時点の人の値を読む（イベントに PII を入れない）。
type PersonReader interface {
	PersonByID(ctx context.Context, id uuid.UUID) (*domain.Person, error)
	// FederatedProviders は人が連携している外部のアカウントの提供元の名前（ID は含めない）
	FederatedProviders(ctx context.Context, id uuid.UUID) ([]string, error)
}

// EventSigner は JWT を署名する（OIDC の署名鍵）。
type EventSigner interface {
	SignToken(ctx context.Context, typ string, claims any) (string, error)
}

// SystemEventsSubscriber は人の状態・写しの変化を、KOS（services/system）へ署名つきの JWT で送る（outbox。再送つき）。
// 受け側は JWKS で検証し、jti で重複を捨てる（KOS の側）。送れなければエラーを返し、outbox がやり直す。
type SystemEventsSubscriber struct {
	URL      string // SYSTEM_EVENTS_URL
	Audience string // SYSTEM_OIDC_CLIENT_ID
	Issuer   string // ID_PUBLIC_ORIGIN（iss）
	Signer   EventSigner
	People   PersonReader
	HTTP     *http.Client
	Log      *slog.Logger
	Now      func() time.Time
}

var _ outbox.Subscriber = (*SystemEventsSubscriber)(nil)

// Name は配信済みの記録のキー（変えない）。
func (*SystemEventsSubscriber) Name() string { return "system.account-events" }

// Topic は購読するトピック。
func (*SystemEventsSubscriber) Topic() string { return idapp.TopicAccountLifecycle }

// Handle は1件のイベントを KOS へ送る。
func (s *SystemEventsSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	if s.URL == "" {
		return nil // KOS への送り先がなければ送らない（開発）
	}
	var lc struct {
		PersonID uuid.UUID `json:"personId"`
		Event    string    `json:"event"`
	}
	if err := json.Unmarshal(ev.Payload, &lc); err != nil {
		return fmt.Errorf("account event payload: %w", err)
	}
	name, ok := accountEventNames[lc.Event]
	if !ok {
		return nil
	}
	body, err := s.eventBody(ctx, lc.PersonID, lc.Event, name)
	if err != nil {
		return err
	}
	return s.post(ctx, body)
}

// eventBody は JWT を作る。updated は写し（メール・表示名）を入れる。
func (s *SystemEventsSubscriber) eventBody(ctx context.Context, person uuid.UUID, event, name string) (string, error) {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	claims := map[string]any{
		"iss":    s.Issuer,
		"aud":    s.Audience,
		"iat":    now.Unix(),
		"exp":    now.Add(systemEventTTL).Unix(),
		"jti":    uuid.NewString(),
		"sub":    person.String(),
		"events": map[string]any{eventURN(name): map[string]any{"cause": event}},
	}
	if name == "account.updated" || name == "account.withdrawn" {
		p, err := s.People.PersonByID(ctx, person)
		if err != nil {
			return "", err
		}
		fed, err := s.People.FederatedProviders(ctx, person)
		if err != nil {
			return "", err
		}
		if fed == nil {
			fed = []string{}
		}
		// federations は学生の確認（10-FR-73）に使う。提供元の名前だけ（外部の ID は送らない）
		claims["account"] = map[string]any{"email": p.Email, "displayName": p.DisplayName, "status": string(p.Status), "federations": fed}
	}
	return s.Signer.SignToken(ctx, SystemEventTyp, claims)
}

// eventURN は events のキー。
func eventURN(name string) string { return "urn:kosensai:event:" + name }

// post は JWT を application/jwt の本文で送る。2xx 以外は失敗。
func (s *SystemEventsSubscriber) post(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, systemEventTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewBufferString(token))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/jwt")
	req.Header.Set("Cache-Control", "no-store")
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: systemEventTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("system event: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("system event: status %d", resp.StatusCode)
	}
	return nil
}
