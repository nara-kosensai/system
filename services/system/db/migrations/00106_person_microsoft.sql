-- Microsoft Entra ID に直接つなぐ（AUTH_PROVIDER=entra）ときの、人と Entra のアカウント（tid・oid）の対応（ENTRA_PLAN.md）。
-- 人の UUID（person.id）は変えず、Entra の oid を person に結び付ける。KOS と POS で共用する。
-- 同じ人に複数の oid が結び付くことはある（人の統合で二つになる前の行など）ので、person_id には UNIQUE を付けない。
-- ログインの前の行なので、行レベルセキュリティ（RLS）は付けない（person と同じく、ログインの前から読み書きする）。

-- +goose Up
CREATE TABLE person_microsoft (
  tenant    uuid NOT NULL,                                        -- PII（学校のテナント。tid）
  oid       uuid NOT NULL,                                        -- PII（Entra のオブジェクト ID）
  person_id uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  linked_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant, oid)
);
CREATE INDEX person_microsoft_person_idx ON person_microsoft (person_id);

-- +goose Down
DROP TABLE IF EXISTS person_microsoft;
