package domain

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestConfirmersMergePledgesInRoleOrder(t *testing.T) {
	rep, cook := uuid.New(), uuid.New()
	holders := map[string][]uuid.UUID{
		"representative": {rep},
		"cook":           {cook, rep},
	}
	pledges := []Pledge{
		{Role: "cook", Statements: []string{"衛生", "共通"}},
		{Role: "representative", Statements: []string{"説明", "共通"}},
	}
	list, _ := Confirmers([]string{"representative", "cook"}, holders, pledges)
	if len(list) != 2 || list[0].PersonID != rep {
		t.Fatalf("対象者 = %+v", list)
	}
	// 代表は役割の順（代表の宣誓、調理の宣誓）に合わせ、同じ文は一度だけ
	if want := []string{"説明", "共通", "衛生"}; !slices.Equal(list[0].Pledges, want) {
		t.Fatalf("代表の宣誓 = %v, want %v", list[0].Pledges, want)
	}
	if want := []string{"衛生", "共通"}; !slices.Equal(list[1].Pledges, want) {
		t.Fatalf("調理の宣誓 = %v, want %v", list[1].Pledges, want)
	}
}

func TestConfirmedNeedsEveryCurrentPledge(t *testing.T) {
	c := Confirmer{PersonID: uuid.New(), Pledges: []string{"a", "b"}}
	if Confirmed(c, []string{"a", "b"}, false) {
		t.Error("記録がなければ未確認")
	}
	if Confirmed(c, []string{"a"}, true) {
		t.Error("宣誓が一つ足りなければ未確認")
	}
	if !Confirmed(c, []string{"b", "a", "x"}, true) {
		t.Error("今の宣誓をすべて含めば確認済み（余分な文は気にしない）")
	}
	if !Confirmed(Confirmer{PersonID: uuid.New()}, nil, true) {
		t.Error("宣誓のない人は、記録があれば確認済み")
	}
}

func TestRequireAgreed(t *testing.T) {
	c := Confirmer{Pledges: []string{"a", "b"}}
	if err := RequireAgreed(c, []string{"a"}); !errors.Is(err, ErrPledgesRequired) {
		t.Fatalf("一部だけ: %v", err)
	}
	if err := RequireAgreed(c, []string{"b", "a"}); err != nil {
		t.Fatalf("全部: %v", err)
	}
	if err := RequireAgreed(Confirmer{}, nil); err != nil {
		t.Fatalf("宣誓なし: %v", err)
	}
}
