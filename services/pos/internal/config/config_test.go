package config

import (
	"strings"
	"testing"
)

func load(over map[string]string) (*Config, error) {
	env := map[string]string{"DATABASE_URL": "postgres://x", "POS_PUBLIC_ORIGIN": "https://pos.example.test",
		"AUTH_URL": "https://hr.example.test", "ACCOUNTS_ISSUER": "https://accounts.example.test", "POS_OIDC_KEY": "pem", "APP_ENV": "production"}
	for k, v := range over {
		env[k] = v
	}
	return Load(func(k string) string { return env[k] })
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":3003" || c.OIDCClientID != "pos" || !c.SecureCookies() || !c.Compress || c.BodyLimitBytes != 1<<20 {
		t.Fatalf("既定値: %+v", c)
	}
}

func TestLoadRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		over map[string]string
		want string
	}{
		"origin がない":        {map[string]string{"POS_PUBLIC_ORIGIN": ""}, "POS_PUBLIC_ORIGIN"},
		"origin にパスがある":     {map[string]string{"POS_PUBLIC_ORIGIN": "https://pos.example.test/x"}, "POS_PUBLIC_ORIGIN"},
		"KOS と同じ origin":    {map[string]string{"AUTH_URL": "https://pos.example.test/login"}, "different origin"},
		"Kosensai ID がない":   {map[string]string{"ACCOUNTS_ISSUER": ""}, "ACCOUNTS_ISSUER"},
		"DB がない":            {map[string]string{"DATABASE_URL": ""}, "DATABASE_URL"},
		"本番で鍵がない":           {map[string]string{"POS_OIDC_KEY": ""}, "POS_OIDC_KEY"},
		"本番で http":          {map[string]string{"POS_PUBLIC_ORIGIN": "http://pos.example.test"}, "https://"},
		"本番で開発用ログイン":        {map[string]string{"AUTH_DEV_LOGIN": "true"}, "AUTH_DEV_LOGIN"},
		"ステージングで本番の origin": {map[string]string{"APP_ENV": "staging", "AUTH_DEV_LOGIN": "true"}, "-staging"},
		"ステージングで http": {map[string]string{"APP_ENV": "staging", "AUTH_DEV_LOGIN": "true",
			"POS_PUBLIC_ORIGIN": "http://pos-staging.example.test"}, "-staging"},
		"TRUST_PROXY が数でない": {map[string]string{"TRUST_PROXY": "x"}, "TRUST_PROXY"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(tc.over); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v（%s を含むはず）", err, tc.want)
			}
		})
	}
}

// Microsoft Entra ID に直接つなぐとき、POS は Kosensai ID の設定（ACCOUNTS_ISSUER・POS_OIDC_KEY）を要らない（ENTRA_PLAN.md A1）。
func TestEntraNeedsNoKosensaiIDSettings(t *testing.T) {
	c, err := load(map[string]string{"AUTH_PROVIDER": "entra", "ACCOUNTS_ISSUER": "", "POS_OIDC_KEY": "",
		"AUTH_MICROSOFT_ENTRA_ID_ID": "client", "AUTH_MICROSOFT_ENTRA_ID_SECRET": "secret-value",
		"ALLOWED_TENANT_IDS": "11111111-2222-3333-4444-555555555555", "ALLOWED_EMAIL_DOMAINS": "nara-k.ac.jp"})
	if err != nil {
		t.Fatalf("entra では起動できる: %v", err)
	}
	if c.AuthProvider != "entra" {
		t.Fatalf("AUTH_PROVIDER: %q", c.AuthProvider)
	}
}

func TestEntraStillRequiresItsOwnSettingsInPOS(t *testing.T) {
	_, err := load(map[string]string{"AUTH_PROVIDER": "entra", "ACCOUNTS_ISSUER": "", "POS_OIDC_KEY": ""})
	if err == nil || !strings.Contains(err.Error(), "AUTH_MICROSOFT_ENTRA_ID_ID") {
		t.Fatalf("entra の設定が要る: %v", err)
	}
}

// 開発用ログインは、APP_ENV=staging・AUTH_DEV_LOGIN=true・ステージングの origin がそろったときだけ働く。
func TestDevLoginOnlyInStaging(t *testing.T) {
	staging := map[string]string{"APP_ENV": "staging", "AUTH_DEV_LOGIN": "true", "POS_PUBLIC_ORIGIN": "https://pos-staging.example.test",
		"ACCOUNTS_ISSUER": "", "POS_OIDC_KEY": ""}
	c, err := load(staging)
	if err != nil {
		t.Fatalf("ステージングは Kosensai ID なしで起動できる: %v", err)
	}
	if !c.DevLoginEnabled() {
		t.Fatal("ステージングでは働く")
	}
	for name, over := range map[string]map[string]string{
		"開発":               {"APP_ENV": "development", "AUTH_DEV_LOGIN": "true", "POS_PUBLIC_ORIGIN": "http://localhost:3010"},
		"開発（名前だけ staging）": {"APP_ENV": "development", "AUTH_DEV_LOGIN": "true", "POS_PUBLIC_ORIGIN": "https://pos-staging.example.test"},
		"ステージングで設定なし":      {"APP_ENV": "staging", "POS_PUBLIC_ORIGIN": "https://pos-staging.example.test"},
		"本番":               nil,
	} {
		c, err := load(over)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.DevLoginEnabled() {
			t.Errorf("%s では働かない", name)
		}
	}
}
