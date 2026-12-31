package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/crewjam/saml"
	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// crewjam の時刻の検査を、SPEC-08 の ±5分（08-FR-06）に合わせる。パッケージの変数なので、起動のときに一度だけ決める。
func init() {
	saml.MaxIssueDelay = domain.IssueWindow
	saml.MaxClockSkew = domain.IssueWindow
}

// 操作の名前（操作履歴）
const (
	actSPCreate    = "saml.sp.create"
	actSPUpdate    = "saml.sp.update"
	actKeyCreate   = "saml.key.create"
	actKeyPrepare  = "saml.key.prepare"
	actKeyActivate = "saml.key.activate"
	actKeyRetire   = "saml.key.retire"
	actResponse    = "saml.response"
	actDenied      = "saml.denied"
	protocolNS     = "urn:oasis:names:tc:SAML:2.0:protocol"
	bindingNameFmt = "urn:oasis:names:tc:SAML:2.0:attrname-format:basic"
	issuerFormat   = "urn:oasis:names:tc:SAML:2.0:nameid-format:entity"
	bearerMethod   = "urn:oasis:names:tc:SAML:2.0:cm:bearer"
	maxRelayState  = 512
)

// 入口のエラー。ハンドラが HTTP の応答に変える。
var (
	// ErrNotFound は対象がないとき（保留の要求の期限切れや、ほかの人のもの を含む）
	ErrNotFound = errors.New("saml: not found")
	// ErrBadRequest は AuthnRequest が受け付けられないとき（SAML の失敗応答は返さない）
	ErrBadRequest = errors.New("saml: bad request")
	// ErrUnavailable は署名鍵を使えないとき（鍵の環境変数がない・開けない）。SAML の入口は 503
	ErrUnavailable = errors.New("saml: signing key is unavailable")
	// ErrConflict は SP の entity_id が既にあるとき
	ErrConflict = errors.New("saml: conflict")
	// ErrAlreadyAnswered は同じ要求にもう応答を返したとき（08-FR-09）
	ErrAlreadyAnswered = errors.New("saml: already answered")
	// ErrStepUpRequired は共用の ID に aal2 がないとき（08-FR-24）
	ErrStepUpRequired = errors.New("saml: step-up required")
	// ErrNotUsable は選んだ ID を、この人が使えないとき
	ErrNotUsable = errors.New("saml: identity is not usable")
	// ErrNoNextKey は準備中の鍵がないとき（切り替えの前に、次の鍵を作っていない）
	ErrNoNextKey = errors.New("saml: no prepared key")
	// ErrBadVariant はメタデータの種類（both・next）でないとき
	ErrBadVariant = errors.New("saml: unknown metadata variant")
)

// DeniedError は応答を返せない理由（08-FR-20・21）。画面に理由を出す。
type DeniedError struct{ Reason string }

func (e *DeniedError) Error() string { return "saml: denied: " + e.Reason }

// Service は SAML の IdP のユースケース。
type Service struct {
	Store  Store
	Runner tx.Runner
	Audit  auditport.Recorder
	// Env は PurposeSAML の主鍵。nil なら署名鍵を作れず、SAML の入口は 503
	Env        crypto.Envelope
	Directory  port.Directory
	Identities port.Identities
	Periods    port.Periods
	Sessions   port.Sessions
	Tenant     port.Tenant
	Logins     port.LoginLog
	// Origin は IdP の公開の origin（ID_PUBLIC_ORIGIN。例 https://accounts.nara-kosensai.com）。entityID と SSO の URL に使う
	Origin string
	// Now は今の時刻。nil なら実際の時刻（crewjam の検査も実際の時刻を使うため、テストでも実時刻を使う）
	Now func() time.Time
	// IDs は ID の作成。nil なら UUIDv7
	IDs idgen.Generator
	// Dual は二者承認の申請を作る（SP の登録・変更と、鍵の切り替え。08-FR-42）
	Dual port.Dual
	// Admins と Notify は証明書の期限の通知の宛先と送り方（08-FR-41）
	Admins port.Admins
	Notify port.Notifier

	mu  sync.Mutex
	key *signingKey
}

