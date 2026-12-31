-- Microsoft アカウントの写真を、KOS の人のアイコンにする（ENTRA_PLAN.md の「写真」）。
-- 写真は、ログインのときに自動で取り込む。画像は JPEG に直して保存する。
-- 画像のない行は、写真がまだない人（取り込みの同意は求めた）か、自分で写真を消した人（auto が false。自動で取り込まない）。
-- 人の行に付けず別の表にする（一覧や検索で画像を読まないため）。退会では、人の写真を消す（privacy の withdraw）。
-- ログインの前には使わないので、行レベルセキュリティ（RLS）は付けない（person_microsoft と同じ）。

-- +goose Up
CREATE TABLE person_photo (
  person_id  uuid PRIMARY KEY REFERENCES person (id) ON DELETE CASCADE, -- PII（人の id）
  image      bytea,                                                   -- PII（写真の画像。JPEG。NULL は写真なし）
  auto       boolean NOT NULL DEFAULT true,                           -- ログインのときに自動で取り込むか
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS person_photo;
