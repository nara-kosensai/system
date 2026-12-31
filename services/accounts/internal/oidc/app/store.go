package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// Store はこの module の永続化の口（adapter/out/pg が満たす）。
type Store interface {
	Clients(ctx context.Context) ([]domain.Client, error)
	Client(ctx context.Context, id string) (domain.Client, error) // ErrNotFound
	ClientSecretHash(ctx context.Context, id string) (string, error)
	InsertClient(ctx context.Context, c domain.Client, secretHash string) error
	UpdateClient(ctx context.Context, c domain.Client) error
	DeleteClient(ctx context.Context, id string) error

	// LockKeys は鍵の表のロックを、トランザクションの終わりまで取る（同時に一度だけ進める）
	LockKeys(ctx context.Context) error
	Keys(ctx context.Context) ([]KeyRow, error)
	InsertKey(ctx context.Context, k KeyRow) error
	SetKeyState(ctx context.Context, kid string, state domain.KeyState, at time.Time) error
	DeleteKey(ctx context.Context, kid string) error
	DeleteActiveKeys(ctx context.Context) (int, error)

	// PAR の要求（request_uri は一度だけ使える。06-FR-03）
	InsertPushed(ctx context.Context, hash []byte, clientID, params string, now, expires time.Time) error
	TakePushed(ctx context.Context, hash []byte, now time.Time) (PushedRow, error) // ErrNotFound（使用済み・期限切れを含む）

	// private_key_jwt の jti（リプレイの検知）。新しく記録したら true
	RecordAssertionJTI(ctx context.Context, clientID, jti string, expires time.Time) (bool, error)

	// 登録チケットの jti（一度だけ使える）。新しく記録したら true
	UseSignupTicketJTI(ctx context.Context, jti, invite, clientID string, expires, now time.Time) (bool, error)

	// 仮名の sub の鍵（封じたもの）。一度だけ作る
	PairwiseKey(ctx context.Context) ([]byte, error) // ErrNotFound
	InsertPairwiseKey(ctx context.Context, sealed []byte, now time.Time) error

	InsertAuthRequest(ctx context.Context, r AuthRequestRow) error
	AuthRequest(ctx context.Context, id uuid.UUID) (AuthRequestRow, error) // ErrNotFound
	AnswerAuthRequest(ctx context.Context, r AuthRequestRow, at time.Time) (bool, error)
	MarkAuthRequestConsent(ctx context.Context, id uuid.UUID, at time.Time) error

	InsertCode(ctx context.Context, codeHash []byte, requestID uuid.UUID, issued, expires time.Time) error
	UseCode(ctx context.Context, codeHash []byte, now time.Time) (CodeUse, error)

	InsertToken(ctx context.Context, t TokenRow) error

	// リフレッシュトークン（06-FR-13）。使用は1回ずつ・系列ごとに失効させる
	InsertRefresh(ctx context.Context, r RefreshRow, hash []byte) error
	RefreshByHash(ctx context.Context, hash []byte) (RefreshRow, error) // ErrNotFound
	MarkRefreshUsed(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)
	RevokeFamily(ctx context.Context, familyID uuid.UUID, at time.Time) (int, error)

	// 同意（06-FR-30・31）
	Consent(ctx context.Context, person uuid.UUID, clientID string) (ConsentRow, error) // ErrNotFound
	UpsertConsent(ctx context.Context, c ConsentRow) error
	Consents(ctx context.Context, person uuid.UUID) ([]ConsentRow, error)
	DeleteConsent(ctx context.Context, person uuid.UUID, clientID string) (bool, error)
	// 同意を取り消したとき、その人とクライアントのリフレッシュトークン・アクセストークンを失効させる（06-FR-31）
	RevokeForPersonClient(ctx context.Context, person uuid.UUID, clientID string, at time.Time) (refresh, access int, err error)
	Token(ctx context.Context, jti uuid.UUID) (TokenRow, error) // ErrNotFound
	RevokeTokensForRequest(ctx context.Context, requestID uuid.UUID, now time.Time) (int, error)
	RevokeFamiliesForRequest(ctx context.Context, requestID uuid.UUID, now time.Time) (int, error)
	RevokeToken(ctx context.Context, jti uuid.UUID, now time.Time) error

	InsertReveal(ctx context.Context, dualID, requestedBy uuid.UUID, clientID string, sealed []byte, now time.Time) error
	TakeReveal(ctx context.Context, dualID, requestedBy uuid.UUID, now time.Time) (clientID string, sealed []byte, err error) // ErrNotFound

	// DPoP の証明の jti（60秒の重複を拒む。06-FR-14）。新しく記録したら true
	RecordDPoPJTI(ctx context.Context, jti string, now time.Time) (bool, error)

	// セッションとクライアントの対応（sid・Back-Channel Logout。06-FR-41）
	RecordSessionClient(ctx context.Context, r SessionClientRow) error
	SessionClientBySID(ctx context.Context, clientID, sid string) (SessionClientRow, error) // ErrNotFound
	PendingSessionClientsForSession(ctx context.Context, session uuid.UUID) ([]SessionClientRow, error)
	PendingSessionClientsForPerson(ctx context.Context, person uuid.UUID) ([]SessionClientRow, error)
	MarkLoggedOut(ctx context.Context, session uuid.UUID, clientID string, at time.Time) error

	// セッションが終わったとき、その人（または、そのセッション）のリフレッシュトークンとアクセストークンを失効させる（06-FR-15・40）
	RevokeForPerson(ctx context.Context, person uuid.UUID, at time.Time) (refresh, access int, err error)
	RevokeForSession(ctx context.Context, session uuid.UUID, at time.Time) (refresh, access int, err error)

	Cleanup(ctx context.Context, now time.Time) error
}
