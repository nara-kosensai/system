-- 操作履歴の不変性と日次の検証の記録（SPEC-09 09-FR-43・44・46）。
-- 書き換えは常に拒む。削除は保存期間の消去（app.audit_purge = 'on' を SET LOCAL したトランザクション）だけ許す。
-- +goose Up
DROP TRIGGER audit_event_no_update ON audit_event;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_event_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' AND current_setting('app.audit_purge', true) = 'on' THEN
    RETURN OLD;
  END IF;
  RAISE EXCEPTION 'audit_event は追記だけです（%）', TG_OP;
END $$;
-- +goose StatementEnd
CREATE TRIGGER audit_event_guard BEFORE UPDATE OR DELETE ON audit_event FOR EACH ROW EXECUTE FUNCTION audit_event_guard();

-- 日次の検証の結果。その日の最後のハッシュを持つ（外部の WORM への書き出しは exported_at で記録する）
CREATE TABLE audit_anchor (
  day          date PRIMARY KEY,
  last_seq     bigint NOT NULL,
  last_hash    bytea NOT NULL,
  verified_at  timestamptz NOT NULL,
  ok           boolean NOT NULL,
  exported_at  timestamptz
);

-- +goose Down
DROP TABLE audit_anchor;
DROP TRIGGER audit_event_guard ON audit_event;
DROP FUNCTION audit_event_guard();
CREATE TRIGGER audit_event_no_update BEFORE UPDATE OR DELETE ON audit_event FOR EACH ROW EXECUTE FUNCTION audit_event_immutable();
