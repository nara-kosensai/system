package domain

import "errors"

// Term は人の、ある年度の学年・クラス・学科（10-FR-11）。学生以外や未入力は空・0。
type Term struct {
	Grade      int // 1〜5。0 は未入力
	ClassName  string
	Department string
}

// ErrTermInvalid は学年などの値が正しくないとき。
var ErrTermInvalid = errors.New("directory: invalid grade, class, or department value")

// Validate は値の範囲を検査する。
func (t Term) Validate() error {
	if t.Grade < 0 || t.Grade > 5 {
		return ErrTermInvalid
	}
	if len([]rune(t.ClassName)) > 20 || len([]rune(t.Department)) > 40 {
		return ErrTermInvalid
	}
	return nil
}

// ShopRepresentativeGrade は、模擬店の代表者になれる学年の下限（10-FR-43）。
const ShopRepresentativeGrade = 3

// CheckGrade は、学年による資格（10-FR-43）を検査する。模擬店の代表者は、学年の登録があり、3年生以上であること。
// 学年が未登録（0）なら grade-required。だれの操作でも同じ（学年を持たない教員・外部の人も、模擬店の代表者にはなれない）。
// ほかの役割と、展示・企画の代表者は学年を問わない。1・2年生の模擬店への参加も、アプリでは止めない（ユーザーの判断）。
func CheckGrade(role Role, kind Kind, grade int) error {
	if role != RoleRepresentative || kind != KindShop {
		return nil
	}
	if grade == 0 {
		return &RuleViolation{Rule: "grade-required"}
	}
	if grade < ShopRepresentativeGrade {
		return &RuleViolation{Rule: "shop-representative-grade"}
	}
	return nil
}

// LastGrade は高専の最終学年（5 年）。これを越える学生は卒業生（10-FR-04）
const LastGrade = 5

// IsGraduate は、来年度（toFY）に卒業生になるか（10-FR-04）。
// 学生で、来年度の学年（入力があればその値。なければ今年の学年の次）が最終学年を越えるとき。
// 学年がどちらも不明なら卒業としない（外さない側に倒す。運営が確かめる）。
func IsGraduate(affiliation string, fromGrade, toGrade int) bool {
	if affiliation != "student" {
		return false
	}
	g := toGrade
	if g == 0 && fromGrade > 0 {
		g = fromGrade + 1
	}
	return g > LastGrade
}
