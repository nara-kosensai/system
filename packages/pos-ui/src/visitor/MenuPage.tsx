import { useEffect, useMemo, useRef, useState } from 'react';
import { Alert, AlertDescription, AlertTitle } from '@kosensai/ui/components/alert';
import { Button } from '@kosensai/ui/components/button';
import { Skeleton } from '@kosensai/ui/components/skeleton';
import { ApiFailure, createPublicOrder, getPublicMenu, isNetworkError } from '../api/pos';
import { messageFor } from '../api/messages';
import { useLoad } from '../hooks/useLoad';
import {
  cartSummary,
  canAddOne,
  changeQty,
  pruneCart,
  sameCart,
  validateForOrder,
  type Cart,
  type CartProduct,
} from '../lib/cart';
import { allergenText } from '../lib/allergens';
import { retryOnNetworkError } from '../lib/retry';
import { uuidv7 } from '../lib/uuid';
import { formatYen } from '../lib/time';
import { pushSupported, subscribeForOrder, type PushState } from './push';
import { deviceId, newToken, saveOrder, type SavedOrder } from './store';
import { TEXTS } from '../lib/texts';

const closedText: Record<string, string> = {
  closed: 'まだ営業していません',
  paused: '店舗は受付を停止中です',
  global: '現在、全店舗で受付を停止中です',
  queue_full: TEXTS.menu.queueFull,
};

/**
 * 来場者のメニューと注文（21-FR-50・51）。ログインなし。品切れは選べず、合計を出し、注文の番号と見るための URL を出す。
 * 注文の ID と秘密のトークンは確定の前に端末で作り、通信が切れたら同じもので送り直す（二重にならない）。
 */
