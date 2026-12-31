package app

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/beevik/etree"
	"github.com/crewjam/saml"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// responseInput は応答の中身（08-FR-07・08）。
type responseInput struct {
	Now               time.Time
	IdPEntityID       string // IdP の entityID（Issuer）
	SP                SP
	IdentityPrincipal string // NameID（<ID>@<テナントのドメイン>）
	RequestID         string // AuthnRequest の ID（InResponseTo）
	ACSURL            string
	AuthTime          time.Time // AuthnInstant（セッションの本人確認の時刻）
	SessionID         string    // SessionIndex
	ClassRef          string    // AuthnContextClassRef（08-FR-10）
	Attributes        []saml.Attribute
}

// attributesOf は属性を作る（08-FR-4-2）。電話番号は出さない。title は役職がある ID だけ出す（08-FR-27）。
func attributesOf(id port.Identity) []saml.Attribute {
	// 部門は共用の ID の管理部門だけ（人の所属は Kosensai ID に持たない。06-FR-21）
	dept := id.Department
	var out []saml.Attribute
	add := func(name, value string) {
		if value == "" {
			return
		}
		out = append(out, saml.Attribute{Name: name, NameFormat: bindingNameFmt,
			Values: []saml.AttributeValue{{Value: value}}})
	}
	add("displayName", id.DisplayName)
	add("department", dept)
	add("title", id.Title)
	return out
}

// newSigningContext は現役の鍵の署名の文脈を作る（RSA-SHA256・exc-c14n。08-FR-07）。署名は goxmldsig が行う。
func newSigningContext(k *signingKey) (*dsig.SigningContext, error) {
	sc, err := dsig.NewSigningContext(k.signer, [][]byte{k.cert.Raw})
	if err != nil {
		return nil, err
	}
	sc.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	if err := sc.SetSignatureMethod(dsig.RSASHA256SignatureMethod); err != nil {
		return nil, err
	}
	return sc, nil
}

// randomID は SAML の ID（"id-" と 20 バイトの16進数）。
func randomID() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "id-" + hex.EncodeToString(b), nil
}

// buildResponse は Response と Assertion を組み立てて署名し、XML を返す。
// 署名の有無は SP の設定（sign_response・sign_assertion）に従う。構造は crewjam の型で作る。
func buildResponse(k *signingKey, in responseInput) ([]byte, error) {
	sc, err := newSigningContext(k)
	if err != nil {
		return nil, err
	}
	aID, err := randomID()
	if err != nil {
		return nil, err
	}
	rID, err := randomID()
	if err != nil {
		return nil, err
	}
	idpIssuer := saml.Issuer{Format: issuerFormat, Value: in.IdPEntityID}
	now := in.Now
	assertion := &saml.Assertion{
		ID:           aID,
		Version:      "2.0",
		IssueInstant: now,
		Issuer:       idpIssuer,
		Subject: &saml.Subject{
			NameID: &saml.NameID{Format: in.SP.NameIDFormat, Value: in.IdentityPrincipal},
			SubjectConfirmations: []saml.SubjectConfirmation{{
				Method: bearerMethod,
				SubjectConfirmationData: &saml.SubjectConfirmationData{
					NotOnOrAfter: now.Add(domain.AssertionTTL),
					Recipient:    in.ACSURL,
					InResponseTo: in.RequestID,
				},
			}},
		},
		Conditions: &saml.Conditions{
			NotBefore:    now.Add(-time.Minute),
			NotOnOrAfter: now.Add(domain.AssertionTTL),
			AudienceRestrictions: []saml.AudienceRestriction{{
				Audience: saml.Audience{Value: in.SP.EntityID},
			}},
		},
		AuthnStatements: []saml.AuthnStatement{{
			AuthnInstant: in.AuthTime,
			SessionIndex: in.SessionID,
			AuthnContext: saml.AuthnContext{AuthnContextClassRef: &saml.AuthnContextClassRef{Value: in.ClassRef}},
		}},
	}
	if len(in.Attributes) > 0 {
		assertion.AttributeStatements = []saml.AttributeStatement{{Attributes: in.Attributes}}
	}
	assertionEl := assertion.Element()
	if in.SP.SignAssertion {
		signed, err := sc.SignEnveloped(assertionEl)
		if err != nil {
			return nil, err
		}
		assertion.Signature = lastChild(signed)
		assertionEl = assertion.Element()
	}

	response := &saml.Response{
		ID:           rID,
		InResponseTo: in.RequestID,
		Version:      "2.0",
		IssueInstant: now,
		Destination:  in.ACSURL,
		Issuer:       &saml.Issuer{Format: issuerFormat, Value: idpIssuer.Value},
		Status:       saml.Status{StatusCode: saml.StatusCode{Value: saml.StatusSuccess}},
	}
	responseEl := response.Element()
	responseEl.AddChild(assertionEl)
	if in.SP.SignResponse {
		signed, err := sc.SignEnveloped(responseEl)
		if err != nil {
			return nil, err
		}
		response.Signature = lastChild(signed)
		responseEl = response.Element()
		responseEl.AddChild(assertionEl)
	}
	doc := etree.NewDocument()
	doc.SetRoot(responseEl)
	return doc.WriteToBytes()
}

// lastChild は署名の要素（SignEnveloped は署名を末尾に足す）。
func lastChild(el *etree.Element) *etree.Element {
	c := el.ChildElements()
	return c[len(c)-1]
}
