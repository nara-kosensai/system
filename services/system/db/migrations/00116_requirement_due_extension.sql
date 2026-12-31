-- 団体ごとの締切の延長（11-FR-87）。2026-12-29 の決定。
-- +goose Up

-- フォームの締切より後のときだけ効く（requirement.due_at を後で延ばしたら、遅いほう）。締切を消したフォームには効かない
CREATE TABLE requirement_due_extension (
  requirement_id   uuid NOT NULL REFERENCES requirement (id) ON DELETE CASCADE,
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  due_at           timestamptz NOT NULL,
  reason           text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),  -- 管理者だけが見る
  granted_by       uuid NOT NULL REFERENCES person (id),
  updated_at       timestamptz NOT NULL,
  PRIMARY KEY (requirement_id, participation_id)
);
CREATE INDEX requirement_due_extension_participation_idx ON requirement_due_extension (participation_id);

-- +goose Down
DROP TABLE requirement_due_extension;
