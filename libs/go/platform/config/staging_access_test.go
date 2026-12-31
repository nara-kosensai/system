package config

import (
	"strings"
	"testing"
)

func TestStagingAccess(t *testing.T) {
	const id, acc = "aa0a4aab-672b-4bdb-bc33-a59f1130a11f", "0123456789abcdef0123456789abcdef"
	c, err := Load(env(base()))
	if err != nil || len(c.StagingAccessGroups) != 0 {
		t.Fatalf("未設定: %v %v", c, err)
	}
	set := func(groups, account, token string) map[string]string {
		m := base()
		m["STAGING_ACCESS_GROUPS"], m["CLOUDFLARE_ACCOUNT_ID"], m["CLOUDFLARE_ACCESS_TOKEN"] = groups, account, token
		return m
	}
	c, err = Load(env(set("全ステージング="+id+", Web サイト=bb0a4aab-672b-4bdb-bc33-a59f1130a11f", acc, "tok")))
	if err != nil || len(c.StagingAccessGroups) != 2 || c.StagingAccessGroups[0] != (StagingAccessGroup{Name: "全ステージング", ID: id}) ||
		c.StagingAccessGroups[1].Name != "Web サイト" {
		t.Fatalf("グループ: %+v %v", c, err)
	}
	for name, m := range map[string]map[string]string{
		"トークンがない": set("a="+id, acc, ""),
		"id でない":  set("a=xyz", acc, "tok"),
		"名前がない":   set(id, acc, "tok"),
		"同じ id":   set("a="+id+",b="+id, acc, "tok"),
		"アカウントの形": set("a="+id, "../x", "tok"),
	} {
		if _, err := Load(env(m)); err == nil || strings.Contains(err.Error(), "tok ") {
			t.Errorf("%s を通した: %v", name, err)
		}
	}
	m := set("a="+id, acc, "tok")
	m["CLOUDFLARE_API_URL"] = "http://evil.example"
	if _, err := Load(env(m)); err == nil {
		t.Error("https でない送り先を通した")
	}
}
