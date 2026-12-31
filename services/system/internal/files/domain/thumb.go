package domain

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // PNG を読む（サムネイル用）
)

// ThumbMaxEdge はサムネイルの長い辺の上限（ピクセル）。
const ThumbMaxEdge = 320

// maxThumbPixels は、解凍して読む画素数の上限（画像の爆弾を防ぐ）。
const maxThumbPixels = 40_000_000

// ErrNoThumbnail は、サムネイルを作れない種類・中身のとき。
var ErrNoThumbnail = errors.New("files: no thumbnail for this file")

// Thumbnail は画像（PNG・JPEG）の JPEG のサムネイルを作る。Go の標準ライブラリだけを使う（CGO・外部の変換を使わない）。
// PDF の一頁目は、描画に CGO か外部のラスタライザが要るので作らない（ErrNoThumbnail）。WebP・HEIC も同じ。
// 縮小は最近傍法（画質より、依存の少なさを優先）。
func Thumbnail(kind string, data []byte) ([]byte, error) {
	switch kind {
	case "png", "jpeg":
	default:
		return nil, ErrNoThumbnail
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNoThumbnail
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		return nil, ErrNoThumbnail
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNoThumbnail
	}
	dst := scaleNearest(src, ThumbMaxEdge)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// scaleNearest は長い辺が max になるように最近傍法で縮小する（大きければ。小さい画像はそのまま）。透過は白の地に載せる。
func scaleNearest(src image.Image, max int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	switch {
	case w <= max && h <= max:
		// 小さい画像はそのまま
	case w >= h:
		h = h * max / w
		w = max
	default:
		w = w * max / h
		h = max
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := b.Min.Y + y*b.Dy()/h
		for x := 0; x < w; x++ {
			sx := b.Min.X + x*b.Dx()/w
			r, g, bl, a := src.At(sx, sy).RGBA()
			out.SetRGBA(x, y, blend(r, g, bl, a))
		}
	}
	return out
}

func blend(r, g, b, a uint32) color.RGBA {
	const white = 0xffff
	inv := white - a
	return color.RGBA{R: to8(r + inv), G: to8(g + inv), B: to8(b + inv), A: 0xff}
}

// to8 は 16 ビットの色の値を 8 ビットにする。前もって r <= a <= 0xffff なので結果は必ず 255 以下になる。
func to8(v uint32) uint8 {
	v >>= 8
	if v > 0xff {
		v = 0xff
	}
	return uint8(v) // #nosec G115 -- 上の検査で 0xff 以下に抑えてある
}
