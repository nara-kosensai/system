package main

import (
	"fmt"
	"strings"
)

// CheckToolchain は、生成に使っている Go（runtime.Version()）が go.mod の toolchain と同じことを確かめる。
// 生成物に埋め込む仕様書の圧縮の結果は Go のバージョンで変わるため、違う Go で作ると CI の生成物の検査で落ちる。
// go.mod に toolchain の行がなければ確かめない。
func CheckToolchain(goMod []byte, running string) error {
	for line := range strings.Lines(string(goMod)) {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "toolchain" {
			continue
		}
		// 配布元の印（go1.27.5-X:nodwarf5 など）は比べない
		got, _, _ := strings.Cut(running, "-")
		got, _, _ = strings.Cut(got, " ")
		if got != f[1] {
			return fmt.Errorf("生成に使う Go は %s ですが、%s で動いています。go generate を直接使わず、make generate を使ってください", f[1], running)
		}
		return nil
	}
	return nil
}
