package domain

import (
	"regexp"
	"strconv"
	"strings"
)

// csvRow は CSV の1行（開始行番号つき）。
type csvRow struct {
	line  int
	cells []string
}

// parseCSV は引用符・改行入りセル・BOM に対応した最小の CSV 解析（旧 parseCsv）。
// 行の番号は、その行が始まる行。空白だけの行は読まない。
func parseCSV(text string) []csvRow {
	src := []rune(strings.TrimPrefix(text, "\uFEFF"))
	var rows []csvRow
	var cells []string
	var cell strings.Builder
	quoted := false
	line, rowLine := 1, 1
	endRow := func() {
		cells = append(cells, cell.String())
		if anyNonBlank(cells) {
			rows = append(rows, csvRow{line: rowLine, cells: cells})
		}
		cells = nil
		cell.Reset()
	}
	for i := 0; i < len(src); i++ {
		ch := src[i]
		switch {
		case quoted:
			if ch == '"' && i+1 < len(src) && src[i+1] == '"' {
				cell.WriteRune('"')
				i++
			} else if ch == '"' {
				quoted = false
			} else {
				if ch == '\n' {
					line++
				}
				cell.WriteRune(ch)
			}
		case ch == '"':
			quoted = true
		case ch == ',':
			cells = append(cells, cell.String())
			cell.Reset()
		case ch == '\n' || ch == '\r':
			if ch == '\r' && i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			endRow()
			line++
			rowLine = line
		default:
			cell.WriteRune(ch)
		}
	}
	endRow()
	return rows
}

func anyNonBlank(cells []string) bool {
	for _, c := range cells {
		if JSTrim(c) != "" {
			return true
		}
	}
	return false
}

// jsNumberPattern は JavaScript の Number(文字列) が数として読む10進の形（符号・小数・指数）。
var jsNumberPattern = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

// jsNumber は JavaScript の Number(s) と同じに数を読む（前後の空白は除き、16進・8進・2進も読む）。
// 有限の数でなければ ok=false（NaN・Infinity を含む）。
func jsNumber(s string) (float64, bool) {
	s = JSTrim(s)
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			v, err := strconv.ParseUint(s[2:], base, 64)
			if err != nil {
				return 0, false
			}
			return float64(v), true
		}
	}
	if !jsNumberPattern.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
