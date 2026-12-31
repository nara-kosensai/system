package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// waUser は go-webauthn の User を満たす。
type waUser struct {
	p    *domain.Person
	keys []Passkey
}

func (u *waUser) WebAuthnID() []byte          { return u.p.WebAuthnHandle }
func (u *waUser) WebAuthnName() string        { return u.p.Email }
func (u *waUser) WebAuthnDisplayName() string { return u.p.DisplayName }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(u.keys))
	for _, k := range u.keys {
		ts := make([]protocol.AuthenticatorTransport, 0, len(k.Transports))
		for _, t := range k.Transports {
			ts = append(ts, protocol.AuthenticatorTransport(t))
		}
		out = append(out, webauthn.Credential{
			ID: k.CredentialID, PublicKey: k.PublicKey, Transport: ts,
			Flags:         webauthn.CredentialFlags{UserPresent: true, UserVerified: true, BackupEligible: k.BackupEligible, BackupState: k.BackupState},
			Authenticator: webauthn.Authenticator{AAGUID: k.AAGUID[:], SignCount: k.SignCount},
		})
	}
	return out
}

const (
	preLogin    = "webauthn_login"
	preRegister = "webauthn_register"
	preStepUp   = "webauthn_step_up"
)

// BeginPasskeyLogin はログイン用のチャレンジを作る（discoverable。03-FR-12, 03-FR-13）。
func (s *Service) BeginPasskeyLogin(ctx context.Context, preTok string) (*protocol.CredentialAssertion, error) {
	opts, sd, err := s.WebAuthn.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, err
	}
	sd.Expires = s.Clock.Now().Add(5 * time.Minute)
	if err := putPre(ctx, s.Store, preTok, preLogin, sd, s.Clock.Now()); err != nil {
		return nil, err
	}
	return opts, nil
}

// FinishPasskeyLogin は応答を検証してログインする（03-FR-14）。
func (s *Service) FinishPasskeyLogin(ctx context.Context, preTok string, body []byte, m Meta) (*Login, error) {
	var sd webauthn.SessionData
	if err := takePre(ctx, s.Store, preTok, preLogin, &sd, s.Clock.Now()); err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(body)
	if err != nil {
		s.Log.InfoContext(ctx, "identity: passkey response malformed", "err", err)
		return nil, domain.ErrLoginFailed
	}
	var person *domain.Person
	var stored *Passkey
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		pk, err := s.Store.PasskeyByCredentialID(ctx, rawID)
		if err != nil {
			return nil, err
		}
		p, err := s.Store.PersonByID(ctx, pk.PersonID)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(p.WebAuthnHandle, userHandle) {
			return nil, domain.ErrLoginFailed
		}
		person, stored = p, pk
		return &waUser{p: p, keys: []Passkey{*pk}}, nil
	}
	_, cred, err := s.WebAuthn.ValidatePasskeyLogin(handler, sd, parsed)
	if err != nil {
		s.Log.InfoContext(ctx, "identity: passkey login rejected", "err", err)
		if person != nil {
			_ = s.audit(ctx, nil, m, "identity.login", "person", uuid.UUID(person.ID).String(), "denied", "passkey_invalid", nil)
		}
		return nil, domain.ErrLoginFailed
	}
	if err := s.checkAndUse(ctx, stored, cred, m); err != nil {
		return nil, err
	}
	return s.startSession(ctx, person, domain.FactorPasskey, m)
}

// checkAndUse は要確認の印と signCount の後退を検査し、使った記録を残す。
func (s *Service) checkAndUse(ctx context.Context, stored *Passkey, cred *webauthn.Credential, m Meta) error {
	now := s.Clock.Now()
	if stored.FlaggedAt != nil {
		return domain.ErrLoginFailed
	}
	if cred.Authenticator.CloneWarning {
		// 0 でない signCount が後退した: 鍵が複製された兆候。要確認にしてログインを拒否する
		_ = s.Runner.Run(ctx, func(ctx context.Context) error {
			if err := s.Store.FlagPasskey(ctx, stored.ID, now); err != nil {
				return err
			}
			return s.audit(ctx, nil, m, "identity.passkey.flag", "passkey", stored.ID.String(), "denied", "sign_count_regressed",
				map[string]any{"person": stored.PersonID.String()})
		})
		s.Log.WarnContext(ctx, "identity: passkey sign count regressed", "passkey", stored.ID)
		return domain.ErrLoginFailed
	}
	return s.Store.UsePasskey(ctx, stored.ID, cred.Authenticator.SignCount, cred.Flags.BackupState, now)
}

