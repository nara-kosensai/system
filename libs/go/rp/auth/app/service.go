// Package app は KOS の RP としての流れ（ログイン・再認証・ログアウト・Back-Channel Logout・アカウントのイベント）。
package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/auth/domain"
	port "github.com/fumikun/hr/libs/go/rp/principal"
)

// 人の状態（port の値。identity の domain.Status と同じ文字列）
const (
	statusActive    = "active"
	statusSuspended = "suspended"
	statusDormant   = "dormant"
	statusWithdrawn = "withdrawn"
	acrAAL2         = "aal2"
)

// hashKey は pre-login の Cookie の値から pre_session の鍵を作る（SHA-256）。
func hashKey(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// 公開の URL（KOS の中の路径）
const (
	CallbackPath = "/api/v1/auth/callback"
	LoginPage    = "/login"
	// preLoginTTL はログインを始めてから戻るまでの期限（10分）
	preLoginTTL = 10 * time.Minute
	preKey      = "rp"
)

// ErrReplay は、受けたトークンの jti が既に使われていたとき（再送の重複・リプレイ）。
var ErrReplay = errors.New("auth: token already used")

// Sessions は KOS の identity（セッションと人）。*identity の app.Service が満たす（port の型だけを使う）。
type Sessions interface {
	StartOIDCSession(ctx context.Context, personID uuid.UUID, l port.RPLogin, authTime time.Time, m port.Meta) (string, *port.Principal, error)
	ReauthOIDCSession(ctx context.Context, sessionID, personID uuid.UUID, l port.RPLogin, authTime time.Time, m port.Meta) error
	RevokeOIDCSID(ctx context.Context, sid string, m port.Meta) (int, error)
	EndAllSessions(ctx context.Context, personID uuid.UUID, m port.Meta) (int, error)
	ApplyAccountStatus(ctx context.Context, personID uuid.UUID, status string, reason string, m port.Meta) error
	ApplyAccountProfile(ctx context.Context, personID uuid.UUID, email, displayName string, federations []string, m port.Meta) error
	PersonState(ctx context.Context, personID uuid.UUID) (string, bool, error)
	SessionHint(ctx context.Context, sessionID uuid.UUID) (string, error)
	Logout(ctx context.Context, pr *port.Principal, m port.Meta) error
}

// Pre はログインの途中の状態（pre_session。10分）。
type Pre interface {
	PutPre(ctx context.Context, h []byte, data map[string]json.RawMessage, exp time.Time) error
	GetPre(ctx context.Context, h []byte, now time.Time) (map[string]json.RawMessage, error)
}

// Replay は受けたトークンの jti を記録する（期限まで。新しければ true）。
type Replay interface {
	RecordJTI(ctx context.Context, jti, kind string, expires time.Time) (bool, error)
}

// Service は RP のユースケース。
type Service struct {
	OP       *OP
	Sessions Sessions
	Pre      Pre
	Replay   Replay
	Runner   tx.Runner
	Clock    clock.Clock
	Log      *slog.Logger
	// SiteURL は KOS の公開の URL（AUTH_URL）。redirect_uri と post_logout_redirect_uri の元
	SiteURL string
	// Issuer と ClientID は検証の相手（iss と aud）
	Issuer   string
	ClientID string
	// Joiner は、登録チケットでログインした人を、招待のリンクで KOS の人にする（nil なら登録は受けない）
	Joiner Joiner
	// Registrar は、招待なしで初めてログインした学校の人を登録する（Entra のときだけ使う。nil なら登録せず not-invited。POS は nil）
	Registrar Registrar
	// Scope はログインで求めるスコープ（空なら KOS の既定: openid と kosensai:federations）。POS は openid profile email
	Scope string
	// LoginPage は失敗したときの戻り先（空なら KOS の /login）。POS は、失敗の理由を出すページ
	LoginPage string
	// HomePage はログアウトのあとの戻り先（id_token_hint がないとき。空なら LoginPageURL）
	HomePage string
	// Entra は Microsoft Entra ID に直接つなぐ（AUTH_PROVIDER=entra。nil なら Kosensai ID の経路）。
	// Entra のとき、PAR・FedCM・Back-Channel Logout・アカウントのイベントは使わない（entra_service.go）
	Entra *Entra
	// Logins は、Entra のアカウント（tid・oid）と人の対応（Entra のとき使う）
	Logins Logins
	// Photos は、Microsoft アカウントの写真を保存する（Entra のとき。nil なら写真の機能は使わない。POS は nil）
	Photos Photos
}

// Photos は、人の写真を保存する（KOS の identity が実装する。画像は JPEG に直して保存する）。
type Photos interface {
	SavePhoto(ctx context.Context, person uuid.UUID, image []byte) error
	// PhotoAuto は、ログインのときに写真を自動で取り込んでよいか（auto。自分で写真を消した人は false）と、
	// 自動の取り込みの同意をもう求めたか（asked）を返す
	PhotoAuto(ctx context.Context, person uuid.UUID) (auto, asked bool, err error)
	// MarkPhotoAsked は、自動の取り込みの同意を求めたことを覚える（同意の画面を、ログインのたびに出さないため）
	MarkPhotoAsked(ctx context.Context, person uuid.UUID) error
}

// Logins は port.Logins（KOS と POS が同じ表を使う）。
type Logins = port.Logins

// LoginPageURL は失敗のときの戻り先。
func (s *Service) LoginPageURL() string {
	if s.LoginPage != "" {
		return s.LoginPage
	}
	return LoginPage
}

func (s *Service) loginScope() string {
	if s.Entra != nil {
		return entraScope
	}
	if s.Scope != "" {
		return s.Scope
	}
	return "openid " + domain.ScopeFederations
}

// Joiner は、登録チケットでログインした人を、招待（リンク）の属性で KOS の人にする（invite が実装する）。
// 新しく作ったら true。既にいる人なら false（属性は変えない）。使えない招待は ErrSignupUnusable。
type Joiner interface {
	Join(ctx context.Context, inviteID string, person uuid.UUID, email, displayName string, m port.Meta) (bool, error)
}

// Registrar は、検査を通った学校のアカウントの人を、所属なしで登録する（KOS の invite が実装する）。
type Registrar interface {
	Register(ctx context.Context, person uuid.UUID, email, displayName string, m port.Meta) error
}

// JoinRuleError は、招待コードの所属が登録の決まり（団体は種類ごとに一つ、など）に合わないこと。
type JoinRuleError struct{ Rule string }

func (e *JoinRuleError) Error() string {
	return "auth: the invite does not meet the registration rule " + e.Rule
}

// InvitePage は、ログインした人が招待コードを入力する KOS の画面。
const InvitePage = "/join/code"

// ErrSignupUnusable は、登録チケットの招待が使えないとき（期限切れ・取り消し・上限・無い・メールが別の人のもの）。
var ErrSignupUnusable = errors.New("auth: signup invite is not usable")

// SignupDone は登録のあとに戻る先（KOS の画面。status は created か existing）。
const SignupDone = "/join/done"

// signupScope は登録のログインで求めるスコープ（名前とメールを、KOS の人の作成に使う）。
// 登録の提供元（Kosensai ID の登録）は、要求したクライアントが許されているスコープだけ返す。
const signupScope = "openid profile email " + domain.ScopeFederations

// preState はログインの途中の状態（Cookie の値を鍵にして pre_session に置く）。
type preState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Next     string `json:"next"`
	// Reauth は再認証のときの KOS のセッション（そのセッションの人の再認証）。空なら新しいログイン
	Reauth string `json:"reauth,omitempty"`
	AAL2   bool   `json:"aal2,omitempty"`
	// Signup は登録チケットの招待の id（登録のログインのとき）。空なら、ふつうのログイン
	Signup string `json:"signup,omitempty"`
	// FedCM は FedCM のログイン（認可コードは CompleteFedCM で受ける。リダイレクトの戻りでは使わない）
	FedCM bool `json:"fedcm,omitempty"`
	// StartedAt は、ログインを始めた時刻（unix 秒）。Entra の再認証で、auth_time がこれより前なら認めない
	StartedAt int64 `json:"started_at,omitempty"`
	// Photo は写真の要求のときの、いま使っている人の UUID（空なら、ふつうのログインなど）。セッションは作らない
	Photo string `json:"photo,omitempty"`
	// PhotoAuto は、ログインに続けて自動で始めた写真の要求（結果の photo= を next に付けない）
	PhotoAuto bool `json:"photo_auto,omitempty"`
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now()
	}
	return time.Now()
}

