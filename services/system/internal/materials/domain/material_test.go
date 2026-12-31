package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/fumikun/hr/services/system/internal/materials/domain"
)

func TestContentClean(t *testing.T) {
	cond := []domain.Condition{{Key: "food", Values: []string{"yes"}}}
	for name, tc := range map[string]struct {
		in domain.Content
		ok bool
	}{
		"ふつう":        {domain.Content{Title: " 搬入図 ", Kinds: []string{"shop", "exhibit"}}, true},
		"条件つき":       {domain.Content{Title: "衛生", Kinds: []string{"shop"}, Conditions: cond}, true},
		"名前なし":       {domain.Content{Title: "  ", Kinds: []string{"shop"}}, false},
		"長い名前":       {domain.Content{Title: strings.Repeat("あ", 101), Kinds: []string{"shop"}}, false},
		"対象なし":       {domain.Content{Title: "x"}, false},
		"知らない種類":     {domain.Content{Title: "x", Kinds: []string{"goods"}}, false},
		"種類の重複":      {domain.Content{Title: "x", Kinds: []string{"shop", "shop"}}, false},
		"種類が二つで条件つき": {domain.Content{Title: "x", Kinds: []string{"shop", "stage"}, Conditions: cond}, false},
		"値のない条件":     {domain.Content{Title: "x", Kinds: []string{"shop"}, Conditions: []domain.Condition{{Key: "food"}}}, false},
	} {
		got, err := tc.in.Clean()
		if tc.ok && (err != nil || got.Title != strings.TrimSpace(tc.in.Title)) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		if !tc.ok && !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
