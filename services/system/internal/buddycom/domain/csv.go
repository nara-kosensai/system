package domain

import (
	"regexp"
	"strconv"
	"strings"
)

// Row は Buddycom の CSV の1行（取り込みの形）。
type Row struct {
	StudentNo   string // 数字でない ID（教員・共用アカウント）もそのまま入る（16-FR-10）
	DisplayName string
	OrgName     *string
	RoleName    *string
	Email       *string
	Password    string
}

// CSVError は行番号つきの検査の失敗。
type CSVError struct {
	Line    int
	Message string
}

// ParseResult は CSV の読み取りの結果。
type ParseResult struct {
	Accounts []Row
	// Others は数字でない ID の行の数（教員・共用アカウント）。保存する
	Others int
	// Ignored は DELETE / MOVE の行の数。無視する
	Ignored int
	Errors  []CSVError
}

var (
	useCommand  = map[string]bool{"INSERT": true, "UPDATE": true}
	skipCommand = map[string]bool{"DELETE": true, "MOVE": true}
	digitsOnly  = regexp.MustCompile(`^\d+$`)
)

// unquote は Excel が数字の前に付ける ' を外して、空白を除く。
func unquote(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "'")
	return strings.TrimSpace(s)
}

func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ParseBuddycomCSV は Buddycom の一括登録 CSV（templateVersion=4.0）を読む。列の位置はヘッダの列名で決める。
func ParseBuddycomCSV(text string) ParseResult {
	res := ParseResult{}
	required := []string{"コマンド", "ユーザーID", "ユーザー表示名", "パスワード"}
	fileError := func(line int, msg string) ParseResult {
		res.Errors = append(res.Errors, CSVError{Line: line, Message: msg})
		return res
	}

	var col map[string]int
	seen := map[string]int{}
	for _, row := range parseCSVRows(text) {
		cells, line := row.cells, row.line
		first := unquote(cell(cells, 0))
		if strings.HasPrefix(first, "#") {
			if col == nil && first == "#コマンド" {
				col = map[string]int{}
				for i, c := range cells {
					col[strings.TrimPrefix(unquote(c), "#")] = i
				}
				var missing []string
				for _, r := range required {
					if _, ok := col[r]; !ok {
						missing = append(missing, r)
					}
				}
				if len(missing) > 0 {
					return fileError(line, "ヘッダに列がありません: "+strings.Join(missing, "、"))
				}
			}
			continue
		}
		if col == nil {
			return fileError(line, "ヘッダ行（#コマンド）がありません")
		}

		get := func(name string) string {
			i, ok := col[name]
			if !ok {
				return ""
			}
			return strings.TrimSpace(cell(cells, i))
		}
		command := strings.ToUpper(get("コマンド"))
		if skipCommand[command] {
			res.Ignored++
			continue
		}
		if !useCommand[command] {
			res.Errors = append(res.Errors, CSVError{Line: line, Message: "不明なコマンド: " + get("コマンド")})
			continue
		}

		userID := unquote(get("ユーザーID"))
		if userID == "" {
			res.Errors = append(res.Errors, CSVError{Line: line, Message: "ユーザーIDが空です"})
			continue
		}
		if !digitsOnly.MatchString(userID) {
			res.Others++
		}
		before := len(res.Errors)
		displayName := get("ユーザー表示名")
		password := get("パスワード")
		if displayName == "" {
			res.Errors = append(res.Errors, CSVError{Line: line, Message: "ユーザー表示名が空です"})
		}
		if password == "" {
			res.Errors = append(res.Errors, CSVError{Line: line, Message: "パスワードが空です（Buddycom では変更なし）"})
		}
		if prev, dup := seen[userID]; dup {
			res.Errors = append(res.Errors, CSVError{Line: line, Message: "ユーザーIDが重複（" + strconv.Itoa(prev) + " 行目と同じ）: " + userID})
		} else {
			seen[userID] = line
		}
		if len(res.Errors) > before {
			continue
		}
		res.Accounts = append(res.Accounts, Row{
			StudentNo:   userID,
			DisplayName: displayName,
			OrgName:     orNil(get("組織名")),
			RoleName:    orNil(get("役職名")),
			Email:       orNil(get("メールアドレス")),
			Password:    password,
		})
	}
	if col == nil {
		return fileError(1, "ヘッダ行（#コマンド）がありません")
	}
	return res
}

func cell(cells []string, i int) string {
	if i < 0 || i >= len(cells) {
		return ""
	}
	return cells[i]
}

type csvRow struct {
	line  int
	cells []string
}

// parseCSVRows は引用符・改行入りセル・BOM に対応した最小の CSV 解析（旧 admin/csv.ts の parseCsv と同じ）。
// 各行に開始行番号を付け、全部が空白の行は読み飛ばす。
func parseCSVRows(text string) []csvRow {
	src := strings.TrimPrefix(text, "\uFEFF")
	var rows []csvRow
	var cells []string
	var cur strings.Builder
	quoted := false
	line, rowLine := 1, 1
	endRow := func() {
		cells = append(cells, cur.String())
		keep := false
		for _, c := range cells {
			if strings.TrimSpace(c) != "" {
				keep = true
				break
			}
		}
		if keep {
			rows = append(rows, csvRow{line: rowLine, cells: cells})
		}
		cells = nil
		cur.Reset()
	}
	for i := 0; i < len(src); i++ {
		ch := src[i]
		switch {
		case quoted:
			if ch == '"' && i+1 < len(src) && src[i+1] == '"' {
				cur.WriteByte('"')
				i++
			} else if ch == '"' {
				quoted = false
			} else {
				if ch == '\n' {
					line++
				}
				cur.WriteByte(ch)
			}
		case ch == '"':
			quoted = true
		case ch == ',':
			cells = append(cells, cur.String())
			cur.Reset()
		case ch == '\n' || ch == '\r':
			if ch == '\r' && i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			endRow()
			line++
			rowLine = line
		default:
			cur.WriteByte(ch)
		}
	}
	endRow()
	return rows
}
