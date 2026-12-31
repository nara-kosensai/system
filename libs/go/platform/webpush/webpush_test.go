package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// RFC 8291 付録 A の例。
func TestEncryptRFC8291Vector(t *testing.T) {
	as, err := ecdh.P256().NewPrivateKey(mustB64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	ua, err := ecdh.P256().NewPublicKey(mustB64(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt(as, ua, mustB64(t, "BTBZMqHH6r4Tts7J_aSIgg"), mustB64(t, "DGv6ra1nlYgDCS1FRnbzlw"),
		[]byte("When I grow up, I want to be a watermelon"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if g := base64.RawURLEncoding.EncodeToString(got); g != want {
		t.Fatalf("got %s\nwant %s", g, want)
	}
}

func TestAllowedEndpoint(t *testing.T) {
	for ep, ok := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":            true,
		"https://updates.push.services.mozilla.com/wpush/v2": true,
		"https://web.push.apple.com/QGx":                     true,
		"http://fcm.googleapis.com/x":                        false,
		"https://evil.example/fcm.googleapis.com":            false,
		"https://fcm.googleapis.com.evil.example/x":          false,
		"https://fcm.googleapis.com:8443/x":                  false,
		"https://user@fcm.googleapis.com/x":                  false,
		"https://127.0.0.1/x":                                false,
	} {
		if AllowedEndpoint(ep) != ok {
			t.Errorf("%s: want %v", ep, ok)
		}
	}
}

func TestSendVAPIDAndGone(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSender(key, "mailto:pos@example.com")
	if err != nil {
		t.Fatal(err)
	}
	ua, _ := ecdh.P256().GenerateKey(nil)
	sub := Subscription{P256dh: base64.RawURLEncoding.EncodeToString(ua.PublicKey().Bytes()),
		Auth: base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef"))}
	status := http.StatusCreated
	var gotAuth, gotTTL string
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotTTL = r.Header.Get("Authorization"), r.Header.Get("TTL")
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	s.Client, s.Allow = srv.Client(), func(string) bool { return true }
	sub.Endpoint = srv.URL + "/push/1"
	if err := s.Send(context.Background(), sub, []byte(`{"title":"x"}`), Options{TTL: 2 * time.Minute, Urgency: "high"}); err != nil {
		t.Fatal(err)
	}
	if gotTTL != "120" || len(body) < 86+17 {
		t.Fatalf("ttl=%s len=%d", gotTTL, len(body))
	}
	// JWT の署名と aud を確かめる
	parts := strings.SplitN(strings.TrimPrefix(gotAuth, "vapid t="), ", k=", 2)
	if len(parts) != 2 || parts[1] != s.PublicKey() {
		t.Fatalf("auth=%s", gotAuth)
	}
	seg := strings.Split(parts[0], ".")
	var claims map[string]any
	_ = json.Unmarshal(mustB64(t, seg[1]), &claims)
	if claims["aud"] != srv.URL || claims["sub"] != "mailto:pos@example.com" {
		t.Fatalf("claims=%v", claims)
	}
	pk, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), mustB64(t, s.PublicKey()))
	if err != nil {
		t.Fatal(err)
	}
	sig := mustB64(t, seg[2])
	d := sha256.Sum256([]byte(seg[0] + "." + seg[1]))
	if !ecdsa.Verify(pk, d[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("署名が合いません")
	}
	status = http.StatusGone
	if err := s.Send(context.Background(), sub, []byte("x"), Options{}); !errors.Is(err, ErrGone) {
		t.Fatalf("err=%v", err)
	}
	// 既定の確認では任意のホストに送らない
	s.Allow = nil
	if err := s.Send(context.Background(), sub, []byte("x"), Options{}); !errors.Is(err, ErrEndpoint) {
		t.Fatalf("err=%v", err)
	}
}
