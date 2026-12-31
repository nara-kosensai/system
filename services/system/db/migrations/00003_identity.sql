-- ID 基盤（SPEC-03）と操作履歴（SPEC-09）。
-- SPEC-02 §5-2 の「拡張」の段: 新しい表を足し、既存の users・user_identities を写す。
-- Hono が users を書き換えている間は、トリガーで person に写し続ける（users が正）。
-- +goose Up

-- 人（認証に関わる列。業務の列は SPEC-10 で足す）
CREATE TABLE person (
  id            uuid PRIMARY KEY,
  legacy_id     integer UNIQUE REFERENCES users (id) ON DELETE CASCADE, -- 旧 users.id
  email         text NOT NULL UNIQUE,                                   -- PII（小文字で保存）
  display_name  text NOT NULL,                                          -- PII
  affiliation   text NOT NULL CHECK (affiliation IN ('student', 'teacher', 'external')),
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('invited', 'active', 'suspended', 'dormant')),
  is_admin      boolean NOT NULL DEFAULT false,
  admin_since   timestamptz,
  activated_at  timestamptz,
  -- パスキーの user.id（不透明な64バイト）。最初のパスキーの登録で作る
  webauthn_user_handle bytea UNIQUE,
  version       integer NOT NULL DEFAULT 1,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  CHECK (email = lower(email))
);