// RedirectURI は認可コードを受ける URL（KOS の公開の URL + CallbackPath）。
func (s *Service) RedirectURI() string { return strings.TrimRight(s.SiteURL, "/") + CallbackPath }

// newPre は、ログインの途中の状態（state・nonce・PKCE）と、PAR の要求の基になるパラメータを作る。
func newPre(next, scope string) (preState, url.Values, error) {
	state, err := randomToken(32)
	if err != nil {
		return preState{}, nil, err
	}
	nonce, err := randomToken(32)
	if err != nil {
		return preState{}, nil, err
	}
	verifier, err := randomToken(48)
	if err != nil {
		return preState{}, nil, err
	}
	st := preState{State: state, Nonce: nonce, Verifier: verifier, Next: SafeNext(next)}
	params := url.Values{
		"response_type": {"code"}, "redirect_uri": {""}, "scope": {scope},
		"state": {state}, "nonce": {nonce}, "code_challenge": {s256(verifier)}, "code_challenge_method": {"S256"},
	}
	return st, params, nil
}

// Begin はログイン（再認証なら reauth の対象のセッションを渡す）を始める。戻り値は Kosensai ID の画面の URL と、
// Cookie に入れる pre-login の値。
func (s *Service) Begin(ctx context.Context, next string, reauth *uuid.UUID, aal2 bool) (authURL, preTok string, err error) {
	st, params, err := newPre(next, s.loginScope())
	if err != nil {
		return "", "", err
	}
	st.AAL2 = aal2
	if reauth != nil {
		// 再認証は必ず認証をやり直す（max_age=0）。操作が2要素を求めるなら acr も
		st.Reauth = reauth.String()
		params.Set("max_age", "0")
		if aal2 {
			params.Set("acr_values", acrAAL2)
		}
	}
	return s.push(ctx, st, params)
}

