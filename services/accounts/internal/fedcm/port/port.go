// Package port は FedCM（SPEC-07）が OpenID Connect の Provider と、アカウントの表から受ける口。
// 実装は internal/app の glue が作る（oidc の app の関数を包む）。
package port

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
)

// ErrNotFound は、読もうとしたもの（人・クライアント）がない。
var ErrNotFound = errors.New("fedcm: not found")

// ErrRejected は、認可要求が登録・PKCE・スコープの検査で断られた（OIDC の検査の結果。中身は問わない）。
var ErrRejected = errors.New("fedcm: authorization request rejected")

// Login は今のログイン（セッション）。
type Login struct {
	PersonID  uuid.UUID
	SessionID uuid.UUID
	AAL       string
	AMR       []string
	AuthTime  time.Time
}

// Sessions は今のログインを返す。ログインしていなければ nil。
type Sessions interface {
	Current(ctx context.Context) (*Login, error)
}

// Account は RP に出してよいアカウントの情報（人の表の一部。学籍番号などは含めない）。
type Account struct {
	ID     uuid.UUID
	Name   string
	Email  string
	Active bool
}

// Accounts は人の情報を読む。いなければ ErrNotFound。
type Accounts interface {
	Account(ctx context.Context, id uuid.UUID) (Account, error)
}

// Client は登録されたクライアントのうち、FedCM に要る部分。
type Client struct {
	ID           string
	FedCMOrigins []string
	RedirectURIs []string
	FirstParty   bool
	Disabled     bool
}

// StartInput は id_assertion の認可要求（PKCE と戻り先は RP が params で渡す）。
type StartInput struct {
	ClientID            string
	RedirectURI         string
	Scopes              []string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	// Pushed は PAR で送られた要求か（PAR を要るクライアントに必要）
	Pushed bool
}

// PushedRequest は PAR で送られた要求の中身（request_uri を一度だけ使って読む）。
type PushedRequest struct {
	ClientID            string
	RedirectURI         string
	Scope               string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
}

// Decision は、保留の認可要求で次に行うこと（FedCM の口の形）。
type Decision int

const (
	DecisionIssue   Decision = iota + 1 // 認可コードを出せる
	DecisionConsent                     // 同意が要る
	DecisionOther                       // ログインのやり直しなど（FedCM では扱わない）
)

// Provider は OpenID Connect の Provider の口（クライアント・同意・認可コード）。
type Provider interface {
	Clients(ctx context.Context) ([]Client, error)
	Client(ctx context.Context, id string) (Client, error) // ErrNotFound
	// ConsentedClients は、この人が同意したクライアントの ID（同意の取り消しの後は含まない）
	ConsentedClients(ctx context.Context, person uuid.UUID) ([]string, error)
	// Start は認可要求を確かめて保留の行にし、その id と、絞ったスコープを返す。断られたら ErrRejected
	Start(ctx context.Context, in StartInput) (uuid.UUID, []string, error)
	// Pushed は request_uri を一度だけ使い、PAR で送られた要求を返す（60秒。クライアントが一致しなければ ErrRejected）
	Pushed(ctx context.Context, requestURI, clientID string) (PushedRequest, error)
	Decide(ctx context.Context, id uuid.UUID, l Login) (Decision, error)
	GrantConsent(ctx context.Context, l Login, clientID string, scopes []string) error
	// Issue は認可要求に答えて、認可コードを返す（RP が PKCE で SPEC-06 のトークンエンドポイントに交換する）
	Issue(ctx context.Context, id uuid.UUID, l Login) (string, error)
	// Revoke は同意を取り消す（06-FR-31）。同意がなくても ErrNotFound 以外は nil
	Revoke(ctx context.Context, l Login, clientID string) error
}

// Audit は操作履歴（libs/go/audit）。
type Audit = auditport.Recorder
