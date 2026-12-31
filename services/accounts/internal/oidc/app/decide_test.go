package app

import (
	"testing"
	"time"

	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// 認可要求の続きの判定（06-FR-07）: prompt・max_age・acr_values の組み合わせ。
func TestDecide(t *testing.T) {
	now := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	created := now.Add(-time.Second)
	fresh := &port.Login{AAL: "aal1", AuthTime: now.Add(-time.Minute)}
	old := &port.Login{AAL: "aal1", AuthTime: now.Add(-2 * time.Hour)}
	two := &port.Login{AAL: "aal2", AuthTime: now.Add(-time.Minute)}
	maxAge := int64(3600)
	cases := []struct {
		name   string
		params AuthParams
		login  *port.Login
		want   Decision
	}{
		{"no session", AuthParams{}, nil, DecisionLogin},
		{"no session prompt none", AuthParams{Prompt: []string{"none"}}, nil, DecisionLoginRequired},
		{"fresh session", AuthParams{}, fresh, DecisionIssue},
		{"prompt login reauths", AuthParams{Prompt: []string{"login"}}, fresh, DecisionReauth},
		{"prompt login none", AuthParams{Prompt: []string{"none"}}, nil, DecisionLoginRequired},
		{"max_age exceeded", AuthParams{MaxAge: &maxAge}, old, DecisionReauth},
		{"max_age ok", AuthParams{MaxAge: &maxAge}, fresh, DecisionIssue},
		{"aal2 needs step-up", AuthParams{ACRValues: []string{"aal2"}}, fresh, DecisionStepUp},
		{"aal2 satisfied", AuthParams{ACRValues: []string{"aal2"}}, two, DecisionIssue},
		{"aal2 prompt none", AuthParams{ACRValues: []string{"aal2"}, Prompt: []string{"none"}}, fresh, DecisionInteractionRequired},
	}
	for _, c := range cases {
		row := AuthRequestRow{Params: c.params, CreatedAt: created}
		if got := decide(row, c.login, now); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// パスワードのハッシュ（Argon2id）は、合う秘密だけを通す（06-FR-52）。
func TestSecretHashRoundTrip(t *testing.T) {
	h, err := hashSecret("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !verifySecret("correct horse", h) {
		t.Fatal("right secret rejected")
	}
	if verifySecret("wrong", h) || verifySecret("correct horse", "not-a-phc") {
		t.Fatal("wrong secret or malformed hash accepted")
	}
}
