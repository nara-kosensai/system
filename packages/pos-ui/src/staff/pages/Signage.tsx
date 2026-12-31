import { getSignage } from '../../api/pos';
import { useAutoReload } from '../../hooks/useAutoReload';
import { useLoad } from '../../hooks/useLoad';
import { ErrorBlock, LoadingBlock } from '../common';

/** サイネージ（21-FR-63・任意）。今日の売れた数だけを大きく出す。金額は出さない（端末の用途が signage のとき） */
export function SignagePage() {
  const data = useLoad(getSignage, 'signage');
  useAutoReload(true);
  if (data.error !== undefined)
    return (
      <ErrorBlock
        error={data.error}
        onRetry={data.reload}
        title="売れた数の読み込みに失敗しました"
      />
    );
  if (data.data === undefined) return <LoadingBlock label="読み込み中…" />;
  return (
    <div className="min-h-dvh bg-background p-6">
      <h1 className="mb-4 text-2xl font-semibold">今日の売れた数</h1>
      <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {data.data.items.map((item) => (
          <li key={item.productId} className="rounded-2xl border p-5">
            <p className="text-xl">{item.name}</p>
            <p className="text-6xl font-bold tabular-nums">{item.qty}</p>
          </li>
        ))}
      </ul>
    </div>
  );
}
