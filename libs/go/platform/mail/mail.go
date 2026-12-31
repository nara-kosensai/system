// Package mail はメールの送信（SMTP）。
package mail

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// SMTP は SMTP_URL（smtp://user:pass@host:587 は STARTTLS 必須、smtps://…:465 は TLS）で送る。
// 平文は、接続先がループバック（localhost・127.0.0.1・::1）で STARTTLS がないときだけ（開発の Mailpit）。
type SMTP struct {
	addr, host, from string
	implicitTLS      bool
	auth             smtp.Auth
}

// NewSMTP は SMTP_URL を解釈する。
func NewSMTP(raw, from string) (*SMTP, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "smtp" && u.Scheme != "smtps") {
		return nil, errors.New("mail: SMTP_URL must be of the form smtp://user:pass@host:587 or smtps://…:465")
	}
	s := &SMTP{addr: u.Host, host: u.Hostname(), from: from, implicitTLS: u.Scheme == "smtps"}
	if u.Port() == "" {
		port := "587"
		if s.implicitTLS {
			port = "465"
		}
		s.addr = net.JoinHostPort(s.host, port)
	}
	if u.User != nil {
		pw, _ := u.User.Password()
		s.auth = smtp.PlainAuth("", u.User.Username(), pw, s.host)
	}
	return s, nil
}

// Send は text/plain の1通を送る。
func (s *SMTP) Send(ctx context.Context, to, subject, body string) error {
	if strings.ContainsAny(to, "\r\n") || strings.ContainsAny(subject, "\r\n") {
		return errors.New("mail: line breaks are not allowed in headers")
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if s.implicitTLS {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", s.addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", s.addr)
	}
	if err != nil {
		return fmt.Errorf("mail: connect: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if !s.implicitTLS {
		// 平文の送信は、ループバックの接続先（開発の Mailpit など）だけ許す。それ以外は STARTTLS が必須（パスワードとログインコードを守る）
		offers, _ := c.Extension("STARTTLS")
		useSTARTTLS, err := decideSTARTTLS(s.host, offers)
		if err != nil {
			return err
		}
		if useSTARTTLS {
			if err := c.StartTLS(&tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}); err != nil {
				return err
			}
		}
	}
	if s.auth != nil {
		if err := c.Auth(s.auth); err != nil {
			return err
		}
	}
	if err := c.Mail(s.from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	msg := "From: " + s.from + "\r\nTo: " + to + "\r\nSubject: " + mime.BEncoding.Encode("UTF-8", subject) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\nDate: " +
		time.Now().Format(time.RFC1123Z) + "\r\n\r\n" + strings.ReplaceAll(body, "\n", "\r\n")
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// decideSTARTTLS は平文の接続（STARTTLS でない）で送ってよいかを決める。
// 相手が STARTTLS を出すなら、それを使う（true）。出さないときは、接続先がループバック（localhost・127.0.0.1・::1）の
// ときだけ平文のまま送る（false。通信は自分のマシンの中だけ）。ほかの接続先では、STARTTLS がないと送らない（エラー）。
func decideSTARTTLS(host string, offersSTARTTLS bool) (bool, error) {
	if offersSTARTTLS {
		return true, nil
	}
	if isLoopbackHost(host) {
		return false, nil
	}
	return false, errors.New("mail: server does not support STARTTLS (plaintext SMTP is allowed only to a loopback host)")
}

// isLoopbackHost は接続先がループバックか（localhost・IPv4 の 127.0.0.0/8・IPv6 の ::1）。
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// DeriveKey は秘密から用途ごとの32バイトの鍵を作る（HKDF-SHA256）。
func DeriveKey(secret, info string) []byte {
	k, err := hkdf.Key(sha256.New, []byte(secret), nil, info, 32)
	if err != nil {
		panic(err)
	}
	return k
}
