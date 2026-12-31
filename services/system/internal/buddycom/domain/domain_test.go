package domain

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"
)

// 旧 Hono の unit.test.ts・bulk.test.ts の写し（架空のデータ）。

func TestStudentNoFromEmail(t *testing.T) {
	cases := map[string]string{
		"i11401@nara.kosen-ac.jp":   "11401",
		"I9908@nara.kosen-ac.jp":    "9908",
		"ai1182@nara.kosen-ac.jp":   "1182",
		"ashihara@nara.kosen-ac.jp": "",
		"i11401@example.com":        "",
		"11401@nara.kosen-ac.jp":    "",
	}
	for email, want := range cases {
		got, ok := StudentNoFromEmail(email)
		if (want == "") == ok || got != want {
			t.Errorf("%s → %q,%v, want %q", email, got, ok, want)
		}
	}
	if LoginID("11401", "") != "11401@nara-k.ac.jp" || LoginID("11401", "x@example.test") != "x@example.test" {
		t.Errorf("LoginID")
	}
	if AccountKey(7, "ashihara@nara.kosen-ac.jp") != "user-7" {
		t.Errorf("AccountKey fallback")
	}
}

const buddyCSV = "\uFEFF#templateVersion=4.0\n# コメント行\n" +
	"#コマンド,階層ID,ユーザーID,ユーザー表示名,パスワード,組織名,役職名,電話番号,メールアドレス,templateVersion,\n" +
	"UPDATE,1,10001,山田 太郎,Pass-0001,総務部警備課,委員長,,I10001@nara.kosen-ac.jp,4.0,\n" +
	"INSERT,1,'9908,鈴木 花子,\"Pa,ss\"\"2\",,,,,4.0,\n" +
	"UPDATE,1,teacher1,先生,pw,,,,teacher1@nara-k.ac.jp,4.0,\n" +
	"UPDATE,1,kosensai1,共用,pw,,,,,4.0,\n" +
	"DELETE,1,10002,消す人,,,,,,4.0,\n" +
	"MOVE,1,10003,移す人,,,,,,4.0,\n"

func TestParseBuddycomCSV(t *testing.T) {
	r := ParseBuddycomCSV(buddyCSV)
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %v", r.Errors)
	}
	if len(r.Accounts) != 4 {
		t.Fatalf("accounts = %d, want 4 (teacher and shared rows are kept)", len(r.Accounts))
	}
	a := r.Accounts[0]
	if a.StudentNo != "10001" || a.DisplayName != "山田 太郎" || *a.OrgName != "総務部警備課" || *a.RoleName != "委員長" || *a.Email != "I10001@nara.kosen-ac.jp" || a.Password != "Pass-0001" {
		t.Errorf("row 0 = %+v", a)
	}
	b := r.Accounts[1]
	if b.StudentNo != "9908" || b.OrgName != nil || b.RoleName != nil || b.Email != nil || b.Password != `Pa,ss"2` {
		t.Errorf("row 1 = %+v", b)
	}
	if r.Accounts[2].StudentNo != "teacher1" || r.Accounts[3].StudentNo != "kosensai1" {
		t.Errorf("teacher/shared rows = %+v", r.Accounts[2:])
	}
	if r.Others != 2 || r.Ignored != 2 {
		t.Errorf("others=%d ignored=%d", r.Others, r.Ignored)
	}
}

func TestParseColumnsByName(t *testing.T) {
	r := ParseBuddycomCSV("#コマンド,新しい列,ユーザーID,ユーザー表示名,パスワード\nUPDATE,x,10001,A,pw\n")
	if len(r.Accounts) != 1 || r.Accounts[0].StudentNo != "10001" {
		t.Errorf("accounts = %+v", r.Accounts)
	}
}

func TestParseErrorsWithLines(t *testing.T) {
	header := "#コマンド,階層ID,ユーザーID,ユーザー表示名,パスワード,組織名,役職名,電話番号,メールアドレス\n"
	r := ParseBuddycomCSV(header + "UPDATE,1,10001,A,,,,,\nUPDATE,1,10002,B,pw,,,,\nUPDATE,1,10002,C,pw,,,,\nUPDATE,1,10004,,pw,,,,\n")
	var lines []int
	for _, e := range r.Errors {
		lines = append(lines, e.Line)
	}
	if fmt.Sprint(lines) != "[2 4 5]" {
		t.Errorf("error lines = %v", lines)
	}
	if len(r.Accounts) != 1 || r.Accounts[0].StudentNo != "10002" {
		t.Errorf("accounts = %+v", r.Accounts)
	}
}

