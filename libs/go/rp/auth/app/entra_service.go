package app

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	port "github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
)

// ErrNotForEntra は、Kosensai ID の経路（PAR・FedCM・Back-Channel Logout・アカウントのイベント）を、
// Microsoft Entra ID に直接つなぐとき呼んだこと。HTTP の入口は、この経路を登録しないので 404 になる。
var ErrNotForEntra = errors.New("auth: this flow is not used with Microsoft Entra ID")

// reauthSkew は、再認証の auth_time と、ログインを始めた時刻のずれの許容（秒。時計のずれ）
const reauthSkew = 60

// acrAAL1 は保証レベル aal1（パスワード・メールのコードなどの一要素）
const acrAAL1 = "aal1"

// entraLogin は、検査を通った Entra のログインを、KOS（POS）の RP のログインの値にする。
// amr の先頭に "entra" を足す。ACR は amr に mfa があれば aal2。sid が空なら、新しい値を作る
// （sid が空だと、ストアが OIDC のセッションとして扱わないため）。ID トークンは保存しない。
func entraLogin(c EntraClaims) port.RPLogin {
	sid := c.SID
	if sid == "" {
		sid = "entra-" + uuid.NewString()
	}
	acr := acrAAL1
	if slices.Contains(c.AMR, "mfa") {
		acr = acrAAL2
	}
	return port.RPLogin{
		SID: sid, ACR: acr, AMR: append([]string{session.AMREntra}, c.AMR...),
		Federations: []string{entraProvider},
	}
}

// finishEntra は、Entra の認可コードを交換し、ID トークンを検査して、セッションを作る（または再認証で更新する）。
// 写真の要求（st.Photo）は、セッションに触れずに finishPhoto で処理する。
// 通信の失敗は ErrOPUnavailable のまま返す（画面はその理由を出す）。検査の誤りは sign-in にする。
func (s *Service) finishEntra(ctx context.Context, st preState, code string, m port.Meta) (CallbackResult, error) {
	if st.Photo != "" {
		return s.finishPhoto(ctx, st, code), nil
	}
	tok, err := s.Entra.exchange(ctx, code, st.Verifier, s.RedirectURI(), entraScope)
	if err != nil {
		if errors.Is(err, ErrOPUnavailable) {
			return CallbackResult{}, err
		}
		s.log(ctx, "auth: entra token exchange", err)
		return CallbackResult{Failure: "sign-in"}, nil
	}
	c, err := s.Entra.Verify(ctx, tok.IDToken, st.Nonce, s.now())
	if err != nil {
		if errors.Is(err, ErrOPUnavailable) {
			return CallbackResult{}, err
		}
		s.log(ctx, "auth: entra id token", err)
		return CallbackResult{Failure: "sign-in"}, nil
	}
	if st.Reauth != "" {
		return s.reauthEntra(ctx, st, c, m)
	}
	res, err := s.loginEntra(ctx, st, c, m)
	if err == nil && res.SessionToken != "" {
		// 写真を自動で取り込む（失敗してもログインは済んでいる）
		s.autoPhoto(ctx, c, tok, &res)
	}
	return res, err
}

// loginEntra は、ふつうのログイン（Entra の ID トークンを検査した後）を写す。人の引き当て・登録・セッションを行う。
func (s *Service) loginEntra(ctx context.Context, st preState, c EntraClaims, m port.Meta) (CallbackResult, error) {
	// ふつうのログインで auth_time がなければ、再認証済みと見なさないため、最も古い時刻にする（now にしてはいけない）
	authTime := time.Unix(0, 0)
	if c.AuthTime > 0 {
		authTime = time.Unix(c.AuthTime, 0)
	}
	login := entraLogin(c)
	person, found, failure, err := s.resolveEntra(ctx, c, m)
	if err != nil {
		return CallbackResult{}, err
	}
	if failure != "" {
		return CallbackResult{Failure: failure}, nil
	}
	created := false
	if !found {
		// 学校のアカウント（許可したテナントとドメイン）なら、招待がなくても登録する。登録の受け口がない口（POS）は入れない
		if s.Registrar == nil {
			return CallbackResult{Failure: "not-invited"}, nil
		}
		person, failure, err = s.registerEntra(ctx, c, m)
		if err != nil || failure != "" {
			return CallbackResult{Failure: failure}, err
		}
		created = true
	}
	res, err := s.startEntra(ctx, st, person, login, authTime, m)
	if err != nil || res.Failure != "" {
		return res, err
	}
	switch {
	case st.Signup != "":
		res.Next, err = s.applyInvite(ctx, st.Signup, person, c, created, m)
		if err != nil {
			return CallbackResult{}, err
		}
	case created:
		res.Next = InvitePage + "?welcome=1"
	}
	return res, nil
}

