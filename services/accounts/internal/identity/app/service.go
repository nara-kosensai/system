package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// Mailer はメールを送る。
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Service は ID 基盤のユースケース。
type Service struct {
	Store    Store
	Runner   tx.Runner
	Clock    clock.Clock
	IDs      idgen.Generator
	Audit    auditport.Recorder
	Log      *slog.Logger
	WebAuthn *webauthn.WebAuthn
	Entra    *Entra  // nil なら Microsoft でのログインはない（最初のログインの手段）
	Google   *Google // nil なら Google でのログインはない（決定 7）
	GitHub   *GitHub // nil なら GitHub でのログインはない
	// Mailer は通知などのメール（ログインには使わない。決定 1）。nil なら送らない
	Mailer   Mailer
	DevLogin bool
	// SiteURL は招待のリンクの元になる URL（AUTH_URL）
	SiteURL string
	// SecondFactor は2つ目の要素（認証アプリ・リカバリーコード）。nil なら求めない（05-FR-10）
	SecondFactor SecondFactor
	// TOTP は管理者による認証アプリの解除（05-FR-16）の相手。nil なら解除の申請を受けない
	TOTP TOTPAdmin
	// Notifier は本人の受信箱に項目を入れる（05-FR-17）。nil なら通知しない
	Notifier PersonNotifier
	// Events は、人のセッションが終わったときのイベントを書く（OIDC の Back-Channel Logout。nil なら書かない）
	Events SessionEvents
	// ReturnOrigins は、KOS（サービス）が登録の後に戻る先として許す origin（https://system.… など）
	ReturnOrigins []string
	// SignupOf は、戻り先（認可の続き）に付いた登録チケットの id を返す（Microsoft の認可の開始で使う）。nil なら無し
	SignupOf func(ctx context.Context, returnTo string) (string, error)
	// performers は、ほかのモジュールの二者承認の操作（RegisterDual で入れる）。操作の名前で引く
	performers map[string]DualPerformer
}

// SecondFactor は、パスキー以外の1つ目の要素の後に求める2つ目の要素（SPEC-05）。
// 実装は totp の app が持つ。見つからない・未登録は呼び出し側で扱う。
type SecondFactor interface {
	// Enrolled は確定済みの認証アプリの登録があるか
	Enrolled(ctx context.Context, person uuid.UUID) (bool, error)
	// VerifyTOTP は認証アプリのコードを検査する。間違いや止めている間は totp のエラーを返す
	VerifyTOTP(ctx context.Context, person uuid.UUID, code string) error
	// UseRecoveryCode はリカバリーコードを1回使う
	UseRecoveryCode(ctx context.Context, person uuid.UUID, code string) error
}

// TOTPAdmin は、管理者による認証アプリの解除（05-FR-16）の相手。実装は totp の app を glue が包む。
type TOTPAdmin interface {
	// Enrolled は確定済みの認証アプリの登録があるか
	Enrolled(ctx context.Context, person uuid.UUID) (bool, error)
	// RecoveryCodesLeft は使えるリカバリーコードの数
	RecoveryCodesLeft(ctx context.Context, person uuid.UUID) (int, error)
	// Remove は登録とリカバリーコードを消す（操作の記録には pr と m を使う）
	Remove(ctx context.Context, person uuid.UUID, pr *port.Principal, m Meta) error
}

// PersonNotifier は、本人の受信箱に項目を入れる（重要な項目はメールも送られる。05-FR-17）。
type PersonNotifier interface {
	Notify(ctx context.Context, person uuid.UUID, title, body string) error
}

// Meta は要求の付帯情報（監査・セッションの表示用）。
type Meta struct {
	IP        string
	UserAgent string
	RequestID string
}

// Login はログインの結果。
type Login struct {
	Token     string // セッションの Cookie に入れる値（Pending のときは 2 つ目の要素を待つ状態の値）
	Principal *port.Principal
	// Pending は、2つ目の要素を待つこと。セッションはまだない（05-FR-10）
	Pending bool
}

// NewToken は32バイトの乱数のトークンと、その SHA-256 を返す。
func NewToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, HashToken(tok)
}

