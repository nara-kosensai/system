-- ステージング環境に入れる外部の人（SPEC-26 26-FR-08）。KOS に登録のない人を、メールで入れる。
-- 写すのは、KOS の人と同じく Cloudflare Access の Rule group の include（メール）だけ。KOS へのログインには別のアカウントが要る。

-- +goose Up
CREATE TABLE staging_access_guest (
  id        uuid PRIMARY KEY,
  group_id  uuid NOT NULL,
  email     text NOT NULL, -- 小文字に正規化して持つ（PII）
  name      text NOT NULL, -- 表示名（PII）
  added_at  timestamptz NOT NULL
);
-- 同じグループに同じメールの外部の人は一人だけ
CREATE UNIQUE INDEX staging_access_guest_email_idx ON staging_access_guest (group_id, lower(email));

-- RLS: 読み書きは、認可（管理者だけ）を通ったサービスがシステムの接続（tx.WithSystem）で行う（staging_access_member と同じ）
ALTER TABLE staging_access_guest ENABLE ROW LEVEL SECURITY;
ALTER TABLE staging_access_guest FORCE ROW LEVEL SECURITY;
CREATE POLICY staging_access_guest_system ON staging_access_guest FOR ALL USING (app_bypass()) WITH CHECK (app_bypass());

-- +goose Down
DROP TABLE staging_access_guest;
