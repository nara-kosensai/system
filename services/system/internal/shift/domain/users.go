package domain

// 利用者（旧 users）・役職・有効化の規則。旧 Hono の admin の zod（userSchema）・roles.ts・csv.ts・activation の logic.ts の写し。
// 文字数は JavaScript と同じ UTF-16 単位で数え、前後の空白は JavaScript の trim と同じものを落とす。

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 利用者の管理の失敗。HTTP の出し分けは app 層が行う（旧 Hono の応答の code と同じ）。
var (
	ErrEmailTaken       = errors.New("shift: email taken")
	ErrStudentNoTaken   = errors.New("shift: student no taken")
	ErrUnknownUnit      = errors.New("shift: unknown unit")
	ErrCannotDemoteSelf = errors.New("shift: cannot demote self")
	ErrCannotDeleteSelf = errors.New("shift: cannot delete self")
)

// UserRole は利用者の役職（旧 user_roles）。Kind は "general"（一般）か "manager"（幹部）。
type UserRole struct {
	DepartmentID         int
	RequiresAvailability bool
	Kind                 string
	Position             *string
	UnitID               *int
}

// UserGroup は執行部・放送部の所属（役職つき。ユーザー画面で付ける）。高実は部門の所属で決まり、ここには入らない。
type UserGroup struct {
	Code  string
	Title string
}

// UserGroupCodes は利用者に付けられる所属の code（並びは表示の順）
var UserGroupCodes = []string{"executive", "broadcast"}

// UserGroupTitleMax は所属の役職の長さの上限（文字）
const UserGroupTitleMax = 100

// UserInput は利用者の入力（作る・変える・取り込む）。
type UserInput struct {
	Email         string
	Name          string
	IsAdmin       bool
	TargetMinutes *int
	MaxMinutes    *int
	Roles         []UserRole
	// Groups は所属。GroupsSet が偽なら変えない（CSV の取り込みなど）。真なら、Groups で置き換える
	Groups    []UserGroup
	GroupsSet bool
}

// User は登録済みの利用者（旧 AdminUser）。
type User struct {
	ID int
	// PersonID は person の ID（アイコンの写真を引くのに使う。なければ nil。domain は uuid を import しない）
	PersonID *[16]byte
	UserInput
}

// DeptRef と UnitRef は CSV の部門名・課班名を引くための、部門と課・班の名前と ID。
type DeptRef struct {
	ID   int
	Name string
}

type UnitRef struct {
	ID           int
	DepartmentID int
	Name         string
}

// CSVError は CSV の1行の誤り（旧 CsvError）。
type CSVError struct {
	Line    int
	Message string
}

// UTF16Len は JavaScript の文字数（UTF-16 単位）。
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// JSTrim は JavaScript の trim と同じ空白を落とす。
func JSTrim(s string) string { return strings.TrimFunc(s, jsSpace) }

// jsWhitespaceClass は JavaScript の正規表現の \s と同じ文字の集合（正規表現の文字クラスの中身）。
const jsWhitespaceClass = `\t\n\x{0B}\x{0C}\r \x{A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}`

// emailPattern は zod（v4）の email の検査と同じ。
var emailPattern = regexp.MustCompile(`^(?:[A-Za-z0-9_'+\-]+\.)*[A-Za-z0-9_'+\-]*[A-Za-z0-9_+-]@(?:[A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}$`)

// csvEmailPattern は CSV のメールの検査（空白と @ を含まない形）。
var csvEmailPattern = regexp.MustCompile(`^[^` + jsWhitespaceClass + `@]+@[^` + jsWhitespaceClass + `@]+\.[^` + jsWhitespaceClass + `@]+$`)

// mgrPattern は幹部の区分（旧 /^(.*?):mgr(?::(.*))?$/。JavaScript の . は改行の文字を除く）。
var mgrPattern = regexp.MustCompile(`^([^\n\r\x{2028}\x{2029}]*?):mgr(?::([^\n\r\x{2028}\x{2029}]*))?$`)

