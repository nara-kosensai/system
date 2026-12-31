-- 高専祭の会計・予算（計画書「予算の管理」、2026-12-30）。
-- 番号 00122 は、main の 00121 の次。00116 までの記録が古く、00117〜00121 が使用中だったため（PR の本文に書く）。
-- 予算の決まり（残り・融通・確定の上限）は services/system/internal/accounting/domain にあり、ここでは持ち方だけを決める。
-- +goose Up

-- 財源（学生会・後援会）の年度ごとの総額（円）
CREATE TABLE accounting_source (
  fiscal_year_id uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  source         text NOT NULL CHECK (source IN ('committee_fee', 'reserve', 'sponsor_aid')),
  total_yen      bigint NOT NULL CHECK (total_yen >= 0),
  created_at     timestamptz NOT NULL,
  PRIMARY KEY (fiscal_year_id, source)
);

-- 予算の動き（割当・融通）。追記だけで持つ。取り消しは逆向きの融通として足す
CREATE TABLE accounting_budget_movement (
  id             uuid PRIMARY KEY,
  fiscal_year_id uuid NOT NULL,
  source         text NOT NULL,
  kind           text NOT NULL CHECK (kind IN ('allocation', 'transfer')),
  -- 割当のときは NULL（未割当から配る）。融通のときは出す側の部署
  from_dept      uuid REFERENCES department (id),
  to_dept        uuid NOT NULL REFERENCES department (id),
  amount_yen     bigint NOT NULL CHECK (amount_yen > 0),
  reason         text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
  requested_by   uuid NOT NULL REFERENCES person (id),
  confirmed_by   uuid NOT NULL REFERENCES person (id),
  created_at     timestamptz NOT NULL,
  FOREIGN KEY (fiscal_year_id, source) REFERENCES accounting_source (fiscal_year_id, source) ON DELETE CASCADE,
  CHECK (
    (kind = 'allocation' AND from_dept IS NULL) OR
    (kind = 'transfer' AND from_dept IS NOT NULL AND from_dept <> to_dept)
  )
);
CREATE INDEX accounting_budget_movement_year_idx ON accounting_budget_movement (fiscal_year_id, source);

-- 追記だけ。更新と削除は、表の権限があってもトリガーが拒む（audit_event と同じ扱い）
-- +goose StatementBegin
CREATE FUNCTION accounting_reject_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'accounting budget movements are append-only';
END
$$;
-- +goose StatementEnd
CREATE TRIGGER accounting_budget_movement_append_only
  BEFORE UPDATE OR DELETE ON accounting_budget_movement
  FOR EACH ROW EXECUTE FUNCTION accounting_reject_change();

-- 確定した支出（残りから引く）。確定前の支出は見込みとして別に持つ
CREATE TABLE accounting_spend (
  id             uuid PRIMARY KEY,
  fiscal_year_id uuid NOT NULL,
  source         text NOT NULL,
  dept           uuid NOT NULL REFERENCES department (id),
  amount_yen     bigint NOT NULL CHECK (amount_yen > 0),
  confirmed      boolean NOT NULL DEFAULT false,
  created_at     timestamptz NOT NULL,
  FOREIGN KEY (fiscal_year_id, source) REFERENCES accounting_source (fiscal_year_id, source) ON DELETE CASCADE
);
CREATE INDEX accounting_spend_year_idx ON accounting_spend (fiscal_year_id, source, dept) WHERE confirmed;

-- 会計の表は、行レベルセキュリティを入れる。見る権限は、サービスの層（会計の担当・委員長など）で決める。
-- ここでは、管理者とシステムの仕事（app_bypass）以外からは見えないようにしておく。
ALTER TABLE accounting_source ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounting_budget_movement ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounting_spend ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_source_bypass ON accounting_source USING (app_bypass());
CREATE POLICY accounting_budget_movement_bypass ON accounting_budget_movement USING (app_bypass());
CREATE POLICY accounting_spend_bypass ON accounting_spend USING (app_bypass());

-- +goose Down
DROP TABLE accounting_spend;
DROP TRIGGER accounting_budget_movement_append_only ON accounting_budget_movement;
DROP FUNCTION accounting_reject_change();
DROP TABLE accounting_budget_movement;
DROP TABLE accounting_source;
