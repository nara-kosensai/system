package domain

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func pngBytes(t *testing.T, w, h int, a uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: 200, G: 30, B: 30, A: a})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// サムネイル: 長い辺を 320 以下にした JPEG になる。小さい画像は大きくしない。透過は白になる。
func TestThumbnailScalesAndFlattens(t *testing.T) {
	out, err := Thumbnail("png", pngBytes(t, 1000, 500, 0))
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "jpeg" || cfg.Width != ThumbMaxEdge || cfg.Height != 160 {
		t.Fatalf("got %dx%d %s %v", cfg.Width, cfg.Height, format, err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(10, 10).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("transparent pixels should become white, got %d %d %d", r>>8, g>>8, b>>8)
	}
	small, err := Thumbnail("png", pngBytes(t, 20, 10, 255))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, _, _ := image.DecodeConfig(bytes.NewReader(small)); cfg.Width != 20 || cfg.Height != 10 {
		t.Fatalf("small image was resized to %dx%d", cfg.Width, cfg.Height)
	}
}

// PDF や WebP、壊れた画像はサムネイルなし（CGO を使わない方針）。
func TestThumbnailUnsupported(t *testing.T) {
	for _, kind := range []string{"pdf", "webp", "heic", "docx"} {
		if _, err := Thumbnail(kind, []byte("x")); !errors.Is(err, ErrNoThumbnail) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if _, err := Thumbnail("png", []byte("\x89PNG\r\n\x1a\nbroken")); !errors.Is(err, ErrNoThumbnail) {
		t.Errorf("broken png: %v", err)
	}
}

// 名前の早い検査: 許可の拡張子は通り、マクロ付きは ErrMacro、それ以外は ErrNotAllowed。
func TestCheckName(t *testing.T) {
	for name, want := range map[string]error{
		"a.PDF": nil, "b.docx": nil, "c.jpeg": nil,
		"d.xlsm": ErrMacro, "e.DOCM": ErrMacro,
		"f.exe": ErrNotAllowed, "noext": ErrNotAllowed,
	} {
		if err := CheckName(name); !errors.Is(err, want) && err != want {
			t.Errorf("%s: got %v want %v", name, err, want)
		}
	}
}
