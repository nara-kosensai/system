package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// DualAction は承認された二者承認の申請（identity の二者承認から呼ぶ）。
type DualAction struct {
	ID          uuid.UUID
	Action      string
	Data        []byte
	RequestedBy uuid.UUID
}

// clientData は二者承認の申請の中身（クライアントの内容。秘密は含まない）。
type clientData struct {
	ClientID               string          `json:"clientId,omitempty"`
	ID                     string          `json:"id"`
	Name                   string          `json:"name"`
	LogoURL                string          `json:"logoUrl,omitempty"`
	Kind                   string          `json:"kind"`
	FirstParty             bool            `json:"firstParty"`
	RedirectURIs           []string        `json:"redirectUris"`
	PostLogoutRedirectURIs []string        `json:"postLogoutRedirectUris,omitempty"`
	BackchannelLogoutURI   string          `json:"backchannelLogoutUri,omitempty"`
	AllowedScopes          []string        `json:"allowedScopes"`
	AuthMethod             string          `json:"authMethod,omitempty"`
	JWKS                   json.RawMessage `json:"jwks,omitempty"`
	AllowedResources       []string        `json:"allowedResources,omitempty"`
	Service                bool            `json:"service,omitempty"`
	FedCMOrigins           []string        `json:"fedcmOrigins,omitempty"`
	AccessTokenTTLSec      int64           `json:"accessTokenTtlSeconds"`
	Disabled               bool            `json:"disabled"`
}

func dataOf(in ClientInput) clientData {
	return clientData{ID: in.ID, Name: in.Name, LogoURL: in.LogoURL, Kind: in.Kind, FirstParty: in.FirstParty,
		RedirectURIs: in.RedirectURIs, PostLogoutRedirectURIs: in.PostLogoutRedirectURIs,
		BackchannelLogoutURI: in.BackchannelLogoutURI, AllowedScopes: in.AllowedScopes, FedCMOrigins: in.FedCMOrigins,
		AuthMethod: in.AuthMethod, JWKS: in.JWKS, AllowedResources: in.AllowedResources, Service: in.Service,
		AccessTokenTTLSec: int64(in.AccessTokenTTL / time.Second), Disabled: in.Disabled}
}

func (d clientData) input() ClientInput {
	return ClientInput{ID: d.ID, Name: d.Name, LogoURL: d.LogoURL, Kind: d.Kind, FirstParty: d.FirstParty,
		RedirectURIs: d.RedirectURIs, PostLogoutRedirectURIs: d.PostLogoutRedirectURIs,
		BackchannelLogoutURI: d.BackchannelLogoutURI, AllowedScopes: d.AllowedScopes, FedCMOrigins: d.FedCMOrigins,
		AuthMethod: d.AuthMethod, JWKS: d.JWKS, AllowedResources: d.AllowedResources, Service: d.Service,
		AccessTokenTTL: time.Duration(d.AccessTokenTTLSec) * time.Second, Disabled: d.Disabled}
}

// ListClients は登録の一覧（秘密は含まない）。
func (s *Service) ListClients(ctx context.Context) ([]Client, error) {
	return s.Store.Clients(ctx)
}

// GetClient は登録の1件。
func (s *Service) GetClient(ctx context.Context, id string) (Client, error) {
	return s.Store.Client(ctx, id)
}

// RequestCreateClient は登録の申請（二者承認。06-FR-50）。承認と同時に作り、機密なら秘密を一度だけ申請者に渡す。
func (s *Service) RequestCreateClient(ctx context.Context, c port.Caller, in ClientInput, note string) (port.DualRequest, error) {
	if !s.Ready() {
		return port.DualRequest{}, ErrUnavailable
	}
	if err := validateClientInput(in); err != nil {
		return port.DualRequest{}, err
	}
	if _, err := s.Store.Client(ctx, in.ID); err == nil {
		return port.DualRequest{}, ErrConflict
	} else if !IsNotFound(err) {
		return port.DualRequest{}, err
	}
	data, err := json.Marshal(dataOf(in))
	if err != nil {
		return port.DualRequest{}, err
	}
	return s.Dual.Request(ctx, c, ActionClientCreate, note, data)
}

