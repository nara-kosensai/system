import { v1 } from './auth';

// 招待コード（管理者と団体の代表者が作り、人が入力して登録する。KOS の API の /invite-links と /join。API の名前は招待URL のころのまま）
export type InviteAffiliation = 'student' | 'teacher' | 'external';
/** Buddycom の利用者にできる所属（高実は実行委員の所属で決まるので選べない） */
export type InviteLicenseGroup = 'executive' | 'broadcast';
export type InviteStatus = 'active' | 'expired' | 'revoked' | 'exhausted';
export type InviteLinkUser = { personId: string; displayName: string; usedAt: string };
export type InviteLink = {
  id: string;
  /** コード（使えるものだけ。控えのない古いコードにはない） */
  code?: string;
  label?: string;
  affiliation: InviteAffiliation;
  participationId?: string;
  participationName?: string;
  organizationName?: string;
  role?: string;
  /** Buddycom の利用者にする所属と役職（10-FR-56） */
  licenseGroup?: InviteLicenseGroup;
  licenseTitle?: string;
  createdAt: string;
  expiresAt: string;
  maxUses?: number;
  uses: number;
  status: InviteStatus;
  revokedAt?: string;
  users: InviteLinkUser[];
};
export type CreatedInviteLink = InviteLink & { code: string };
export type InviteTarget = {
  /** 参加の種類（選べる役職が変わる。10-FR-81） */
  kind: 'exhibit' | 'shop' | 'stage';
  participationId: string;
  participationName: string;
  organizationName: string;
};
export type CreateInviteLinkBody = {
  label?: string;
  affiliation: InviteAffiliation;
  participationId?: string;
  role?: string;
  licenseGroup?: InviteLicenseGroup;
  licenseTitle?: string;
  expiresAt: string;
  maxUses?: number;
};
/** 登録の画面に出す内容（使えるコードを入れたときだけ） */
export type JoinLinkView = {
  affiliation: InviteAffiliation;
  participationName?: string;
  organizationName?: string;
  role?: string;
  expiresAt: string;
};

export const inviteApi = {
  list: () => v1<InviteLink[]>('/invite-links'),
  targets: () => v1<InviteTarget[]>('/invite-links/targets'),
  create: (body: CreateInviteLinkBody) => v1<CreatedInviteLink>('/invite-links', 'POST', body),
  revoke: (id: string) => v1<void>(`/invite-links/${encodeURIComponent(id)}`, 'DELETE'),
};

/** その参加の、今使える招待コード（代表者と管理者） */
export const activeInvitesOf = async (participationId: string): Promise<InviteLink[]> =>
  (await inviteApi.list()).filter(
    (l) => l.participationId === participationId && l.status === 'active',
  );

export const joinApi = {
  view: (code: string) => v1<JoinLinkView>(`/join/${encodeURIComponent(code)}`),
  /** ログイン中の自分に、コードの所属を付ける */
  redeem: (code: string) => v1<void>('/me/invite-code', 'POST', { code }),
};

/** 招待コードを一度も使っていない人（10-FR-54） */
export type UnusedPerson = {
  personId: string;
  displayName: string;
  email: string;
  affiliation: InviteAffiliation;
  /** 今の年度の部門と団体の名前 */
  belongs: string[];
  /** ほかに代表者のいない団体の代表者（消せない） */
  soleRepresentative: boolean;
};
export type SkipReason = 'not-unused' | 'representative-required' | 'has-records';
export type DeleteUnusedResult = {
  deleted: number;
  skipped: { personId: string; reason: SkipReason }[];
};

export const unusedApi = {
  list: () => v1<UnusedPerson[]>('/invite-links/unused-people'),
  delete: (personIds: string[]) =>
    v1<DeleteUnusedResult>('/invite-links/unused-people/delete', 'POST', { personIds }),
};