// signingKey は読み込んだ署名鍵。
type signingKey struct {
	id     uuid.UUID
	signer *rsa.PrivateKey
	cert   *x509.Certificate
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// newID は行の ID（時刻順の v7）。保留中の要求の ID は URL に載り、最初に開いた人に結び付くので、
// 推測できない乱数の v4（uuid.New）を使う。
func (s *Service) newID() uuid.UUID {
	if s.IDs != nil {
		return s.IDs.New()
	}
	return uuid.Must(uuid.NewV7())
}

func (s *Service) entityID() string { return strings.TrimRight(s.Origin, "/") + "/saml/metadata" }
func (s *Service) ssoURL() string   { return strings.TrimRight(s.Origin, "/") + "/saml/sso" }

// signingKey は現役の署名鍵を読む。なければ作る（08-FR-40）。鍵を封じられないときは ErrUnavailable。
func (s *Service) signingKey(ctx context.Context) (*signingKey, error) {
	if s.Env == nil {
		return nil, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, err := s.Store.ActiveKey(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		if row, err = s.createKey(ctx); err != nil {
			return nil, err
		}
	}
	if s.key != nil && s.key.id == row.ID {
		return s.key, nil
	}
	k, err := s.loadKey(ctx, row)
	if err != nil {
		return nil, err
	}
	s.key = k
	return k, nil
}

// newKey は RSA 3072 の鍵と、有効3年の自己署名の証明書を作り、秘密鍵を封じた行を返す（08-FR-40）。状態は state。
func (s *Service) newKey(ctx context.Context, state string) (SigningKey, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return SigningKey{}, err
	}
	now := s.now()
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return SigningKey{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial.Add(serial, big.NewInt(1)),
		Subject:      pkix.Name{CommonName: "hr SAML IdP"},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(domain.CertValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return SigningKey{}, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return SigningKey{}, err
	}
	sealed, err := s.Env.Seal(ctx, crypto.PurposeSAML, pkcs8)
	if err != nil {
		return SigningKey{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return SigningKey{
		ID:            s.newID(),
		PrivateKeyEnc: sealed,
		CertPEM:       string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		NotBefore:     tmpl.NotBefore,
		NotAfter:      tmpl.NotAfter,
		State:         state,
		CreatedAt:     now,
	}, nil
}

// createKey は現役の鍵を作る（まだ一つもないとき）。
func (s *Service) createKey(ctx context.Context) (*SigningKey, error) {
	k, err := s.newKey(ctx, domain.KeyActive)
	if err != nil {
		return nil, err
	}
	active, created, err := s.Store.CreateActiveKey(ctx, k)
	if err != nil {
		return nil, err
	}
	if created {
		if err := s.Audit.Record(ctx, auditport.Event{Action: actKeyCreate, ResourceKind: "saml_signing_key", ResourceID: active.ID.String(), Result: "success"}); err != nil {
			return nil, err
		}
	}
	return active, nil
}

// loadKey は保存した鍵を開く。
func (s *Service) loadKey(ctx context.Context, row *SigningKey) (*signingKey, error) {
	cert, err := domain.ParseCertPEM(row.CertPEM)
	if err != nil {
		return nil, fmt.Errorf("saml: stored certificate: %w", err)
	}
	der, err := s.Env.Open(ctx, crypto.PurposeSAML, row.PrivateKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("saml: stored private key: %w", err)
	}
	rk, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("saml: stored private key is not RSA")
	}
	return &signingKey{id: row.ID, signer: rk, cert: cert}, nil
}

// idp は crewjam の IdentityProvider を作る。AuthnRequest の解析と検査にだけ使う（応答の組み立ては response.go）。
func (s *Service) idp(k *signingKey) (*saml.IdentityProvider, error) {
	md, err := url.Parse(s.entityID())
	if err != nil {
		return nil, err
	}
	sso, err := url.Parse(s.ssoURL())
	if err != nil {
		return nil, err
	}
	return &saml.IdentityProvider{
		Signer:                  k.signer,
		Certificate:             k.cert,
		MetadataURL:             *md,
		SSOURL:                  *sso,
		ServiceProviderProvider: spProvider{s: s},
	}, nil
}

// spProvider は crewjam に、登録の SP の内容を渡す（無効の SP は存在しないものとする。08-FR-04）。
type spProvider struct{ s *Service }

func (p spProvider) GetServiceProvider(r *http.Request, id string) (*saml.EntityDescriptor, error) {
	sp, err := p.s.Store.SPByEntityID(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if sp == nil || !sp.Enabled() {
		return nil, os.ErrNotExist
	}
	return spDescriptor(*sp)
}

// spDescriptor は SP の登録から、crewjam が読む SP のメタデータを作る。
func spDescriptor(sp SP) (*saml.EntityDescriptor, error) {
	yes := true
	sd := saml.SPSSODescriptor{
		SSODescriptor: saml.SSODescriptor{RoleDescriptor: saml.RoleDescriptor{ProtocolSupportEnumeration: protocolNS}},
		AssertionConsumerServices: []saml.IndexedEndpoint{{
			Binding: saml.HTTPPostBinding, Location: sp.ACSURL, Index: 1, IsDefault: &yes,
		}},
	}
	if sp.SPCertPEM != "" {
		c, err := domain.ParseCertPEM(sp.SPCertPEM)
		if err != nil {
			return nil, err
		}
		sd.KeyDescriptors = []saml.KeyDescriptor{keyDescriptor(c)}
	}
	return &saml.EntityDescriptor{EntityID: sp.EntityID, SPSSODescriptors: []saml.SPSSODescriptor{sd}}, nil
}

func keyDescriptor(c *x509.Certificate) saml.KeyDescriptor {
	return saml.KeyDescriptor{Use: "signing", KeyInfo: saml.KeyInfo{X509Data: saml.X509Data{
		X509Certificates: []saml.X509Certificate{{Data: base64.StdEncoding.EncodeToString(c.Raw)}},
	}}}
}

// メタデータの種類（08-FR-42）。both は現役と準備中の鍵、next は準備中の鍵だけ。
const (
	MetadataBoth = "both"
	MetadataNext = "next"
)

// Metadata は IdP のメタデータ（08-FR-02）。現役の鍵と、準備中の鍵の証明書を並べる。
func (s *Service) Metadata(ctx context.Context) ([]byte, error) {
	return s.metadata(ctx, MetadataBoth)
}

// AdminMetadata は管理画面の配布用のメタデータ。variant は both（既定）か next（準備中の鍵だけ。08-FR-42）。
// next で準備中の鍵がなければ ErrNotFound。
func (s *Service) AdminMetadata(ctx context.Context, variant string) ([]byte, error) {
	switch variant {
	case "", MetadataBoth:
		return s.metadata(ctx, MetadataBoth)
	case MetadataNext:
		return s.metadata(ctx, MetadataNext)
	}
	return nil, ErrBadVariant
}

func (s *Service) metadata(ctx context.Context, variant string) ([]byte, error) {
	var keys []saml.KeyDescriptor
	if variant == MetadataBoth {
		k, err := s.signingKey(ctx)
		if err != nil {
			return nil, err
		}
		keys = append(keys, keyDescriptor(k.cert))
	}
	next, err := s.Store.NextKeys(ctx)
	if err != nil {
		return nil, err
	}
	if variant == MetadataNext && len(next) == 0 {
		return nil, ErrNotFound
	}
	for _, n := range next {
		c, err := domain.ParseCertPEM(n.CertPEM)
		if err != nil {
			return nil, err
		}
		keys = append(keys, keyDescriptor(c))
	}
	no := false
	ed := &saml.EntityDescriptor{
		EntityID: s.entityID(),
		IDPSSODescriptors: []saml.IDPSSODescriptor{{
			SSODescriptor: saml.SSODescriptor{RoleDescriptor: saml.RoleDescriptor{
				ProtocolSupportEnumeration: protocolNS,
				KeyDescriptors:             keys,
			}, NameIDFormats: []saml.NameIDFormat{saml.NameIDFormat(domain.NameIDEmailFormat)}},
			WantAuthnRequestsSigned: &no,
			SingleSignOnServices: []saml.Endpoint{
				{Binding: saml.HTTPRedirectBinding, Location: s.ssoURL()},
				{Binding: saml.HTTPPostBinding, Location: s.ssoURL()},
			},
		}},
	}
	body, err := xml.MarshalIndent(ed, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}

// Accept は AuthnRequest を受け、保留の要求を作る（08-FR-01・03〜06）。返す ID で SPA の選択画面に進む。
// 失敗のときは ErrBadRequest。SAML の失敗応答は SP に返さない（08-FR-21）。
func (s *Service) Accept(ctx context.Context, r *http.Request) (uuid.UUID, error) {
	k, err := s.signingKey(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	idp, err := s.idp(k)
	if err != nil {
		return uuid.Nil, err
	}
	req, err := saml.NewIdpAuthnRequest(idp, r)
	if err != nil {
		return uuid.Nil, bad("cannot read the request", err)
	}
	if hasDoctype(req.RequestBuffer) {
		return uuid.Nil, bad("DTD is not allowed", nil)
	}
	if err := req.Validate(); err != nil {
		return uuid.Nil, bad("the request is not valid", err)
	}
	ar := req.Request
	if ar.Issuer == nil || ar.ID == "" {
		return uuid.Nil, bad("the request has no issuer or ID", nil)
	}
	sp, err := s.Store.SPByEntityID(ctx, ar.Issuer.Value)
	if err != nil {
		return uuid.Nil, err
	}
	if sp == nil || !sp.Enabled() {
		return uuid.Nil, bad("unknown service provider", nil)
	}
	// ACS は登録と完全一致（08-FR-04）。なければ登録の ACS を使う
	if ar.AssertionConsumerServiceURL != "" && ar.AssertionConsumerServiceURL != sp.ACSURL {
		return uuid.Nil, bad("assertion consumer service does not match", nil)
	}
	now := s.now()
	if !domain.IssueInstantOK(ar.IssueInstant, now) {
		return uuid.Nil, bad("IssueInstant is out of the window", nil)
	}
	if len(req.RelayState) > maxRelayState {
		return uuid.Nil, bad("RelayState is too long", nil)
	}
	nameID := ""
	if ar.Subject != nil && ar.Subject.NameID != nil {
		nameID = ar.Subject.NameID.Value
	}
	var id uuid.UUID
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		fresh, err := s.Store.MarkSeen(ctx, sp.ID, ar.ID, now)
		if err != nil {
			return err
		}
		if !fresh {
			return bad("the request ID was already used", nil)
		}
		p := Pending{
			ID: uuid.New(), SPID: sp.ID, RequestID: ar.ID, RelayState: req.RelayState, ACSURL: sp.ACSURL,
			NameID: nameID, CreatedAt: now, ExpiresAt: now.Add(domain.PendingTTL),
		}
		if err := s.Store.InsertPending(ctx, p); err != nil {
			return err
		}
		id = p.ID
		return nil
	})
	return id, err
}

// hasDoctype は DTD の宣言を含むか（08-FR-11。実体の展開を許さない）。大文字・小文字は問わない。
func hasDoctype(b []byte) bool {
	return strings.Contains(strings.ToUpper(string(b)), "<!DOCTYPE")
}

// bad は要求の誤りを作る（ErrBadRequest に包む）。
func bad(msg string, err error) error {
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrBadRequest, msg, err)
	}
	return fmt.Errorf("%w: %s", ErrBadRequest, msg)
}

// record は操作履歴を書く（成功の記録）。
func (s *Service) record(ctx context.Context, c port.Caller, action, result, reason, kind, id string, changes map[string]any) error {
	return s.Audit.Record(ctx, auditport.Event{
		ActorPersonID: c.PersonID, ActorSessionID: c.SessionID, Action: action, ResourceKind: kind,
		ResourceID: id, Result: result, Reason: reason, RequestID: c.RequestID, Changes: changes,
	})
}

// Cleanup は期限の切れた記録を消す（10分より前の AuthnRequest の ID など）。
func (s *Service) Cleanup(ctx context.Context) error {
	return s.Store.Cleanup(ctx, s.now())
}
