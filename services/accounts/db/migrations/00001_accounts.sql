-- Kosensai ID（accounts）の最初のスキーマ（KOSENSAI_ID_PLAN.md §5）。HR の DB とは別のデータベース。
-- 人の id（account.id）は HR の person.id と同じ UUID で、OIDC の sub になる。HR の属性（学籍番号・所属・旧 ID）は持たない。
-- 元は services/system の 00002（outbox）・00003（ID 基盤）・00005（TOTP）・00010/00040（招待）・00041（二者承認）・
-- 00051（レート制限の記録）・00068（操作履歴の不変性と検証の記録）。移行の時点で HR の表を切り離して、一つにまとめた。
-- +goose Up

-- 人（認証の主体）。メールは小文字で保存する（大文字小文字を区別しない一意性）
CREATE TABLE account (
  id            uuid PRIMARY KEY,
  email         text NOT NULL UNIQUE,                                   -- PII（小文字で保存）
  display_name  text NOT NULL,                                          -- PII
  status        text NOT NULL DEFAULT 'active'
                CHECK (status IN ('active', 'suspended', 'dormant', 'withdrawn')),
  is_admin      boolean NOT NULL DEFAULT false,
  admin_since   timestamptz,
  activated_at  timestamptz,
  last_seen_at  timestamptz,
  -- パスキーの user.id（不透明な64バイト）。最初のパスキーの登録で作る
  webauthn_user_handle bytea UNIQUE,
  version       integer NOT NULL DEFAULT 1,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  CHECK (email = lower(email))
);

CREATE TABLE passkey (
  id              uuid PRIMARY KEY,
  person_id       uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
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

-- Microsoft（と将来の外部アカウント）の結び付け
CREATE TABLE federated_identity (
  id             uuid PRIMARY KEY,
  person_id      uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  provider       text NOT NULL CHECK (provider IN ('microsoft', 'google', 'github', 'hatena')),
  subject        text NOT NULL, -- Microsoft は oid（なければ sub）
  tenant         text NOT NULL DEFAULT '', -- Microsoft の tid。他は空
  display_handle text, -- PII
  linked_at      timestamptz NOT NULL DEFAULT now(),
  last_used_at   timestamptz,
  UNIQUE (provider, tenant, subject)
);
-- Microsoft は1人1つ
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

-- ログイン前の状態（パスキーのチャレンジなど）。__Host-pre Cookie と結び付く（03-FR-56）
CREATE TABLE pre_session (
  token_hash bytea PRIMARY KEY,
  data       jsonb NOT NULL DEFAULT '{}',
  expires_at timestamptz NOT NULL
);

CREATE TABLE session (
  id           uuid PRIMARY KEY,
  token_hash   bytea NOT NULL UNIQUE,
  person_id    uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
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

-- 招待（03-FR-40〜41）。回復（03-FR-71）と、アカウントの登録の招待に使う。トークンは SHA-256 のハッシュだけを持つ。1回限り
CREATE TABLE invitation (
  id           uuid PRIMARY KEY,
  email        text NOT NULL,                           -- 宛先（小文字）
  purpose      text NOT NULL CHECK (purpose IN ('registration', 'recovery')),
  invited_by   uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  token_hash   bytea NOT NULL UNIQUE,
  expires_at   timestamptz NOT NULL,
  used_at      timestamptz,
  revoked_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (email = lower(email))
);
CREATE INDEX invitation_email_idx ON invitation (email);

-- 二者承認（03-FR-65）: 申請と別の管理者の承認の2段で行う操作の記録
CREATE TABLE dual_control_request (
  id           uuid PRIMARY KEY,
  action       text NOT NULL,
  payload      jsonb NOT NULL,
  requested_by uuid NOT NULL REFERENCES account (id),
  requested_at timestamptz NOT NULL,
  approved_by  uuid REFERENCES account (id),
  decided_at   timestamptz,
  status       text NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'expired')),
  CHECK (approved_by IS NULL OR approved_by <> requested_by)
);
CREATE INDEX dual_control_request_pending_idx ON dual_control_request (requested_at) WHERE status = 'pending';

-- 2段階認証（SPEC-05 §4）。シークレットは crypto.Envelope（用途 totp）で封じ、リカバリーコードは SHA-256 で持つ。
CREATE TABLE totp_factor (
  person_id     uuid PRIMARY KEY REFERENCES account (id) ON DELETE CASCADE,
  secret_enc    bytea NOT NULL,
  digits        smallint NOT NULL DEFAULT 6,
  period        smallint NOT NULL DEFAULT 30,
  algorithm     text NOT NULL DEFAULT 'SHA1',
  last_used_step bigint,
  failed_count  int NOT NULL DEFAULT 0,
  locked_until  timestamptz,
  confirmed_at  timestamptz,               -- null は登録中（未確定）
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE recovery_code (
  id          uuid PRIMARY KEY,
  person_id   uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
  code_hash   bytea NOT NULL,
  used_at     timestamptz,
  generation  int NOT NULL
);
CREATE INDEX recovery_code_person_idx ON recovery_code (person_id, generation);

-- 固定窓のレート制限（SPEC-19 §3-4）
CREATE TABLE rate_limit (
  key          text NOT NULL,
  window_start timestamptz NOT NULL,
  count        int NOT NULL,
  PRIMARY KEY (key, window_start)
);

-- レート制限の記録（SPEC-19 19-FR-30）。スライディングウィンドウの記録。古い行は定期的に消す。
CREATE TABLE rate_limit_hit (
  id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  key     text NOT NULL,
  at      timestamptz NOT NULL
);
CREATE INDEX rate_limit_hit_key_at_idx ON rate_limit_hit (key, at);

-- 操作履歴（SPEC-09 §4-5）。前の記録のハッシュを含めた連鎖で、改ざんを検知できる（libs/go/audit）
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

-- 操作履歴の不変性（09-FR-43）。書き換えは常に拒む。削除は保存期間の消去（app.audit_purge = 'on'）だけ許す
-- +goose StatementBegin
CREATE FUNCTION audit_event_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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

-- アウトボックス（libs/go/platform/outbox）。イベントは同じトランザクションで書き、配信は購読者ごとに記録する
CREATE TABLE outbox_events (
  id              uuid PRIMARY KEY,
  topic           text NOT NULL,
  aggregate_id    uuid NOT NULL,
  payload         jsonb NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  dispatched_at   timestamptz,
  attempts        int NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  last_error      text
);
CREATE INDEX outbox_events_pending_idx ON outbox_events (next_attempt_at) WHERE dispatched_at IS NULL;

CREATE TABLE outbox_deliveries (
  event_id     uuid NOT NULL REFERENCES outbox_events (id) ON DELETE CASCADE,
  subscriber   text NOT NULL,
  delivered_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (event_id, subscriber)
);

-- +goose Down
DROP TABLE outbox_deliveries;
DROP TABLE outbox_events;
DROP TABLE audit_anchor;
DROP TRIGGER audit_event_guard ON audit_event;
DROP FUNCTION audit_event_guard();
DROP TABLE audit_event;
DROP TABLE rate_limit_hit;
DROP TABLE rate_limit;
DROP TABLE recovery_code;
DROP TABLE totp_factor;
DROP TABLE dual_control_request;
DROP TABLE invitation;
DROP TABLE session, pre_session, email_otp, federated_identity, passkey, account;