// studentEmailPattern は学籍番号を取り出す形（buddycom の規則と同じ）。
var studentEmailPattern = regexp.MustCompile(`(?i)^[a-z]+(\d+)@nara\.kosen-ac\.jp$`)

// ValidEmail はメールを trim・小文字にして検める（旧 zod の trim・toLowerCase・email・max(254)）。
func ValidEmail(s string) (string, bool) {
	e := strings.ToLower(JSTrim(s))
	return e, emailPattern.MatchString(e) && UTF16Len(e) <= 254
}

// ValidUserName は名前を trim して 1〜100 文字か検める。
func ValidUserName(s string) (string, bool) {
	t := JSTrim(s)
	n := UTF16Len(t)
	return t, n >= 1 && n <= 100
}

// StudentNoFromEmail はメールから学籍番号を取り出す（`I11401@…` → `11401`）。取り出せなければ ok=false。
func StudentNoFromEmail(email string) (string, bool) {
	m := studentEmailPattern.FindStringSubmatch(JSTrim(email))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// NormalizeUser は役職の整えを行う（旧 normalizeUserInput）。幹部のポジションは trim して、空なら無し。一般役職は無し。
func NormalizeUser(in UserInput) UserInput {
	roles := make([]UserRole, 0, len(in.Roles))
	for _, r := range in.Roles {
		if r.Kind == "manager" {
			r.Position = trimmedOrNil(r.Position)
		} else {
			r.Position = nil
		}
		roles = append(roles, r)
	}
	in.Roles = roles
	return in
}

func trimmedOrNil(p *string) *string {
	if p == nil {
		return nil
	}
	t := JSTrim(*p)
	if t == "" {
		return nil
	}
	return &t
}

// CheckUser は JSON の利用者の入力を検めて整える（旧 userSchema）。役職の区分は general か manager、
// ポジションは trim して 50 文字以内、部門は重複させない、目標と上限は 0 以上で、両方あれば上限が目標以上。
// 役職の課・班が部門のものかは、呼び出し側が確かめる。
func CheckUser(in UserInput) (UserInput, bool) {
	email, ok := ValidEmail(in.Email)
	if !ok {
		return UserInput{}, false
	}
	name, ok := ValidUserName(in.Name)
	if !ok {
		return UserInput{}, false
	}
	if (in.TargetMinutes != nil && *in.TargetMinutes < 0) || (in.MaxMinutes != nil && *in.MaxMinutes < 0) {
		return UserInput{}, false
	}
	if in.TargetMinutes != nil && in.MaxMinutes != nil && *in.MaxMinutes < *in.TargetMinutes {
		return UserInput{}, false
	}
	groups, ok := checkGroups(in.Groups)
	if !ok {
		return UserInput{}, false
	}
	seen := map[int]bool{}
	roles := make([]UserRole, 0, len(in.Roles))
	for _, r := range in.Roles {
		if r.Kind != "general" && r.Kind != "manager" {
			return UserInput{}, false
		}
		if r.Position != nil {
			t := JSTrim(*r.Position)
			if UTF16Len(t) > 50 {
				return UserInput{}, false
			}
			r.Position = &t
		}
		if seen[r.DepartmentID] {
			return UserInput{}, false
		}
		seen[r.DepartmentID] = true
		roles = append(roles, r)
	}
	return NormalizeUser(UserInput{Email: email, Name: name, IsAdmin: in.IsAdmin,
		TargetMinutes: in.TargetMinutes, MaxMinutes: in.MaxMinutes, Roles: roles,
		Groups: groups, GroupsSet: in.GroupsSet}), true
}

// checkGroups は所属を検める。code は執行部か放送部で、重複させない。役職は前後の空白を除き、空なら「一般」、100 文字以内。
// 並びは code の順（UserGroupCodes）。
func checkGroups(gs []UserGroup) ([]UserGroup, bool) {
	byCode := map[string]UserGroup{}
	for _, g := range gs {
		if !slices.Contains(UserGroupCodes, g.Code) {
			return nil, false
		}
		if _, dup := byCode[g.Code]; dup {
			return nil, false
		}
		title := JSTrim(g.Title)
		if title == "" {
			title = "一般"
		}
		if utf8.RuneCountInString(title) > UserGroupTitleMax {
			return nil, false
		}
		byCode[g.Code] = UserGroup{Code: g.Code, Title: title}
	}
	out := []UserGroup{}
	for _, code := range UserGroupCodes {
		if g, ok := byCode[code]; ok {
			out = append(out, g)
		}
	}
	return out, true
}

// ActivationState は有効化の状態（旧 ActivationState）。Via は admin・manager・user・department のどれか（なければ空）。
type ActivationState struct {
	Status string // active・reserved・inactive
	Via    string
	At     *time.Time
}

// ActivationOf はアカウントが有効（ログインできる）かを決める（旧 activationOf）。
// 管理者と幹部は常に有効。個人か所属部門の有効になる日時が過ぎていれば有効。予約中は、いちばん早い日時を返す。
func ActivationOf(isAdmin, isManager bool, own *time.Time, deptActivations []*time.Time, now time.Time) ActivationState {
	if isAdmin {
		return ActivationState{Status: "active", Via: "admin"}
	}
	if isManager {
		return ActivationState{Status: "active", Via: "manager"}
	}
	if own != nil && !own.After(now) {
		return ActivationState{Status: "active", Via: "user", At: own}
	}
	var depts []time.Time
	for _, d := range deptActivations {
		if d != nil {
			depts = append(depts, *d)
		}
	}
	var deptPast *time.Time
	for i := range depts {
		d := depts[i]
		if !d.After(now) && (deptPast == nil || d.Before(*deptPast)) {
			deptPast = &d
		}
	}
	if deptPast != nil {
		return ActivationState{Status: "active", Via: "department", At: deptPast}
	}
	var future *time.Time
	consider := func(t time.Time) {
		if future == nil || t.Before(*future) {
			future = &t
		}
	}
	if own != nil {
		consider(*own)
	}
	for _, d := range depts {
		consider(d)
	}
	if future != nil {
		return ActivationState{Status: "reserved", At: future}
	}
	return ActivationState{Status: "inactive"}
}

// ParseUserCSV は利用者の CSV を読む（旧 parseUserCsv）。1行でも誤りがあれば、利用者は返さない（呼び出し側は全部か無しか）。
// ヘッダ: email,name,is_admin,target_hours,max_hours,departments（email と name は必須）。
// departments は `|` 区切り。`:no` は希望入力が不要、`:mgr` は幹部（`:mgr:` の後がポジション）。課・班は `/` で続ける。
func ParseUserCSV(text string, depts []DeptRef, units []UnitRef) ([]UserInput, []CSVError) {
	users := []UserInput{}
	rows := parseCSV(text)
	if len(rows) == 0 {
		return users, []CSVError{{Line: 1, Message: "ヘッダ行がありません"}}
	}
	header := rows[0]
	col := map[string]int{}
	for i, c := range header.cells {
		col[strings.ToLower(JSTrim(c))] = i
	}
	var errs []CSVError
	for _, required := range []string{"email", "name"} {
		if _, ok := col[required]; !ok {
			errs = append(errs, CSVError{Line: header.line, Message: "ヘッダに " + required + " 列がありません"})
		}
	}
	if len(errs) > 0 {
		return users, errs
	}
	deptByName := map[string]int{}
	for _, d := range depts {
		deptByName[d.Name] = d.ID
	}
	seen := map[string]int{}
	seenStudentNo := map[string]int{}
	get := func(cells []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(cells) {
			return ""
		}
		return JSTrim(cells[i])
	}

	for _, r := range rows[1:] {
		line, cells := r.line, r.cells
		before := len(errs)
		fail := func(msg string) { errs = append(errs, CSVError{Line: line, Message: msg}) }

		email := strings.ToLower(get(cells, "email"))
		name := get(cells, "name")
		if !csvEmailPattern.MatchString(email) {
			fail("メールアドレスが不正です: " + email)
		} else if first, dup := seen[email]; dup {
			fail(fmt.Sprintf("メールアドレスが重複しています（%d 行目と同じ）: %s", first, email))
		} else {
			seen[email] = line
			if no, ok := StudentNoFromEmail(email); ok {
				if first, dup := seenStudentNo[no]; dup {
					fail(fmt.Sprintf("学籍番号が重複しています（%d 行目と同じ）: %s", first, no))
				} else {
					seenStudentNo[no] = line
				}
			}
		}
		if name == "" {
			fail("name が空です")
		} else if UTF16Len(name) > 100 {
			fail("name は100文字以内にしてください")
		}
		if UTF16Len(email) > 254 {
			fail("メールアドレスが長すぎます")
		}

		adminCell := strings.ToLower(get(cells, "is_admin"))
		if !csvTrue[adminCell] && !csvFalse[adminCell] {
			fail("is_admin が不正です: " + adminCell)
		}

		hours := func(colName string) *int {
			v := get(cells, colName)
			if v == "" {
				return nil
			}
			n, ok := jsNumber(v)
			// JavaScript の Math.round（.5 は大きい方へ）。DB の整数の範囲を超えるものは不正として扱う
			minutes := math.Floor(n*60 + 0.5)
			if !ok || n < 0 || minutes > math.MaxInt32 {
				fail(colName + " が不正です: " + v)
				return nil
			}
			m := int(minutes)
			return &m
		}
		targetMinutes := hours("target_hours")
		maxMinutes := hours("max_hours")
		if targetMinutes != nil && maxMinutes != nil && *maxMinutes < *targetMinutes {
			fail("max_hours が target_hours より小さいです")
		}

		var roles []UserRole
		for _, token := range strings.Split(get(cells, "departments"), "|") {
			token = JSTrim(token)
			if token == "" {
				continue
			}
			mgr := mgrPattern.FindStringSubmatch(token)
			manager := mgr != nil
			noInput := !manager && strings.HasSuffix(token, ":no")
			place := token
			switch {
			case manager:
				place = JSTrim(mgr[1])
			case noInput:
				place = JSTrim(token[:len(token)-3])
			}
			deptName := place
			var unitName *string
			if slash := strings.Index(place, "/"); slash >= 0 {
				deptName = place[:slash]
				u := JSTrim(place[slash+1:])
				unitName = &u
			}
			deptName = JSTrim(deptName)
			position := ""
			if manager {
				position = JSTrim(mgr[2])
			}
			if UTF16Len(position) > 50 {
				fail("ポジションは50文字以内にしてください: " + deptName)
			}
			deptID, deptFound := deptByName[deptName]
			var unitID *int
			unitFound := true
			if unitName != nil {
				unitFound = false
				for _, u := range units {
					if u.DepartmentID == deptID && deptFound && u.Name == *unitName {
						id := u.ID
						unitID, unitFound = &id, true
						break
					}
				}
			}
			kind := "general"
			if manager {
				kind = "manager"
			}
			var pos *string
			if position != "" {
				pos = &position
			}
			switch {
			case !deptFound:
				fail("未知の部門です: " + deptName)
			case !unitFound:
				fail(deptName + "に「" + *unitName + "」という課・班はありません")
			case hasDeptRole(roles, deptID):
				fail("部門が重複しています: " + deptName)
			default:
				roles = append(roles, UserRole{DepartmentID: deptID, RequiresAvailability: !noInput,
					Kind: kind, Position: pos, UnitID: unitID})
			}
		}

		if len(errs) == before {
			users = append(users, NormalizeUser(UserInput{Email: email, Name: name, IsAdmin: csvTrue[adminCell],
				TargetMinutes: targetMinutes, MaxMinutes: maxMinutes, Roles: roles}))
		}
	}
	return users, errs
}

var (
	csvTrue  = map[string]bool{"1": true, "true": true, "yes": true, "y": true, "○": true}
	csvFalse = map[string]bool{"": true, "0": true, "false": true, "no": true, "n": true}
)

func hasDeptRole(roles []UserRole, deptID int) bool {
	for _, r := range roles {
		if r.DepartmentID == deptID {
			return true
		}
	}
	return false
}
