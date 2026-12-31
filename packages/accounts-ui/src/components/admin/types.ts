// 管理の画面（連携アプリ・SAML と署名鍵・承認待ち）で使う API の形と、表示の文。
// 形は services/accounts/api/openapi.yaml の components に合わせる。

export interface OidcClient {
  id: string;
  name: string;
  logoUrl?: string;
  kind: 'confidential' | 'public';
  firstParty: boolean;
  redirectUris: string[];
  postLogoutRedirectUris: string[];
  backchannelLogoutUri?: string;
  allowedScopes: string[];
  subjectType: string;
  authMethod: 'client_secret_basic' | 'private_key_jwt' | 'none';
  hasSecret: boolean;
  requirePar?: boolean;
  service?: boolean;
  allowedResources?: string[];
  jwks?: Record<string, unknown>;
  fedcmOrigins: string[];
  accessTokenTtlSeconds: number;
  disabled: boolean;
  createdAt: string;
  updatedAt: string;
}

/** 連携アプリの登録・変更の入力（OidcClientInput） */
export interface OidcClientInput {
  id?: string;
  name: string;
  logoUrl?: string;
  kind: 'confidential' | 'public';
  firstParty?: boolean;
  redirectUris: string[];
  postLogoutRedirectUris?: string[];
  backchannelLogoutUri?: string;
  allowedScopes: string[];
  authMethod?: 'client_secret_basic' | 'private_key_jwt';
  jwks?: Record<string, unknown>;
  allowedResources?: string[];
  fedcmOrigins?: string[];
  accessTokenTtlSeconds: number;
  disabled?: boolean;
  note?: string;
}

export interface OidcClientSecret {
  clientId: string;
  clientSecret: string;
}

export interface SamlSp {
  id: string;
  name: string;
  entityId: string;
  acsUrl: string;
  nameIdFormat: string;
  signResponse: boolean;
  signAssertion: boolean;
  spCertPem?: string | null;
  disabled: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface SamlSpInput {
  name: string;
  entityId: string;
  acsUrl: string;
  nameIdFormat: 'urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress';
  signResponse: boolean;
  signAssertion: boolean;
  spCertPem?: string | null;
  disabled: boolean;
}

export interface SamlSigningKey {
  id: string;
  state: 'next' | 'active' | 'retired';
  certPem: string;
  notBefore: string;
  notAfter: string;
  valid: boolean;
  createdAt: string;
}

export interface SamlKeyRotation {
  step: 'prepare' | 'activate' | 'retire-next';
  key?: SamlSigningKey;
  dualRequest?: DualRequest;
}

export type DualAction =
  | 'people.totp_reset'
  | 'saml.sp.create'
  | 'saml.sp.update'
  | 'saml.key.activate'
  | 'oidc.client.create'
  | 'oidc.client.update'
  | 'oidc.client.delete'
  | 'oidc.key.emergency';

export type Verification = 'in_person' | 'id_card' | 'teacher_confirmed' | 'other';

/** 人を名前かメールで探した結果（GET /admin/people/search） */
export interface PersonHit {
  id: string;
  name: string;
  email: string;
}

export interface DualRequest {
  id: string;
  action: DualAction;
  personId?: string;
  personName?: string;
  verification?: Verification;
  spId?: string;
  sp?: SamlSpInput;
  keyId?: string;
  clientId?: string;
  client?: OidcClientInput;
  note?: string;
  status: 'pending' | 'approved' | 'rejected' | 'expired';
  requestedBy: string;
  requestedAt: string;
  approvedBy?: string;
  decidedAt?: string;
}

export const ACTION_LABEL: Record<DualAction, string> = {
  'people.totp_reset': '認証アプリの解除',
  'saml.sp.create': 'SAML の接続先の登録',
  'saml.sp.update': 'SAML の接続先の変更',
  'saml.key.activate': 'SAML の署名鍵の切り替え',
  'oidc.client.create': '連携アプリの登録',
  'oidc.client.update': '連携アプリの変更',
  'oidc.client.delete': '連携アプリの削除',
  'oidc.key.emergency': 'OIDC の署名鍵の緊急の入れ替え',
};

export const VERIFICATION_LABEL: Record<Verification, string> = {
  in_person: '対面で確認',
  id_card: '身分証で確認',
  teacher_confirmed: '教員が確認',
  other: 'その他',
};

export const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** 管理の画面の共通の失敗の文（ほかの画面と同じ文を使い、自分の申請の承認は別の文にする） */
export const SELF_TEXT = '自分の申請は承認できません。別の管理者に頼んでください。';
export const DECIDED_TEXT = 'この申請はすでに決まっています。一覧を更新します。';