// RequestUpdateClient は登録の変更の申請（二者承認）。種類（機密・公開）は変えられない。
func (s *Service) RequestUpdateClient(ctx context.Context, c port.Caller, id string, in ClientInput, note string) (port.DualRequest, error) {
	if !s.Ready() {
		return port.DualRequest{}, ErrUnavailable
	}
	cur, err := s.Store.Client(ctx, id)
	if err != nil {
		return port.DualRequest{}, err
	}
	in.ID = id
	if in.AuthMethod == "" {
		in.AuthMethod = cur.AuthMethod // 指定がなければ今の方式のまま
	}
	if err := validateClientInput(in); err != nil {
		return port.DualRequest{}, err
	}
	if in.Kind != cur.Kind || domain.ResolveAuthMethod(in.Kind, in.AuthMethod) != cur.AuthMethod {
		// 種類と認証方式は変えられない（秘密と JWKS の持ち方が変わるため）
		return port.DualRequest{}, domain.ErrInvalidClient
	}
	d := dataOf(in)
	d.ClientID = id
	data, err := json.Marshal(d)
	if err != nil {
		return port.DualRequest{}, err
	}
	return s.Dual.Request(ctx, c, ActionClientUpdate, note, data)
}

// RequestDeleteClient は登録の削除の申請（二者承認）。
func (s *Service) RequestDeleteClient(ctx context.Context, c port.Caller, id, note string) (port.DualRequest, error) {
	if _, err := s.Store.Client(ctx, id); err != nil {
		return port.DualRequest{}, err
	}
	data, err := json.Marshal(map[string]string{"clientId": id})
	if err != nil {
		return port.DualRequest{}, err
	}
	return s.Dual.Request(ctx, c, ActionClientDelete, note, data)
}

// RequestEmergencyRotation は署名鍵の緊急の更新の申請（二者承認。06-FR-54）。
func (s *Service) RequestEmergencyRotation(ctx context.Context, c port.Caller, note string) (port.DualRequest, error) {
	if !s.Ready() {
		return port.DualRequest{}, ErrUnavailable
	}
	return s.Dual.Request(ctx, c, ActionKeyEmergency, note, []byte("{}"))
}

// ApplyDual は承認された申請の操作を行う（承認と同じトランザクション。失敗したら承認も戻る）。
// 申請した人と承認した人が別であることは identity が確かめる。
func (s *Service) ApplyDual(ctx context.Context, c port.Caller, d DualAction) error {
	if !s.Ready() {
		return ErrUnavailable
	}
	switch d.Action {
	case ActionClientCreate:
		var r clientData
		if err := json.Unmarshal(d.Data, &r); err != nil {
			return ErrBadRequest
		}
		return s.createClient(ctx, c, r.input(), d)
	case ActionClientUpdate:
		var r clientData
		if err := json.Unmarshal(d.Data, &r); err != nil {
			return ErrBadRequest
		}
		return s.updateClient(ctx, c, r.ClientID, r.input(), d)
	case ActionClientDelete:
		var r struct {
			ClientID string `json:"clientId"`
		}
		if err := json.Unmarshal(d.Data, &r); err != nil {
			return ErrBadRequest
		}
		return s.deleteClient(ctx, c, r.ClientID, d)
	case ActionKeyEmergency:
		return s.emergencyRotate(ctx, c, d)
	}
	return ErrBadRequest
}

func (s *Service) createClient(ctx context.Context, c port.Caller, in ClientInput, d DualAction) error {
	if err := validateClientInput(in); err != nil {
		return err
	}
	now := s.now()
	cl := toClient(in, now)
	var secret, hash string
	// 共有の秘密は client_secret_basic のときだけ作る。private_key_jwt は秘密を持たない（06-FR-08・52）
	if cl.AuthMethod == domain.AuthMethodBasic {
		raw, err := randomBytes(32)
		if err != nil {
			return err
		}
		secret = b64(raw)
		h, err := hashSecret(secret)
		if err != nil {
			return err
		}
		hash = h
	}
	cl.HasSecret = secret != ""
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertClient(ctx, cl, hash); err != nil {
			return err
		}
		if secret != "" {
			sealed, err := s.Env.Seal(ctx, crypto.PurposeOIDC, []byte(secret))
			if err != nil {
				return err
			}
			if err := s.Store.InsertReveal(ctx, d.ID, d.RequestedBy, cl.ID, sealed, now); err != nil {
				return err
			}
		}
		return s.record(ctx, c, actClientCreate, "success", "", "oidc_client", cl.ID,
			map[string]any{"dual_control": d.ID.String(), "kind": in.Kind, "requested_by": d.RequestedBy.String()})
	})
}

