package app

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // PNG を読む
)

// maxShrinkPixels は解凍して読む画素数の上限（画像の爆弾を防ぐ。サムネイルと同じ）。
const maxShrinkPixels = 40_000_000

// shrinkImage は長い辺が edge を超える PNG・JPEG を、面の平均で縮めた JPEG にする（原材料表記の細かい字を読めるように、
// サムネイルの最近傍法は使わない）。小さい画像・読めない画像は ok が偽（呼ぶ側が元の中身を使う）。
func shrinkImage(data []byte, edge int) (out []byte, ok bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || max(cfg.Width, cfg.Height) <= edge || int64(cfg.Width)*int64(cfg.Height) > maxShrinkPixels {
		return nil, false
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	long := max(b.Dx(), b.Dy())
	w, h := max(b.Dx()*edge/long, 1), max(b.Dy()*edge/long, 1)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			dst.SetRGBA(x, y, average(src, x0, y0, x1, y1))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

// average は範囲の色の平均。透過は白の地に載せる。
func average(src image.Image, x0, y0, x1, y1 int) color.RGBA {
	var r, g, b, n uint64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			cr, cg, cb, ca := src.At(x, y).RGBA()
			white := uint64(0xffff - ca)
			r, g, b, n = r+uint64(cr)+white, g+uint64(cg)+white, b+uint64(cb)+white, n+1
		}
	}
	if n == 0 {
		return color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	}
	to8 := func(v uint64) uint8 { return uint8(min(v/n>>8, 0xff)) } // #nosec G115 -- 0xff 以下に抑えてある
	return color.RGBA{R: to8(r), G: to8(g), B: to8(b), A: 0xff}
}