// reauthEntra は再認証（max_age=0 の往復）を写す。auth_time が無い、またはログインを始めた時刻より前なら失敗にする。
// 別の人の再認証は、ReauthOIDCSession が拒否する（今の Kosensai ID の経路と同じ）。
func (s *Service) reauthEntra(ctx context.Context, st preState, c EntraClaims, m port.Meta) (CallbackResult, error) {
	if c.AuthTime == 0 {
		s.log(ctx, "auth: entra reauth has no auth_time (add the optional claim auth_time to the app registration in Microsoft Entra ID)", errors.New("auth_time is missing"))
		return CallbackResult{Failure: "reauth"}, nil
	}
	if st.StartedAt == 0 || c.AuthTime < st.StartedAt-reauthSkew {
		return CallbackResult{Failure: "reauth"}, nil
	}
	sid, err := uuid.Parse(st.Reauth)
	if err != nil {
		return CallbackResult{Failure: "reauth"}, nil
	}
	person, found, failure, err := s.resolveEntra(ctx, c, m)
	if err != nil {
		return CallbackResult{}, err
	}
	if failure != "" {
		return CallbackResult{Failure: failure}, nil
	}
	if !found {
		return CallbackResult{Failure: "reauth"}, nil
	}
	err = s.Sessions.ReauthOIDCSession(ctx, sid, person, entraLogin(c), time.Unix(c.AuthTime, 0), m)
	if err != nil {
		if errors.Is(err, port.ErrNotFound) {
			return CallbackResult{Failure: "reauth"}, nil
		}
		return CallbackResult{}, err
	}
	return CallbackResult{Next: SafeNext(st.Next), Reauthed: true}, nil
}

// resolveEntra は Entra の人を KOS（POS）の人に引き当てる（1 と 2 の規則）。
//  1. (tid, oid) に結び付いた人
//  2. なければ、メールが一致する active の人で、まだ結び付いていない人（結び付けて、操作履歴に残す）
//
// 見つからなければ found が false（招待の流れは呼び出し側で決める）。拒否の理由は failure に入れる。
func (s *Service) resolveEntra(ctx context.Context, c EntraClaims, m port.Meta) (person uuid.UUID, found bool, failure string, err error) {
	if s.Logins == nil {
		return uuid.Nil, false, "", errors.New("auth: entra logins are not configured")
	}
	person, ok, err := s.Logins.PersonByMicrosoft(ctx, c.Tenant, c.OID)
	if err != nil {
		return uuid.Nil, false, "", err
	}
	if ok {
		return person, true, "", nil
	}
	res, person, err := s.Logins.LinkByEmail(ctx, c.Email, c.Tenant, c.OID, m)
	if err != nil {
		if errors.Is(err, port.ErrLinkConflict) {
			return uuid.Nil, false, "sign-in", nil
		}
		return uuid.Nil, false, "", err
	}
	switch res {
	case port.LinkDone:
		return person, true, "", nil
	case port.LinkInactive:
		return uuid.Nil, false, "inactive", nil
	case port.LinkConflict:
		return uuid.Nil, false, "sign-in", nil
	}
	return uuid.Nil, false, "", nil
}

// registerEntra は、まだ人のいない Entra のアカウントの人を作って結び付ける。
// 人の作成と結び付けは一つのトランザクション（どちらかが失敗したら何も残らない）。
func (s *Service) registerEntra(ctx context.Context, c EntraClaims, m port.Meta) (person uuid.UUID, failure string, err error) {
	person = uuid.New()
	// 登録の人はまだ主体がないので、システムの仕事として始める（入れ子の登録は、この外側のトランザクションの設定で動く）
	err = s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if err := s.Registrar.Register(ctx, person, c.Email, entraName(c), m); err != nil {
			return err
		}
		return s.Logins.Link(ctx, person, c.Tenant, c.OID, m)
	})
	switch {
	case errors.Is(err, ErrSignupUnusable), errors.Is(err, port.ErrLinkConflict):
		// 同時の初回ログインなどで、同じメールか同じアカウントの人が先にできた
		return uuid.Nil, "sign-in", nil
	case err != nil:
		return uuid.Nil, "", err
	}
	return person, "", nil
}

// entraName は登録に使う表示名。Entra に表示名がない人は、メールの @ の前を仮の名前にする。
func entraName(c EntraClaims) string {
	if c.Name != "" {
		return c.Name
	}
	name, _, _ := strings.Cut(c.Email, "@")
	return name
}

