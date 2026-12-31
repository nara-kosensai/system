package domain

import (
	"errors"
	"testing"
	"time"
)

func TestCheckRequirement(t *testing.T) {
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	if err := CheckRequirement(&now, &later); err != nil {
		t.Fatalf("正しい要件を通さない: %v", err)
	}
	if err := CheckRequirement(&later, &now); !errors.Is(err, ErrRequirementInvalid) {
		t.Fatalf("締切が開始より前を通した: %v", err)
	}
}

// 要件の設定の確かめ（11-FR-10・72）: 役割は所属の役割だけ、空は既定、締切後の扱い・回答の単位は決まった値だけ。
func TestCheckRequirementSettings(t *testing.T) {
	roles, err := CheckSubmitterRoles(nil)
	if err != nil || len(roles) != 1 || roles[0] != "representative" {
		t.Fatalf("役割の既定: %v %v", roles, err)
	}
	if roles, err := CheckSubmitterRoles([]string{"cook", "cook"}); err != nil || len(roles) != 1 {
		t.Fatalf("重複は除く: %v %v", roles, err)
	}
	if _, err := CheckSubmitterRoles([]string{"principal"}); !errors.Is(err, ErrRequirementInvalid) {
		t.Fatalf("役割にないもの: %v", err)
	}
	if p, err := CheckLatePolicy(""); err != nil || p != "reject" {
		t.Fatalf("締切後の既定: %v %v", p, err)
	}
	if _, err := CheckLatePolicy("maybe"); !errors.Is(err, ErrRequirementInvalid) {
		t.Fatalf("締切後の不正: %v", err)
	}
	if s, err := CheckRespondentScope(""); err != nil || s != "participation" {
		t.Fatalf("回答の単位の既定: %v %v", s, err)
	}
	if _, err := CheckRespondentScope("club"); !errors.Is(err, ErrRequirementInvalid) {
		t.Fatalf("回答の単位の不正: %v", err)
	}
}
