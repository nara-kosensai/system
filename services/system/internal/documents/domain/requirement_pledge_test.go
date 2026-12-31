package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCheckConfirmPledges(t *testing.T) {
	roles := []string{"representative", "cook"}
	cases := []struct {
		name     string
		pledges  []ConfirmPledge
		roles    []string
		want     error
		wantRole []string
	}{
		{"空は宣誓なし", nil, roles, nil, nil},
		{"役割の順に並べ、前後の空白を除く", []ConfirmPledge{
			{Role: "cook", Statements: []string{"  衛生を守ります。 "}},
			{Role: "representative", Statements: []string{"説明しました。", "従います。"}},
		}, roles, nil, []string{"representative", "cook"}},
		{"確認の役割にない宣誓", []ConfirmPledge{{Role: "seller", Statements: []string{"販売します。"}}}, roles, ErrRequirementInvalid, nil},
		{"役割が重複", []ConfirmPledge{{Role: "cook", Statements: []string{"a"}}, {Role: "cook", Statements: []string{"b"}}}, roles, ErrRequirementInvalid, nil},
		{"文がない役割", []ConfirmPledge{{Role: "cook", Statements: nil}}, roles, ErrRequirementInvalid, nil},
		{"文が十一個", []ConfirmPledge{{Role: "cook", Statements: manyStatements(11)}}, roles, ErrRequirementInvalid, nil},
		{"文が十個は通る", []ConfirmPledge{{Role: "cook", Statements: manyStatements(10)}}, roles, nil, []string{"cook"}},
		{"空白だけの文", []ConfirmPledge{{Role: "cook", Statements: []string{" \t "}}}, roles, ErrRequirementInvalid, nil},
		{"千一字", []ConfirmPledge{{Role: "cook", Statements: []string{strings.Repeat("字", 1001)}}}, roles, ErrRequirementInvalid, nil},
		{"千字は通る", []ConfirmPledge{{Role: "cook", Statements: []string{strings.Repeat("字", 1000)}}}, roles, nil, []string{"cook"}},
		{"同じ役割の中で同じ文（空白の違いを含む）", []ConfirmPledge{{Role: "cook", Statements: []string{"a", " a "}}}, roles, ErrRequirementInvalid, nil},
		{"役割が空のときは宣誓もない", []ConfirmPledge{{Role: "cook", Statements: []string{"a"}}}, nil, ErrRequirementInvalid, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := CheckConfirmPledges(c.pledges, c.roles)
			if !errors.Is(err, c.want) && err != c.want {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if c.want != nil {
				return
			}
			if got == nil {
				t.Fatal("nil ではなく空の並びを返すはず")
			}
			var names []string
			for _, p := range got {
				names = append(names, p.Role)
			}
			if !slices.Equal(names, c.wantRole) {
				t.Fatalf("役割 = %v, want %v", names, c.wantRole)
			}
		})
	}
}

func TestCheckConfirmPledgesKeepsNewlinesAndTrimsEnds(t *testing.T) {
	got, err := CheckConfirmPledges([]ConfirmPledge{{Role: "cook", Statements: []string{"\n一行目\n二行目\n"}}}, []string{"cook"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "一行目\n二行目"; got[0].Statements[0] != want {
		t.Fatalf("文 = %q, want %q", got[0].Statements[0], want)
	}
}

func manyStatements(n int) []string {
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, "文"+strings.Repeat("あ", i))
	}
	return out
}
