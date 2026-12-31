-- Kosensai ID の分離（KOSENSAI_ID_PLAN.md §5 の 3〜4 の T3b）。ログイン（パスキー・メールのコード・外部のアカウント・
-- 認証アプリ・リカバリーコード）・OIDC・SAML・Buddycom のログインの記録は services/accounts の表に移った。
-- HR の表からは、移った表と列を消す。移す前の中身は、accounts の DB への移行（SPEC-02 の移行の手順）で運ぶ前提。
-- HR に残るもの: session（HR の RP のセッション）・pre_session・rp_received_jti・rate_limit_hit・user_identities（旧 Hono が使う）・
-- dual_control_request（人の統合と非常時の CSV）・buddycom_grant（HR の割り当てと許可。同期の元）。
-- +goose Up
-- 移った操作の未決の申請は、もう実行できないので閉じる（決めた記録は残す）
UPDATE dual_control_request SET status = 'expired', decided_at = now()
WHERE status = 'pending' AND action NOT IN ('people.merge', 'buddycom.emergency_csv');

-- SAML の設定は accounts が持つ。HR の buddycom の SAML の有効化フラグは、もう読まない
DELETE FROM settings WHERE key = 'buddycom.saml_enabled';

-- 子から先に消す（OIDC・SAML の表は互いに参照する）
DROP TABLE IF EXISTS buddycom_login CASCADE;
DROP TABLE IF EXISTS saml_request_seen CASCADE;
DROP TABLE IF EXISTS saml_pending CASCADE;
DROP TABLE IF EXISTS saml_cert_notice CASCADE;
DROP TABLE IF EXISTS saml_signing_key CASCADE;
DROP TABLE IF EXISTS saml_sp CASCADE;
DROP TABLE IF EXISTS oidc_client_secret_reveal CASCADE;
DROP TABLE IF EXISTS oidc_session_client CASCADE;
DROP TABLE IF EXISTS oidc_refresh_token CASCADE;
DROP TABLE IF EXISTS oidc_token CASCADE;
DROP TABLE IF EXISTS oidc_code CASCADE;
DROP TABLE IF EXISTS oidc_consent CASCADE;
DROP TABLE IF EXISTS oidc_pairwise_key CASCADE;
DROP TABLE IF EXISTS oidc_pushed_request CASCADE;
DROP TABLE IF EXISTS oidc_auth_request CASCADE;
DROP TABLE IF EXISTS oidc_assertion_jti CASCADE;
DROP TABLE IF EXISTS oidc_signing_key CASCADE;
DROP TABLE IF EXISTS oidc_client CASCADE;
DROP TABLE IF EXISTS dpop_jti CASCADE;
DROP TABLE IF EXISTS recovery_code CASCADE;
DROP TABLE IF EXISTS totp_factor CASCADE;
DROP TABLE IF EXISTS passkey CASCADE;
DROP TABLE IF EXISTS federated_identity CASCADE;
DROP TABLE IF EXISTS email_otp CASCADE;

-- パスキーの用の識別子（accounts の表に移った）
ALTER TABLE person DROP COLUMN IF EXISTS webauthn_user_handle;

-- +goose Down
-- 戻せない: 移した表の中身（ログイン・セッション・OIDC・SAML の鍵・Buddycom のログインの記録）は accounts にしか残らない。
-- 戻すには accounts から移し直す（SPEC-02 の移行の手順）。何も戻さずに黙って成功させないよう、ここで止める。
DO $$ BEGIN
  RAISE EXCEPTION '00081_kosensai_id_split は戻せない（移したログイン・OIDC・SAML の表は accounts にある）';
END $$;
