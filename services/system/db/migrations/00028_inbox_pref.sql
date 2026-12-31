-- 受信箱の通知の経路の設定（SPEC-12 12-FR-10）。人ごと、経路ごと。設定がなければ、どちらも送る。
-- +goose Up
CREATE TABLE inbox_channel_pref (
  person_id  uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
  channel    text NOT NULL CHECK (channel IN ('email', 'push')),
  enabled    boolean NOT NULL,
  PRIMARY KEY (person_id, channel)
);

-- +goose Down
DROP TABLE inbox_channel_pref;
