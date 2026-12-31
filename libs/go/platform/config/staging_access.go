package config

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// StagingAccessGroup は、ステージング環境に入れる人のグループ（Cloudflare Access の Rule group。SPEC-26）。
type StagingAccessGroup struct {
	Name string
	ID   string // Rule group の id（UUID）
}

var (
	uuidRe      = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	cfAccountRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// loadStagingAccess は STAGING_ACCESS_GROUPS と CLOUDFLARE_* を読む。値そのものは誤りの文に出さない。
func loadStagingAccess(c *Config, getenv func(string) string) []error {
	groups := splitList(getenv("STAGING_ACCESS_GROUPS"))
	c.CloudflareAccountID = strings.TrimSpace(getenv("CLOUDFLARE_ACCOUNT_ID"))
	c.CloudflareAccessToken = strings.TrimSpace(getenv("CLOUDFLARE_ACCESS_TOKEN"))
	c.CloudflareAPIURL = strings.TrimRight(def(getenv("CLOUDFLARE_API_URL"), "https://api.cloudflare.com/client/v4"), "/")
	if len(groups) == 0 && c.CloudflareAccountID == "" && c.CloudflareAccessToken == "" {
		return nil
	}
	var errs []error
	if len(groups) == 0 || c.CloudflareAccountID == "" || c.CloudflareAccessToken == "" {
		errs = append(errs, errors.New("STAGING_ACCESS_GROUPS, CLOUDFLARE_ACCOUNT_ID and CLOUDFLARE_ACCESS_TOKEN must be set together"))
	}
	if c.CloudflareAccountID != "" && !cfAccountRe.MatchString(c.CloudflareAccountID) {
		errs = append(errs, errors.New("CLOUDFLARE_ACCOUNT_ID must be 32 hexadecimal characters"))
	}
	// トークンを送る先なので、https か、試験用のループバックだけ
	if u, err := url.Parse(c.CloudflareAPIURL); err != nil || u.Host == "" ||
		(u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1")) {
		errs = append(errs, errors.New("CLOUDFLARE_API_URL must be an https:// URL"))
	}
	seen := map[string]bool{}
	for _, g := range groups {
		name, id, _ := strings.Cut(g, "=")
		name, id = strings.TrimSpace(name), strings.ToLower(strings.TrimSpace(id))
		if name == "" || !uuidRe.MatchString(id) || seen[id] {
			errs = append(errs, errors.New("STAGING_ACCESS_GROUPS must be a comma-separated list of name=<rule group UUID> without duplicates"))
			break
		}
		seen[id] = true
		c.StagingAccessGroups = append(c.StagingAccessGroups, StagingAccessGroup{Name: name, ID: id})
	}
	return errs
}
