// Package domain はマップの印の規則（旧 Hono の map の routes.ts の markerBody と同じ検査）。
package domain

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

// Kinds は印の種類（旧 MARKER_KINDS）。
var Kinds = []string{"post", "hq", "aid", "facility", "trash", "other"}

// ErrInvalid は入力が規則に合わない。
var ErrInvalid = errors.New("mapping: invalid marker")

// Input は印の入力。BuildingID・Level・Color・PostID は nil なら null。
type Input struct {
	Kind       string
	Label      string
	Lng        float64
	Lat        float64
	BuildingID *string
	Level      *int
	Color      *string
	PostID     *int
}

// Marker は保存された印。
type Marker struct {
	ID        int
	Input     Input
	UpdatedAt time.Time
}

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Normalize は入力を検めて整える（ラベルの前後の空白を除く）。規則に合わなければ ErrInvalid。
func Normalize(in Input) (Input, error) {
	out := in
	out.Label = strings.TrimSpace(in.Label)
	if !contains(Kinds, in.Kind) || out.Label == "" || utf16Len(out.Label) > 50 {
		return Input{}, ErrInvalid
	}
	if in.Lng < -180 || in.Lng > 180 || in.Lat < -90 || in.Lat > 90 {
		return Input{}, ErrInvalid
	}
	if in.BuildingID != nil && utf16Len(*in.BuildingID) > 40 {
		return Input{}, ErrInvalid
	}
	if in.Level != nil && (*in.Level < 1 || *in.Level > 20) {
		return Input{}, ErrInvalid
	}
	if in.Color != nil && !colorPattern.MatchString(*in.Color) {
		return Input{}, ErrInvalid
	}
	return out, nil
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// utf16Len は JavaScript の文字列の長さ（UTF-16 の単位の数）。旧 Hono の .max() と同じ数え方にする。
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}
