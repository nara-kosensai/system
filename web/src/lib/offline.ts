import { useSyncExternalStore } from 'react';

// 電波が弱いときのために、自分のシフト・希望・マップの印だけを端末に控えておく。
// 通信が失敗したときだけ控えを返し、いつの情報かを画面に出す。ログアウト時に消す（pwaCache.ts）。
export const SNAPSHOT_PREFIX = 'hr:snap:';
/** 入力途中の下書き。控えと同じく、利用者が変わる・ログアウトするときに消す */
export const DRAFT_PREFIX = 'availability-draft:';
/** 最後に使ったワークスペースと画面（workspaces.ts の NAV_PREFIX と同じ）。同じく消す */
const NAV_PREFIX = 'hr:nav:';
const OWNER_KEY = 'hr:snap-owner';

type Snapshot<T> = { savedAt: string; data: T };

/** 控えを使っている資源 → 控えた時刻 */
let stale = new Map<string, string>();
let staleSince: string | null = null;
const listeners = new Set<() => void>();
const publish = () => {
  staleSince = [...stale.values()].sort()[0] ?? null;
  listeners.forEach((l) => l());
};

/** 通信そのものが失敗した（オフライン・圏外）。サーバーが返したエラーは含めない */
export const isNetworkError = (e: unknown) => e instanceof TypeError;

function readSnapshot<T>(key: string): Snapshot<T> | null {
  try {
    return JSON.parse(localStorage.getItem(SNAPSHOT_PREFIX + key) ?? 'null') as Snapshot<T> | null;
  } catch {
    return null;
  }
}

/**
 * fetcher が成功したら結果を控え、通信が失敗したら控えを返す。
 * 控えがなければ元のエラーを投げる。サーバーのエラー（401 など）はそのまま投げる。
 */
export async function withSnapshot<T>(key: string, fetcher: () => Promise<T>): Promise<T> {
  try {
    const data = await fetcher();
    // ログアウト状態（null）は控えない。オフラインでログイン済みに見せないため
    if (data !== null)
      try {
        const snap: Snapshot<T> = { savedAt: new Date().toISOString(), data };
        localStorage.setItem(SNAPSHOT_PREFIX + key, JSON.stringify(snap));
      } catch {
        // 保存できない環境では控えなしで動く
      }
    if (stale.delete(key)) publish();
    return data;
  } catch (e) {
    if (!isNetworkError(e)) throw e;
    const snap = readSnapshot<T>(key);
    if (!snap) throw e;
    stale = new Map(stale).set(key, snap.savedAt);
    publish();
    return snap.data;
  }
}

/** 控えの情報を見せているとき、その時刻（いちばん古いもの）。最新なら null */
export function useStaleSince(): string | null {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => staleSince,
  );
}

/**
 * 今ログインしている利用者を伝える。ログアウト状態（null）や、前回と別の利用者のときは、
 * 前の人の控えと下書きをすべて消す（共用の端末で次の人に見せない）。
 */
export function adoptOwner(id: number | string | null) {
  try {
    const prev = localStorage.getItem(OWNER_KEY);
    if (id === null) {
      clearSnapshots();
    } else if (prev !== String(id)) {
      clearSnapshots();
      localStorage.setItem(OWNER_KEY, String(id));
    }
  } catch {
    // 保存できない環境では何もしない
  }
}

export function clearSnapshots() {
  try {
    localStorage.removeItem(OWNER_KEY);
    for (const k of Object.keys(localStorage))
      if ([SNAPSHOT_PREFIX, DRAFT_PREFIX, NAV_PREFIX].some((p) => k.startsWith(p)))
        localStorage.removeItem(k);
  } catch {
    // 何もしない
  }
  stale = new Map();
  publish();
}
