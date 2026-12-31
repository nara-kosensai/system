import { v1 } from './auth';
import { TEXTS } from './texts';
import type { components } from './api/schema';

// 所属（高実・執行部・放送部。SPEC-10 10-FR-55〜58）。高実は部門の所属で決まり、執行部・放送部はユーザーの画面で付ける
/** 所属の区分（OpenAPI の Me.groups。高実は部門の所属から導く） */
export type GroupCode = 'committee' | 'executive' | 'broadcast';
/** ユーザーの画面で付ける所属（執行部・放送部） */
export type RosterGroupCode = 'executive' | 'broadcast';
/** ユーザーの画面で付けられる所属（画面に出す順） */
export const ROSTER_GROUPS: RosterGroupCode[] = ['executive', 'broadcast'];
export const GROUP_LABEL: Record<GroupCode, string> = TEXTS.groupLabel;

/** ユーザーに付いた執行部・放送部と、その役職（AdminUser.groups） */
export type UserGroup = { code: RosterGroupCode; title: string };

/** OpenAPI の Me（GET /api/v1/me）。groups は所属の区分 */
export type OpenApiMe = components['schemas']['Me'];

// 画面遷移では複数のローダーが同時に /me を読むので、短時間は1回の通信を共有する
let meCache: { at: number; promise: Promise<OpenApiMe | null> } | null = null;
const ME_TTL_MS = 3000;

/** GET /api/v1/me（OpenAPI の Me）。取れなければ null（ほかの画面は使える） */
export function fetchOpenApiMe(): Promise<OpenApiMe | null> {
  if (meCache && Date.now() - meCache.at < ME_TTL_MS) return meCache.promise;
  const promise = v1<OpenApiMe>('/me').catch(() => null);
  meCache = { at: Date.now(), promise };
  return promise;
}

/** ログインしている人の所属。取れなければ空（ほかの画面は使える） */
export async function fetchMyGroups(): Promise<GroupCode[]> {
  return (await fetchOpenApiMe())?.groups ?? [];
}

/**
 * 利用者の登録だけの人（10-FR-58）: 執行部・放送部の所属があり、高実の所属・ほかの所属（団体・審査）がない人。
 * 見た目の制限で、本当の権限はサーバーが判定する。管理者は対象外（ホーム以外の画面も使う）。
 */
export function isRosterOnly(input: {
  isAdmin: boolean;
  groups: GroupCode[];
  /** 団体の参加・審査など、ほかの所属があるか */
  hasOtherWork: boolean;
}): boolean {
  const { isAdmin, groups, hasOtherWork } = input;
  if (isAdmin || hasOtherWork) return false;
  return groups.length > 0 && !groups.includes('committee');
}
