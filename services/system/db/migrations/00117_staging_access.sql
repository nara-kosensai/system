-- ステージング環境に入れる人（SPEC-26）。KOS が正で、Cloudflare Access の Rule group に写す。2026-12-29 の決定。
-- +goose Up

-- group_id は Cloudflare の Rule group の id。グループの名前と一覧は設定（STAGING_ACCESS_GROUPS）が持つ
CREATE TABLE staging_access_member (
  group_id  uuid NOT NULL,
  person_id uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  added_at  timestamptz NOT NULL,
  PRIMARY KEY (group_id, person_id)
);
CREATE INDEX staging_access_member_person_idx ON staging_access_member (person_id);

-- 最後に写した結果。emails_hash は、最後に写せたメールの一覧の SHA-256（変わったかを見る）
CREATE TABLE staging_access_sync (
  group_id    uuid PRIMARY KEY,
  emails_hash bytea,
  synced_at   timestamptz,
  error       text CHECK (error IN ('auth', 'not-found', 'unavailable'))
);

-- RLS: 読み書きは、認可（管理者だけ）を通ったサービスがシステムの接続（tx.WithSystem）で行う
ALTER TABLE staging_access_member ENABLE ROW LEVEL SECURITY;
ALTER TABLE staging_access_member FORCE ROW LEVEL SECURITY;
CREATE POLICY staging_access_member_system ON staging_access_member FOR ALL USING (app_bypass()) WITH CHECK (app_bypass());
ALTER TABLE staging_access_sync ENABLE ROW LEVEL SECURITY;
ALTER TABLE staging_access_sync FORCE ROW LEVEL SECURITY;
CREATE POLICY staging_access_sync_system ON staging_access_sync FOR ALL USING (app_bypass()) WITH CHECK (app_bypass());

-- +goose Down
DROP TABLE staging_access_sync;
DROP TABLE staging_access_member;