// BeginSignup は、登録チケットつきのログインを始める（KOS の招待の受け取り）。
// チケット（登録の招待の id を持つ JWT）は PAR の要求に入れる（Kosensai ID が検査する。KOS との契約 4）。
// 戻ったら、KOS は招待の id で人を作り、ログインさせる（SignupDone へ）。
func (s *Service) BeginSignup(ctx context.Context, inviteID, ticket string) (authURL, preTok string, err error) {
	scope := signupScope
	if s.Entra != nil {
		// Entra には登録チケットを渡さない（招待の id は pre-login の状態にだけ置く。entra_service.go）
		scope = entraScope
	}
	st, params, err := newPre(SignupDone, scope)
	if err != nil {
		return "", "", err
	}
	st.Signup = inviteID
	if s.Entra == nil {
		params.Set(signupTicketParam, ticket)
	}
	return s.push(ctx, st, params)
}

// signupTicketParam は PAR の要求で登録チケットを渡すパラメータ（Kosensai ID の名前と同じ）。
const signupTicketParam = "signup_ticket"

// push は要求を PAR に送り、Kosensai ID の画面の URL と、pre-login の Cookie の値を返す（状態は保存する）。
func (s *Service) push(ctx context.Context, st preState, params url.Values) (authURL, preTok string, err error) {
	params.Set("redirect_uri", s.RedirectURI())
	st.StartedAt = s.now().Unix()
	if s.Entra != nil {
		// Entra は PAR を使わず、認可の URL を直接作る（state・nonce・PKCE は params と pre-login の状態）
		authURL = s.Entra.AuthorizeURL(params)
	} else {
		var requestURI string
		requestURI, err = s.OP.PushAuthRequest(ctx, params, s.now())
		if err != nil {
			return "", "", err
		}
		authURL, err = s.OP.AuthorizeURL(requestURI)
		if err != nil {
			return "", "", err
		}
	}
	preTok, err = randomToken(32)
	if err != nil {
		return "", "", err
	}
	if err := s.putState(ctx, preTok, st); err != nil {
		return "", "", err
	}
	return authURL, preTok, nil
}

