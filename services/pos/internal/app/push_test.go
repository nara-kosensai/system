package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/webpush"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
)

// decryptAES128GCM は RFC 8291 の aes128gcm の本文を、購読者の秘密鍵で開く（試験の確認用）。
func decryptAES128GCM(t *testing.T, ua *ecdh.PrivateKey, auth, body []byte) []byte {
	t.Helper()
	if len(body) < 21 {
		t.Fatalf("本文が短い: %d", len(body))
	}
	salt := body[:16]
	idlen := int(body[20])
	if len(body) < 21+idlen {
		t.Fatal("ヘッダーが短い")
	}
	asPub, err := ecdh.P256().NewPublicKey(body[21 : 21+idlen])
	if err != nil {
		t.Fatal(err)
	}
	secret, err := ua.ECDH(asPub)
	if err != nil {
		t.Fatal(err)
	}
	info := "WebPush: info\x00" + string(ua.PublicKey().Bytes()) + string(asPub.Bytes())
	ikm, err := hkdf.Key(sha256.New, secret, auth, info, 32)
	if err != nil {
		t.Fatal(err)
	}
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	blk, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	pt, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		t.Fatalf("開けない（鍵・暗号の誤り）: %v", err)
	}
	i := len(pt) - 1
	for i >= 0 && pt[i] == 0 {
		i--
	}
	if i < 0 || pt[i] != 0x02 {
		t.Fatal("区切りがない")
	}
	return pt[:i]
}

// TestPOSPushSendsSignedAndEncryptedToEndpoint は、できあがりの Push の送り方（VAPID の署名・aes128gcm の暗号化・
// Topic・TTL）を、偽の Push サービス（httptest）で確かめる（21-FR-53）。送り先の確認（AllowedEndpoint）は試験で外す。
func TestPOSPushSendsSignedAndEncryptedToEndpoint(t *testing.T) {
	key, err := webpush.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	p, err := newPOSPush(key, "mailto:pos@example.com")
	if err != nil {
		t.Fatal(err)
	}
	pp := p.(posPush)

	ua, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := []byte("0123456789abcdef")
	status := http.StatusCreated
	var gotBody []byte
	var gotHdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHdr = r.Header.Clone()
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	pp.s.Client, pp.s.Allow = srv.Client(), func(string) bool { return true }

	sub := posapp.PushSub{Endpoint: srv.URL + "/push/1", P256dh: base64.RawURLEncoding.EncodeToString(ua.PublicKey().Bytes()),
		Auth: base64.RawURLEncoding.EncodeToString(auth)}
	msg := []byte(`{"title":"4S 焼きそば","body":"12 番ができあがりました","tag":"pos-x","url":"/m/4s-yakisoba"}`)
	ctx := context.Background()
	if err := p.Send(ctx, sub, msg, "pos-x"); err != nil {
		t.Fatalf("送る: %v", err)
	}
	if gotHdr.Get("Content-Encoding") != "aes128gcm" || gotHdr.Get("Topic") != "pos-x" || gotHdr.Get("TTL") != "1800" {
		t.Fatalf("ヘッダー: %v", gotHdr)
	}
	// VAPID: 公開鍵（k=）が秘密鍵の対で、JWT の aud は送り先のオリジン
	const pre = "vapid t="
	if !strings.HasPrefix(gotHdr.Get("Authorization"), pre) || !strings.HasSuffix(gotHdr.Get("Authorization"), ", k="+p.PublicKey()) {
		t.Fatalf("Authorization: %s（公開鍵 %s）", gotHdr.Get("Authorization"), p.PublicKey())
	}
	// 本文は購読者の鍵で開ける（ほかの人は読めない）。中身は店名と番号の通知そのもの
	if got := decryptAES128GCM(t, ua, auth, gotBody); string(got) != string(msg) {
		t.Fatalf("本文: %s", got)
	}
	// 送り先が無効（410）なら、購読を消すために ErrPushGone
	status = http.StatusGone
	if err := p.Send(ctx, sub, msg, "pos-x"); !errors.Is(err, posapp.ErrPushGone) {
		t.Fatalf("410: %v", err)
	}
}
