package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func base() map[string]string {
	return map[string]string{
		"NODE_ENV":     "production",
		"DATABASE_URL": "postgres://x",
		"AUTH_URL":     "https://hr.nara-kosensai.com",
		// POS（services/pos）へのリンク
		"POS_PUBLIC_ORIGIN": "https://pos.nara-kosensai.com",
		"ACCOUNTS_ISSUER":   "https://id.nara-kosensai.com",
	}
}

func TestLoadProductionOK(t *testing.T) {
	c, err := Load(env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if !c.IsProduction() || c.Addr != ":3001" {
		t.Fatalf("unexpected %+v", c)
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]func(m map[string]string){
		"http の URL":  func(m map[string]string) { m["AUTH_URL"] = "http://hr" },
		"AUTH_URL の形": func(m map[string]string) { m["AUTH_URL"] = "https://" },
		"開発用ログイン":     func(m map[string]string) { m["AUTH_DEV_LOGIN"] = "1" },
		"DB 未設定":      func(m map[string]string) { delete(m, "DATABASE_URL") },
		"不正な停止猶予":     func(m map[string]string) { m["SHUTDOWN_TIMEOUT"] = "soon" },
		"PDF の宛先の形":   func(m map[string]string) { m["GOTENBERG_URL"] = "gotenberg:3000" },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			m := base()
			mut(m)
			if _, err := Load(env(m)); err == nil {
				t.Fatal("起動を止めるべき設定が通った")
			}
		})
	}
}

// 以前は KOS が読んでいた ID の設定（ID_PUBLIC_ORIGIN・WEBAUTHN_*・Microsoft・AUTH_SECRET・ENC_KEYS_TOTP/SAML/OIDC）は、
// KOS の設定に残らない。値があっても読まず、起動も止めない。
func TestIDSettingsAreNotRead(t *testing.T) {
	m := base()
	m["ID_PUBLIC_ORIGIN"] = "https://accounts.nara-kosensai.com"
	m["WEBAUTHN_RP_ID"] = "nara-kosensai.com"
	m["AUTH_MICROSOFT_ENTRA_ID_ID"] = "a"
	m["AUTH_MICROSOFT_ENTRA_ID_SECRET"] = "b"
	m["AUTH_SECRET"] = "change-me"
	m["ENC_KEYS_TOTP"] = "k1:AAAA"
	m["ENC_KEYS_SAML"] = "k1:AAAA"
	m["ENC_KEYS_OIDC"] = "k1:AAAA"
	c, err := Load(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.EncKeys) != 0 {
		t.Fatalf("KOS が使わない用途の鍵を読んでいる: %v", c.EncKeys)
	}
}

func TestEncKeysForHRPurposes(t *testing.T) {
	m := base()
	m["ENC_KEYS_BUDDYCOM"] = "k1:AAAA"
	m["ENC_KEYS_SENSITIVE"] = "k1:BBBB"
	m["ENC_KEYS_FILES"] = "k1:CCCC"
	c, err := Load(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.EncKeys["buddycom"] != "k1:AAAA" || c.EncKeys["sensitive"] != "k1:BBBB" || c.EncKeys["files"] != "k1:CCCC" {
		t.Fatalf("EncKeys = %v", c.EncKeys)
	}
}

func TestDevelopmentSkipsProductionChecks(t *testing.T) {
	m := map[string]string{"DATABASE_URL": "postgres://x", "AUTH_DEV_LOGIN": "1", "AUTH_URL": "http://127.0.0.1:3001"}
	if _, err := Load(env(m)); err != nil {
		t.Fatal(err)
	}
}

func TestDevLoginEnabled(t *testing.T) {
	cases := []struct {
		name string
		m    map[string]string
		want bool
	}{
		{"開発・ループバック・true", map[string]string{"DATABASE_URL": "postgres://x", "AUTH_URL": "http://localhost:3001", "AUTH_DEV_LOGIN": "true"}, true},
		{"値が true でない", map[string]string{"DATABASE_URL": "postgres://x", "AUTH_URL": "http://localhost:3001", "AUTH_DEV_LOGIN": "1"}, false},
		{"ステージング", map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "AUTH_URL": "https://system-staging.example", "AUTH_DEV_LOGIN": "true"}, true},
		{"ステージングでも AUTH_DEV_LOGIN がなければ無効", map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "AUTH_URL": "https://system-staging.example"}, false},
		{"ステージングの URL でも development では無効", map[string]string{"DATABASE_URL": "postgres://x", "AUTH_URL": "https://system-staging.example", "AUTH_DEV_LOGIN": "true"}, false},
		{"ループバックでない", map[string]string{"DATABASE_URL": "postgres://x", "AUTH_URL": "https://hr.example", "AUTH_DEV_LOGIN": "true"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(env(tc.m))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.DevLoginEnabled(); got != tc.want {
				t.Fatalf("DevLoginEnabled = %v, want %v", got, tc.want)
			}
		})
	}
}