func (s *Service) putState(ctx context.Context, preTok string, st preState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	now := s.now()
	return s.Pre.PutPre(ctx, hashKey(preTok), map[string]json.RawMessage{preKey: b}, now.Add(preLoginTTL))
}

// takeState は pre-login の状態を読んで、1回限りにするため消す（無ければ false）。
func (s *Service) takeState(ctx context.Context, preTok string) (preState, bool, error) {
	if preTok == "" {
		return preState{}, false, nil
	}
	h := hashKey(preTok)
	now := s.now()
	data, err := s.Pre.GetPre(ctx, h, now)
	if err != nil {
		return preState{}, false, nil // 期限切れ・無い
	}
	raw, ok := data[preKey]
	if !ok {
		return preState{}, false, nil
	}
	delete(data, preKey)
	if err := s.Pre.PutPre(ctx, h, data, now.Add(preLoginTTL)); err != nil {
		return preState{}, false, err
	}
	var st preState
	if err := json.Unmarshal(raw, &st); err != nil {
		return preState{}, false, nil
	}
	return st, true, nil
}

// CallbackResult は認可コードの戻りの結果。Failure が空なら成功（SessionToken か Reauthed）。
type CallbackResult struct {
	SessionToken string
	Next         string
	Reauthed     bool
	// PhotoURL は、ログインに続けて写真を取り込むときの Entra の認可の URL（空なら Next へ進む）。PhotoPre は、その pre-login の値
	PhotoURL string
	PhotoPre string
	Failure  string // not-invited・inactive・sign-in・expired・state・reauth
}

// FedCMRequest は FedCM の要求の中身（ブラウザが navigator.credentials.get に渡す値）。
type FedCMRequest struct {
	ConfigURL string            `json:"config_url"`
	ClientID  string            `json:"client_id"`
	Nonce     string            `json:"nonce"`
	Params    map[string]string `json:"params"`
}

// FedCMConfigURL は Kosensai ID の FedCM の設定ファイルの URL（発行者の origin の下。07-FR-02）。
func (s *Service) FedCMConfigURL() string {
	return strings.TrimRight(s.Issuer, "/") + "/fedcm/config.json"
}

// BeginFedCM は FedCM のログインを始める（ふつうのログインだけ。招待・再認証は FedCM では扱わない）。
// 要求は PAR で Kosensai ID に送る（KOS の鍵で認証する。06-FR-03）。FedCM の params には request_uri だけを入れる。
// PKCE の verifier と nonce は pre-login の状態に置き、CompleteFedCM で使う（戻り値の Cookie の値）。
func (s *Service) BeginFedCM(ctx context.Context, next string) (FedCMRequest, string, error) {
	if s.Entra != nil {
		return FedCMRequest{}, "", ErrNotForEntra
	}
	st, params, err := newPre(next, s.loginScope())
	if err != nil {
		return FedCMRequest{}, "", err
	}
	st.FedCM = true
	params.Set("redirect_uri", s.RedirectURI())
	requestURI, err := s.OP.PushAuthRequest(ctx, params, s.now())
	if err != nil {
		return FedCMRequest{}, "", err
	}
	preTok, err := randomToken(32)
	if err != nil {
		return FedCMRequest{}, "", err
	}
	if err := s.putState(ctx, preTok, st); err != nil {
		return FedCMRequest{}, "", err
	}
	return FedCMRequest{ConfigURL: s.FedCMConfigURL(), ClientID: s.ClientID, Nonce: st.Nonce,
		Params: map[string]string{"request_uri": requestURI}}, preTok, nil
}

// CompleteFedCM は FedCM で得た認可コードを、Callback と同じ検証（トークン交換・ID トークン・nonce・セッション）で処理する。
// pre-login の状態は FedCM のものだけ受ける（リダイレクトの途中の状態は使わない）。
func (s *Service) CompleteFedCM(ctx context.Context, preTok, code string, m port.Meta) (CallbackResult, error) {
	if s.Entra != nil {
		return CallbackResult{}, ErrNotForEntra
	}
	st, ok, err := s.takeState(ctx, preTok)
	if err != nil {
		return CallbackResult{}, err
	}
	if !ok || !st.FedCM || code == "" {
		return CallbackResult{Failure: "expired"}, nil
	}
	return s.finish(ctx, st, code, m)
}

