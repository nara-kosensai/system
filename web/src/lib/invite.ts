import { TEXTS } from './texts';
import {
  joinApi,
  type CreateInviteLinkBody,
  type InviteAffiliation,
  type InviteLicenseGroup,
  type InviteStatus,
  type JoinLinkView,
} from '@/lib/inviteApi';
import { ProblemError } from '@/lib/auth';

const T = TEXTS.invite;

/** 招待コードの表示名（KOS の API の値と対応する） */
export const AFFILIATION_LABEL: Record<InviteAffiliation, string> = {
  student: T.affiliationStudent,
  teacher: T.affiliationTeacher,
  external: T.affiliationExternal,
};

export const ROLE_LABEL: Record<string, string> = {
  representative: T.roleRepresentative,
  cook: T.roleCook,
  seller: T.roleSeller,
  ingredient_manager: T.roleIngredientManager,
  performer: T.rolePerformer,
  member: T.roleMember,
};

export const STATUS_LABEL: Record<InviteStatus, string> = {
  active: T.statusActive,
  expired: T.statusExpired,
  revoked: T.statusRevoked,
  exhausted: T.statusExhausted,
};

/** 状態の色（Badge の variant）。使えるものだけ目立たせる */
export const STATUS_VARIANT: Record<
  InviteStatus,
  'success' | 'secondary' | 'destructive' | 'outline'
> = {
  active: 'success',
  expired: 'outline',
  revoked: 'destructive',
  exhausted: 'secondary',
};

/** 期限の選択肢（期限は必ず決める。既定は14日、最長は90日） */
export const EXPIRY_OPTIONS = [
  { days: 7, label: T.expiryOptions },
  { days: 14, label: T.expiryOptions2 },
  { days: 30, label: T.expiryOptions3 },
  { days: 90, label: T.expiryOptions4 },
] as const;

export const DEFAULT_EXPIRY_DAYS = 14;

/** 今から days 日後の期限（ISO 8601 の文字列） */
export function expiresAtFromDays(days: number, now: Date = new Date()): string {
  return new Date(now.getTime() + days * 24 * 60 * 60 * 1000).toISOString();
}

/** 日時の表示（日本語の年月日と時刻） */
export function formatDateTime(iso: string): string {
  return new Date(iso).toLocaleString('ja-JP', { dateStyle: 'medium', timeStyle: 'short' });
}

export type InviteForm = {
  label: string;
  affiliation: InviteAffiliation;
  /** 参加の id（空なら参加なし。所属だけのコード） */
  participationId: string;
  /** 参加のときの役割（参加がなければ使わない） */
  role: string;
  /** Buddycom の利用者にする所属（空ならしない）。参加とは一緒に選べない */
  licenseGroup: InviteLicenseGroup | '';
  /** その所属での役職（所属を選んだら必須） */
  licenseTitle: string;
  expiresDays: number;
  /** 使える人数の上限（空なら無制限） */
  maxUses: string;
};

export const EMPTY_INVITE_FORM: InviteForm = {
  label: '',
  affiliation: 'student',
  participationId: '',
  role: 'member',
  licenseGroup: '',
  licenseTitle: '',
  expiresDays: DEFAULT_EXPIRY_DAYS,
  maxUses: '',
};

/** 画面の入力を、KOS の作成の要求にする。参加と役割は、両方つくか、どちらもつかないか */
export function toCreateBody(f: InviteForm, now: Date = new Date()): CreateInviteLinkBody {
  const body: CreateInviteLinkBody = {
    affiliation: f.affiliation,
    expiresAt: expiresAtFromDays(f.expiresDays, now),
  };
  const label = f.label.trim();
  if (label) body.label = label;
  if (f.participationId) {
    body.participationId = f.participationId;
    body.role = f.role || 'member';
  } else if (f.licenseGroup) {
    body.licenseGroup = f.licenseGroup;
    body.licenseTitle = f.licenseTitle.trim();
  }
  const max = f.maxUses.trim();
  if (max) body.maxUses = Number(max);
  return body;
}

/** コードの入力をそろえる（全角・小文字・空白・ハイフン）。サーバーも同じようにそろえる */
export const normalizeCode = (s: string): string =>
  s
    .normalize('NFKC')
    .replace(/[\s\-ー−]/g, '')
    .toUpperCase();

/** 招待コードの長さ（文字） */
export const INVITE_CODE_LENGTH = 8;

/** 登録の画面で、コードを使えない理由（KOS の問題の種類）を、次に何をすればよいかの文言にする */
export function joinErrorText(problem: string): string {
  if (problem === 'invite-link-unusable') return TEXTS.join.unusable;
  if (problem === 'rate-limited') return TEXTS.join.rateLimited;
  return TEXTS.join.checkFailed;
}

/** 登録に失敗して戻ってきたときと、以前の招待URL を開いたときの文言（?error=） */
export function joinNotice(error: string | null): string | null {
  if (error === 'unusable') return TEXTS.join.unusable;
  if (error === 'unavailable') return TEXTS.join.checkFailed;
  if (error === 'url') return TEXTS.join.urlRetired;
  return null;
}

/** 招待コードを確かめる。使えないコードは、理由の文言を返す */
export async function checkInviteCode(
  code: string,
): Promise<{ view: JoinLinkView; error: null } | { view: null; error: string }> {
  try {
    return { view: await joinApi.view(code), error: null };
  } catch (e) {
    return { view: null, error: joinErrorText(e instanceof ProblemError ? e.problem : '') };
  }
}
