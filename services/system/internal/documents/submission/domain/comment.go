package domain

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	// ErrCommentInvalid は、コメントの本文・項目の場所が正しくないとき（11-FR-40）。
	ErrCommentInvalid = errors.New("submission: the comment is invalid")
	// ErrCommentResolveReply は、返信を直接解決しようとしたとき（解決は根のコメントで行う。11-FR-41）。
	ErrCommentResolveReply = errors.New("submission: resolve the thread from its first comment")
)

// MaxCommentLength はコメントの本文の上限（文字数）。
const MaxCommentLength = 2000

// CheckComment はコメントの本文と項目の場所を確かめる。
// 項目の場所は JSON Pointer（"" は全体、それ以外は "/" で始まる）。
func CheckComment(body, pointer string) error {
	if strings.TrimSpace(body) == "" || utf8.RuneCountInString(body) > MaxCommentLength {
		return ErrCommentInvalid
	}
	if pointer != "" && !strings.HasPrefix(pointer, "/") {
		return ErrCommentInvalid
	}
	return nil
}