// Callback は認可コードを ID トークンに替えて検証し、KOS のセッションを作る（または再認証で更新する）。
func (s *Service) Callback(ctx context.Context, preTok, state, code string, m port.Meta) (CallbackResult, error) {
	st, ok, err := s.takeState(ctx, preTok)
	if err != nil {
		return CallbackResult{}, err
	}
	if !ok {
		return CallbackResult{Failure: "expired"}, nil
	}
	if st.FedCM || subtle.ConstantTimeCompare([]byte(st.State), []byte(state)) != 1 {
		return CallbackResult{Failure: "state"}, nil
	}
	return s.finish(ctx, st, code, m)
}

// finish は認可コードを交換し、ID トークンを検証して、KOS のセッションを作る（Callback と CompleteFedCM の共通の経路）。
func (s *Service) finish(ctx context.Context, st preState, code string, m port.Meta) (CallbackResult, error) {
	if s.Entra != nil {
		return s.finishEntra(ctx, st, code, m)
	}
	now := s.now()
	raw, err := s.OP.Exchange(ctx, code, st.Verifier, s.RedirectURI(), now)
	if err != nil {
		s.log(ctx, "auth: token exchange", err)
		return CallbackResult{Failure: "sign-in"}, nil
	}
	c, err := s.verifyIDToken(ctx, raw)
	if err != nil {
		s.log(ctx, "auth: id token", err)
		return CallbackResult{Failure: "sign-in"}, nil
	}
	var idc struct {
		Sub         string   `json:"sub"`
		Nonce       string   `json:"nonce"`
		SID         string   `json:"sid"`
		ACR         string   `json:"acr"`
		AMR         []string `json:"amr"`
		AuthTime    int64    `json:"auth_time"`
		Federations []string `json:"kosensai:federations"`
		// Signup は登録チケットでログインしたときの招待の id（KOS との契約 5）。Email と Name は、人の作成に使う
		Signup string `json:"kosensai_signup"`
		Email  string `json:"email"`
		Name   string `json:"name"`
	}
	if err := c.Claims(&idc); err != nil {
		return CallbackResult{Failure: "sign-in"}, nil
	}
	person, err := uuid.Parse(idc.Sub)
	if err != nil || idc.Nonce == "" || subtle.ConstantTimeCompare([]byte(idc.Nonce), []byte(st.Nonce)) != 1 || idc.SID == "" || idc.AuthTime == 0 {
		return CallbackResult{Failure: "sign-in"}, nil
	}
	login := port.RPLogin{SID: idc.SID, ACR: idc.ACR, AMR: idc.AMR, IDToken: raw, Federations: idc.Federations}
	authTime := time.Unix(idc.AuthTime, 0)
	if st.Reauth != "" {
		sid, err := uuid.Parse(st.Reauth)
		if err != nil {
			return CallbackResult{Failure: "reauth"}, nil
		}
		if err := s.Sessions.ReauthOIDCSession(ctx, sid, person, login, authTime, m); err != nil {
			if errors.Is(err, port.ErrNotFound) {
				return CallbackResult{Failure: "reauth"}, nil
			}
			return CallbackResult{}, err
		}
		return CallbackResult{Next: SafeNext(st.Next), Reauthed: true}, nil
	}
	if st.Signup != "" {
		return s.signupSignIn(ctx, st, person, login, authTime, idc.Signup, idc.Email, idc.Name, m)
	}
	personStatus, present, err := s.Sessions.PersonState(ctx, person)
	if err != nil {
		return CallbackResult{}, err
	}
	if !present {
		// Kosensai ID に登録があっても、KOS の招待を受けていない人は入れない
		return CallbackResult{Failure: "not-invited"}, nil
	}
	if personStatus != statusActive {
		return CallbackResult{Failure: "inactive"}, nil
	}
	tok, _, err := s.Sessions.StartOIDCSession(ctx, person, login, authTime, m)
	if err != nil {
		if errors.Is(err, port.ErrLoginFailed) {
			return CallbackResult{Failure: "inactive"}, nil
		}
		return CallbackResult{}, err
	}
	return CallbackResult{SessionToken: tok, Next: SafeNext(st.Next)}, nil
}

