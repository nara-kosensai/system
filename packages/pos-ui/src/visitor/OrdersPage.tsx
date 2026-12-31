import { useEffect, useState } from 'react';
import { Alert, AlertDescription, AlertTitle } from '@kosensai/ui/components/alert';
import { Badge } from '@kosensai/ui/components/badge';
import { Button } from '@kosensai/ui/components/button';
import { ApiFailure, cancelPublicOrder, getPublicOrder, type PublicOrder } from '../api/pos';
import { messageFor } from '../api/messages';
import { subscribe } from '../lib/sse';
import { formatYen } from '../lib/time';
import { forgetOrder, savedOrders, type SavedOrder } from './store';
import type { PosPublicOrderEvents } from '../api/events';

const statusText: Record<PublicOrder['kitchenStatus'], string> = {
  received: '受付済み',
  cooking: '調理中',
  ready: 'できあがり。受け取りに来てください',
  served: '受け取り済み',
  cancelled: '取消済み',
};

/** この端末で注文した分の一覧。注文ごとに、進みを SSE で受け取って更新する */
export function OrdersPage({ navigate }: { navigate: (to: string) => void }) {
  const [list, setList] = useState<SavedOrder[]>(() => savedOrders());
  if (list.length === 0) {
    return (
      <Alert className="my-4">
        <AlertTitle>この端末の注文はありません</AlertTitle>
        <AlertDescription>
          <p>注文すると、ここで進みが見られます。</p>
          <Button className="mt-2" onClick={() => navigate('/m/')}>
            お店を探す
          </Button>
        </AlertDescription>
      </Alert>
    );
  }
  return (
    <div className="flex flex-col gap-4 py-4">
      <h1 className="text-xl font-semibold">注文の状態</h1>
      <ul className="flex flex-col gap-3">
        {list.map((saved) => (
          <li key={saved.token}>
            <OrderWatcher
              saved={saved}
              onForget={() => {
                forgetOrder(saved.token);
                setList(savedOrders());
              }}
            />
          </li>
        ))}
      </ul>
    </div>
  );
}

function OrderWatcher({ saved, onForget }: { saved: SavedOrder; onForget: () => void }) {
  const [order, setOrder] = useState<PublicOrder | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [online, setOnline] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let alive = true;
    getPublicOrder(saved.token).then(
      (o) => alive && setOrder(o),
      (e: unknown) => alive && setError(e),
    );
    const close = subscribe<PosPublicOrderEvents>(
      `/api/v1/pos/public/orders/${encodeURIComponent(saved.token)}/events`,
      {
        order: (data) => setOrder(data),
      },
      { onOpen: () => setOnline(true), onError: () => setOnline(false) },
    );
    return () => {
      alive = false;
      close();
    };
  }, [saved.token]);

  async function cancel() {
    setBusy(true);
    try {
      setOrder(await cancelPublicOrder(saved.token));
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  }

  if (error instanceof ApiFailure && error.status === 404) {
    return (
      <article className="flex flex-col gap-2 rounded-lg border p-4">
        <p className="font-semibold">
          {saved.shopName} {saved.number}番
        </p>
        <p className="text-sm text-text-2">この注文は見つかりません（完了または取消済み）。</p>
        <Button variant="outline" size="sm" className="w-fit" onClick={onForget}>
          一覧から消す
        </Button>
      </article>
    );
  }

  const ahead = order?.ahead ?? 0;
  return (
    <article
      className="flex flex-col gap-2 rounded-lg border p-4"
      aria-label={`${saved.shopName} ${saved.number}番の注文`}
    >
      <div className="flex items-start justify-between gap-2">
        <div>
          <p className="text-sm text-text-2">{saved.shopName}</p>
          <p className="text-4xl font-bold tabular-nums">{saved.number}</p>
        </div>
        {order ? (
          <Badge variant={order.kitchenStatus === 'ready' ? 'success' : 'outline'}>
            {statusText[order.kitchenStatus]}
          </Badge>
        ) : (
          <Badge variant="outline">読み込み中</Badge>
        )}
      </div>
      {order && (order.kitchenStatus === 'received' || order.kitchenStatus === 'cooking') && (
        <p className="text-sm">{ahead === 0 ? 'もうすぐです' : `前に ${ahead} 組`}</p>
      )}
      {error !== null && <p className="text-sm text-text-assertive">{messageFor(error)}</p>}
      {order && (
        <>
          <ul className="text-sm text-text-2">
            {order.items.map((i, idx) => (
              <li key={idx}>
                {i.name} × {i.qty}
              </li>
            ))}
          </ul>
          <p className="text-sm tabular-nums">合計 {formatYen(order.total)}</p>
        </>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {order?.cancellable && (
          <Button variant="outline" size="sm" disabled={busy} onClick={() => void cancel()}>
            この注文を取り消す
          </Button>
        )}
        {order && (order.kitchenStatus === 'served' || order.kitchenStatus === 'cancelled') && (
          <Button variant="ghost" size="sm" onClick={onForget}>
            一覧から消す
          </Button>
        )}
        {!online && order && <span className="text-xs text-text-2">接続待ち…</span>}
      </div>
    </article>
  );
}
