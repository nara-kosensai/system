-- 代理操作（管理者が任意の人として操作する。SPEC-09）。管理者のセッションに、代理される人を結び付ける。
-- session 表には列を足さない（POS と共用のため）。権限は session と同じ（RLS なし。hr_app は既定の権限で読み書きする）。

-- +goose Up
CREATE TABLE session_acting (
  session_id uuid PRIMARY KEY REFERENCES session ON DELETE CASCADE,
  person_id  uuid NOT NULL REFERENCES person ON DELETE CASCADE, -- 代理される人
  started_at timestamptz NOT NULL
);
COMMENT ON TABLE session_acting IS '代理操作の対象。管理者のセッション（session_id）が、代理される人（person_id）として操作している間だけ行がある';

-- +goose Down
DROP TABLE session_acting;
