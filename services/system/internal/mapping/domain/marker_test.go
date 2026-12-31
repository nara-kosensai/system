package domain

import (
	"strings"
	"testing"
)

func base() Input {
	return Input{Kind: "aid", Label: "救護", Lng: 135.7587, Lat: 34.648}
}

func str(s string) *string { return &s }
func num(n int) *int       { return &n }

func TestNormalize(t *testing.T) {
	ok := []struct {
		name string
		in   Input
	}{
		{"基本", base()},
		{"ラベルの空白は除く", func() Input { b := base(); b.Label = "  救護  "; return b }()},
		{"棟・階・色・持ち場", func() Input {
			b := base()
			b.BuildingID, b.Level, b.Color, b.PostID = str("honkan"), num(2), str("#ff0000"), num(3)
			return b
		}()},
		{"経度の端", func() Input { b := base(); b.Lng = -180; b.Lat = 90; return b }()},
		{"ラベル50文字（UTF-16）", func() Input { b := base(); b.Label = strings.Repeat("あ", 50); return b }()},
	}
	for _, c := range ok {
		if _, err := Normalize(c.in); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	bad := []struct {
		name string
		in   Input
	}{
		{"種類", func() Input { b := base(); b.Kind = "bomb"; return b }()},
		{"空のラベル", func() Input { b := base(); b.Label = "   "; return b }()},
		{"ラベル51文字", func() Input { b := base(); b.Label = strings.Repeat("あ", 51); return b }()},
		{"ラベルが絵文字で超える", func() Input { b := base(); b.Label = strings.Repeat("😀", 26); return b }()},
		{"緯度", func() Input { b := base(); b.Lat = 91; return b }()},
		{"経度", func() Input { b := base(); b.Lng = -180.1; return b }()},
		{"棟 41 文字", func() Input { b := base(); b.BuildingID = str(strings.Repeat("a", 41)); return b }()},
		{"階 0", func() Input { b := base(); b.Level = num(0); return b }()},
		{"階 21", func() Input { b := base(); b.Level = num(21); return b }()},
		{"色", func() Input { b := base(); b.Color = str("red"); return b }()},
	}
	for _, c := range bad {
		if _, err := Normalize(c.in); err == nil {
			t.Errorf("%s: want ErrInvalid", c.name)
		}
	}
}
