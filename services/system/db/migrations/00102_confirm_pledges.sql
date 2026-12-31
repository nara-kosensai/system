-- 提出前の確認の宣誓（SPEC-11 11-FR-85）。役割ごとの宣誓文を要件に持ち、確認した人が同意した文を残す。
-- 古い Pod が動いている間（ローリング更新）も壊れないように、足すのは既定値のある列と、新しい表だけにする。
-- +goose Up
ALTER TABLE requirement ADD COLUMN confirm_pledges jsonb NOT NULL DEFAULT '[]';

-- 確認の記録に、同意した文を残す（確認の時点の今の宣誓。二度目の確認で上書きする）
ALTER TABLE submission_confirmation ADD COLUMN pledges text[] NOT NULL DEFAULT '{}';

-- 提出の前に確認した人の記録（提出した改訂と一緒に残る。提出のたびに改訂ごとに作る）
CREATE TABLE revision_confirmation (
  revision_id  uuid NOT NULL REFERENCES revision (id) ON DELETE CASCADE,
  person_id    uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  roles        text[] NOT NULL,
  pledges      text[] NOT NULL,
  confirmed_at timestamptz NOT NULL,
  PRIMARY KEY (revision_id, person_id)
);
-- 見えない改訂の確認は見せない。読めるかは改訂と同じ（改訂と同じ決まり）
ALTER TABLE revision_confirmation ENABLE ROW LEVEL SECURITY;
ALTER TABLE revision_confirmation FORCE ROW LEVEL SECURITY;
CREATE POLICY revision_confirmation_visible ON revision_confirmation FOR ALL
  USING (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM revision rv WHERE rv.id = revision_confirmation.revision_id))
  WITH CHECK (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM revision rv WHERE rv.id = revision_confirmation.revision_id));

-- +goose Down
DROP POLICY revision_confirmation_visible ON revision_confirmation;
ALTER TABLE revision_confirmation NO FORCE ROW LEVEL SECURITY;
ALTER TABLE revision_confirmation DISABLE ROW LEVEL SECURITY;
DROP TABLE revision_confirmation;
ALTER TABLE submission_confirmation DROP COLUMN pledges;
ALTER TABLE requirement DROP COLUMN confirm_pledges;