// HashToken は Cookie の値から DB のキーを作る。
func HashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// startSession は人のセッションを作る（ログインの最後の段）。パスキーのログインはこれを直接使う。
func (s *Service) startSession(ctx context.Context, p *domain.Person, f domain.Factor, m Meta) (*Login, error) {
	return s.issueSession(ctx, p, f, nil, "", m)
}

// completeFirst は、パスキー以外の1つ目の要素が済んだ後の段。
func (s *Service) completeFirst(ctx context.Context, p *domain.Person, f domain.Factor, m Meta) (*Login, error) {
	return s.completeFirstWith(ctx, p, f, "", m)
}

// completeFirstWith は completeFirst の本体（登録チケットの id を持つ）。
// 2つ目の確認（認証アプリ）は任意。登録している人だけ、一つ目の要素のあとに求める（決定 2026-12-22）。
// 登録していない人は、一つ目の要素（SSO かパスキー）だけでセッションを作る。
func (s *Service) completeFirstWith(ctx context.Context, p *domain.Person, f domain.Factor, signup string, m Meta) (*Login, error) {
	if s.SecondFactor == nil {
		return s.issueSession(ctx, p, f, nil, signup, m)
	}
	enrolled, err := s.SecondFactor.Enrolled(ctx, uuid.UUID(p.ID))
	if err != nil {
		return nil, err
	}
	if !enrolled {
		return s.issueSession(ctx, p, f, nil, signup, m)
	}
	now := s.Clock.Now()
	ok, err := s.Store.Activated(ctx, p, now)
	if err != nil {
		return nil, err
	}
	if err := p.CanLogin(ok); err != nil {
		_ = s.audit(ctx, nil, m, "identity.login", "person", uuid.UUID(p.ID).String(), "denied", "inactive", map[string]any{"factor": f})
		return nil, domain.ErrLoginFailed
	}
	tok, h := NewToken()
	data := map[string]json.RawMessage{}
	b, err := json.Marshal(pendingSecond{PersonID: uuid.UUID(p.ID), First: f, Signup: signup})
	if err != nil {
		return nil, err
	}
	data[preSecond] = b
	if err := s.Store.PutPre(ctx, h, data, now.Add(domain.PreSessionTTL)); err != nil {
		return nil, err
	}
	_ = s.audit(ctx, nil, m, "identity.login", "person", uuid.UUID(p.ID).String(), "pending", "second_factor", map[string]any{"factor": f})
	return &Login{Token: tok, Pending: true}, nil
}

// pendingSecond は2つ目の要素を待つ間の状態（pre-session に入れる。10分で消える）。
type pendingSecond struct {
	PersonID uuid.UUID     `json:"person"`
	First    domain.Factor `json:"first"`
	Signup   string        `json:"signup,omitempty"`
}

const preSecond = "second"

// FinishSecondFactor は、2つ目の要素（TOTP かリカバリーコード）を検査してログインを完了する（05-FR-10・11）。
// 間違えても pre-session は残す。止める回数は totp の側で数える。成功したら1回限り。
func (s *Service) FinishSecondFactor(ctx context.Context, preTok string, f domain.Factor, code string, m Meta) (*Login, error) {
	if s.SecondFactor == nil {
		return nil, domain.ErrNotFound
	}
	now := s.Clock.Now()
	if preTok == "" {
		return nil, domain.ErrLoginFailed
	}
	data, err := s.Store.GetPre(ctx, HashToken(preTok), now)
	if err != nil {
		return nil, domain.ErrLoginFailed
	}
	raw, ok := data[preSecond]
	if !ok {
		return nil, domain.ErrLoginFailed
	}
	var pend pendingSecond
	if err := json.Unmarshal(raw, &pend); err != nil {
		return nil, domain.ErrLoginFailed
	}
	switch f {
	case domain.FactorTOTP:
		err = s.SecondFactor.VerifyTOTP(ctx, pend.PersonID, code)
	case domain.FactorRecoveryCode:
		err = s.SecondFactor.UseRecoveryCode(ctx, pend.PersonID, code)
	default:
		return nil, domain.ErrLoginFailed
	}
	if err != nil {
		_ = s.audit(ctx, nil, m, "identity.login", "person", uuid.UUID(pend.PersonID).String(), "denied", "second_factor", map[string]any{"factor": f})
		return nil, err
	}
	var consumed pendingSecond
	if err := takePre(ctx, s.Store, preTok, preSecond, &consumed, now); err != nil {
		return nil, domain.ErrLoginFailed
	}
	p, err := s.Store.PersonByID(ctx, pend.PersonID)
	if err != nil {
		return nil, domain.ErrLoginFailed
	}
	second := f
	return s.issueSession(ctx, p, pend.First, &second, pend.Signup, m)
}

