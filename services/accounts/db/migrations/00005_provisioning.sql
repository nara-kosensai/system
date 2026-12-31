-- Kosensai ID の人の作成・登録の招待（HR からの同期。KOSENSAI_ID_PLAN.md §4・§5 の 3・4）。
-- HR（services/system）が作る招待は、招待した account がいない。その出所（HR の OIDC client_id）を残す。
-- return_to は登録の後に戻る先（HR の origin だけを、アプリが検査して入れる）。
-- +goose Up
ALTER TABLE invitation ALTER COLUMN invited_by DROP NOT NULL;
ALTER TABLE invitation ADD COLUMN invited_via_client text;
ALTER TABLE invitation ADD COLUMN return_to text;
ALTER TABLE invitation ADD CONSTRAINT invitation_inviter_chk
  CHECK (invited_by IS NOT NULL OR invited_via_client IS NOT NULL);

-- +goose Down
ALTER TABLE invitation DROP CONSTRAINT invitation_inviter_chk;
ALTER TABLE invitation DROP COLUMN return_to;
ALTER TABLE invitation DROP COLUMN invited_via_client;
ALTER TABLE invitation ALTER COLUMN invited_by SET NOT NULL;
