package domain

import (
	"strings"
	"testing"
	"time"
)

// 旧 Hono の csv.test.ts と logic.test.ts（activationOf）の写し。

var testDepts = []DeptRef{{ID: 1, Name: "総務部"}, {ID: 2, Name: "模擬店部"}}

const csvHeader = "email,name,is_admin,target_hours,max_hours,departments\n"

func parseBody(body string) ([]UserInput, []CSVError) {
	return ParseUserCSV(csvHeader+body, testDepts, nil)
}

func TestParseCSVQuotesBOMAndCRLF(t *testing.T) {
	rows := parseCSV("\uFEFFa,b\r\n\"x,1\",\"y\n\"\"z\"\"\"\r\n")
	if len(rows) != 2 || rows[0].cells[1] != "b" || rows[1].cells[0] != "x,1" || rows[1].cells[1] != "y\n\"z\"" {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[1].line != 2 {
		t.Errorf("line of row 2 = %d", rows[1].line)
	}
}

func TestParseValidRow(t *testing.T) {
	users, errs := parseBody("A@Example.test,山田,true,7.5,10,総務部|模擬店部:no\n")
	if len(errs) != 0 || len(users) != 1 {
		t.Fatalf("errs=%v users=%v", errs, users)
	}
	u := users[0]
	if u.Email != "a@example.test" || u.Name != "山田" || !u.IsAdmin || *u.TargetMinutes != 450 || *u.MaxMinutes != 600 {
		t.Fatalf("user = %+v", u)
	}
	if len(u.Roles) != 2 || u.Roles[0].DepartmentID != 1 || !u.Roles[0].RequiresAvailability || u.Roles[0].Kind != "general" ||
		u.Roles[1].DepartmentID != 2 || u.Roles[1].RequiresAvailability {
		t.Fatalf("roles = %+v", u.Roles)
	}
}

func TestParseOptionalColumnsBlank(t *testing.T) {
	users, errs := ParseUserCSV("email,name\nb@example.test,佐藤\n", testDepts, nil)
	if len(errs) != 0 || len(users) != 1 || users[0].IsAdmin || users[0].TargetMinutes != nil || len(users[0].Roles) != 0 {
		t.Fatalf("errs=%v users=%+v", errs, users)
	}
}

func TestParseReportsErrorsWithLines(t *testing.T) {
	users, errs := parseBody(strings.Join([]string{
		"a@example.test,A,,,,総務部",
		"a@example.test,A2,,,,",
		"bad,B,,,,",
		"c@example.test,,,,,",
		"d@example.test,D,maybe,,,",
		"e@example.test,E,,10,5,",
		"f@example.test,F,,x,,",
		"g@example.test,G,,,,存在しない部",
		"h@example.test,H,,,,総務部|総務部",
	}, "\n"))
	if len(users) != 1 {
		t.Fatalf("users = %d", len(users))
	}
	var lines []int
	for _, e := range errs {
		lines = append(lines, e.Line)
	}
	want := []int{3, 4, 5, 6, 7, 8, 9, 10}
	if len(lines) != len(want) {
		t.Fatalf("error lines = %v, want %v (%+v)", lines, want, errs)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("error lines = %v, want %v", lines, want)
		}
	}
	if !strings.Contains(errs[0].Message, "重複") {
		t.Errorf("first message = %q", errs[0].Message)
	}
}

func TestParseMissingHeaderColumn(t *testing.T) {
	_, errs := ParseUserCSV("name\nA\n", testDepts, nil)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "email") {
		t.Fatalf("errs = %+v", errs)
	}
	_, errs = ParseUserCSV("", testDepts, nil)
	if len(errs) != 1 {
		t.Fatalf("empty errs = %+v", errs)
	}
}

func TestParseManagerRolesAndNoInput(t *testing.T) {
	users, errs := parseBody(strings.Join([]string{
		"a@example.test,部長,,6,8,総務部:mgr",
		"b@example.test,兼務,,6,8,総務部:mgr|模擬店部",
		"c@example.test,一般,,,,総務部:no",
	}, "\n"))
	if len(errs) != 0 {
		t.Fatalf("errs = %+v", errs)
	}
	if u := users[0]; *u.TargetMinutes != 360 || len(u.Roles) != 1 || u.Roles[0].Kind != "manager" || !u.Roles[0].RequiresAvailability {
		t.Fatalf("manager user = %+v", u)
	}
	if u := users[1]; len(u.Roles) != 2 || u.Roles[1].Kind != "general" || !u.Roles[1].RequiresAvailability {
		t.Fatalf("dual user = %+v", u.Roles)
	}
	if r := users[2].Roles; len(r) != 1 || r[0].RequiresAvailability {
		t.Fatalf("no-input roles = %+v", r)
	}
}

func TestParsePositionAfterMgr(t *testing.T) {
	users, errs := parseBody(strings.Join([]string{
		"a@example.test,A,,,,総務部:mgr:部長",
		"b@example.test,B,,,,総務部:mgr: 副部長 |模擬店部:mgr",
		"c@example.test,C,,,,総務部:mgr:",
	}, "\n"))
	if len(errs) != 0 {
		t.Fatalf("errs = %+v", errs)
	}
	if p := users[0].Roles[0].Position; p == nil || *p != "部長" {
		t.Errorf("position a = %v", p)
	}
	if p := users[1].Roles[0].Position; p == nil || *p != "副部長" {
		t.Errorf("position b = %v", p)
	}
	if users[1].Roles[1].Position != nil || users[2].Roles[0].Position != nil {
		t.Errorf("empty positions should be nil")
	}
}