// issueSession は人のセッションを作る。second があれば2つ目の要素として記録する（保証レベル aal2）。
// signup は登録チケットの id（このログインがチケットで行われたとき。ID トークンの sign_up クレーム）。
func (s *Service) issueSession(ctx context.Context, p *domain.Person, f domain.Factor, second *domain.Factor, signup string, m Meta) (*Login, error) {
	now := s.Clock.Now()
	ok, err := s.Store.Activated(ctx, p, now)
	if err != nil {
		return nil, err
	}
	if err := p.CanLogin(ok); err != nil {
		_ = s.audit(ctx, nil, m, "identity.login", "person", uuid.UUID(p.ID).String(), "denied", "inactive", map[string]any{"factor": f})
		return nil, domain.ErrLoginFailed
	}
	tok, h := NewToken()
	sess := domain.NewSession(s.IDs.New(), p.ID, f, now, DeviceLabel(m.UserAgent))
	sess.SignupInvite = signup
	if second != nil {
		sess.AddFactor(*second, now)
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertSession(ctx, sess, h, m.IP); err != nil {
			return err
		}
		pr := principal(p, sess)
		return s.audit(ctx, pr, m, "identity.login", "person", uuid.UUID(p.ID).String(), "success", "", map[string]any{"factor": f, "second_factor": second})
	})
	if err != nil {
		return nil, err
	}
	return &Login{Token: tok, Principal: principal(p, sess)}, nil
}

func principal(p *domain.Person, s *domain.Session) *port.Principal {
	amr := make([]string, 0, len(s.AMR))
	for _, f := range s.AMR {
		amr = append(amr, string(f))
	}
	return &port.Principal{
		PersonID: p.ID, SessionID: s.ID, Email: p.Email, Name: p.DisplayName,
		IsAdmin: p.IsAdmin, AdminSince: p.AdminSince, SignupInvite: s.SignupInvite, AAL: string(s.AAL), AMR: amr,
	}
}

// Resolve は Cookie の値からログイン中の人を返す。無効なら nil。
func (s *Service) Resolve(ctx context.Context, tok string) (*port.Principal, error) {
	if tok == "" {
		return nil, nil
	}
	row, err := s.Store.SessionByTokenHash(ctx, HashToken(tok))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	// 停止した人は即時にログアウト扱い（03-FR-03）
	if !row.Session.Valid(now) || row.Person.Status != domain.StatusActive {
		return nil, nil
	}
	if row.Session.NeedsTouch(now) {
		if err := s.Store.TouchSession(ctx, row.Session.ID, now); err != nil {
			s.Log.WarnContext(ctx, "identity: touch session", "err", err)
		}
	}
	return principal(row.Person, row.Session), nil
}

// Logout はセッションを失効させる。
func (s *Service) Logout(ctx context.Context, pr *port.Principal, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.RevokeSession(ctx, pr.PersonID, pr.SessionID, s.Clock.Now()); err != nil {
			return err
		}
		if err := s.publishEnded(ctx, pr.PersonID, &pr.SessionID, "logout"); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.logout", "session", pr.SessionID.String(), "success", "", nil)
	})
}

// Sessions は自分のセッションの一覧。
func (s *Service) Sessions(ctx context.Context, pr *port.Principal) ([]SessionInfo, error) {
	return s.Store.ListSessions(ctx, pr.PersonID, s.Clock.Now())
}

// RevokeSession は自分のセッションの1つを失効させる。
func (s *Service) RevokeSession(ctx context.Context, pr *port.Principal, id uuid.UUID, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.RevokeSession(ctx, pr.PersonID, id, s.Clock.Now()); err != nil {
			return err
		}
		if err := s.publishEnded(ctx, pr.PersonID, &id, "revoked"); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.session.revoke", "session", id.String(), "success", "", nil)
	})
}

