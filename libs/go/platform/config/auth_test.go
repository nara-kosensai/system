package config

import (
	"strings"
	"testing"
)

const testTenant = "11111111-2222-3333-4444-555555555555"

// entraEnv は、AUTH_PROVIDER=entra で起動できる最小の環境。
func entraEnv(over map[string]string) map[string]string {
	env := map[string]string{
		"DATABASE_URL":                   "postgres://x",
		"AUTH_URL":                       "https://system.example.test",
		"APP_ENV":                        "production",
		"AUTH_PROVIDER":                  "entra",
		"AUTH_MICROSOFT_ENTRA_ID_ID":     "client-id",
		"AUTH_MICROSOFT_ENTRA_ID_SECRET": "super-secret-value-123",
		"ALLOWED_TENANT_IDS":             testTenant,
		"ALLOWED_EMAIL_DOMAINS":          "nara-k.ac.jp",
	}
	for k, v := range over {
		if v == "" {
			delete(env, k)
		} else {
			env[k] = v
		}
	}
	return env
}

func loadEnv(env map[string]string) (*Config, error) {
	return Load(func(k string) string { return env[k] })
}

func TestAccountsIsTheDefaultAndIgnoresEntraSettings(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://x", "AUTH_URL": "http://localhost:3001"}
	c, err := loadEnv(env)
	if err != nil {
		t.Fatal(err)
	}
	if c.AuthProvider != AuthProviderAccounts || c.EntraEnabled() {
		t.Fatalf("既定は accounts: %+v", c.AuthProvider)
	}
}

func TestEntraLoadsWhenComplete(t *testing.T) {
	c, err := loadEnv(entraEnv(nil))
	if err != nil {
		t.Fatalf("揃っていれば起動できる: %v", err)
	}
	if !c.EntraEnabled() || c.Entra.Authority != DefaultEntraAuthority {
		t.Fatalf("既定の authority: %+v", c.Entra)
	}
}

func TestEntraRequiresItsSettingsInEveryEnvironment(t *testing.T) {
	cases := map[string]struct {
		over map[string]string
		want string
	}{
		"ID がない":           {map[string]string{"AUTH_MICROSOFT_ENTRA_ID_ID": ""}, "AUTH_MICROSOFT_ENTRA_ID_ID"},
		"secret がない":       {map[string]string{"AUTH_MICROSOFT_ENTRA_ID_SECRET": ""}, "AUTH_MICROSOFT_ENTRA_ID_SECRET"},
		"テナントがない":          {map[string]string{"ALLOWED_TENANT_IDS": ""}, "ALLOWED_TENANT_IDS"},
		"テナントが二つ":          {map[string]string{"ALLOWED_TENANT_IDS": testTenant + "," + "99999999-8888-7777-6666-555555555555"}, "exactly one"},
		"テナントが GUID でない":   {map[string]string{"ALLOWED_TENANT_IDS": "nara-k.onmicrosoft.com"}, "GUID"},
		"ドメインがない":          {map[string]string{"ALLOWED_EMAIL_DOMAINS": ""}, "ALLOWED_EMAIL_DOMAINS"},
		"ドメインが不正":          {map[string]string{"ALLOWED_EMAIL_DOMAINS": "@nara-k.ac.jp"}, "not a domain"},
		"authority が http": {map[string]string{"AUTH_MICROSOFT_ENTRA_ID_AUTHORITY": "http://login.example.test"}, "AUTH_MICROSOFT_ENTRA_ID_AUTHORITY"},
		"authority にパス":    {map[string]string{"AUTH_MICROSOFT_ENTRA_ID_AUTHORITY": "https://login.example.test/tenant"}, "AUTH_MICROSOFT_ENTRA_ID_AUTHORITY"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := loadEnv(entraEnv(tc.over))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: 起動を止めるべき（%v）", name, err)
			}
		})
	}
}

func TestEntraErrorsNeverShowTheSecret(t *testing.T) {
	const secret = "super-secret-value-123"
	for _, over := range []map[string]string{
		{"ALLOWED_TENANT_IDS": "not-a-guid-" + secret},
		{"ALLOWED_EMAIL_DOMAINS": "@" + secret},
		{"AUTH_MICROSOFT_ENTRA_ID_AUTHORITY": "http://x/" + secret},
	} {
		_, err := loadEnv(entraEnv(over))
		if err == nil {
			t.Fatal("誤りがあるのに起動できた")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("エラーに secret が出ている: %v", err)
		}
	}
}

func TestEntraAuthorityHTTPOnlyForLoopbackInDevelopment(t *testing.T) {
	dev := entraEnv(map[string]string{"APP_ENV": "development", "AUTH_URL": "http://localhost:3001", "AUTH_MICROSOFT_ENTRA_ID_AUTHORITY": "http://127.0.0.1:9999"})
	if _, err := loadEnv(dev); err != nil {
		t.Fatalf("開発の loopback の偽の Entra は許す: %v", err)
	}
	prod := entraEnv(map[string]string{"AUTH_MICROSOFT_ENTRA_ID_AUTHORITY": "http://127.0.0.1:9999"})
	if _, err := loadEnv(prod); err == nil {
		t.Fatal("本番では http は許さない")
	}
}

func TestUnknownAuthProviderStopsTheStart(t *testing.T) {
	env := entraEnv(map[string]string{"AUTH_PROVIDER": "google"})
	if _, err := loadEnv(env); err == nil || !strings.Contains(err.Error(), "AUTH_PROVIDER") {
		t.Fatalf("他の値は起動時エラー: %v", err)
	}
}

func TestEntraDoesNotNeedAccountsSettingsInProduction(t *testing.T) {
	env := entraEnv(map[string]string{"ACCOUNTS_ISSUER": "", "SYSTEM_OIDC_KEY": "", "SYSTEM_OIDC_CLIENT_ID": ""})
	if _, err := loadEnv(env); err != nil {
		t.Fatalf("entra では Kosensai ID の設定は要らない: %v", err)
	}
}

func TestEntraSecretIsRedactedWhenPrinted(t *testing.T) {
	e := EntraSettings{ClientID: "c", ClientSecret: "super-secret-value-123", Authority: DefaultEntraAuthority}
	for _, s := range []string{e.String(), e.GoString()} {
		if strings.Contains(s, "super-secret") {
			t.Fatalf("表示に secret が出ている: %s", s)
		}
	}
}

func TestNormalizedTenantAndDomains(t *testing.T) {
	e := ReadEntra(func(k string) string {
		return map[string]string{"ALLOWED_TENANT_IDS": " " + strings.ToUpper(testTenant) + " ,", "ALLOWED_EMAIL_DOMAINS": "Nara-K.ac.jp, ,"}[k]
	})
	if len(e.TenantIDs) != 1 || len(e.EmailDomains) != 1 {
		t.Fatalf("空の要素と空白は捨てる: %+v", e)
	}
	if e.NormalizedTenantIDs()[0] != testTenant || e.NormalizedDomains()[0] != "nara-k.ac.jp" {
		t.Fatalf("小文字に揃える: %v %v", e.NormalizedTenantIDs(), e.NormalizedDomains())
	}
}
