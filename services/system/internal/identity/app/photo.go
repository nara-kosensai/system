package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png" // PNG を読めるようにする（image.Decode の登録）
	"time"

	"github.com/google/uuid"
)

// 写真の上限（縦横それぞれ。Microsoft アカウントの写真は 96x96 を取る。大きすぎるものは受けない）
const maxPhotoSide = 1024

// photoQuality は JPEG に直すときの画質（アイコンの大きさには十分）
const photoQuality = 85

// ErrPhotoInvalid は、写真が JPEG か PNG として読めないとき・大きすぎるとき。
var ErrPhotoInvalid = errors.New("identity: the photo is not a usable JPEG or PNG image")

// PhotoStore は人の写真の保存（adapter/out/pg が実装する）。
type PhotoStore interface {
	PutPersonPhoto(ctx context.Context, person uuid.UUID, img []byte) error
	GetPersonPhoto(ctx context.Context, person uuid.UUID) ([]byte, time.Time, error)
	PersonPhotoUpdatedAt(ctx context.Context, person uuid.UUID) (time.Time, bool, error)
	PersonPhotosUpdatedAt(ctx context.Context, persons []uuid.UUID) (map[uuid.UUID]time.Time, error)
	PersonPhotoAuto(ctx context.Context, person uuid.UUID) (auto, asked bool, err error)
	MarkPersonPhotoAsked(ctx context.Context, person uuid.UUID) error
	DeletePersonPhoto(ctx context.Context, person uuid.UUID) error
}

// PhotoService は人のアイコンの写真を扱う。保存の前に JPEG か PNG かを確かめて、JPEG に直す。
type PhotoService struct {
	Store PhotoStore
}

// SavePhoto は Microsoft アカウントの写真を、人の写真として保存する（JPEG に直して置く）。
// JPEG と PNG 以外、読めないもの、大きすぎるものは ErrPhotoInvalid（保存しない）。
func (s *PhotoService) SavePhoto(ctx context.Context, person uuid.UUID, img []byte) error {
	jpg, err := normalizePhoto(img)
	if err != nil {
		return err
	}
	return s.Store.PutPersonPhoto(ctx, person, jpg)
}

// Photo は人の写真と、置いた時刻を返す（無ければ domain の ErrNotFound 相当。PhotoStore の値をそのまま返す）。
func (s *PhotoService) Photo(ctx context.Context, person uuid.UUID) ([]byte, time.Time, error) {
	return s.Store.GetPersonPhoto(ctx, person)
}

// PhotoUpdatedAt は写真の置いた時刻（無ければ ok が false）。
func (s *PhotoService) PhotoUpdatedAt(ctx context.Context, person uuid.UUID) (time.Time, bool, error) {
	return s.Store.PersonPhotoUpdatedAt(ctx, person)
}

// PhotosUpdatedAt は、写真のある人だけの、置いた時刻を返す。
func (s *PhotoService) PhotosUpdatedAt(ctx context.Context, persons []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	return s.Store.PersonPhotosUpdatedAt(ctx, persons)
}

// PhotoAuto は、ログインのときに写真を自動で取り込んでよいか（自分で消した人は false）と、同意をもう求めたかを返す。
func (s *PhotoService) PhotoAuto(ctx context.Context, person uuid.UUID) (auto, asked bool, err error) {
	return s.Store.PersonPhotoAuto(ctx, person)
}

// MarkPhotoAsked は、自動の取り込みの同意を求めたことを覚える。
func (s *PhotoService) MarkPhotoAsked(ctx context.Context, person uuid.UUID) error {
	return s.Store.MarkPersonPhotoAsked(ctx, person)
}

// DeletePhoto は人の写真を消し、ログインのときに自動で取り込まないようにする（写真が無くてもよい）。
func (s *PhotoService) DeletePhoto(ctx context.Context, person uuid.UUID) error {
	return s.Store.DeletePersonPhoto(ctx, person)
}

// normalizePhoto は、JPEG か PNG の写真を確かめて、JPEG に直した中身を返す。
// 寸法は読めるだけ先に確かめる（大きすぎるものは、展開する前に落とす）。
func normalizePhoto(b []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, ErrPhotoInvalid
	}
	if format != "jpeg" && format != "png" {
		return nil, ErrPhotoInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPhotoSide || cfg.Height > maxPhotoSide {
		return nil, ErrPhotoInvalid
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, ErrPhotoInvalid
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: photoQuality}); err != nil {
		return nil, ErrPhotoInvalid
	}
	return out.Bytes(), nil
}