// Suspend は人を停止し、全セッションを失効させる（03-FR-03）。
func (s *Service) Suspend(ctx context.Context, pr *port.Principal, personID uuid.UUID, m Meta) error {
	if personID == pr.PersonID {
		return domain.ErrSelf
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SetStatus(ctx, personID, domain.StatusSuspended); err != nil {
			return err
		}
		n, err := s.Store.RevokeAllSessions(ctx, personID, s.Clock.Now())
		if err != nil {
			return err
		}
		if err := s.publishEnded(ctx, personID, nil, "suspended"); err != nil {
			return err
		}
		if err := s.publishLifecycle(ctx, personID, "suspended"); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.person.suspend", "person", personID.String(), "success", "", map[string]any{"revoked_sessions": n})
	})
}

// Reactivate は停止を解く。
func (s *Service) Reactivate(ctx context.Context, pr *port.Principal, personID uuid.UUID, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SetStatus(ctx, personID, domain.StatusActive); err != nil {
			return err
		}
		if err := s.publishLifecycle(ctx, personID, "activated"); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.person.activate", "person", personID.String(), "success", "", nil)
	})
}

// RevokeAll は人の全セッションを失効させる（管理者）。
func (s *Service) RevokeAll(ctx context.Context, pr *port.Principal, personID uuid.UUID, m Meta) (int, error) {
	var n int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		if n, err = s.Store.RevokeAllSessions(ctx, personID, s.Clock.Now()); err != nil {
			return err
		}
		if err := s.publishEnded(ctx, personID, nil, "revoked"); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.sessions.revoke_all", "person", personID.String(), "success", "", map[string]any{"revoked_sessions": n})
	})
	return n, err
}

// StepUpSatisfied は port.StepUpChecker の実装。
func (s *Service) StepUpSatisfied(ctx context.Context, pr *port.Principal, maxAge time.Duration, factors []string, passkeyAbsentOnly bool) (bool, error) {
	row, err := s.Store.SessionByID(ctx, pr.SessionID)
	if err != nil {
		return false, err
	}
	pks, err := s.Store.Passkeys(ctx, pr.PersonID)
	if err != nil {
		return false, err
	}
	req := domain.StepUp{MaxAge: maxAge, PasskeyAbsentOnly: passkeyAbsentOnly}
	for _, f := range factors {
		req.Factors = append(req.Factors, domain.Factor(f))
	}
	return row.Satisfies(req, s.Clock.Now(), len(pks) > 0), nil
}

// DevLoginAs は開発用ログイン（03-FR-80。条件は config で検査済み）。
func (s *Service) DevLoginAs(ctx context.Context, email string, m Meta) (*Login, error) {
	if !s.DevLogin {
		return nil, domain.ErrNotFound
	}
	p, err := s.Store.PersonByEmail(ctx, normalizeEmail(email))
	if err != nil {
		return nil, domain.ErrLoginFailed
	}
	return s.completeFirst(ctx, p, domain.FactorDev, m)
}

func (s *Service) audit(ctx context.Context, pr *port.Principal, m Meta, action, kind, id, result, reason string, changes map[string]any) error {
	e := auditport.Event{Action: action, ResourceKind: kind, ResourceID: id, Result: result, Reason: reason, RequestID: m.RequestID, IP: m.IP, Changes: changes}
	if pr != nil {
		e.ActorPersonID, e.ActorSessionID = pr.PersonID, pr.SessionID
	}
	return s.Audit.Record(ctx, e)
}

// pre-session の値を読み書きする補助
func putPre(ctx context.Context, st Store, tok string, key string, v any, now time.Time) error {
	data, err := st.GetPre(ctx, HashToken(tok), now)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if data == nil {
		data = map[string]json.RawMessage{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data[key] = b
	return st.PutPre(ctx, HashToken(tok), data, now.Add(domain.PreSessionTTL))
}

// takePre は値を読み、1回限りにするため消す。
func takePre(ctx context.Context, st Store, tok, key string, v any, now time.Time) error {
	if tok == "" {
		return domain.ErrLoginFailed
	}
	data, err := st.GetPre(ctx, HashToken(tok), now)
	if err != nil {
		return domain.ErrLoginFailed
	}
	raw, ok := data[key]
	if !ok {
		return domain.ErrLoginFailed
	}
	delete(data, key)
	if err := st.PutPre(ctx, HashToken(tok), data, now.Add(domain.PreSessionTTL)); err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
