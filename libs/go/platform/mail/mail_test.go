package mail

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP は 127.0.0.1 で待つ最小の SMTP の相手（STARTTLS は出さない）。受けたコマンドを記録する。
type fakeSMTP struct {
	ln   net.Listener
	mu   sync.Mutex
	cmds []string
	data string
	done chan struct{}
}

func newFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln, done: make(chan struct{})}
	go f.serve()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *fakeSMTP) addr() string { return f.ln.Addr().String() }

// wait は接続が終わるのを待つ（終わらなければ失敗）。
func (f *fakeSMTP) wait(t *testing.T) {
	t.Helper()
	select {
	case <-f.done:
	case <-time.After(5 * time.Second):
		t.Fatal("fake SMTP server did not finish")
	}
}

func (f *fakeSMTP) serve() {
	defer close(f.done)
	conn, err := f.ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	w := func(s string) { _, _ = fmt.Fprintf(conn, "%s\r\n", s) }
	w("220 fake.local ESMTP ready")
	r := bufio.NewReader(conn)
	inData := false
	var data strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if inData {
			if line == "." {
				inData = false
				f.mu.Lock()
				f.data = data.String()
				f.mu.Unlock()
				w("250 OK queued")
				continue
			}
			data.WriteString(line + "\n")
			continue
		}
		f.mu.Lock()
		f.cmds = append(f.cmds, strings.ToUpper(line))
		f.mu.Unlock()
		switch up := strings.ToUpper(line); {
		case strings.HasPrefix(up, "EHLO"), strings.HasPrefix(up, "HELO"):
			w("250 fake.local")
		case strings.HasPrefix(up, "MAIL FROM"), strings.HasPrefix(up, "RCPT TO"), strings.HasPrefix(up, "RSET"):
			w("250 OK")
		case up == "DATA":
			inData = true
			w("354 end with <CRLF>.<CRLF>")
		case up == "QUIT":
			w("221 bye")
			return
		default:
			w("502 not implemented")
		}
	}
}

func (f *fakeSMTP) sawCommand(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cmds {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func TestDecideSTARTTLS(t *testing.T) {
	cases := []struct {
		name     string
		host     string
		offers   bool
		wantTLS  bool
		wantFail bool
	}{
		{"STARTTLS offered, any host", "smtp.example.test", true, true, false},
		{"STARTTLS offered, loopback", "127.0.0.1", true, true, false},
		{"no STARTTLS, localhost is plaintext", "localhost", false, false, false},
		{"no STARTTLS, LOCALHOST (case-insensitive)", "LOCALHOST", false, false, false},
		{"no STARTTLS, 127.0.0.1 is plaintext", "127.0.0.1", false, false, false},
		{"no STARTTLS, 127.0.0.2 (loopback range) is plaintext", "127.0.0.2", false, false, false},
		{"no STARTTLS, ::1 is plaintext", "::1", false, false, false},
		{"no STARTTLS, public host must fail", "smtp.example.test", false, false, true},
		{"no STARTTLS, private address must fail", "10.0.0.5", false, false, true},
		{"no STARTTLS, lookalike host must fail", "localhost.example.test", false, false, true},
		{"no STARTTLS, empty host must fail", "", false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decideSTARTTLS(tc.host, tc.offers)
			if (err != nil) != tc.wantFail {
				t.Fatalf("err = %v, wantFail = %v", err, tc.wantFail)
			}
			if got != tc.wantTLS {
				t.Fatalf("useSTARTTLS = %v, want %v", got, tc.wantTLS)
			}
		})
	}
}

// 開発の Mailpit と同じ形（STARTTLS がない・ループバック）へ、平文で送れることを確かめる。
func TestSendPlaintextToLoopback(t *testing.T) {
	f := newFakeSMTP(t)
	_, port, err := net.SplitHostPort(f.addr())
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSMTP("smtp://127.0.0.1:"+port, "no-reply@nara-kosensai.com")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Send(ctx, "student@example.test", "ログインコード", "123456"); err != nil {
		t.Fatalf("Send to loopback without STARTTLS: %v", err)
	}
	f.wait(t)
	if !f.sawCommand("MAIL FROM") || !f.sawCommand("RCPT TO") {
		t.Fatalf("envelope not sent: %v", f.cmds)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(f.data, "123456") {
		t.Fatalf("body not delivered: %q", f.data)
	}
}

// 接続先が公開のホストなら、STARTTLS がないサーバーへは送らない（メールの中身も送らない）。
// 接続だけは 127.0.0.1 の fake へ向けつつ、判定に使う host を公開のホスト名にする。
func TestSendRefusesPlaintextToNonLoopback(t *testing.T) {
	f := newFakeSMTP(t)
	s := &SMTP{addr: f.addr(), host: "mail.example.test", from: "no-reply@nara-kosensai.com"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.Send(ctx, "student@example.test", "ログインコード", "123456")
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err = %v, want a STARTTLS refusal", err)
	}
	f.wait(t)
	if f.sawCommand("MAIL FROM") || f.sawCommand("RCPT TO") {
		t.Fatalf("message envelope was sent over plaintext: %v", f.cmds)
	}
	if f.data != "" {
		t.Fatalf("body was sent over plaintext: %q", f.data)
	}
}