// signupSignIn は、登録チケットでログインが済んだ人を、招待（リンク）の属性で KOS の人にしてから、ログインさせる。
// ID トークンの招待（claim）が、このログインの招待と違えば、登録は受けない。既にいる人は、属性を変えず、そのままログインする。
// 戻り先は SignupDone（status = created か existing）。
func (s *Service) signupSignIn(ctx context.Context, st preState, person uuid.UUID, login port.RPLogin, authTime time.Time,
	claim, email, name string, m port.Meta) (CallbackResult, error) {
	if s.Joiner == nil || claim != st.Signup {
		return CallbackResult{Failure: "join-invalid"}, nil
	}
	personStatus, present, err := s.Sessions.PersonState(ctx, person)
	if err != nil {
		return CallbackResult{}, err
	}
	status := "existing"
	if !present {
		created, err := s.Joiner.Join(ctx, st.Signup, person, email, name, m)
		switch {
		case errors.Is(err, ErrSignupUnusable):
			return CallbackResult{Failure: "join-invalid"}, nil
		case err != nil:
			return CallbackResult{}, err
		}
		if created {
			status = "created"
		}
		personStatus = statusActive
	}
	if personStatus != statusActive {
		return CallbackResult{Failure: "inactive"}, nil
	}
	tok, _, err := s.Sessions.StartOIDCSession(ctx, person, login, authTime, m)
	if err != nil {
		if errors.Is(err, port.ErrLoginFailed) {
			return CallbackResult{Failure: "inactive"}, nil
		}
		return CallbackResult{}, err
	}
	return CallbackResult{SessionToken: tok, Next: SignupDone + "?status=" + status}, nil
}

// verifyIDToken は ID トークンの署名と iss・aud・exp・alg を見る（go-oidc。ES256 だけ）。
func (s *Service) verifyIDToken(ctx context.Context, raw string) (interface {
	Claims(any) error
}, error) {
	v, err := s.OP.Verifier(ctx)
	if err != nil {
		return nil, err
	}
	return v.Verify(ctx, raw)
}

// Logout は KOS のセッションを終え、Kosensai ID のログアウトの URL を返す（id_token_hint があれば）。
func (s *Service) Logout(ctx context.Context, pr *port.Principal, m port.Meta) (string, error) {
	if s.Entra != nil {
		// Entra のログアウトは id_token_hint を送らない（ID トークンは保存しない）。戻り先は登録された SiteURL のトップ
		if err := s.Sessions.Logout(ctx, pr, m); err != nil {
			return "", err
		}
		return s.Entra.LogoutURL(strings.TrimRight(s.SiteURL, "/") + "/"), nil
	}
	hint, err := s.Sessions.SessionHint(ctx, pr.SessionID)
	if err != nil {
		return "", err
	}
	if err := s.Sessions.Logout(ctx, pr, m); err != nil {
		return "", err
	}
	home := strings.TrimRight(s.SiteURL, "/") + "/"
	if hint == "" {
		if s.HomePage != "" {
			return s.HomePage, nil
		}
		return s.LoginPageURL(), nil
	}
	return s.OP.EndSessionURL(hint, home)
}

// BackchannelLogout は Kosensai ID からのログアウトトークンを受ける（OpenID Back-Channel Logout）。
// 署名・iss・aud・期限・typ・events・sid か sub を見てから、jti を記録して、その sid（なければ sub）のセッションを終える。
func (s *Service) BackchannelLogout(ctx context.Context, raw string, m port.Meta) error {
	if s.Entra != nil {
		return ErrNotForEntra
	}
	if typ, err := headerTyp(raw); err != nil || typ != domain.TypLogout {
		return domain.ErrInvalidToken
	}
	c, err := s.verifyClaims(ctx, raw)
	if err != nil {
		return err
	}
	if err := domain.CheckLogout(c, s.Issuer, s.ClientID, s.now()); err != nil {
		return err
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		fresh, err := s.Replay.RecordJTI(ctx, c.JTI, "logout", time.Unix(c.Expiry, 0))
		if err != nil {
			return err
		}
		if !fresh {
			return ErrReplay
		}
		if c.SID != "" {
			_, err := s.Sessions.RevokeOIDCSID(ctx, c.SID, m)
			return err
		}
		person, err := uuid.Parse(c.Subject)
		if err != nil {
			return domain.ErrInvalidToken
		}
		_, err = s.Sessions.EndAllSessions(ctx, person, m)
		return err
	})
}