func (s *Service) updateClient(ctx context.Context, c port.Caller, id string, in ClientInput, d DualAction) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		cur, err := s.Store.Client(ctx, id)
		if err != nil {
			return err
		}
		in.ID = id
		if in.AuthMethod == "" {
			in.AuthMethod = cur.AuthMethod
		}
		if err := validateClientInput(in); err != nil {
			return err
		}
		if in.Kind != cur.Kind || domain.ResolveAuthMethod(in.Kind, in.AuthMethod) != cur.AuthMethod {
			return domain.ErrInvalidClient
		}
		next := toClient(in, s.now())
		// 作成のときに決めた値は変えない（sector_id を変えると、仮名の sub が全部変わる。06-FR-11）
		next.CreatedAt = cur.CreatedAt
		next.HasSecret = cur.HasSecret
		next.SectorID = cur.SectorID
		next.SubjectType = cur.SubjectType
		next.AuthMethod = cur.AuthMethod
		next.RequirePAR = cur.RequirePAR
		next.Service = cur.Service // サービスの印は作るときだけ決める（変更で昇格させない）
		if err := s.Store.UpdateClient(ctx, next); err != nil {
			return err
		}
		return s.record(ctx, c, actClientUpdate, "success", "", "oidc_client", id, map[string]any{"dual_control": d.ID.String()})
	})
}

// SetFedCMOrigins は、クライアントの FedCM の許可オリジンだけを置き換える（CLI の運用。二者承認を通さない。
// 他の項目は変えない。組み込みの add と同じく、最初の登録の後の運用の修正に使う）。
func (s *Service) SetFedCMOrigins(ctx context.Context, id string, origins []string) error {
	if err := domain.CheckFedCMOrigins(origins); err != nil {
		return err
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		cur, err := s.Store.Client(ctx, id)
		if err != nil {
			return err
		}
		cur.FedCMOrigins = append([]string(nil), origins...)
		cur.UpdatedAt = s.now()
		return s.Store.UpdateClient(ctx, cur)
	})
}

func (s *Service) deleteClient(ctx context.Context, c port.Caller, id string, d DualAction) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.DeleteClient(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, c, actClientDelete, "success", "", "oidc_client", id, map[string]any{"dual_control": d.ID.String()})
	})
}

// TakeClientSecret は作成時の秘密を、申請した管理者に一度だけ渡す（06-FR-52）。二度目と、申請した人以外は ErrNotFound。
// 開けるまでを同じトランザクションで行う（開けられなければ、取り出しも取り消す）。秘密は記録に残さない。
func (s *Service) TakeClientSecret(ctx context.Context, c port.Caller, dualID uuid.UUID) (clientID, secret string, err error) {
	if !s.Ready() {
		return "", "", ErrUnavailable
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		id, sealed, err := s.Store.TakeReveal(ctx, dualID, c.PersonID, s.now())
		if err != nil {
			return err
		}
		plain, err := s.Env.Open(ctx, crypto.PurposeOIDC, sealed)
		if err != nil {
			return err
		}
		clientID, secret = id, string(plain)
		return s.record(ctx, c, actClientSecret, "success", "", "oidc_client", id, map[string]any{"dual_control": dualID.String()})
	})
	if err != nil {
		return "", "", err
	}
	return clientID, secret, nil
}

// toClient は入力から登録の1件を作る（秘密はここでは扱わない）。
func toClient(in ClientInput, now time.Time) Client {
	ttl := in.AccessTokenTTL
	if ttl == 0 {
		ttl = domain.MaxAccessTokenTTL
	}
	var dis *time.Time
	if in.Disabled {
		dis = &now
	}
	// sub の種類（06-FR-11）。既定は仮名。内部のアプリ（first_party）だけ public にできる（PublicSubject）
	subject := domain.SubjectPairwise
	if in.FirstParty {
		subject = domain.SubjectPublic
	}
	method := domain.ResolveAuthMethod(in.Kind, in.AuthMethod)
	var jwks []byte
	if method == domain.AuthMethodJWT {
		jwks = in.JWKS
	}
	return Client{ID: in.ID, Name: in.Name, LogoURL: in.LogoURL, Kind: in.Kind, FirstParty: in.FirstParty,
		RedirectURIs: in.RedirectURIs, PostLogoutRedirectURIs: in.PostLogoutRedirectURIs,
		BackchannelLogoutURI: in.BackchannelLogoutURI, AllowedScopes: in.AllowedScopes,
		SubjectType: subject, SectorID: domain.SectorFromRedirect(in.RedirectURIs),
		AuthMethod: method, JWKS: jwks, RequirePAR: in.Kind == domain.KindConfidential,
		AllowedResources: in.AllowedResources, Service: in.Service, FedCMOrigins: in.FedCMOrigins, AccessTokenTTL: ttl,
		DisabledAt: dis, CreatedAt: now, UpdatedAt: now}
}
