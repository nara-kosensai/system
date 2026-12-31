package domain

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// PlainText は Markdown の本文を、メールに載せる素の文にする（12-FR-36）。
// 見出し・強調・取り消し・コードの記号を外し、リンクは「文（URL）」にする。コードフェンスの中身は変えない。
// 語の中の記号（snake_case・3*4*5）と URL の中の記号は残す。
func PlainText(md string) string {
	var out []string
	fenced := false
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			out = append(out, line)
			continue
		}
		out = append(out, plainLine(line))
	}
	return strings.Join(out, "\n")
}

var (
	reHeading     = regexp.MustCompile(`^\s{0,3}#{1,6}\s+`)
	reQuote       = regexp.MustCompile(`^\s*>\s?`)
	reBullet      = regexp.MustCompile(`^(\s*)[-*+]\s+`)
	reCode        = regexp.MustCompile("`([^`]*)`")
	reImage       = regexp.MustCompile(`!\[([^\]]*)\]\(([^()\s]+)(?:\s+"[^"]*")?\)`)
	reLink        = regexp.MustCompile(`\[([^\]]*)\]\(([^()\s]+)(?:\s+"[^"]*")?\)`)
	reURL         = regexp.MustCompile(`https?://[^\s<>()（）「」、。]+`)
	reEscaped     = regexp.MustCompile("\\\\[!-/:-@\\[-`{-~]")
	reAutolink    = regexp.MustCompile(`<((?:https?|mailto|tel):[^>\s]+)>`)
	rePlaceholder = regexp.MustCompile("\x00(\\d+)\x00")
)

// plainLine は一行の見出し・引用・リストの記号を外し、文の中の記号を外す。
func plainLine(line string) string {
	line = reHeading.ReplaceAllString(line, "")
	for reQuote.MatchString(line) {
		line = reQuote.ReplaceAllString(line, "")
	}
	if m := reBullet.FindStringSubmatch(line); m != nil {
		line = m[1] + "・" + line[len(m[0]):]
	}
	return inlineText(line)
}

// inlineText は文の中の記号を外す。コード・リンクは先に仮の印にして、中の記号を触らない。
func inlineText(s string) string {
	var held []string
	hold := func(v string) string {
		held = append(held, v)
		return "\x00" + strconv.Itoa(len(held)-1) + "\x00"
	}
	s = reCode.ReplaceAllStringFunc(s, func(m string) string {
		return hold(reCode.FindStringSubmatch(m)[1])
	})
	// \ を付けた記号は、記号として読まない（見たままの編集が付ける）。URL の https\:// は、URL として読めるように先に戻す
	s = strings.ReplaceAll(s, `\://`, "://")
	s = reEscaped.ReplaceAllStringFunc(s, func(m string) string { return hold(m[1:]) })
	s = strings.ReplaceAll(strings.TrimSuffix(s, `\`), "&#x20;", " ")
	s = reAutolink.ReplaceAllString(s, "$1")
	s = reImage.ReplaceAllStringFunc(s, func(m string) string {
		g := reImage.FindStringSubmatch(m)
		return hold(linkText(stripEmphasis(g[1]), g[2]))
	})
	s = reLink.ReplaceAllStringFunc(s, func(m string) string {
		g := reLink.FindStringSubmatch(m)
		return hold(linkText(stripEmphasis(g[1]), g[2]))
	})
	s = reURL.ReplaceAllStringFunc(s, func(m string) string {
		// 末尾の強調の記号（**URL** の閉じ）は URL に含めない
		u := strings.TrimRight(m, "*_~")
		return hold(u) + m[len(u):]
	})
	s = stripEmphasis(s)
	// 仮の印の中に、もう一つの仮の印（リンクの文のコード）がありうるので、なくなるまで戻す
	for i := 0; i < 3 && strings.Contains(s, "\x00"); i++ {
		s = rePlaceholder.ReplaceAllStringFunc(s, func(m string) string {
			n, err := strconv.Atoi(m[1 : len(m)-1])
			if err != nil || n >= len(held) {
				return "" // 本文にもとから入っていた制御文字
			}
			return held[n]
		})
	}
	return s
}

// linkText はリンクの表示。文と URL が同じ（または文がない）なら URL だけ。
func linkText(text, url string) string {
	if text == "" || text == url {
		return url
	}
	return text + "（" + url + "）"
}

// stripEmphasis は強調（* _）と取り消し（~~）の記号を外す。
// 記号の両どなりが英数字（3*4*5・snake_case）なら語の中なので残す。空白だけに挟まれた単独の記号（2 * 3）も残す。
// 日本語の文に付いた記号（**太字**と）は外す。
func stripEmphasis(s string) string {
	r := []rune(s)
	var b strings.Builder
	for i := 0; i < len(r); {
		c := r[i]
		if c != '*' && c != '_' && c != '~' {
			b.WriteRune(c)
			i++
			continue
		}
		j := i
		for j < len(r) && r[j] == c {
			j++
		}
		n := j - i
		prev, next := ' ', ' '
		if i > 0 {
			prev = r[i-1]
		}
		if j < len(r) {
			next = r[j]
		}
		marker := (c == '~' && n == 2) || (c != '~' && n <= 3)
		inner := isASCIIAlnum(prev) && isASCIIAlnum(next)
		edge := !unicode.IsSpace(prev) || !unicode.IsSpace(next)
		if !(marker && edge && !inner) {
			b.WriteString(string(r[i:j]))
		}
		i = j
	}
	return b.String()
}

func isASCIIAlnum(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r))
}