// AccountEvent は Kosensai ID からのアカウントのイベントを受けて、KOS の写しに反映する（jti で重複を捨てる）。
// 戻り値はイベントの名前（重複なら applied が false）。人が KOS になければ何もしない。
func (s *Service) AccountEvent(ctx context.Context, raw string, m port.Meta) (name string, applied bool, err error) {
	if s.Entra != nil {
		return "", false, ErrNotForEntra
	}
	if typ, err := headerTyp(raw); err != nil || typ != domain.TypEvent {
		return "", false, domain.ErrInvalidToken
	}
	c, err := s.verifyClaims(ctx, raw)
	if err != nil {
		return "", false, err
	}
	name, err = domain.CheckEvent(c, s.Issuer, s.ClientID, s.now())
	if err != nil {
		return "", false, err
	}
	person, err := uuid.Parse(c.Subject)
	if err != nil {
		return "", false, domain.ErrInvalidToken
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		fresh, err := s.Replay.RecordJTI(ctx, c.JTI, "event", time.Unix(c.Expiry, 0))
		if err != nil {
			return err
		}
		if !fresh {
			applied = false
			return nil
		}
		applied = true
		_, present, err := s.Sessions.PersonState(ctx, person)
		if err != nil {
			return err
		}
		if !present {
			s.log(ctx, "auth: account event for a person not in KOS", errors.New(name))
			return nil
		}
		return s.apply(ctx, person, name, c, m)
	})
	return name, applied, err
}

// apply はイベントを KOS の写しに反映する（停止・休眠・退会は全セッションを終える）。
func (s *Service) apply(ctx context.Context, person uuid.UUID, name string, c domain.Claims, m port.Meta) error {
	switch name {
	case "account.suspended":
		return s.Sessions.ApplyAccountStatus(ctx, person, statusSuspended, name, m)
	case "account.activated":
		return s.Sessions.ApplyAccountStatus(ctx, person, statusActive, name, m)
	case "account.dormant":
		return s.Sessions.ApplyAccountStatus(ctx, person, statusDormant, name, m)
	case "account.withdrawn":
		return s.Sessions.ApplyAccountStatus(ctx, person, statusWithdrawn, name, m)
	case "account.updated":
		if c.Account == nil || c.Account.Email == "" || c.Account.DisplayName == "" {
			return domain.ErrInvalidToken
		}
		return s.Sessions.ApplyAccountProfile(ctx, person, c.Account.Email, c.Account.DisplayName, c.Account.Federations, m)
	}
	return fmt.Errorf("auth: unknown event %s", name)
}

// verifyClaims は署名を確かめて、クレームを読む（iss・aud・exp の検査は呼び出し側の domain で行う）。
func (s *Service) verifyClaims(ctx context.Context, raw string) (domain.Claims, error) {
	v, err := s.OP.Verifier(ctx)
	if err != nil {
		return domain.Claims{}, err
	}
	// go-oidc は aud に ClientID を要求する（ログアウトトークン・イベントの aud）。iss も発行者と一致すること
	tok, err := v.Verify(ctx, raw)
	if err != nil {
		return domain.Claims{}, domain.ErrInvalidToken
	}
	var c domain.Claims
	if err := tok.Claims(&c); err != nil {
		return domain.Claims{}, domain.ErrInvalidToken
	}
	return c, nil
}

// headerTyp は JWS の typ（ES256 だけ受ける）。
func headerTyp(raw string) (string, error) {
	jws, err := jose.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(jws.Signatures) != 1 {
		return "", domain.ErrInvalidToken
	}
	typ, _ := jws.Signatures[0].Header.ExtraHeaders[jose.HeaderKey("typ")].(string)
	return typ, nil
}

func (s *Service) log(ctx context.Context, msg string, err error) {
	if s.Log != nil {
		s.Log.ErrorContext(ctx, msg, "err", err)
	}
}

// SafeNext は戻り先を、KOS の中のパス（先頭が / で、// や \ を含まない）に限る。違えば "/"。
func SafeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Host != "" || u.Scheme != "" || u.User != nil {
		return "/"
	}
	return next
}
