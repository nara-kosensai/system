import { useEffect, useSyncExternalStore } from 'react';
import type { components } from './api/schema';
import { v1 } from './auth';

export type NoticeAttachment = components['schemas']['NoticeAttachment'];

// 受信箱（SPEC-12）。KOS の API の /inbox
export type InboxItem = {
  id: string;
  kind: 'todo' | 'notice';
  title: string;
  body: string;
  link: string;
  dueAt?: string;
  priority: number;
  source: string;
  createdAt: string;
  read: boolean;
  done: boolean;
  /** お知らせの添付。なければ省く */
  attachments?: NoticeAttachment[];
};
export type InboxCount = { unread: number; openTodos: number };
export type InboxPrefs = { email: boolean; push: boolean };

export const inboxApi = {
  /** 期限の近い順。完了した「やること」は含まない */
  list: () => v1<InboxItem[]>('/inbox'),
  count: () => v1<InboxCount>('/inbox/count'),
  read: (id: string) => v1<void>(`/inbox/${encodeURIComponent(id)}/read`, 'POST'),
  prefs: () => v1<InboxPrefs>('/inbox/preferences'),
  setPrefs: (p: InboxPrefs) => v1<void>('/inbox/preferences', 'PUT', p),
};

/**
 * 全文を画面の中で開くお知らせ（本文か添付がある、お知らせの配信）。
 * システムの通知の本文は Markdown として扱わないので、開かない（今のまま）。ホームと受信箱で共用する。
 */
export const hasNoticeDetail = (i: InboxItem): boolean =>
  i.source === 'announcement' && (i.body.trim() !== '' || (i.attachments?.length ?? 0) > 0);

/** ホームに出す受信箱。使えない・取れないときは空にして、ほかのカードを出す */
export const inboxForHome = (): Promise<InboxItem[]> => inboxApi.list().catch(() => []);

/** このアプリに画面がある URL の先頭 */
const APP_ROOTS = [
  'staff',
  'stage',
  'admin',
  'inbox',
  'settings',
  'shifts',
  'map',
  'org',
  'orgs',
  'review',
];

export type InboxLink = { href: string; kind: 'app' | 'document' };

/**
 * 項目のリンクの開き方。app は画面の移動、document は別のサイト・ファイル。
 * まだ画面のない行き先（提出・参加など）と、http(s) 以外は null（リンクにしない）。
 */
export function inboxLink(link: string): InboxLink | null {
  if (!link) return null;
  if (link.startsWith('/api/v1/exports/')) return { href: link, kind: 'document' };
  let url: URL;
  try {
    url = new URL(link, window.location.origin);
  } catch {
    return null;
  }
  if (url.protocol !== 'https:' && url.protocol !== 'http:') return null;
  if (url.origin !== window.location.origin) return { href: url.href, kind: 'document' };
  // 団体（参加）の画面。サーバーの通知は参加・要件の URL で送るので、団体の画面の URL に直す
  const participation = url.pathname.match(/^\/participations\/([^/]+)$/);
  if (participation) return { href: `/orgs/${participation[1]}`, kind: 'app' };
  const requirement = url.pathname.match(/^\/requirements\/([^/]+)$/);
  const pid = url.searchParams.get('participation');
  if (requirement && pid)
    return { href: `/orgs/${pid}/submissions/${requirement[1]}`, kind: 'app' };
  // 審査待ち（段の担当に来る「やること」）。提出の審査の画面へ（サーバーの通知は /submissions/{id} の URL）
  const submission = url.pathname.match(/^\/submissions\/([^/]+)$/);
  if (submission) return { href: `/review/submissions/${submission[1]}`, kind: 'app' };
  const root = url.pathname.split('/')[1] ?? '';
  if (root !== '' && !APP_ROOTS.includes(root)) return null;
  return { href: url.pathname + url.search + url.hash, kind: 'app' };
}

// ───────── 件数（ナビの印） ─────────

let count: InboxCount | null = null;
let loadedAt = 0;
const listeners = new Set<() => void>();
const FRESH_MS = 30_000;

/** 件数を取り直す。force でなければ、直近の結果を使い回す */
export async function refreshInboxCount(force = false) {
  if (!force && Date.now() - loadedAt < FRESH_MS) return;
  loadedAt = Date.now();
  try {
    count = await inboxApi.count();
    listeners.forEach((l) => l());
  } catch {
    // 件数が出せなくても、画面の操作には影響しない
  }
}

/** 未読の件数。画面を移ったとき・アプリに戻ったときに取り直す */
export function useInboxCount(pathname: string): number {
  useEffect(() => void refreshInboxCount(), [pathname]);
  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === 'visible') void refreshInboxCount();
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => document.removeEventListener('visibilitychange', onVisible);
  }, []);
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => count?.unread ?? 0,
  );
}
