-- お知らせの予約と既読の集計（SPEC-12 12-FR-32〜34）、配信先の条件（SPEC-11 11-FR-10）、
-- 参加の追加項目の画面の定義（SPEC-10 10-FR-21）、お問い合わせ（SPEC-23）。2026-12-27 の決定。

-- +goose Up

-- (1) お知らせ: 予約した配信は sent_at が空。取り消したものは canceled_at を入れる
ALTER TABLE announcement
  ADD COLUMN scheduled_at timestamptz,
  ADD COLUMN sent_at      timestamptz,
  ADD COLUMN canceled_at  timestamptz;
UPDATE announcement SET sent_at = created_at;
ALTER TABLE announcement ADD CONSTRAINT announcement_state_check
  CHECK (NOT (sent_at IS NOT NULL AND canceled_at IS NOT NULL) AND (sent_at IS NOT NULL OR canceled_at IS NOT NULL OR scheduled_at IS NOT NULL));
CREATE INDEX announcement_due_idx ON announcement (scheduled_at) WHERE sent_at IS NULL AND canceled_at IS NULL;
-- どの配信で入った項目か。これより前の項目は空のまま（既読を集計できない）
ALTER TABLE inbox_item ADD COLUMN announcement_id uuid REFERENCES announcement (id) ON DELETE SET NULL;
CREATE INDEX inbox_item_announcement_idx ON inbox_item (announcement_id) WHERE announcement_id IS NOT NULL;

-- (2) 配信先の条件。[{"key": "追加項目の名前", "values": ["値", …]}, …]。条件どうしは「かつ」、値どうしは「または」
ALTER TABLE requirement ADD COLUMN target_conditions jsonb NOT NULL DEFAULT '[]'
  CHECK (jsonb_typeof(target_conditions) = 'array');
-- 追加項目の答え（participation.extra）が条件に合うか。答えがなければ合わない。条件が空なら合う。
-- はい/いいえは 'true'・'false'、複数選択はどれか一つが入っていれば合う。フォームとお知らせで共用する。
-- +goose StatementBegin
CREATE FUNCTION extra_matches(extra jsonb, conditions jsonb) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
  SELECT NOT EXISTS (
    SELECT 1 FROM jsonb_array_elements(conditions) c
    WHERE NOT coalesce(
      CASE jsonb_typeof(extra -> (c ->> 'key'))
        WHEN 'array' THEN EXISTS (
          SELECT 1 FROM jsonb_array_elements_text(
            CASE jsonb_typeof(extra -> (c ->> 'key')) WHEN 'array' THEN extra -> (c ->> 'key') ELSE '[]'::jsonb END) v
          WHERE (c -> 'values') ? v)
        ELSE (c -> 'values') ? (extra ->> (c ->> 'key'))
      END, false))
$$;
-- +goose StatementEnd

-- (3) 追加項目の画面の定義（並び・説明など。フォームの uiSchema と同じ形）
ALTER TABLE participation_extra_schema ADD COLUMN ui_schema jsonb NOT NULL DEFAULT '{}'
  CHECK (jsonb_typeof(ui_schema) = 'object');

-- (4) お問い合わせ。参加ごとのスレッド
CREATE TABLE inquiry (
  id               uuid PRIMARY KEY,
  participation_id uuid NOT NULL REFERENCES participation (id) ON DELETE CASCADE,
  subject          text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 100),
  status           text NOT NULL CHECK (status IN ('open', 'in_progress', 'resolved')),
  assignee_id      uuid REFERENCES person (id) ON DELETE SET NULL,
  created_by       uuid NOT NULL REFERENCES person (id),
  created_at       timestamptz NOT NULL,
  updated_at       timestamptz NOT NULL
);
CREATE INDEX inquiry_participation_idx ON inquiry (participation_id, updated_at DESC);
CREATE INDEX inquiry_assignee_idx ON inquiry (assignee_id) WHERE assignee_id IS NOT NULL;

CREATE TABLE inquiry_message (
  id          uuid PRIMARY KEY,
  inquiry_id  uuid NOT NULL REFERENCES inquiry (id) ON DELETE CASCADE,
  author_id   uuid NOT NULL REFERENCES person (id),
  author_side text NOT NULL CHECK (author_side IN ('org', 'staff')),
  body        text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
  -- 添付（file_object の id の文字列の配列。提出の file_ids と同じ形）
  file_ids    jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(file_ids) = 'array'),
  created_at  timestamptz NOT NULL
);
CREATE INDEX inquiry_message_thread_idx ON inquiry_message (inquiry_id, created_at, id);
CREATE INDEX inquiry_message_files_idx ON inquiry_message USING gin (file_ids);

-- 読めるのは、管理者・スタッフ・その参加の代表者と学生責任者（構成員と担当教員には見せない）
CREATE FUNCTION app_leads_participation(p uuid) RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public AS $$
  SELECT EXISTS (SELECT 1 FROM membership m WHERE m.participation_id = p AND m.person_id = app_person()
                 AND m.role IN ('representative', 'student_lead'))
$$;
ALTER TABLE inquiry ENABLE ROW LEVEL SECURITY;
ALTER TABLE inquiry FORCE ROW LEVEL SECURITY;
CREATE POLICY inquiry_visible ON inquiry FOR ALL
  USING (app_bypass() OR app_is_staff() OR app_leads_participation(participation_id))
  WITH CHECK (app_bypass() OR app_is_staff() OR app_leads_participation(participation_id));
ALTER TABLE inquiry_message ENABLE ROW LEVEL SECURITY;
ALTER TABLE inquiry_message FORCE ROW LEVEL SECURITY;
CREATE POLICY inquiry_message_visible ON inquiry_message FOR ALL
  USING (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM inquiry i WHERE i.id = inquiry_message.inquiry_id))
  WITH CHECK (app_bypass() OR app_is_staff() OR EXISTS (SELECT 1 FROM inquiry i WHERE i.id = inquiry_message.inquiry_id));

-- 添付は、見えるお問い合わせから参照されているものも読める（書く側の条件は広げない。ポリシーは「または」で足される）
CREATE POLICY file_object_inquiry_visible ON file_object FOR SELECT
  USING (EXISTS (SELECT 1 FROM inquiry_message m WHERE m.file_ids ? file_object.id::text));

-- +goose Down
DROP POLICY file_object_inquiry_visible ON file_object;
DROP TABLE inquiry_message;
DROP TABLE inquiry;
DROP FUNCTION app_leads_participation(uuid);
ALTER TABLE participation_extra_schema DROP COLUMN ui_schema;
DROP FUNCTION extra_matches(jsonb, jsonb);
ALTER TABLE requirement DROP COLUMN target_conditions;
DROP INDEX inbox_item_announcement_idx;
ALTER TABLE inbox_item DROP COLUMN announcement_id;
-- 送っていない予約と取り消した配信は、前の形では表せないので消す
DELETE FROM announcement WHERE sent_at IS NULL;
DROP INDEX announcement_due_idx;
ALTER TABLE announcement DROP CONSTRAINT announcement_state_check;
ALTER TABLE announcement DROP COLUMN scheduled_at, DROP COLUMN sent_at, DROP COLUMN canceled_at;
