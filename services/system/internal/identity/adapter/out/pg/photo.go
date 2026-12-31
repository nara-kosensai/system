package pg

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/identity/domain"
)

// PutPersonPhoto は人の写真を置く（あれば取り替える。updated_at を今にし、自動の取り込みを有効に戻す）。
func (s *Store) PutPersonPhoto(ctx context.Context, person uuid.UUID, img []byte) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person_photo (person_id, image, updated_at) VALUES ($1, $2, now())
		ON CONFLICT (person_id) DO UPDATE SET image = EXCLUDED.image, updated_at = now(), auto = true`, person, img)
	return err
}

// GetPersonPhoto は人の写真と、置いた時刻を返す（無ければ domain.ErrNotFound）。
func (s *Store) GetPersonPhoto(ctx context.Context, person uuid.UUID) ([]byte, time.Time, error) {
	var img []byte
	var at time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT image, updated_at FROM person_photo WHERE person_id = $1 AND image IS NOT NULL`, person).Scan(&img, &at)
	if err != nil {
		return nil, time.Time{}, notFound(err)
	}
	return img, at, nil
}

// PersonPhotoUpdatedAt は写真の置いた時刻だけを返す（無ければ ok が false。画像は読まない）。
func (s *Store) PersonPhotoUpdatedAt(ctx context.Context, person uuid.UUID) (time.Time, bool, error) {
	var at time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT updated_at FROM person_photo WHERE person_id = $1 AND image IS NOT NULL`, person).Scan(&at)
	if err != nil {
		if notFound(err) == domain.ErrNotFound {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, err
	}
	return at, true, nil
}

// PersonPhotosUpdatedAt は、渡した人のうち写真のある人の、置いた時刻を返す（画像は読まない）。
func (s *Store) PersonPhotosUpdatedAt(ctx context.Context, persons []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT person_id, updated_at FROM person_photo WHERE person_id = ANY($1) AND image IS NOT NULL`, persons)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]time.Time{}
	for rows.Next() {
		var id uuid.UUID
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = at
	}
	return out, rows.Err()
}

// PersonPhotoAuto は、写真を自動で取り込んでよいか（auto）と、同意をもう求めたか（asked。行があれば求めた）を返す。
func (s *Store) PersonPhotoAuto(ctx context.Context, person uuid.UUID) (auto, asked bool, err error) {
	err = s.q(ctx).QueryRow(ctx, `SELECT auto FROM person_photo WHERE person_id = $1`, person).Scan(&auto)
	if err != nil {
		if notFound(err) == domain.ErrNotFound {
			return true, false, nil
		}
		return false, false, err
	}
	return auto, true, nil
}

// MarkPersonPhotoAsked は、自動の取り込みの同意を求めたことを、画像のない行で覚える（行があれば何もしない）。
func (s *Store) MarkPersonPhotoAsked(ctx context.Context, person uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person_photo (person_id) VALUES ($1) ON CONFLICT (person_id) DO NOTHING`, person)
	return err
}

// DeletePersonPhoto は人の写真を消し、次のログインで自動で取り込まないように覚える。
func (s *Store) DeletePersonPhoto(ctx context.Context, person uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person_photo (person_id, auto) VALUES ($1, false)
		ON CONFLICT (person_id) DO UPDATE SET image = NULL, updated_at = now(), auto = false`, person)
	return err
}