export function MenuPage({ code, navigate }: { code: string; navigate: (to: string) => void }) {
  const menu = useLoad(() => getPublicMenu(code), code);
  const [category, setCategory] = useState<string>('all');
  const [cart, setCartState] = useState<Cart>({});
  const [sending, setSending] = useState(false);
  const [placed, setPlaced] = useState<SavedOrder | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [push, setPush] = useState<PushState | null>(null);
  const pending = useRef<{ id: string; token: string } | null>(null);

  const data = menu.data;
  const perItem = data?.limits.perItem ?? 10;
  const totalLimit = data?.limits.total ?? 20;
  const cartProducts: CartProduct[] = useMemo(
    () =>
      (data?.products ?? []).map((p) => ({
        id: p.id,
        name: p.name,
        price: p.price,
        soldOut: p.soldOut,
        stock: null,
      })),
    [data],
  );
  // 品切れになった商品は、表示と注文の両方から外す
  const live = pruneCart(cart, cartProducts);
  const summary = cartSummary(live, cartProducts);
  const setCart = (next: Cart) => {
    pending.current = null;
    setCartState(next);
  };
  // 品切れ・上限で外れた分をカートの状態にも反映する（表示と注文は live を使う）
  useEffect(() => {
    if (!sameCart(live, cart)) setCartState(live);
  }, [live, cart]);

  if (menu.error !== undefined) {
    const notFound = menu.error instanceof ApiFailure && menu.error.status === 404;
    return (
      <Alert variant="destructive" className="my-4">
        <AlertTitle>
          {notFound ? 'この店舗は見つかりません' : 'メニューの読み込みに失敗しました'}
        </AlertTitle>
        <AlertDescription>
          <p>{notFound ? 'QR コードや URL を確認してください。' : messageFor(menu.error)}</p>
          {!notFound && (
            <Button variant="outline" size="sm" className="mt-2" onClick={menu.reload}>
              再読み込み
            </Button>
          )}
        </AlertDescription>
      </Alert>
    );
  }
  if (data === undefined) {
    return (
      <div className="flex flex-col gap-3 py-4" aria-busy="true">
        <Skeleton className="h-8 w-2/3" />
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-24 w-full" />
      </div>
    );
  }

  const accepting = data.accepting;
  const categories = data.categories;
  const visible = data.products.filter((p) => category === 'all' || p.categoryId === category);
  const atTotalLimit = summary.count >= totalLimit;

  async function submit() {
    const problem = validateForOrder(live);
    if (problem) {
      setNotice(problem);
      return;
    }
    const current = pending.current ?? (pending.current = { id: uuidv7(), token: newToken() });
    const lines = summary.lines.map((l) => ({ productId: l.productId, qty: l.qty }));
    setSending(true);
    setNotice(null);
    try {
      const order = await retryOnNetworkError(
        () =>
          createPublicOrder(code, {
            id: current.id,
            token: current.token,
            deviceId: deviceId(),
            lines,
          }),
        { isNetworkError, attempts: 3 },
      );
      const saved: SavedOrder = {
        token: current.token,
        id: current.id,
        shopCode: code,
        shopName: order.shopName,
        number: order.number,
        createdAt: order.createdAt,
      };
      saveOrder(saved);
      pending.current = null;
      setCartState({});
      setPlaced(saved);
      setPush(null);
    } catch (e) {
      if (!isNetworkError(e)) pending.current = null;
      setNotice(messageFor(e));
      if (e instanceof ApiFailure && e.status === 409) menu.reload();
    } finally {
      setSending(false);
    }
  }

  if (placed) {
    return (
      <Placed
        saved={placed}
        pushKey={data.pushKey}
        push={push}
        onPush={async () => {
          try {
            setPush(await subscribeForOrder(placed.token, data.pushKey ?? ''));
          } catch {
            setPush('denied');
          }
        }}
        onAgain={() => setPlaced(null)}
        navigate={navigate}
      />
    );
  }

  return (
    <div className="flex flex-col gap-4 pb-40">
      <header className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold">{data.shop.name}</h1>
        {data.shop.place && <p className="text-sm text-text-2">{data.shop.place}</p>}
        <p className="text-sm text-text-2">お支払いは店頭で。受け取りは番号でお呼びします。</p>
      </header>

      {!accepting && (
        <Alert variant="warning">
          <AlertTitle>受付を停止中です</AlertTitle>
          <AlertDescription>
            {closedText[data.closedReason ?? 'paused'] ?? '現在注文を受け付けていません'}
          </AlertDescription>
        </Alert>
      )}
      {data.waiting > 0 && accepting && (
        <p className="text-sm text-text-2">現在 {data.waiting} 組待ちです。</p>
      )}

      {categories.length > 0 && (
        <div className="flex flex-wrap gap-2" role="group" aria-label="分類">
          <Button
            size="sm"
            variant={category === 'all' ? 'default' : 'outline'}
            aria-pressed={category === 'all'}
            onClick={() => setCategory('all')}
          >
            すべて
          </Button>
          {categories.map((c) => (
            <Button
              key={c.id}
              size="sm"
              variant={category === c.id ? 'default' : 'outline'}
              aria-pressed={category === c.id}
              onClick={() => setCategory(c.id)}
            >
              {c.name}
            </Button>
          ))}
        </div>
      )}

      <ul className="grid grid-cols-2 gap-3">
        {visible.map((p) => {
          const cp = cartProducts.find((x) => x.id === p.id);
          const can =
            cp !== undefined && canAddOne(live, cp, perItem) && !atTotalLimit && accepting;
          return (
            <li key={p.id}>
              <Button
                variant={p.soldOut ? 'outline' : 'default'}
                disabled={!can}
                aria-label={
                  p.soldOut
                    ? TEXTS.common.soldOutItem(p.name, formatYen(p.price))
                    : `${p.name} ${formatYen(p.price)}`
                }
                onClick={() => setCart(changeQty(live, p.id, 1, perItem))}
                className="flex h-auto min-h-20 w-full flex-col items-start gap-1 rounded-lg p-3 text-left whitespace-normal"
              >
                <span className="font-semibold">{p.name}</span>
                <span className="tabular-nums">{formatYen(p.price)}</span>
                <span className="text-xs opacity-80">
                  {p.soldOut ? '品切れ' : live[p.id] ? `${live[p.id]} 個` : ''}
                </span>
              </Button>
              <p className="mt-1 text-xs text-text-2">{allergenText(p.allergens)}</p>
            </li>
          );
        })}
      </ul>

      <section
        aria-label="注文"
        className="fixed inset-x-0 bottom-0 z-10 flex flex-col gap-2 border-t bg-background p-4"
      >
        {notice && (
          <Alert variant="destructive" role="alert">
            <AlertDescription>{notice}</AlertDescription>
          </Alert>
        )}
        <div className="flex items-center justify-between">
          <span className="text-sm">{TEXTS.menu.itemCount(summary.count)}</span>
          <span className="text-lg font-semibold tabular-nums">
            合計 {formatYen(summary.total)}
          </span>
        </div>
        <div className="flex gap-2">
          <Button
            variant="outline"
            disabled={summary.count === 0 || sending}
            onClick={() => setCart({})}
          >
            やり直す
          </Button>
          <Button
            className="flex-1"
            size="lg"
            disabled={!accepting || summary.count === 0 || sending}
            onClick={() => void submit()}
          >
            {sending ? '注文中' : accepting ? TEXTS.common.placeOrder : TEXTS.menu.stoppedButton}
          </Button>
        </div>
      </section>
    </div>
  );
}

function Placed({
  saved,
  pushKey,
  push,
  onPush,
  onAgain,
  navigate,
}: {
  saved: SavedOrder;
  pushKey: string | undefined;
  push: PushState | null;
  onPush: () => Promise<void>;
  onAgain: () => void;
  navigate: (to: string) => void;
}) {
  const canPush = pushKey !== undefined && pushKey !== '' && pushSupported() && push !== 'done';
  return (
    <div className="flex flex-col items-center gap-4 py-6 text-center">
      <p className="text-base">注文を受け付けました。呼び出し番号は</p>
      <p
        className="text-8xl font-bold tabular-nums"
        aria-label={TEXTS.menu.callNumber(saved.number)}
      >
        {saved.number}
      </p>
      <p className="text-sm text-text-2">{saved.shopName}</p>
      <p className="max-w-sm text-sm text-text-2">
        番号が呼ばれたら店頭で受け取ってください。注文状態は「注文の一覧」でも確認できます。
      </p>
      {canPush && (
        <Button variant="outline" onClick={() => void onPush()}>
          できあがりを通知で受け取る
        </Button>
      )}
      {push === 'done' && <p className="text-sm">できあがりの通知を設定しました。</p>}
      {push === 'denied' && (
        <p className="text-sm text-text-2">
          通知は許可されませんでした（この画面で確認できます）。
        </p>
      )}
      <div className="flex flex-col gap-2">
        <Button onClick={() => navigate('/m/orders')}>注文の状態を見る</Button>
        <Button variant="ghost" onClick={onAgain}>
          続けて注文する
        </Button>
      </div>
    </div>
  );
}
