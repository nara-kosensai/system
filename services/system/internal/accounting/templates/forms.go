// Package templates は預り金マニュアルの様式（空の Excel）を持つ。記入例の sheet は含まない。
package templates

import _ "embed"

// YokarikinBlank は預り金の様式1〜3を1つにまとめた空の Excel（様式1・2・3 の3シート）。
//
//go:embed yokarikin-youshiki-blank.xlsx
var YokarikinBlank []byte