func TestParseRejectsLongPositionNamesAndEmails(t *testing.T) {
	_, errs := parseBody("a@example.test,A,,,,総務部:mgr:" + strings.Repeat("あ", 51))
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "50文字") {
		t.Fatalf("position errs = %+v", errs)
	}
	_, errs = parseBody("a@example.test," + strings.Repeat("あ", 101) + ",,,,")
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "100文字") {
		t.Fatalf("name errs = %+v", errs)
	}
	_, errs = parseBody(strings.Repeat("a", 250) + "@example.test,A,,,,")
	found := false
	for _, e := range errs {
		found = found || strings.Contains(e.Message, "長すぎ")
	}
	if !found {
		t.Fatalf("email errs = %+v", errs)
	}
}

func TestParseCountsNameLengthInUTF16(t *testing.T) {
	// 𠀀（非 BMP）は JavaScript では2文字。50 字の 𠀀 は 100 単位で、名前の上限（100）ちょうど
	name := strings.Repeat("𠀀", 50)
	if _, errs := parseBody("a@example.test," + name + ",,,,"); len(errs) != 0 {
		t.Fatalf("100 units should pass: %+v", errs)
	}
	if _, errs := parseBody("a@example.test," + name + "あ,,,,"); len(errs) == 0 {
		t.Fatal("101 units should fail")
	}
}

func TestJSNumberLikeNumber(t *testing.T) {
	cases := map[string]struct {
		v  float64
		ok bool
	}{"7.5": {7.5, true}, " 8 ": {8, true}, "0x10": {16, true}, "1e2": {100, true}, ".5": {0.5, true},
		"Infinity": {0, false}, "NaN": {0, false}, "inf": {0, false}, "1_000": {0, false}, "0x1p3": {0, false}}
	for in, want := range cases {
		v, ok := jsNumber(in)
		if ok != want.ok || (ok && v != want.v) {
			t.Errorf("jsNumber(%q) = %v,%v want %v,%v", in, v, ok, want.v, want.ok)
		}
	}
}

func TestCheckUserRules(t *testing.T) {
	ok := func(in UserInput) bool { _, good := CheckUser(in); return good }
	base := UserInput{Email: " A@Example.test ", Name: " 山田 ", Roles: []UserRole{{DepartmentID: 1, Kind: "general"}}}
	if out, good := CheckUser(base); !good || out.Email != "a@example.test" || out.Name != "山田" {
		t.Fatalf("base = %+v %v", out, good)
	}
	if ok(UserInput{Email: "bad", Name: "x"}) || ok(UserInput{Email: "a@example.test", Name: " "}) {
		t.Error("bad email or name should fail")
	}
	n := func(v int) *int { return &v }
	if ok(UserInput{Email: "a@example.test", Name: "x", TargetMinutes: n(10), MaxMinutes: n(5)}) {
		t.Error("max < target should fail")
	}
	if ok(UserInput{Email: "a@example.test", Name: "x", Roles: []UserRole{{DepartmentID: 1, Kind: "general"}, {DepartmentID: 1, Kind: "general"}}}) {
		t.Error("duplicate department should fail")
	}
	if ok(UserInput{Email: "a@example.test", Name: "x", Roles: []UserRole{{DepartmentID: 1, Kind: "boss"}}}) {
		t.Error("bad kind should fail")
	}
}

func TestActivationOf(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	at := func(h int) *time.Time { t := now.Add(time.Duration(h) * time.Hour); return &t }
	if s := ActivationOf(false, false, nil, []*time.Time{nil, nil}, now); s.Status != "inactive" || s.Via != "" || s.At != nil {
		t.Errorf("inactive = %+v", s)
	}
	if s := ActivationOf(false, false, at(-1), nil, now); s.Status != "active" || s.Via != "user" {
		t.Errorf("own past = %+v", s)
	}
	if s := ActivationOf(false, false, at(0), nil, now); s.Status != "active" {
		t.Errorf("own == now = %+v", s)
	}
	if s := ActivationOf(false, false, at(2), nil, now); s.Status != "reserved" || s.At == nil || !s.At.Equal(*at(2)) {
		t.Errorf("reserved = %+v", s)
	}
	if s := ActivationOf(false, false, nil, []*time.Time{nil, at(-5)}, now); s.Status != "active" || s.Via != "department" {
		t.Errorf("dept = %+v", s)
	}
	if s := ActivationOf(false, false, nil, []*time.Time{at(3), nil}, now); s.Status != "reserved" || !s.At.Equal(*at(3)) {
		t.Errorf("dept reserved = %+v", s)
	}
	if s := ActivationOf(false, false, at(-1), []*time.Time{at(-9)}, now); s.Via != "user" {
		t.Errorf("user before dept = %+v", s)
	}
	if s := ActivationOf(false, false, at(5), []*time.Time{at(2)}, now); !s.At.Equal(*at(2)) {
		t.Errorf("earliest reserved = %+v", s)
	}
	if s := ActivationOf(false, true, at(5), []*time.Time{at(3)}, now); s.Status != "active" || s.Via != "manager" {
		t.Errorf("manager = %+v", s)
	}
	if s := ActivationOf(true, false, nil, nil, now); s.Status != "active" || s.Via != "admin" {
		t.Errorf("admin = %+v", s)
	}
}
