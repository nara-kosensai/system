// Package webpush は Web Push（RFC 8030）を VAPID（RFC 8292）と aes128gcm の暗号化（RFC 8291）で送る。
//
// 標準ライブラリだけで書いている。送り先はブラウザの Push サービスの URL なので、利用者が渡した任意の URL に
// サーバーから送らないよう、既知の Push サービスのホストだけを許す（AllowedEndpoint）。
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Subscription はブラウザの PushSubscription（endpoint と keys）。鍵は base64url。
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

var (
	// ErrGone は購読が無効になった（404・410）。購読を消す。
	ErrGone = errors.New("webpush: subscription is invalid")
	// ErrEndpoint は送り先が既知の Push サービスではない。
	ErrEndpoint = errors.New("webpush: endpoint is not a push service")
	// ErrKeys は購読の鍵が正しくない。
	ErrKeys = errors.New("webpush: invalid subscription keys")
)

// pushHosts は既知の Push サービスのホスト（末尾の一致）。
var pushHosts = []string{
	"fcm.googleapis.com",        // Chrome・Edge（Android を含む）
	"push.services.mozilla.com", // Firefox
	"push.apple.com",            // Safari（web.push.apple.com）
	"notify.windows.com",        // 旧 Edge
	"push.api.chromium.org",     // Chromium の代替
	"android.googleapis.com",    // 古い Chrome
}

// AllowedEndpoint は endpoint が https の既知の Push サービスかを返す。
func AllowedEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, s := range pushHosts {
		if h == s || strings.HasSuffix(h, "."+s) {
			return true
		}
	}
	return false
}

// ValidateSubscription は購読の形を確かめる（送らずに）。
func ValidateSubscription(s Subscription) error {
	if len(s.Endpoint) > 1024 || !AllowedEndpoint(s.Endpoint) {
		return ErrEndpoint
	}
	pub, err := b64(s.P256dh)
	if err != nil || len(pub) != 65 {
		return ErrKeys
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return ErrKeys
	}
	auth, err := b64(s.Auth)
	if err != nil || len(auth) != 16 {
		return ErrKeys
	}
	return nil
}

// Sender は VAPID の鍵で送る。
type Sender struct {
	key     *ecdsa.PrivateKey
	pub     string // base64url の非圧縮の公開鍵（applicationServerKey）
	Subject string // mailto: か https:
	Client  *http.Client
	Now     func() time.Time
	// Allow は送り先の確認。nil なら AllowedEndpoint（試験で差し替える）
	Allow func(endpoint string) bool
}

// NewSender は base64url の32バイトの秘密鍵（P-256 のスカラー）から作る。
func NewSender(privateKey, subject string) (*Sender, error) {
	raw, err := b64(privateKey)
	if err != nil {
		return nil, fmt.Errorf("webpush: private key is not base64url: %w", err)
	}
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, fmt.Errorf("webpush: invalid private key: %w", err)
	}
	if !strings.HasPrefix(subject, "mailto:") && !strings.HasPrefix(subject, "https://") {
		return nil, errors.New("webpush: subject must be mailto: or https:")
	}
	pub, err := k.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &Sender{key: k, pub: base64.RawURLEncoding.EncodeToString(pub), Subject: subject,
		Client: &http.Client{Timeout: 10 * time.Second}, Now: time.Now}, nil
}

// GenerateKey は新しい VAPID の秘密鍵を base64url で返す（鍵を作る手順用）。
func GenerateKey() (string, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	raw, err := k.Bytes()
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// PublicKey はブラウザの pushManager.subscribe に渡す applicationServerKey。
func (s *Sender) PublicKey() string { return s.pub }

// Options は送るときの指定。
type Options struct {
	TTL     time.Duration // 既定 1時間
	Urgency string        // very-low | low | normal | high
	Topic   string        // 同じ Topic の未配達の通知は置き換わる（32文字までの base64url）
}

// Send は payload を暗号化して送る。404・410 は ErrGone。
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte, o Options) error {
	allow := s.Allow
	if allow == nil {
		allow = AllowedEndpoint
	}
	if !allow(sub.Endpoint) {
		return ErrEndpoint
	}
	body, err := Encrypt(sub, payload)
	if err != nil {
		return err
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil {
		return ErrEndpoint
	}
	jwt, err := s.vapidJWT(u.Scheme + "://" + u.Host)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	ttl := o.TTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	req.Header.Set("TTL", strconv.Itoa(int(ttl/time.Second)))
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+s.pub)
	if o.Urgency != "" {
		req.Header.Set("Urgency", o.Urgency)
	}
	if o.Topic != "" {
		req.Header.Set("Topic", o.Topic)
	}
	res, err := s.Client.Do(req)
	if err != nil {
		return fmt.Errorf("webpush: cannot send: %w", err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	default:
		return fmt.Errorf("webpush: push service returned %d", res.StatusCode)
	}
}

func (s *Sender) vapidJWT(aud string) (string, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	c, err := json.Marshal(map[string]any{"aud": aud, "exp": now().Add(12 * time.Hour).Unix(), "sub": s.Subject})
	if err != nil {
		return "", err
	}
	in := h + "." + base64.RawURLEncoding.EncodeToString(c)
	d := sha256.Sum256([]byte(in))
	r, ss, err := ecdsa.Sign(rand.Reader, s.key, d[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	return in + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// recordSize は aes128gcm のレコードの大きさ（1レコードだけ使う）。
const recordSize = 4096

// Encrypt は RFC 8291 の aes128gcm で暗号化した本文（ヘッダーつき）を返す。
func Encrypt(sub Subscription, payload []byte) ([]byte, error) {
	uaPubRaw, err := b64(sub.P256dh)
	if err != nil {
		return nil, ErrKeys
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubRaw)
	if err != nil {
		return nil, ErrKeys
	}
	auth, err := b64(sub.Auth)
	if err != nil || len(auth) != 16 {
		return nil, ErrKeys
	}
	// 1レコードに収める: 平文 + 区切り(1) + タグ(16) <= recordSize
	if len(payload)+17 > recordSize {
		return nil, errors.New("webpush: body is too large")
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encrypt(as, uaPub, auth, salt, payload)
}

func encrypt(as *ecdh.PrivateKey, uaPub *ecdh.PublicKey, auth, salt, payload []byte) ([]byte, error) {
	secret, err := as.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	info := "WebPush: info\x00" + string(uaPub.Bytes()) + string(asPub)
	ikm, err := hkdf.Key(sha256.New, secret, auth, info, 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	pt := append(append([]byte(nil), payload...), 0x02) // 最後のレコードの区切り
	hdr := make([]byte, 0, 16+4+1+len(asPub))
	hdr = append(hdr, salt...)
	hdr = binary.BigEndian.AppendUint32(hdr, recordSize)
	if len(asPub) > 255 {
		return nil, errors.New("webpush: public key is too long")
	}
	hdr = append(hdr, byte(len(asPub))) // #nosec G115 -- 上で 255 以下を確かめた
	hdr = append(hdr, asPub...)
	return gcm.Seal(hdr, nonce, pt, nil), nil
}

func b64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	return base64.RawURLEncoding.DecodeString(s)
}