// 本番などの URL のまま APP_ENV=staging にしたら、開発用ログインを開かずに起動を止める
func TestStagingRequiresStagingURL(t *testing.T) {
	for _, u := range []string{"", "https://system.nara-kosensai.com", "http://system-staging.nara-kosensai.com", "https://staging.example-staging.com", "https://system.staging.nara-kosensai.com"} {
		if _, err := Load(env(map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://x", "AUTH_URL": u, "AUTH_DEV_LOGIN": "true"})); err == nil {
			t.Errorf("AUTH_URL=%q で起動した", u)
		}
	}
}

func TestGotenbergURLOptional(t *testing.T) {
	c, err := Load(env(base()))
	if err != nil || c.GotenbergURL != "" {
		t.Fatalf("未設定のとき PDF は無効のまま起動する: %v %q", err, c.GotenbergURL)
	}
	m := base()
	m["GOTENBERG_URL"] = "http://gotenberg.hr.svc.cluster.local:3000"
	c, err = Load(env(m))
	if err != nil || c.GotenbergURL != m["GOTENBERG_URL"] {
		t.Fatalf("設定したとき読めない: %v %q", err, c.GotenbergURL)
	}
}

func TestOriginOf(t *testing.T) {
	if got := OriginOf("https://hr.nara-kosensai.com/some/path/"); got != "https://hr.nara-kosensai.com" {
		t.Fatalf("OriginOf = %q", got)
	}
}

func TestSecureCookies(t *testing.T) {
	c, err := Load(env(base()))
	if err != nil || !c.SecureCookies() {
		t.Fatalf("https の AUTH_URL は Secure の Cookie: %v", err)
	}
}

// POS は別のプロセス（services/pos）。KOS はリンクの origin だけを読み、なければリンクを出さずに警告して動く。
func TestPOSLinkOrigin(t *testing.T) {
	c, err := Load(env(base()))
	if err != nil || !c.POSEnabled() || c.POSPublicOrigin != "https://pos.nara-kosensai.com" {
		t.Fatalf("POS の origin: %v %+v", err, c)
	}
	m := base()
	delete(m, "POS_PUBLIC_ORIGIN")
	c, err = Load(env(m))
	if err != nil || c.POSEnabled() {
		t.Fatalf("POS の origin がなくても KOS は動く: %v", err)
	}
	if !strings.Contains(strings.Join(c.Warnings, "\n"), "POS_PUBLIC_ORIGIN") {
		t.Fatalf("警告がない: %v", c.Warnings)
	}
}

func TestPOSRejects(t *testing.T) {
	for name, origin := range map[string]string{
		"パスがある":          "https://pos.example.com/x",
		"KOS と同じ origin": "https://hr.nara-kosensai.com",
		"本番で http":       "http://pos.example.com",
	} {
		t.Run(name, func(t *testing.T) {
			m := base()
			m["POS_PUBLIC_ORIGIN"] = origin
			if _, err := Load(env(m)); err == nil {
				t.Fatal("起動を止めるべき POS の設定が通った")
			}
		})
	}
}

// R2 は四つ揃うか、四つとも空（11-FR-50）。一部だけは起動で止める。
func TestR2AllOrNothing(t *testing.T) {
	dev := map[string]string{"DATABASE_URL": "postgres://x"}
	if c, err := Load(env(dev)); err != nil || c.R2Enabled() {
		t.Fatalf("R2 は未設定で動くはず: %v", err)
	}
	full := map[string]string{"DATABASE_URL": "postgres://x", "R2_ENDPOINT": "https://acc.r2.cloudflarestorage.com/",
		"R2_BUCKET": "b", "R2_ACCESS_KEY_ID": "id", "R2_SECRET_ACCESS_KEY": "sec"}
	c, err := Load(env(full))
	if err != nil || !c.R2Enabled() || c.R2Endpoint != "https://acc.r2.cloudflarestorage.com" {
		t.Fatalf("four values should load (slash trimmed): %v %+v", err, c)
	}
	partial := map[string]string{"DATABASE_URL": "postgres://x", "R2_BUCKET": "b"}
	if _, err := Load(env(partial)); err == nil || !strings.Contains(err.Error(), "must be set together") {
		t.Fatalf("partial R2 should be rejected: %v", err)
	}
	http := map[string]string{"DATABASE_URL": "postgres://x", "R2_ENDPOINT": "http://acc", "R2_BUCKET": "b", "R2_ACCESS_KEY_ID": "id", "R2_SECRET_ACCESS_KEY": "sec"}
	if _, err := Load(env(http)); err == nil {
		t.Fatal("http R2 endpoint should be rejected")
	}
}

// 本番で R2 と配信の口が未設定なら警告を出す（起動は止めない）。
func TestProductionWarnsWhenR2AndFilesUnset(t *testing.T) {
	c, err := Load(env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 2 {
		t.Fatalf("warnings = %v", c.Warnings)
	}
}

// 配信の口: 署名の鍵は必須。本番は https のみ。AUTH_URL と別の origin。
func TestFilesOriginRules(t *testing.T) {
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" // 32バイト
	m := base()
	m["FILES_PUBLIC_ORIGIN"] = "https://files.nara-kosensai.com"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "FILES_URL_KEY") {
		t.Fatalf("key is required: %v", err)
	}
	m["FILES_URL_KEY"] = key
	c, err := Load(env(m))
	if err != nil || !c.FilesEnabled() || c.FilesAddr != ":3004" || len(c.FilesURLKey) != 32 {
		t.Fatalf("should load with defaults: %v %+v", err, c)
	}
	if len(c.Warnings) != 1 {
		t.Fatalf("only the R2 warning should remain: %v", c.Warnings)
	}
	m["FILES_PUBLIC_ORIGIN"] = "http://files.example"
	if _, err := Load(env(m)); err == nil {
		t.Fatal("http in production should be rejected")
	}
	m["FILES_PUBLIC_ORIGIN"] = "https://hr.nara-kosensai.com"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "different origin") {
		t.Fatalf("same origin as AUTH_URL should be rejected: %v", err)
	}
	dev := map[string]string{"DATABASE_URL": "postgres://x", "APP_ENV": "development", "FILES_PUBLIC_ORIGIN": "http://localhost:3004", "FILES_URL_KEY": key}
	if c, err := Load(env(dev)); err != nil || c.FilesPublicOrigin != "http://localhost:3004" {
		t.Fatalf("dev localhost http should load: %v", err)
	}
	dev["FILES_URL_KEY"] = "AAAA"
	if _, err := Load(env(dev)); err == nil {
		t.Fatal("short key should be rejected")
	}
}

// MCP_REDIRECT_URIS は既定の二つを持ち、https:// の絶対 URL だけを受ける（SPEC-24 24-FR-12）。
func TestMCPRedirectURIs(t *testing.T) {
	c, err := Load(env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.MCPRedirectURIs) != 2 || c.MCPRedirectURIs[0] != "https://claude.ai/api/mcp/auth_callback" {
		t.Fatalf("既定の戻り先: %v", c.MCPRedirectURIs)
	}
	m := base()
	m["MCP_REDIRECT_URIS"] = "https://example.test/cb, http://claude.ai/cb"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "MCP_REDIRECT_URIS") {
		t.Fatalf("http の戻り先を通した: %v", err)
	}
}
