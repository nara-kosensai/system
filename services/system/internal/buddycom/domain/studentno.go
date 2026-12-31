// Package domain は Buddycom 連携（旧 Hono の buddycom）の規則。DB を使わない。
package domain

import (
	"regexp"
	"strconv"
	"strings"
)

// LoginDomain は Buddycom のログインIDに付けるドメイン部分。
const LoginDomain = "nara-k.ac.jp"

var studentEmail = regexp.MustCompile(`(?i)^[a-z]+(\d+)@nara\.kosen-ac\.jp$`)

// StudentNoFromEmail はメールアドレスから学籍番号を取り出す（`I11401@…` → `11401`）。取り出せなければ ok=false。
func StudentNoFromEmail(email string) (string, bool) {
	m := studentEmail.FindStringSubmatch(strings.TrimSpace(email))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// AccountKey はアカウントの保存キー。学籍番号が取れない人（教員など）は、ユーザーIDから決める。
// この場合ログインIDは手動指定が必須。
func AccountKey(userID int, email string) string {
	if no, ok := StudentNoFromEmail(email); ok {
		return no
	}
	return "user-" + strconv.Itoa(userID)
}

// LoginID はログインIDを決める。手動の指定が空なら学籍番号から作る。
func LoginID(studentNo, manual string) string {
	if manual != "" {
		return manual
	}
	return studentNo + "@" + LoginDomain
}
