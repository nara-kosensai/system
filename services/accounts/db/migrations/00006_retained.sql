-- HR が「まだ使う」と送った人の一覧（03-FR-72。KOSENSAI_ID_PLAN.md §4）。年度末の休眠は、この一覧にない人を対象にする。
-- 置き換えは1つのトランザクションで行う（一覧の全体を送る）。retained_list は今の一覧の作られた時刻（HR の時計）と件数。
-- 一覧が古い（48 時間より前）か、まだ一度も来ていなければ、休眠は行わない。
-- +goose Up
CREATE TABLE retained_person (
  person_id uuid PRIMARY KEY
);

CREATE TABLE retained_list (
  id           boolean PRIMARY KEY DEFAULT true CHECK (id),
  generated_at timestamptz NOT NULL,
  received_at  timestamptz NOT NULL,
  count        integer NOT NULL CHECK (count >= 0)
);

-- +goose Down
DROP TABLE retained_list;
DROP TABLE retained_person;
