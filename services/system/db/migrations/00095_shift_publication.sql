-- シフトの公開版を、編集中の割り当て（assignments）と分けて持つ（SPEC-22 22-FR-40〜42・70・71）。
-- 本人に見せるのは published_shifts だけ。枠の時間と持ち場も公開した時点の写しなので、枠を直しても次の公開まで変わらない。
-- 表に書くのは旧 Hono（server/src/assign）。割り当ての移行（SPEC-16 段6）で Go に移す。

-- +goose Up
CREATE TABLE published_shifts (
  user_id       integer NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  slot_id       integer NOT NULL,     -- 公開後に枠を消しても、次の公開まで残す（外部キーを付けない）
  department_id integer NOT NULL REFERENCES departments (id) ON DELETE CASCADE,
  post_id       integer NOT NULL,
  post_name     text NOT NULL,        -- 持ち場を消したあとも名前を出す
  starts_at     timestamptz NOT NULL,
  ends_at       timestamptz NOT NULL,
  published_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, slot_id)
);
CREATE INDEX published_shifts_department_idx ON published_shifts (department_id);

-- 公開後に変わった予定（人 × 枠）。before が空なら追加、after が空なら取り消し。本人が確認するまで画面に出す（22-FR-65）
CREATE TABLE shift_changes (
  id              serial PRIMARY KEY,
  user_id         integer NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  slot_id         integer NOT NULL,
  department_id   integer NOT NULL REFERENCES departments (id) ON DELETE CASCADE,
  before          jsonb,
  after           jsonb,
  published_at    timestamptz NOT NULL DEFAULT now(),
  acknowledged_at timestamptz,
  CHECK (before IS NOT NULL OR after IS NOT NULL)
);
CREATE UNIQUE INDEX shift_changes_open_idx ON shift_changes (user_id, slot_id) WHERE acknowledged_at IS NULL;
CREATE INDEX shift_changes_department_idx ON shift_changes (department_id);

-- 今の公開済みの割り当てを、最初の公開版にする
INSERT INTO published_shifts (user_id, slot_id, department_id, post_id, post_name, starts_at, ends_at)
SELECT a.user_id, a.slot_id, s.department_id, s.post_id, p.name, s.starts_at, s.ends_at
FROM assignments a
JOIN shift_slots s ON s.id = a.slot_id
JOIN posts p ON p.id = s.post_id
WHERE a.status = 'confirmed';

-- +goose Down
DROP TABLE shift_changes;
DROP TABLE published_shifts;
