package domain

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestCheckFormKind(t *testing.T) {
	for in, want := range map[string]string{"": "form", "form": "form", "file": "file", "custom": "custom"} {
		got, err := CheckFormKind(in)
		if err != nil || got != want {
			t.Fatalf("CheckFormKind(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := CheckFormKind("pdf"); !errors.Is(err, ErrFormKind) {
		t.Fatalf("未知の型を通した: %v", err)
	}
}

func TestCheckPrefill(t *testing.T) {
	ok := json.RawMessage(`{"type":"object","properties":{
		"org":{"type":"string","x-prefill":"organization.name"},
		"rep":{"type":"string","x-prefill":"representative.name"},
		"names":{"type":"string","x-prefill":"members.names"}}}`)
	if err := CheckPrefill(ok); err != nil {
		t.Fatalf("既知のパスを拒んだ: %v", err)
	}
	spec, err := PrefillSpec(ok)
	if err != nil || spec["org"] != "organization.name" || len(spec) != 3 {
		t.Fatalf("PrefillSpec = %v, %v", spec, err)
	}
	bad := json.RawMessage(`{"type":"object","properties":{"x":{"type":"string","x-prefill":"bank.account"}}}`)
	if err := CheckPrefill(bad); !errors.Is(err, ErrPrefillPath) {
		t.Fatalf("知らないパスを通した: %v", err)
	}
	// 文字列でない x-prefill も、知らないパスとして拒む
	num := json.RawMessage(`{"type":"object","properties":{"x":{"type":"string","x-prefill":3}}}`)
	if err := CheckPrefill(num); err == nil {
		t.Fatal("文字列でない x-prefill を通した")
	}
}

func TestCheckRespondentRoles(t *testing.T) {
	got, err := CheckRespondentRoles([]string{"performer", "performer", "member"}, "member")
	if err != nil || len(got) != 2 {
		t.Fatalf("役割の重複を除けなかった: %v %v", got, err)
	}
	if got, err := CheckRespondentRoles(nil, "member"); err != nil || got != nil {
		t.Fatalf("空は全員のはず: %v %v", got, err)
	}
	if _, err := CheckRespondentRoles([]string{"performer"}, "participation"); !errors.Is(err, ErrRequirementInvalid) {
		t.Fatalf("参加ごとに役割を付けられた: %v", err)
	}
	if _, err := CheckRespondentRoles([]string{"nobody"}, "member"); !errors.Is(err, ErrRequirementInvalid) {
		t.Fatalf("知らない役割を通した: %v", err)
	}
}