// BeginPasskeyRegistration は登録用のオプションを作る（03-FR-11）。
func (s *Service) BeginPasskeyRegistration(ctx context.Context, pr *port.Principal, preTok string) (*protocol.CredentialCreation, error) {
	p, err := s.Store.PersonByID(ctx, pr.PersonID)
	if err != nil {
		return nil, err
	}
	if len(p.WebAuthnHandle) == 0 {
		h := make([]byte, 64)
		_, _ = rand.Read(h)
		if err := s.Store.SetWebAuthnHandle(ctx, pr.PersonID, h); err != nil {
			return nil, err
		}
		p.WebAuthnHandle = h
	}
	keys, err := s.Store.Passkeys(ctx, pr.PersonID)
	if err != nil {
		return nil, err
	}
	u := &waUser{p: p, keys: keys}
	exclude := make([]protocol.CredentialDescriptor, 0, len(keys))
	for _, c := range u.WebAuthnCredentials() {
		exclude = append(exclude, c.Descriptor())
	}
	opts, sd, err := s.WebAuthn.BeginRegistration(u,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification: protocol.VerificationRequired,
		}),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
		webauthn.WithExclusions(exclude),
		webauthn.WithCredentialParameters([]protocol.CredentialParameter{
			{Type: protocol.PublicKeyCredentialType, Algorithm: -7},   // ES256
			{Type: protocol.PublicKeyCredentialType, Algorithm: -257}, // RS256
		}),
	)
	if err != nil {
		return nil, err
	}
	sd.Expires = s.Clock.Now().Add(5 * time.Minute)
	if err := putPre(ctx, s.Store, preTok, preRegister, sd, s.Clock.Now()); err != nil {
		return nil, err
	}
	return opts, nil
}

// FinishPasskeyRegistration は登録を検証して保存する。
func (s *Service) FinishPasskeyRegistration(ctx context.Context, pr *port.Principal, preTok string, body []byte, nickname string, m Meta) (*Passkey, error) {
	var sd webauthn.SessionData
	if err := takePre(ctx, s.Store, preTok, preRegister, &sd, s.Clock.Now()); err != nil {
		return nil, err
	}
	p, err := s.Store.PersonByID(ctx, pr.PersonID)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(body)
	if err != nil {
		return nil, domain.ErrLoginFailed
	}
	cred, err := s.WebAuthn.CreateCredential(&waUser{p: p}, sd, parsed)
	if err != nil {
		return nil, domain.ErrLoginFailed
	}
	ts := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		ts = append(ts, string(t))
	}
	aaguid, _ := uuid.FromBytes(cred.Authenticator.AAGUID)
	pk := &Passkey{ID: s.IDs.New(), PersonID: pr.PersonID, CredentialID: cred.ID, PublicKey: cred.PublicKey,
		SignCount: cred.Authenticator.SignCount, Transports: ts, BackupEligible: cred.Flags.BackupEligible,
		BackupState: cred.Flags.BackupState, AAGUID: aaguid, Nickname: nickname, CreatedAt: s.Clock.Now()}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertPasskey(ctx, pk); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.passkey.register", "passkey", pk.ID.String(), "success", "", map[string]any{"backup_eligible": pk.BackupEligible})
	})
	return pk, err
}

// HasPasskey は人がパスキーを持つかを返す（2本目以降の登録はステップアップが要る。SPEC-03 §6）。
func (s *Service) HasPasskey(ctx context.Context, personID uuid.UUID) (bool, error) {
	keys, err := s.Store.Passkeys(ctx, personID)
	return len(keys) > 0, err
}

// Passkeys は自分のパスキーの一覧。
func (s *Service) Passkeys(ctx context.Context, pr *port.Principal) ([]Passkey, error) {
	return s.Store.Passkeys(ctx, pr.PersonID)
}

