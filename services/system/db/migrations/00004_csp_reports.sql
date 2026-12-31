-- CSP・Trusted Types の違反報告の集計（SPEC-19 の 19-FR-12）。
-- 同じ違反（指令・ブロックされた URL・画面・ファイル・行）は1行にまとめ、件数だけ増やす。
-- URL はクエリとフラグメントを除いて保存する。違反したコードの断片（sample）は保存しない。保存は最後の報告から90日。
-- +goose Up
CREATE TABLE csp_reports (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  disposition   text NOT NULL CHECK (disposition IN ('enforce', 'report')),
  directive     text NOT NULL,
  blocked_url   text NOT NULL,
  document_url  text NOT NULL,
  source_file   text NOT NULL,
  line          int NOT NULL,
  count         bigint NOT NULL DEFAULT 1,
  first_seen_at timestamptz NOT NULL,
  last_seen_at  timestamptz NOT NULL,
  UNIQUE (disposition, directive, blocked_url, document_url, source_file, line)
);
CREATE INDEX csp_reports_last_seen_idx ON csp_reports (last_seen_at);

-- +goose Down
DROP TABLE csp_reports;