// applyInvite は、招待コードから始めたログインの人に、コードの所属を付け、次に開く画面を返す。
// コードが使えなくても、ログインは済んでいるので、入力の画面で理由を出す。
func (s *Service) applyInvite(ctx context.Context, invite string, person uuid.UUID, c EntraClaims, created bool, m port.Meta) (string, error) {
	if s.Joiner == nil {
		return InvitePage + "?error=unusable", nil
	}
	_, err := s.Joiner.Join(ctx, invite, person, c.Email, entraName(c), m)
	var rule *JoinRuleError
	switch {
	case errors.As(err, &rule):
		return InvitePage + "?rule=" + url.QueryEscape(rule.Rule), nil
	case errors.Is(err, ErrSignupUnusable):
		return InvitePage + "?error=unusable", nil
	case err != nil:
		return "", err
	}
	if created {
		return SignupDone + "?status=created", nil
	}
	return SignupDone + "?status=existing", nil
}

// startEntra は、人がログインできるかを確かめて、KOS（POS）のセッションを作る。
// 戻り先は保存した next（招待や登録のあとの行き先は、呼び出し側が決める）。
func (s *Service) startEntra(ctx context.Context, st preState, person uuid.UUID, login port.RPLogin, authTime time.Time, m port.Meta) (CallbackResult, error) {
	personStatus, present, err := s.Sessions.PersonState(ctx, person)
	if err != nil {
		return CallbackResult{}, err
	}
	if !present {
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

// photoRefreshTimeout は、ふつうのログインのあとに写真を取り直す時間の上限（ログインを待たせすぎないため）
const photoRefreshTimeout = 3 * time.Second

// BeginPhoto は、写真のための同意つきのログインを始める。person はいま使っている人（写真は、この人のものだけ保存する）。
// Entra と写真の保存（Photos）がなければ ErrNotForEntra。戻り値の画面は Microsoft の同意の画面（prompt なし）。
func (s *Service) BeginPhoto(ctx context.Context, person uuid.UUID, next string) (authURL, preTok string, err error) {
	if s.Entra == nil || s.Photos == nil || s.Logins == nil {
		return "", "", ErrNotForEntra
	}
	st, params, err := newPre(next, photoScope)
	if err != nil {
		return "", "", err
	}
	st.Photo = person.String()
	return s.push(ctx, st, params)
}

// beginAutoPhoto は、ログインに続けて写真の要求を始める。いまログインしたアカウントを login_hint で渡し、
// アカウントを選ぶ画面をもう一度出さない。結果は next に付けない（利用者が始めた操作ではないため）。
func (s *Service) beginAutoPhoto(ctx context.Context, person uuid.UUID, email, next string) (authURL, preTok string, err error) {
	st, params, err := newPre(next, photoScope)
	if err != nil {
		return "", "", err
	}
	st.Photo, st.PhotoAuto = person.String(), true
	params.Set("login_hint", email)
	return s.push(ctx, st, params)
}

// photoNext は写真の要求の戻り先。利用者が始めた要求なら、結果を photo= で付ける。
func photoNext(st preState, result string) string {
	if st.PhotoAuto {
		return SafeNext(st.Next)
	}
	return WithQuery(SafeNext(st.Next), "photo", result)
}

// PhotoDenied は、Entra の戻りが error（同意の拒否など）だったときに、写真の要求かを確かめる。
// pre-login の状態が写真のもので、state が一致するときだけ、next（利用者が始めた要求なら photo=denied つき）と true を返す。
// セッションには触れない。それ以外は false（呼び出し側は、ふつうのログインの失敗として扱う）。
func (s *Service) PhotoDenied(ctx context.Context, preTok, state string) (next string, ok bool, err error) {
	if s.Entra == nil {
		return "", false, nil
	}
	st, found, err := s.takeState(ctx, preTok)
	if err != nil {
		return "", false, err
	}
	if !found || st.Photo == "" || subtle.ConstantTimeCompare([]byte(st.State), []byte(state)) != 1 {
		return "", false, nil
	}
	return photoNext(st, "denied"), true, nil
}

// finishPhoto は写真の要求の戻りを処理する。結果は next の photo= の値（ok・none・mismatch・failed）で返す（自動の取り込みでは付けない）。
// 失敗はすべて next へ戻す（ログイン画面へは戻さない）。セッションは作らず、人の作成と結び付けもしない。
// 写真は、Microsoft アカウントが今の人に結び付いているときだけ保存する（メールでは結び付けない）。
func (s *Service) finishPhoto(ctx context.Context, st preState, code string) CallbackResult {
	back := func(result string) CallbackResult {
		return CallbackResult{Next: photoNext(st, result)}
	}
	tok, err := s.Entra.exchange(ctx, code, st.Verifier, s.RedirectURI(), photoScope)
	if err != nil {
		s.log(ctx, "auth: entra photo token exchange", err)
		return back("failed")
	}
	c, err := s.Entra.Verify(ctx, tok.IDToken, st.Nonce, s.now())
	if err != nil {
		s.log(ctx, "auth: entra photo id token", err)
		return back("failed")
	}
	person, found, err := s.Logins.PersonByMicrosoft(ctx, c.Tenant, c.OID)
	if err != nil {
		s.log(ctx, "auth: entra photo person", err)
		return back("failed")
	}
	if !found || person.String() != st.Photo {
		return back("mismatch")
	}
	if tok.AccessToken == "" {
		s.log(ctx, "auth: entra photo", errors.New("no access_token"))
		return back("failed")
	}
	img, err := s.Entra.Photo(ctx, tok.AccessToken)
	if errors.Is(err, ErrNoPhoto) {
		return back("none")
	}
	if err != nil {
		s.log(ctx, "auth: entra photo", err)
		return back("failed")
	}
	if err := s.Photos.SavePhoto(ctx, person, img); err != nil {
		s.log(ctx, "auth: entra photo save", err)
		return back("failed")
	}
	return back("ok")
}

// autoPhoto は、ふつうのログインのあとに写真を自動で取り込む（自分で写真を消した人は除く）。
// 許可（User.Read）が付いていれば、その場で取る（3秒で打ち切る）。付いていなければ、一人につき一度だけ、
// 続けて写真の要求へ進める（res.PhotoURL）。失敗は記録だけで、ログインの結果は変えない。
// User.Read をログインの要求に足さないのは、学校が同意を止めているときに、ログインまでできなくなるため。
func (s *Service) autoPhoto(ctx context.Context, c EntraClaims, tok entraTokens, res *CallbackResult) {
	if s.Photos == nil || s.Logins == nil {
		return
	}
	person, found, err := s.Logins.PersonByMicrosoft(ctx, c.Tenant, c.OID)
	if err != nil || !found {
		if err != nil {
			s.log(ctx, "auth: entra auto photo person", err)
		}
		return
	}
	auto, asked, err := s.Photos.PhotoAuto(ctx, person)
	if err != nil {
		s.log(ctx, "auth: entra auto photo lookup", err)
		return
	}
	if !auto {
		return
	}
	if hasUserRead(tok.Scope) && tok.AccessToken != "" {
		s.refreshPhoto(ctx, person, tok.AccessToken)
		return
	}
	if asked {
		return
	}
	// 先に覚える（同意の画面で止まった人にも、次のログインでもう一度は出さない）
	if err := s.Photos.MarkPhotoAsked(ctx, person); err != nil {
		s.log(ctx, "auth: entra auto photo mark", err)
		return
	}
	authURL, pre, err := s.beginAutoPhoto(ctx, person, c.Email, res.Next)
	if err != nil {
		s.log(ctx, "auth: entra auto photo begin", err)
		return
	}
	res.PhotoURL, res.PhotoPre = authURL, pre
}

// refreshPhoto は、ログインの token で写真を取り直す。3秒で打ち切り、失敗は記録だけにする。
// Microsoft アカウントに写真がなければ、保存してある写真はそのままにする。
func (s *Service) refreshPhoto(ctx context.Context, person uuid.UUID, accessToken string) {
	pctx, cancel := context.WithTimeout(ctx, photoRefreshTimeout)
	defer cancel()
	img, err := s.Entra.Photo(pctx, accessToken)
	if errors.Is(err, ErrNoPhoto) {
		return
	}
	if err != nil {
		s.log(ctx, "auth: entra photo refresh", err)
		return
	}
	if err := s.Photos.SavePhoto(pctx, person, img); err != nil {
		s.log(ctx, "auth: entra photo refresh save", err)
	}
}

// hasUserRead は、token の応答のスコープ（空白の区切り）に User.Read が入っているかを返す（大文字小文字を区別しない）。
func hasUserRead(scope string) bool {
	for _, v := range strings.Fields(scope) {
		v = strings.ToLower(v)
		if v == "user.read" || v == "https://graph.microsoft.com/user.read" {
			return true
		}
	}
	return false
}

// WithQuery は next（KOS の中のパス）の query に key=value を足す。
func WithQuery(path, key, value string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}