// RenamePasskey はパスキーの名前を変える。
func (s *Service) RenamePasskey(ctx context.Context, pr *port.Principal, id uuid.UUID, name string, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.RenamePasskey(ctx, pr.PersonID, id, name); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.passkey.rename", "passkey", id.String(), "success", "", nil)
	})
}

// DeletePasskey はパスキーを消す。最後のログイン手段は消せない（03-FR-04）。
func (s *Service) DeletePasskey(ctx context.Context, pr *port.Principal, id uuid.UUID, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		n, err := s.Store.CountCredentials(ctx, pr.PersonID)
		if err != nil {
			return err
		}
		keys, err := s.Store.Passkeys(ctx, pr.PersonID)
		if err != nil {
			return err
		}
		// 要確認のパスキーはログインに使えないので、数えずに消せる
		usable := true
		for _, k := range keys {
			if k.ID == id {
				usable = k.FlaggedAt == nil
			}
		}
		if usable && n <= 1 {
			return domain.ErrLastCredential
		}
		if err := s.Store.DeletePasskey(ctx, pr.PersonID, id); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.passkey.delete", "passkey", id.String(), "success", "", nil)
	})
}

// BeginStepUp は自分のパスキーでの再認証のチャレンジを作る。
func (s *Service) BeginStepUp(ctx context.Context, pr *port.Principal, preTok string) (*protocol.CredentialAssertion, error) {
	p, err := s.Store.PersonByID(ctx, pr.PersonID)
	if err != nil {
		return nil, err
	}
	keys, err := s.Store.Passkeys(ctx, pr.PersonID)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, domain.ErrNotFound
	}
	opts, sd, err := s.WebAuthn.BeginLogin(&waUser{p: p, keys: keys}, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, err
	}
	sd.Expires = s.Clock.Now().Add(5 * time.Minute)
	if err := putPre(ctx, s.Store, preTok, preStepUp, sd, s.Clock.Now()); err != nil {
		return nil, err
	}
	return opts, nil
}

// FinishStepUp は再認証を検証し、セッションに要素を足してトークンを作り直す（03-FR-52）。新しいトークンを返す。
func (s *Service) FinishStepUp(ctx context.Context, pr *port.Principal, preTok string, body []byte, m Meta) (string, error) {
	var sd webauthn.SessionData
	if err := takePre(ctx, s.Store, preTok, preStepUp, &sd, s.Clock.Now()); err != nil {
		return "", err
	}
	p, err := s.Store.PersonByID(ctx, pr.PersonID)
	if err != nil {
		return "", err
	}
	keys, err := s.Store.Passkeys(ctx, pr.PersonID)
	if err != nil {
		return "", err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(body)
	if err != nil {
		return "", domain.ErrLoginFailed
	}
	cred, err := s.WebAuthn.ValidateLogin(&waUser{p: p, keys: keys}, sd, parsed)
	if err != nil {
		_ = s.audit(ctx, pr, m, "identity.step_up", "session", pr.SessionID.String(), "denied", "passkey_invalid", nil)
		return "", domain.ErrLoginFailed
	}
	var stored *Passkey
	for i := range keys {
		if bytes.Equal(keys[i].CredentialID, cred.ID) {
			stored = &keys[i]
		}
	}
	if stored == nil {
		return "", domain.ErrLoginFailed
	}
	if err := s.checkAndUse(ctx, stored, cred, m); err != nil {
		return "", err
	}
	return s.addFactor(ctx, pr, domain.FactorPasskey, m)
}

// addFactor はセッションに要素を足し、トークンを作り直す。
func (s *Service) addFactor(ctx context.Context, pr *port.Principal, f domain.Factor, m Meta) (string, error) {
	tok, h := NewToken()
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		sess, err := s.Store.SessionByID(ctx, pr.SessionID)
		if err != nil {
			return err
		}
		sess.AddFactor(f, s.Clock.Now())
		if err := s.Store.ReplaceSessionToken(ctx, sess, h); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.step_up", "session", pr.SessionID.String(), "success", "", map[string]any{"factor": f, "aal": sess.AAL})
	})
	if errors.Is(err, domain.ErrNotFound) {
		return "", domain.ErrLoginFailed
	}
	return tok, err
}
