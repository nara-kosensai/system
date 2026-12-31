package app

import (
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
)

// SP は登録された Service Provider（saml_sp）。
type SP struct {
	ID            uuid.UUID
	Name          string
	EntityID      string
	ACSURL        string
	NameIDFormat  string
	SignResponse  bool
	SignAssertion bool
	SPCertPEM     string // 空なら、AuthnRequest の署名は受け付けない
	DisabledAt    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Enabled は SP が使えるか（無効化されていない）。
func (s SP) Enabled() bool { return s.DisabledAt == nil }

// Validate は SP の登録の内容を検査する。
func (s SP) Validate() error {
	return domain.CheckSP(s.Name, s.EntityID, s.ACSURL, s.NameIDFormat, s.SPCertPEM)
}

// SigningKey は IdP の署名鍵（saml_signing_key）。秘密鍵は封じたまま持つ。
type SigningKey struct {
	ID            uuid.UUID
	PrivateKeyEnc []byte
	CertPEM       string
	NotBefore     time.Time
	NotAfter      time.Time
	State         string
	CreatedAt     time.Time
}

// Pending は保留中の AuthnRequest（saml_pending）。
type Pending struct {
	ID           uuid.UUID
	SPID         uuid.UUID
	RequestID    string
	RelayState   string
	ACSURL       string
	NameID       string // AuthnRequest の Subject/NameID（既定の ID の選択に使う）
	PersonID     *uuid.UUID
	DeniedReason string
	AnsweredAt   *time.Time
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// Expired は要求の期限が切れたか。
func (p Pending) Expired(now time.Time) bool { return !now.Before(p.ExpiresAt) }