CREATE TABLE passkey (
  id              uuid PRIMARY KEY,
  person_id       uuid NOT NULL REFERENCES person ON DELETE CASCADE,
  credential_id   bytea NOT NULL UNIQUE,
  public_key      bytea NOT NULL,
  sign_count      bigint NOT NULL,
  transports      text[] NOT NULL DEFAULT '{}',
  backup_eligible boolean NOT NULL,
  backup_state    boolean NOT NULL,
  aaguid          uuid,
  nickname        text,
  flagged_at      timestamptz, -- signCount の後退など。付いたものではログインできない
  last_used_at    timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX passkey_person_idx ON passkey (person_id);

-- Microsoft と、SPEC-04 の外部アカウントで共用
CREATE TABLE federated_identity (
  id             uuid PRIMARY KEY,
  person_id      uuid NOT NULL REFERENCES person ON DELETE CASCADE,
  provider       text NOT NULL CHECK (provider IN ('microsoft', 'google', 'github', 'hatena')),
  subject        text NOT NULL, -- Microsoft は oid（なければ sub）
  tenant         text NOT NULL DEFAULT '', -- Microsoft の tid。他は空
  display_handle text, -- PII
  linked_at      timestamptz NOT NULL DEFAULT now(),
  last_used_at   timestamptz,
  UNIQUE (provider, tenant, subject)
);
-- Microsoft は1人1つ（既存の user_identities と同じ）
CREATE UNIQUE INDEX federated_identity_microsoft_person ON federated_identity (person_id) WHERE provider = 'microsoft';

CREATE TABLE email_otp (
  id          uuid PRIMARY KEY,
  email       text NOT NULL, -- PII
  code_mac    bytea NOT NULL,
  purpose     text NOT NULL CHECK (purpose IN ('login', 'invitation', 'step_up')),
  attempts    int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  consumed_at timestamptz
);
CREATE INDEX email_otp_email_idx ON email_otp (email, purpose, created_at DESC);

-- ログイン前の状態（パスキーのチャレンジ、OAuth の state など）。__Host-pre Cookie と結び付く（03-FR-56）
CREATE TABLE pre_session (
  token_hash bytea PRIMARY KEY,
  data       jsonb NOT NULL DEFAULT '{}',
  expires_at timestamptz NOT NULL
);

CREATE TABLE session (
  id           uuid PRIMARY KEY,
  token_hash   bytea NOT NULL UNIQUE,
  person_id    uuid NOT NULL REFERENCES person ON DELETE CASCADE,
  amr          text[] NOT NULL,
  aal          text NOT NULL CHECK (aal IN ('aal1', 'aal2')),
  auth_time    timestamptz NOT NULL,
  factor_times jsonb NOT NULL, -- {"passkey": "2027-…", "totp": "…"}
  device_label text,
  ip_prefix    inet, -- PII
  created_at   timestamptz NOT NULL,
  last_seen_at timestamptz NOT NULL,
  expires_at   timestamptz NOT NULL,
  revoked_at   timestamptz
);
CREATE INDEX session_person_idx ON session (person_id) WHERE revoked_at IS NULL;

-- 固定窓のレート制限（SPEC-19 §3-4）
CREATE TABLE rate_limit (
  key          text NOT NULL,
  window_start timestamptz NOT NULL,
  count        int NOT NULL,
  PRIMARY KEY (key, window_start)
);

-- 操作履歴（SPEC-09 §4-5）。前の記録のハッシュを含めた連鎖で、改ざんを検知できる
CREATE TABLE audit_event (
  seq              bigserial PRIMARY KEY,
  id               uuid UNIQUE NOT NULL,
  at               timestamptz NOT NULL,
  actor_person_id  uuid,
  actor_session_id uuid,
  action           text NOT NULL,
  resource_kind    text,
  resource_id      text,
  result           text NOT NULL CHECK (result IN ('success', 'denied', 'error')),
  reason           text,
  request_id       text,
  ip_prefix        inet,
  changes          jsonb,
  prev_hash        bytea NOT NULL,
  hash             bytea NOT NULL
);
CREATE INDEX audit_event_resource_idx ON audit_event (resource_kind, resource_id, at);
CREATE INDEX audit_event_actor_idx ON audit_event (actor_person_id, at);

-- 所属（affiliation）をメールのドメインから決める。学生・教員のドメインは計画書 §4-2
-- +goose StatementBegin
CREATE FUNCTION affiliation_of(email text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE split_part(lower(email), '@', 2)
    WHEN 'nara.kosen-ac.jp' THEN 'student'
    WHEN 'nara-k.ac.jp' THEN 'teacher'
    ELSE 'external' END
$$;
-- +goose StatementEnd

-- 既存の利用者を写す（移行の段）
INSERT INTO person (id, legacy_id, email, display_name, affiliation, is_admin, admin_since, activated_at)
SELECT gen_random_uuid(), u.id, lower(u.email), u.name, affiliation_of(u.email), u.is_admin, u.admin_since, u.activated_at
FROM users u;

INSERT INTO federated_identity (id, person_id, provider, subject, tenant, linked_at)
SELECT gen_random_uuid(), p.id, 'microsoft', ui.oid, ui.tid, ui.bound_at
FROM user_identities ui JOIN person p ON p.legacy_id = ui.user_id;

-- users → person の同期（Hono の管理画面での作成・変更。削除は legacy_id の ON DELETE CASCADE）
-- +goose StatementBegin
CREATE FUNCTION sync_person_from_users() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    INSERT INTO person (id, legacy_id, email, display_name, affiliation, is_admin, admin_since, activated_at)
    VALUES (gen_random_uuid(), NEW.id, lower(NEW.email), NEW.name, affiliation_of(NEW.email), NEW.is_admin, NEW.admin_since, NEW.activated_at)
    ON CONFLICT (email) DO UPDATE SET legacy_id = EXCLUDED.legacy_id, display_name = EXCLUDED.display_name,
      is_admin = EXCLUDED.is_admin, admin_since = EXCLUDED.admin_since, activated_at = EXCLUDED.activated_at, updated_at = now();
  ELSE
    UPDATE person SET email = lower(NEW.email), display_name = NEW.name, affiliation = affiliation_of(NEW.email),
      is_admin = NEW.is_admin, admin_since = NEW.admin_since, activated_at = NEW.activated_at,
      version = version + 1, updated_at = now()
    WHERE legacy_id = NEW.id;
    -- メールの変更では Microsoft の結び付けを外す（Hono の既存の規則と同じ）
    IF lower(NEW.email) <> lower(OLD.email) THEN
      DELETE FROM federated_identity f USING person p
      WHERE f.person_id = p.id AND p.legacy_id = NEW.id AND f.provider = 'microsoft';
    END IF;
    -- 管理者でなくなったら、セッションを作り直させる（権限の変更。03-FR-52）
    IF OLD.is_admin AND NOT NEW.is_admin THEN
      UPDATE session s SET revoked_at = now() FROM person p
      WHERE s.person_id = p.id AND p.legacy_id = NEW.id AND s.revoked_at IS NULL;
    END IF;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER users_sync_person AFTER INSERT OR UPDATE ON users FOR EACH ROW EXECUTE FUNCTION sync_person_from_users();

-- 管理者が Entra の結び付けを外したとき（Hono の DELETE /api/admin/users/:id/identity）
-- +goose StatementBegin
CREATE FUNCTION sync_identity_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  DELETE FROM federated_identity f USING person p
  WHERE f.person_id = p.id AND p.legacy_id = OLD.user_id AND f.provider = 'microsoft';
  RETURN OLD;
END $$;
-- +goose StatementEnd
CREATE TRIGGER user_identities_sync_delete AFTER DELETE ON user_identities FOR EACH ROW EXECUTE FUNCTION sync_identity_delete();

-- 移行の段の間に Hono が新しく結び付けたとき
-- +goose StatementBegin
CREATE FUNCTION sync_identity_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO federated_identity (id, person_id, provider, subject, tenant, linked_at)
  SELECT gen_random_uuid(), p.id, 'microsoft', NEW.oid, NEW.tid, NEW.bound_at FROM person p WHERE p.legacy_id = NEW.user_id
  ON CONFLICT DO NOTHING;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER user_identities_sync_insert AFTER INSERT ON user_identities FOR EACH ROW EXECUTE FUNCTION sync_identity_insert();

-- アプリのロールは操作履歴を書き換え・削除できない（09-FR-43）。ロールの分離は本番の DB ユーザーで行う
-- +goose StatementBegin
CREATE FUNCTION audit_event_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'audit_event は追記だけです';
END $$;
-- +goose StatementEnd
CREATE TRIGGER audit_event_no_update BEFORE UPDATE OR DELETE ON audit_event FOR EACH ROW EXECUTE FUNCTION audit_event_immutable();

-- +goose Down
DROP TRIGGER user_identities_sync_insert ON user_identities;
DROP TRIGGER user_identities_sync_delete ON user_identities;
DROP FUNCTION sync_identity_insert();
DROP TRIGGER users_sync_person ON users;
DROP FUNCTION sync_identity_delete();
DROP FUNCTION sync_person_from_users();
DROP TABLE audit_event;
DROP FUNCTION audit_event_immutable();
DROP TABLE rate_limit, session, pre_session, email_otp, federated_identity, passkey, person;
DROP FUNCTION affiliation_of(text);
