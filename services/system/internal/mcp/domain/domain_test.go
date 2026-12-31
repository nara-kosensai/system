package domain

import "testing"

// RFC 7636 の付録 B の例（S256）
func TestPKCERFCExample(t *testing.T) {
	const v = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const c = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if !VerifyPKCE(v, c) {
		t.Fatal("RFC の例が合わない")
	}
	if VerifyPKCE(v+"x", c) || VerifyPKCE("a"+v[1:], c) {
		t.Fatal("違う verifier が通った")
	}
}

func TestPKCEForm(t *testing.T) {
	if ValidVerifier("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOP0"[:42]) {
		t.Error("42文字の verifier を許した")
	}
	if ValidVerifier("a+b" + "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOP0123456") {
		t.Error("記号 + を許した")
	}
	if !ValidVerifier("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOP0123456789-._~") {
		t.Error("unreserved のみの verifier を拒んだ")
	}
	if ValidChallenge("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-c=") {
		t.Error("パディング付きの challenge を許した")
	}
	if ValidChallenge("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM+") {
		t.Error("長い challenge を許した")
	}
}

func TestRedirectAllowed(t *testing.T) {
	allowed := []string{"https://claude.ai/api/mcp/auth_callback", "https://claude.com/api/mcp/auth_callback"}
	ok := []string{
		"https://claude.ai/api/mcp/auth_callback",
		"http://localhost/callback",
		"http://localhost:8080/callback",
		"http://127.0.0.1:53682/callback",
		"http://127.0.0.1/callback",
	}
	for _, u := range ok {
		if !RedirectAllowed(u, allowed) {
			t.Errorf("許すべき戻り先を拒んだ: %s", u)
		}
	}
	ng := []string{
		"",
		"https://claude.ai/api/mcp/auth_callback/",
		"https://claude.ai/api/mcp/auth_callback?x=1",
		"https://claude.ai.evil.com/api/mcp/auth_callback",
		"https://claude.ai@evil.com/api/mcp/auth_callback",
		"https://evil.com/claude.ai/api/mcp/auth_callback",
		"http://claude.ai/api/mcp/auth_callback",
		"javascript:alert(1)",
		"http://localhost.evil.com/callback",
		"http://localhost@evil.com/callback",
		"http://evil.com@localhost/callback",
		"http://localhost:/callback",
		"http://localhost:0/callback",
		"http://localhost:99999/callback",
		"http://localhost/callback/",
		"http://localhost/callbackx",
		"http://localhost/other",
		"http://localhost/callback?x=1",
		"http://localhost/callback#x",
		"http://localhost/callback ",
		"http://10.0.0.1/callback",
		"http://[::1]/callback",
		"https://localhost/callback",
		"http://localhost\\.evil.com/callback",
		"https://claude.com/api/mcp/auth_callback/x",
	}
	for _, u := range ng {
		if RedirectAllowed(u, allowed) {
			t.Errorf("拒むべき戻り先を許した: %q", u)
		}
	}
}

func TestAppName(t *testing.T) {
	if AppName("https://claude.ai/api/mcp/auth_callback") != "claude.ai" || AppName("http://127.0.0.1:1/callback") != "127.0.0.1" {
		t.Fatal("アプリの名前")
	}
}
