import { useEffect, useState } from 'react';

const CHECK_EVERY_MS = 5 * 60_000;
/** 手が空いてから読み込み直すまでの間（次の注文を打ち始めた瞬間に切り替わらないように） */
const IDLE_MS = 10_000;
const RELOADED_KEY = 'pos-reloaded-for';

/** index.html の入口のスクリプト（名前に版が入る）。なければ null（開発サーバーなど） */
export function entryOf(html: string): string | null {
  return /<script[^>]+src="(\/assets\/[^"]+\.js)"/.exec(html)?.[1] ?? null;
}

const currentEntry = () =>
  document.querySelector('script[src^="/assets/"]')?.getAttribute('src') ?? null;
const reloadPage = () => window.location.reload();

/**
 * 新しい版が出たら、手が空いているとき（idle）に自動で読み込み直す（21-FR-83）。
 * 同じ版のために読み込み直すのは1回だけ（配り替えの途中で古い版が返っても、繰り返さない）。
 */
export function useAutoReload(idle: boolean, reload: () => void = reloadPage): void {
  const [target, setTarget] = useState<string | null>(null);

  useEffect(() => {
    const current = currentEntry();
    if (current === null) return;
    let alive = true;
    const check = async () => {
      try {
        const res = await fetch('/index.html', { cache: 'no-store' });
        if (!res.ok) return;
        const next = entryOf(await res.text());
        if (
          alive &&
          next !== null &&
          next !== current &&
          sessionStorage.getItem(RELOADED_KEY) !== next
        )
          setTarget(next);
      } catch {
        // 通信が切れているときは、次の回に確かめる
      }
    };
    const timer = setInterval(() => void check(), CHECK_EVERY_MS);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, []);

  useEffect(() => {
    if (target === null || !idle) return;
    const timer = setTimeout(() => {
      sessionStorage.setItem(RELOADED_KEY, target);
      reload();
    }, IDLE_MS);
    return () => clearTimeout(timer);
  }, [target, idle, reload]);
}
