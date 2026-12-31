// Package domain は SAML の IdP の規則（SPEC-08）。標準ライブラリだけを使う（ID の型も持たない）。
package domain

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// 時刻の規則（08-FR-06・08-FR-08・08-FR-09）
const (
	// IssueWindow は AuthnRequest の IssueInstant と現在時刻のずれの上限（±5分）
	IssueWindow = 5 * time.Minute
	// ReplayWindow は同じ AuthnRequest の ID を拒否する期間（10分）
	ReplayWindow = 10 * time.Minute
	// PendingTTL は保留中の要求の有効期間（10分）
	PendingTTL = 10 * time.Minute
	// AssertionTTL は応答の NotOnOrAfter（5分後）
	AssertionTTL = 5 * time.Minute
	// CertValidity は自己署名の証明書の有効期間（3年。08-FR-40）
	CertValidity = 3 * 365 * 24 * time.Hour
)

// NameIDEmailFormat は NameID の形式（emailAddress。SPEC-08 §3）
const NameIDEmailFormat = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"

// 拒否の理由（08-FR-20・21・26）。SAML の失敗応答は返さず、画面に理由を出す
const (
	ReasonAccountDisabled = "account-disabled"
	ReasonNoIdentity      = "no-identity"
	// ReasonNotApproved は割り当てはあるが、KOS が Buddycom の利用を許可していない（08-FR-26）
	ReasonNotApproved  = "not-approved"
	ReasonPeriodClosed = "period-closed"
)

// 鍵の状態
const (
	KeyNext    = "next"
	KeyActive  = "active"
	KeyRetired = "retired"
)

// CertNoticeDays は、証明書の期限の何日前に管理者へ知らせるか（08-FR-41）
var CertNoticeDays = []int{30, 7}

// JST は表示に使う時刻（期限の日付）
var JST = time.FixedZone("JST", 9*60*60)

// 二者承認の操作の名前（identity の申請に載せる。08-FR-42）
const (
	ActionSPCreate    = "saml.sp.create"
	ActionSPUpdate    = "saml.sp.update"
	ActionKeyActivate = "saml.key.activate"
)

// 認証の文脈（08-FR-10）
const (
	ACUnspecified = "urn:oasis:names:tc:SAML:2.0:ac:classes:unspecified"
	ACHardwareKey = "urn:oasis:names:tc:SAML:2.0:ac:classes:HardwareTokenProtectedTransport"
)

// ErrInvalidSP は SP の登録の内容が正しくないとき。
var ErrInvalidSP = errors.New("saml: invalid service provider")

// CheckSP は SP の登録の内容を検査する（08-FR-04）。
func CheckSP(name, entityID, acsURL, nameIDFormat, spCertPEM string) error {
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 100 {
		return fmt.Errorf("%w: name", ErrInvalidSP)
	}
	if entityID == "" || len(entityID) > 255 || strings.ContainsAny(entityID, " \t\r\n") {
		return fmt.Errorf("%w: entityId", ErrInvalidSP)
	}
	u, err := url.Parse(acsURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Fragment != "" {
		return fmt.Errorf("%w: acsUrl must be an absolute https URL", ErrInvalidSP)
	}
	if nameIDFormat != NameIDEmailFormat {
		return fmt.Errorf("%w: nameIdFormat is not supported", ErrInvalidSP)
	}
	if spCertPEM != "" {
		if _, err := ParseCertPEM(spCertPEM); err != nil {
			return fmt.Errorf("%w: spCertPem: %v", ErrInvalidSP, err)
		}
	}
	return nil
}

// ParseCertPEM は PEM の証明書を1つ読む。
func ParseCertPEM(s string) (*x509.Certificate, error) {
	b, _ := pem.Decode([]byte(s))
	if b == nil || b.Type != "CERTIFICATE" {
		return nil, errors.New("not a PEM certificate")
	}
	return x509.ParseCertificate(b.Bytes)
}

// NameID は IdP が出す NameID（<ID>@<テナントのドメイン>。08-FR-08・§3）。
func NameID(loginID, tenantDomain string) string { return loginID + "@" + tenantDomain }

// AuthnContextClassRef は認証の文脈の値を、人の AMR（RFC 8176）から決める（08-FR-10）。
// パスキー（hwk）は HardwareTokenProtectedTransport、ほかは unspecified。
func AuthnContextClassRef(amr []string) string {
	for _, v := range amr {
		if v == "hwk" {
			return ACHardwareKey
		}
	}
	return ACUnspecified
}

// IssueInstantOK は AuthnRequest の IssueInstant が、今から ±IssueWindow の中か（08-FR-06）。
func IssueInstantOK(issued, now time.Time) bool {
	d := now.Sub(issued)
	if d < 0 {
		d = -d
	}
	return d <= IssueWindow
}

// IsSharedKind は共用の ID か（共用は aal2 が要る。08-FR-24）。
func IsSharedKind(kind string) bool { return kind == "shared" }
