package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

// 登録チケットは、RP の鍵・iss と sub = RP のクライアント id・aud = 発行者・15分以内の exp・UUID の jti・招待の id を持つ。
func TestSignupTicketClaims(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	op := NewOP(OPConfig{Issuer: "https://accounts.example.test", ClientID: "hr-login", Key: key, KeyID: "k1"})
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	raw, err := op.SignupTicket("link-123", now)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := jose.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		t.Fatal(err)
	}
	if obj.Signatures[0].Header.KeyID != "k1" {
		t.Fatalf("kid = %q", obj.Signatures[0].Header.KeyID)
	}
	payload, err := obj.Verify(&key.PublicKey)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	var got struct {
		jwt.Claims
		Invite string `json:"invite"`
	}
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.Issuer != "hr-login" || got.Subject != "hr-login" || got.Invite != "link-123" ||
		len(got.Audience) != 1 || got.Audience[0] != "https://accounts.example.test" {
		t.Fatalf("claims = %+v", got)
	}
	if _, err := uuid.Parse(got.ID); err != nil {
		t.Fatalf("jti は UUID: %q", got.ID)
	}
	if ttl := got.Expiry.Time().Sub(now); ttl <= 0 || ttl > 15*time.Minute {
		t.Fatalf("exp は今から15分以内: %v", ttl)
	}
	if _, err := op.SignupTicket("", now); err == nil {
		t.Fatal("空の招待は作らない")
	}
	if _, err := NewOP(OPConfig{Issuer: "https://accounts.example.test", ClientID: "hr-login"}).SignupTicket("x", now); err == nil {
		t.Fatal("鍵がなければ作らない")
	}
}
