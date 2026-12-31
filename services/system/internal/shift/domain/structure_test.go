package domain

import (
	"reflect"
	"testing"
	"time"
)

// 旧 Hono の admin/slots.test.ts（枠の生成・重なり）と admin/posts.test.ts（持ち場に入れるか）の写し

func jst(hhmm string) time.Time {
	t, err := time.Parse(time.RFC3339, "2026-11-01T"+hhmm+":00+09:00")
	if err != nil {
		panic(err)
	}
	return t
}

func TestTileWindows(t *testing.T) {
	cases := []struct {
		name    string
		windows []Window
		minutes int
		want    []Window
	}{
		{
			name:    "端数は枠にしない（09:00〜12:00 を 125 分で区切ると 1 枠だけ）",
			windows: []Window{{jst("09:00"), jst("12:00")}},
			minutes: 125,
			want:    []Window{{jst("09:00"), jst("11:05")}},
		},
		{
			name:    "時間帯が複数あるとそれぞれ区切る",
			windows: []Window{{jst("09:00"), jst("10:30")}, {jst("13:00"), jst("14:30")}},
			minutes: 45,
			want: []Window{
				{jst("09:00"), jst("09:45")}, {jst("09:45"), jst("10:30")},
				{jst("13:00"), jst("13:45")}, {jst("13:45"), jst("14:30")},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := TileWindows(c.windows, c.minutes); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	if n := SlotCount([]Window{{jst("09:00"), jst("12:00")}}, 125); n != 1 {
		t.Errorf("SlotCount = %d, want 1", n)
	}
}

func TestFindOverlaps(t *testing.T) {
	iv := func(post int, a, b string) Interval { return Interval{PostID: post, StartsAt: jst(a), EndsAt: jst(b)} }
	cases := []struct {
		name  string
		items []Interval
		want  [][2]int
	}{
		{"隣接や別の持ち場は重なりではない", []Interval{iv(1, "09:00", "10:00"), iv(1, "10:00", "11:00"), iv(2, "09:30", "10:30")}, nil},
		{"同じ持ち場で食い違えば重なる", []Interval{iv(1, "09:00", "10:00"), iv(1, "09:55", "11:00")}, [][2]int{{0, 1}}},
		{"並びが前後しても時刻で調べる", []Interval{iv(1, "09:55", "11:00"), iv(1, "09:00", "10:00")}, [][2]int{{1, 0}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FindOverlaps(c.items); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestIsFiveMinute(t *testing.T) {
	if !IsFiveMinute(jst("09:05")) || IsFiveMinute(time.Date(2026, 11, 1, 9, 5, 30, 0, time.UTC)) {
		t.Error("5 分の区切りの判定が違う")
	}
}

func TestPostAccess(t *testing.T) {
	open := PostScope{ID: 1, DepartmentID: 1, Restricted: false, MemberIDs: []int{}}
	closed := PostScope{ID: 2, DepartmentID: 1, Restricted: true, MemberIDs: []int{10}}
	cases := []struct {
		name  string
		post  PostScope
		user  int
		depts []int
		want  bool
	}{
		{"部門の全員が制限なしの持ち場に入れる", open, 5, []int{1}, true},
		{"別の部門の人は入れない", open, 5, []int{2}, false},
		{"別の部門の人は制限ありの持ち場にも入れない", closed, 10, []int{2}, false},
		{"制限ありの持ち場は登録メンバーだけ", closed, 10, []int{1}, true},
		{"制限ありの持ち場で、メンバー以外は入れない", closed, 5, []int{1}, false},
		{"合同の部門の人は合同の持ち場に入れる", PostScope{ID: 3, DepartmentID: 1, SharedDepartmentIDs: []int{2}, MemberIDs: []int{}}, 5, []int{2}, true},
		{"合同の部門でも、関係のない部門は入れない", PostScope{ID: 3, DepartmentID: 1, SharedDepartmentIDs: []int{2}, MemberIDs: []int{}}, 5, []int{3}, false},
		{"合同の制限ありは、合同の部門のメンバーだけ", PostScope{ID: 4, DepartmentID: 1, Restricted: true, MemberIDs: []int{10}, SharedDepartmentIDs: []int{2}}, 10, []int{2}, true},
		{"合同の制限ありで、合同の部門のメンバー以外は入れない", PostScope{ID: 4, DepartmentID: 1, Restricted: true, MemberIDs: []int{10}, SharedDepartmentIDs: []int{2}}, 5, []int{2}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CanWorkPost(c.post, c.user, c.depts); got != c.want {
				t.Errorf("CanWorkPost = %v, want %v", got, c.want)
			}
		})
	}
}

func TestValidName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"  部長 ", "部長", true},
		{"　　", "", false},        // 全角の空白だけ（trim で空になる）
		{"\uFEFF名前", "名前", true}, // BOM は JavaScript の trim が落とす
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := ValidName(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ValidName(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
	// 50 文字はよく、51 文字は駄目（絵文字は JavaScript では 2 文字として数える）
	fifty := ""
	for i := 0; i < 50; i++ {
		fifty += "あ"
	}
	if _, ok := ValidName(fifty); !ok {
		t.Error("50 文字は通るはず")
	}
	if _, ok := ValidName(fifty + "あ"); ok {
		t.Error("51 文字は通らないはず")
	}
	emoji := ""
	for i := 0; i < 25; i++ {
		emoji += "😀"
	}
	if _, ok := ValidName(emoji); !ok {
		t.Error("絵文字 25 個（JavaScript で 50）は通るはず")
	}
	if _, ok := ValidName(emoji + "😀"); ok {
		t.Error("絵文字 26 個（JavaScript で 52）は通らないはず")
	}
}

func TestNormalizePost(t *testing.T) {
	// zod の postBody の写し: 制限ありはメンバー必須（整える前で数える）・重複は除く・合同は昇順
	in := PostInput{Name: " 受付 ", Restricted: false, MemberIDs: []int{3, 1, 3}, SharedDepartmentIDs: []int{5, 2, 5}}
	got, ok := NormalizePost(in)
	if !ok || got.Name != "受付" || !reflect.DeepEqual(got.MemberIDs, []int{3, 1}) || !reflect.DeepEqual(got.SharedDepartmentIDs, []int{2, 5}) {
		t.Errorf("NormalizePost = %+v, %v", got, ok)
	}
	if _, ok := NormalizePost(PostInput{Name: "x", Restricted: true, MemberIDs: []int{}}); ok {
		t.Error("制限ありでメンバーがいなければ駄目")
	}
	if _, ok := NormalizePost(PostInput{Name: "x", MemberIDs: make([]int, 501)}); ok {
		t.Error("メンバーは 500 件まで")
	}
	if _, ok := NormalizePost(PostInput{Name: "x", SharedDepartmentIDs: make([]int, 101)}); ok {
		t.Error("合同の部門は 100 件まで")
	}
}

func TestValidSlotBody(t *testing.T) {
	ok := SlotBody{StartsAt: jst("09:00"), EndsAt: jst("10:00"), MinPeople: 0, MaxPeople: 1}
	if !ValidSlotBody(ok) {
		t.Fatal("正しい枠が通らない")
	}
	cases := map[string]SlotBody{
		"5 分の区切りでない開始": {StartsAt: time.Date(2026, 11, 1, 9, 2, 0, 0, time.FixedZone("JST", 9*3600)), EndsAt: jst("10:00"), MinPeople: 1, MaxPeople: 1},
		"終わりが始まりより前":   {StartsAt: jst("10:00"), EndsAt: jst("09:00"), MinPeople: 1, MaxPeople: 1},
		"終わりが始まりと同じ":   {StartsAt: jst("10:00"), EndsAt: jst("10:00"), MinPeople: 1, MaxPeople: 1},
		"最少人数が負":       {StartsAt: jst("09:00"), EndsAt: jst("10:00"), MinPeople: -1, MaxPeople: 1},
		"最大人数が 0":      {StartsAt: jst("09:00"), EndsAt: jst("10:00"), MinPeople: 0, MaxPeople: 0},
		"最少が最大より多い":    {StartsAt: jst("09:00"), EndsAt: jst("10:00"), MinPeople: 3, MaxPeople: 2},
	}
	for name, b := range cases {
		if ValidSlotBody(b) {
			t.Errorf("%s は駄目なはず", name)
		}
	}
}

func TestValidGenerateAndCopy(t *testing.T) {
	w := []Window{{jst("09:00"), jst("10:00")}}
	if !ValidGenerate(w, 5, 0, 1) {
		t.Error("正しい生成の入力が通らない")
	}
	bad := map[string]func() bool{
		"枠の長さが 5 の倍数でない":  func() bool { return ValidGenerate(w, 7, 0, 1) },
		"枠の長さが 5 分未満":     func() bool { return ValidGenerate(w, 0, 0, 1) },
		"枠の長さが 1440 分を超す": func() bool { return ValidGenerate(w, 1445, 0, 1) },
		"時間帯がない":          func() bool { return ValidGenerate(nil, 5, 0, 1) },
		"時間帯が 100 件を超す":   func() bool { return ValidGenerate(make([]Window, 101), 5, 0, 1) },
		"時間帯の終わりが始まりと同じ":  func() bool { return ValidGenerate([]Window{{jst("09:00"), jst("09:00")}}, 5, 0, 1) },
		"人数の順が逆":          func() bool { return ValidGenerate(w, 5, 2, 1) },
	}
	for name, f := range bad {
		if f() {
			t.Errorf("%s は駄目なはず", name)
		}
	}
	if !ValidCopy([]int{1}, []int{1, -60, 60}) {
		t.Error("正しい複製の入力が通らない")
	}
	if ValidCopy([]int{1}, []int{0}) || ValidCopy([]int{1}, []int{61}) || ValidCopy(nil, []int{1}) || ValidCopy([]int{1}, nil) {
		t.Error("複製の入力の範囲が違う")
	}
}
