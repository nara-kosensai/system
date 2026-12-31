import { useEffect } from 'react';
import { getBoard, type Board } from '../../api/pos';
import { useLoad } from '../../hooks/useLoad';
import { useLive } from '../../hooks/useLive';
import { useAutoReload } from '../../hooks/useAutoReload';
import { useScreenWakeLock } from '../../lib/wakeLock';
import { LoadingBlock, ErrorBlock } from '../common';
import { useShopContext } from '../shopContext';
import type { PosShopEvents } from '../../api/events';

/**
 * 呼び出し表示（21-FR-44）。できあがりの番号を大きく出す。ログインは要らない（端末の Cookie）。
 * 通知で更新し、通知が届かなくても 10 秒ごとに取り直す。
 */
export function DisplayPage() {
  const { shop } = useShopContext();
  const board = useLoad<Board>(() => getBoard(shop.id), shop.id);
  useScreenWakeLock(true);
  useAutoReload(true);

  useLive<PosShopEvents>(`/api/v1/pos/shops/${shop.id}/events`, {
    order: () => reload(),
    resync: () => reload(),
  });

  const reload = board.reload;
  useEffect(() => {
    const timer = setInterval(reload, 10_000);
    return () => clearInterval(timer);
  }, [reload]);

  if (board.error !== undefined)
    return (
      <ErrorBlock
        error={board.error}
        onRetry={board.reload}
        title="呼び出し番号の読み込みに失敗しました"
      />
    );
  if (board.data === undefined) return <LoadingBlock label="読み込み中…" />;
  const { ready, preparing } = board.data;

  return (
    <div className="grid min-h-dvh grid-cols-1 gap-6 bg-background p-6 md:grid-cols-[2fr_1fr]">
      <section aria-labelledby="ready-title" className="flex flex-col gap-4">
        <h1 id="ready-title" className="text-2xl font-semibold">
          できあがりました
        </h1>
        <ul className="flex flex-wrap gap-4" aria-label="できあがりの番号">
          {ready.length === 0 && <li className="text-lg text-text-2">なし</li>}
          {ready.map((n) => (
            <li
              key={`r-${n}`}
              className="rounded-2xl border-2 border-success px-8 py-6 text-7xl font-bold tabular-nums text-text-success"
            >
              {n}
            </li>
          ))}
        </ul>
      </section>
      <section aria-labelledby="prep-title" className="flex flex-col gap-4">
        <h2 id="prep-title" className="text-xl font-semibold text-text-2">
          調理中
        </h2>
        <ul className="flex flex-wrap gap-3" aria-label="調理中の番号">
          {preparing.map((n) => (
            <li key={`p-${n}`} className="rounded-xl border px-5 py-3 text-3xl tabular-nums">
              {n}
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
