package domain

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// joinSegments は部分をつないだ本文を返す。
func joinSegments(segs []Segment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

func TestAttribute(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	tests := []struct {
		name string
		prev []Segment
		next string
		by   uuid.UUID
		want []Segment
	}{
		{
			name: "空から書く",
			prev: nil, next: "金額", by: a,
			want: []Segment{{a, "金額"}},
		},
		{
			name: "同じなら変わらない",
			prev: []Segment{{a, "金額"}, {b, "を直す"}}, next: "金額を直す", by: c,
			want: []Segment{{a, "金額"}, {b, "を直す"}},
		},
		{
			name: "末尾の追加は書いた人",
			prev: []Segment{{a, "金額"}}, next: "金額を直す", by: b,
			want: []Segment{{a, "金額"}, {b, "を直す"}},
		},
		{
			name: "途中の挿入は挿入した人",
			prev: []Segment{{a, "金額を直す"}}, next: "金額を至急直す", by: b,
			want: []Segment{{a, "金額を"}, {b, "至急"}, {a, "直す"}},
		},
		{
			name: "先頭の追加",
			prev: []Segment{{a, "直す"}}, next: "すぐ直す", by: b,
			want: []Segment{{b, "すぐ"}, {a, "直す"}},
		},
		{
			name: "削除は消えた部分の人の文字を残さない",
			prev: []Segment{{a, "金額を"}, {b, "至急"}, {a, "直す"}}, next: "金額を直す", by: c,
			want: []Segment{{a, "金額を直す"}},
		},
		{
			name: "置き換えは置き換えた人",
			prev: []Segment{{a, "金額を"}, {b, "直す"}}, next: "金額を見る", by: c,
			want: []Segment{{a, "金額を"}, {c, "見る"}},
		},
		{
			name: "全部消すと空",
			prev: []Segment{{a, "金額"}}, next: "", by: b,
			want: nil,
		},
		{
			name: "絵文字は一文字として扱う",
			prev: []Segment{{a, "良い👍です"}}, next: "良い🎉です", by: b,
			want: []Segment{{a, "良い"}, {b, "🎉"}, {a, "です"}},
		},
		{
			name: "別の人の交互の編集",
			prev: []Segment{{a, "ABC"}}, next: "AXBYC", by: b,
			want: []Segment{{a, "A"}, {b, "X"}, {a, "B"}, {b, "Y"}, {a, "C"}},
		},
		{
			name: "同じ人が続けて書けば一つにまとまる",
			prev: []Segment{{a, "ab"}}, next: "abcd", by: a,
			want: []Segment{{a, "abcd"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Attribute(tt.prev, tt.next, tt.by)
			if joinSegments(got) != tt.next {
				t.Fatalf("つないだ本文が一致しない: %q, want %q", joinSegments(got), tt.next)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("部分の数: got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("部分 %d: got %v, want %v", i, got[i], tt.want[i])
				}
			}
			for i := 1; i < len(got); i++ {
				if got[i].PersonID == got[i-1].PersonID {
					t.Fatalf("隣り合う同じ人がまとまっていない: %v", got)
				}
				if got[i].Text == "" {
					t.Fatalf("空の部分がある: %v", got)
				}
			}
		})
	}
}

func TestAttributeLargeFallsBackToAuthor(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	prev := []Segment{{a, strings.Repeat("x", 3000)}}
	next := strings.Repeat("y", 3000) + "x"
	got := Attribute(prev, next, b)
	if joinSegments(got) != next {
		t.Fatal("つないだ本文が一致しない")
	}
	if len(got) != 2 || got[0].PersonID != b || got[1].PersonID != a {
		// 頭と尻の共通部分（末尾の x）は前の人のまま残る
		t.Fatalf("積が大きいときの扱いが違う: %d 部分", len(got))
	}
}
