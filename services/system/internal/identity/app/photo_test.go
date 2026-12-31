package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakePhotoStore は保存の代わり（最後に置いた画像を覚える）。
type fakePhotoStore struct {
	img []byte
	n   int
}

func (f *fakePhotoStore) PutPersonPhoto(_ context.Context, _ uuid.UUID, img []byte) error {
	f.img = img
	f.n++
	return nil
}
func (f *fakePhotoStore) GetPersonPhoto(context.Context, uuid.UUID) ([]byte, time.Time, error) {
	return nil, time.Time{}, errors.New("unused")
}
func (f *fakePhotoStore) PersonPhotoUpdatedAt(context.Context, uuid.UUID) (time.Time, bool, error) {
	return time.Time{}, false, nil
}
func (f *fakePhotoStore) PersonPhotosUpdatedAt(context.Context, []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	return nil, nil
}
func (f *fakePhotoStore) PersonPhotoAuto(context.Context, uuid.UUID) (bool, bool, error) {
	return true, false, nil
}
func (f *fakePhotoStore) MarkPersonPhotoAsked(context.Context, uuid.UUID) error { return nil }
func (f *fakePhotoStore) DeletePersonPhoto(context.Context, uuid.UUID) error    { return nil }

func encodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// SavePhoto は JPEG と PNG を受けて、JPEG に直して保存する。それ以外（読めないもの・GIF・大きすぎるもの）は保存しない。
func TestSavePhotoAcceptsJPEGAndPNGOnly(t *testing.T) {
	ctx := context.Background()
	person := uuid.New()

	st := &fakePhotoStore{}
	svc := &PhotoService{Store: st}
	if err := svc.SavePhoto(ctx, person, encodePNG(t, 4, 4)); err != nil {
		t.Fatalf("PNG は受ける: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(st.img)); err != nil {
		t.Fatalf("保存は JPEG に直したもの: %v", err)
	}

	rejects := map[string][]byte{
		"空":        nil,
		"テキスト":     []byte("<html>not an image</html>"),
		"GIF":      gifBytes(t),
		"大きすぎる幅":   encodeJPEG(t, 1025, 1),
		"大きすぎる高さ":  encodeJPEG(t, 1, 1025),
		"切れた JPEG": encodeJPEG(t, 8, 8)[:20],
	}
	for name, b := range rejects {
		before := st.n
		if err := svc.SavePhoto(ctx, person, b); !errors.Is(err, ErrPhotoInvalid) {
			t.Errorf("%s: ErrPhotoInvalid を期待: %v", name, err)
		}
		if st.n != before {
			t.Errorf("%s: 保存してはいけない", name)
		}
	}
}

func gifBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	pal := color.Palette{color.Black, color.White}
	img := image.NewPaletted(image.Rect(0, 0, 2, 2), pal)
	if err := gif.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
