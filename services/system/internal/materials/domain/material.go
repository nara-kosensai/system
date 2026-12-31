// Package domain は、団体に見せる資料（SPEC-25）の決まり。
package domain

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	// ErrInvalid は、資料の名前・説明・対象が正しくないとき。
	ErrInvalid = errors.New("materials: invalid material")
	// ErrInvalidFile は、ファイルが使えないとき（ほかの人のもの・検査を通っていない）。
	ErrInvalidFile = errors.New("materials: invalid file")
	// ErrNotAllowed は、資料を管理できない人のとき。
	ErrNotAllowed = errors.New("materials: not allowed")
	// ErrNotFound は、資料がない（消した・対象でない）とき。
	ErrNotFound = errors.New("materials: not found")
	// ErrStale は、確認しようとした版が今の版でない（差し替わった・確認を求めなくなった）とき。
	ErrStale = errors.New("materials: the material was replaced")
)

// 上限。条件の上限はフォームの対象（11-FR-10）と同じ。
const (
	MaxTitle           = 100
	MaxDescription     = 500
	maxConditions      = 10
	maxConditionKey    = 100
	maxConditionValues = 50
	maxConditionValue  = 500
)

// Condition は追加項目の答えで対象を絞る条件。条件どうしは「かつ」、値どうしは「または」。
type Condition struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

// Content は資料の、ファイル以外の内容。
type Content struct {
	Title       string
	Description string
	Kinds       []string // 参加の種類
	Conditions  []Condition
	AskConfirm  bool
}

// Clean は前後の空白を落として、内容を確かめる。
func (c Content) Clean() (Content, error) {
	c.Title, c.Description = strings.TrimSpace(c.Title), strings.TrimSpace(c.Description)
	if c.Title == "" || utf8.RuneCountInString(c.Title) > MaxTitle || utf8.RuneCountInString(c.Description) > MaxDescription {
		return Content{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, k := range c.Kinds {
		if (k != "exhibit" && k != "shop" && k != "stage") || seen[k] {
			return Content{}, ErrInvalid
		}
		seen[k] = true
	}
	// 追加項目は種類ごとに違うので、条件は種類が一つのときだけ
	if len(c.Kinds) == 0 || len(c.Conditions) > maxConditions || (len(c.Conditions) > 0 && len(c.Kinds) != 1) {
		return Content{}, ErrInvalid
	}
	for _, cond := range c.Conditions {
		if n := utf8.RuneCountInString(cond.Key); n < 1 || n > maxConditionKey || len(cond.Values) < 1 || len(cond.Values) > maxConditionValues {
			return Content{}, ErrInvalid
		}
		for _, v := range cond.Values {
			if utf8.RuneCountInString(v) > maxConditionValue {
				return Content{}, ErrInvalid
			}
		}
	}
	return c, nil
}
