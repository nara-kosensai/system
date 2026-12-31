package domain

import "testing"

// Markdown をメールの素の文にする表（12-FR-36）。
func TestPlainText(t *testing.T) {
	cases := []struct{ name, md, want string }{
		{"見出しの記号", "# 見出し", "見出し"},
		{"小見出しと本文", "## 小見出し\n本文", "小見出し\n本文"},
		{"太字・斜体・取り消し", "**太字** と *斜体* と ~~取消~~", "太字 と 斜体 と 取消"},
		{"日本語に付いた強調", "**太字**です", "太字です"},
		{"コードの記号は残す", "`コード` と `a*b_c`", "コード と a*b_c"},
		{"リンクは文（URL）", "[公式サイト](https://example.test/a_b_c)", "公式サイト（https://example.test/a_b_c）"},
		{"文と URL が同じなら URL だけ", "[https://example.test](https://example.test)", "https://example.test"},
		{"画像は文（URL）", "![写真](https://example.test/p.png)", "写真（https://example.test/p.png）"},
		{"画像の文がなければ URL だけ", "![](https://example.test/p.png)", "https://example.test/p.png"},
		{"強調つきのリンクの文", "[**強調**リンク](https://example.test/x_y)", "強調リンク（https://example.test/x_y）"},
		{"コードフェンスは行を消し中身は残す", "```go\nfmt.Println(\"*x*\")\n```\n後", "fmt.Println(\"*x*\")\n後"},
		{"引用の記号", "> 引用\n> 二行目", "引用\n二行目"},
		{"リストの記号は・", "- 一\n* 二\n+ 三", "・一\n・二\n・三"},
		{"番号つきは残す", "1. 最初\n2. 次", "1. 最初\n2. 次"},
		{"語の中の記号は残す", "snake_case と 3*4*5", "snake_case と 3*4*5"},
		{"そのまま書いた URL の記号は残す", "https://example.test/_a/*b と **https://example.test/_c**", "https://example.test/_a/*b と https://example.test/_c"},
		{"本文にもとからある制御文字で落ちない", "a\x009\x00b", "ab"},
		{"エスケープした記号は記号のまま", `2\*3\*4 と \*\*そのまま\*\* と 1\. と \[x]\(y)`, "2*3*4 と **そのまま** と 1. と [x](y)"},
		{"エスケープした URL", `https\://example.test/a_b <https://example.test/c>`, "https://example.test/a_b https://example.test/c"},
		{"行末の改行の印", "一\\\n二", "一\n二"},
		{"空白に挟まれた記号は残す", "2 * 3 = 6", "2 * 3 = 6"},
	}
	for _, c := range cases {
		if got := PlainText(c.md); got != c.want {
			t.Errorf("%s: PlainText(%q) = %q, want %q", c.name, c.md, got, c.want)
		}
	}
}