func TestParseFileErrors(t *testing.T) {
	if r := ParseBuddycomCSV("UPDATE,1,10001,A,pw\n"); len(r.Errors) != 1 {
		t.Errorf("no header = %+v", r.Errors)
	}
	if r := ParseBuddycomCSV(""); len(r.Errors) != 1 {
		t.Errorf("empty = %+v", r.Errors)
	}
	r := ParseBuddycomCSV("#コマンド,ユーザーID\nUPDATE,10001\n")
	if len(r.Errors) == 0 || !strings.Contains(r.Errors[0].Message, "パスワード") || len(r.Accounts) != 0 {
		t.Errorf("missing columns = %+v", r)
	}
}

func TestLegacyCipherCompatibleWithHono(t *testing.T) {
	// 旧 Hono の crypto.ts で作った暗号文（鍵は 0x00〜0x1f）。Go で同じ平文に戻ること
	key, _ := base64.StdEncoding.DecodeString("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	ct, _ := base64.StdEncoding.DecodeString("3H6BT0q0XZ9EY2o5Tgk35Pp4hPZgHJPTnc2rMI5cIwCTXzd14rj2NkGHOHM=")
	got, err := DecryptLegacy(key, "10001", ct)
	if err != nil || got != "Pass-0001 パス" {
		t.Fatalf("decrypt = %q, %v", got, err)
	}
	if _, err := DecryptLegacy(key, "10002", ct); err == nil {
		t.Errorf("other student number must not decrypt")
	}
	bad := append([]byte(nil), ct...)
	bad[len(bad)-1] ^= 1
	if _, err := DecryptLegacy(key, "10001", bad); err == nil {
		t.Errorf("tampered must not decrypt")
	}
	if _, err := DecryptLegacy(key, "10001", []byte{1, 2, 3}); err == nil {
		t.Errorf("short must fail")
	}
	// 往復
	enc, err := EncryptLegacy(key, "10001", "round", nil)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := DecryptLegacy(key, "10001", enc); err != nil || back != "round" {
		t.Errorf("roundtrip = %q, %v", back, err)
	}
	if ParseLegacyKey(base64.StdEncoding.EncodeToString(make([]byte, 16))) != nil || ParseLegacyKey("") != nil {
		t.Errorf("ParseLegacyKey must accept only 32 bytes")
	}
}

func TestPeriods(t *testing.T) {
	at := func(s string) *time.Time { v, _ := time.Parse(time.RFC3339, "2026-10-"+s); return &v }
	global := Period{OpensAt: at("20T00:00:00+09:00"), ClosesAt: at("30T00:00:00+09:00")}
	now := *at("25T12:00:00+09:00")
	if open, closes := Distribution(global, nil, []int{1}, now); !open || !closes.Equal(*global.ClosesAt) {
		t.Errorf("global inherited = %v %v", open, closes)
	}
	if open, _ := Distribution(Period{}, nil, []int{1}, now); open {
		t.Errorf("unset must not be open")
	}
	dept := map[int]Period{1: {OpensAt: at("26T00:00:00+09:00"), ClosesAt: at("27T00:00:00+09:00")}}
	if open, _ := Distribution(global, dept, []int{1}, now); open {
		t.Errorf("department period overrides global")
	}
	if open, _ := Distribution(global, dept, []int{2}, now); !open {
		t.Errorf("other department follows global")
	}
	if !IsOpenAt(global, *global.OpensAt) || IsOpenAt(global, *global.ClosesAt) {
		t.Errorf("start inclusive, end exclusive")
	}
	dept2 := map[int]Period{1: {OpensAt: at("01T00:00:00+09:00"), ClosesAt: at("02T00:00:00+09:00")}, 2: {OpensAt: at("24T00:00:00+09:00"), ClosesAt: at("28T00:00:00+09:00")}}
	if open, closes := Distribution(Period{}, dept2, []int{1, 2}, now); !open || !closes.Equal(*at("28T00:00:00+09:00")) {
		t.Errorf("latest close among open = %v", closes)
	}
	if StateAt(Period{}, now) != StateUnset || StateAt(Period{OpensAt: at("26T00:00:00+09:00"), ClosesAt: at("27T00:00:00+09:00")}, now) != StateBefore {
		t.Errorf("StateAt")
	}
}
