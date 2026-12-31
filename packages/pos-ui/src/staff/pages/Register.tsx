import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
  IconButton,
  Tabs,
  TabsList,
  TabsTrigger,
  toast,
} from '@kosensai/ui';
import { MinusIcon, PlusIcon } from 'lucide-react';
import { ApiFailure, createOrder, getCatalog, isNetworkError, type Order } from '../../api/pos';
import { useLoad } from '../../hooks/useLoad';
import { useLive } from '../../hooks/useLive';
import {
  cartSummary,
  canAddOne,
  changeQty,
  pruneCart,
  sameCart,
  validateForOrder,
  type Cart,
  type CartProduct,
} from '../../lib/cart';
import { uuidv7 } from '../../lib/uuid';
import { retryOnNetworkError } from '../../lib/retry';
import { formatYen } from '../../lib/time';
import { messageFor } from '../../api/messages';
import { ErrorBlock, LoadingBlock } from '../common';
import { RegisterKeys, keyFor } from '../RegisterKeys';
import { allergenText } from '../../lib/allergens';
import { useAutoReload } from '../../hooks/useAutoReload';
import { useShopContext } from '../shopContext';
import type { PosShopEvents } from '../../api/events';
import { TEXTS } from '../../lib/texts';

/**
 * レジ（21-FR-20〜25）。商品をタップしてカートに入れ、数量を直し、「注文する」で確定する。
 * 注文の ID は確定の前に作り、通信が切れたときは同じ ID で送り直す（サーバーで二重にならない）。
 */
export function RegisterPage() {
  const { shop, reload: reloadShop } = useShopContext();
  const catalog = useLoad(() => getCatalog(shop.id), shop.id);
  const [category, setCategory] = useState<string>('all');
  const [cart, setCartState] = useState<Cart>({});
  /** スマホで、注文の内訳を開いているか */
  const [detail, setDetail] = useState(false);
  const [sending, setSending] = useState(false);
  const [placed, setPlaced] = useState<Order | null>(null);
  // 送っている途中の注文の ID。カートを変えたら作り直す（別の注文になるため）
  const pendingId = useRef<string | null>(null);

  const products = useMemo(
    () => (catalog.data?.products ?? []).filter((p) => p.visible),
    [catalog.data],
  );
  const cartProducts: CartProduct[] = useMemo(
    () =>
      products.map((p) => ({
        id: p.id,
        name: p.name,
        price: p.price,
        soldOut: p.soldOut,
        stock: p.stock ?? null,
      })),
    [products],
  );
  // 品切れ・残数の変更で外れる分を、表示と注文の両方から除く（下の effect でカートの状態も直す）
  const liveCart = pruneCart(cart, cartProducts);
  const summary = cartSummary(liveCart, cartProducts);

  // 新しい版への切り替えは、注文の途中でないときだけ
  useAutoReload(summary.count === 0 && !sending && placed === null);

  const setCart = (next: Cart) => {
    pendingId.current = null;
    setCartState(next);
  };

  useEffect(() => {
    if (sameCart(liveCart, cart)) return;
    setCartState(liveCart);
    pendingId.current = null;
    toast.warning('品切れ・残数変更でカートを修正しました', {
      description: '合計を確認してから注文してください',
    });
  }, [liveCart, cart]);

  useLive<PosShopEvents>(`/api/v1/pos/shops/${shop.id}/events`, {
    product: () => catalog.reload(),
    catalog: () => catalog.reload(),
    resync: () => catalog.reload(),
    shop: () => reloadShop(),
  });

  if (catalog.error !== undefined)
    return (
      <ErrorBlock
        error={catalog.error}
        onRetry={catalog.reload}
        title="メニューの読み込みに失敗しました"
      />
    );
  if (catalog.data === undefined) return <LoadingBlock label="読み込み中" />;

  const categories = catalog.data.categories;
  const visible = products.filter((p) => category === 'all' || p.categoryId === category);

  async function submit() {
    const problem = validateForOrder(liveCart);
    if (problem) {
      toast.error(problem);
      return;
    }
    const id = pendingId.current ?? (pendingId.current = uuidv7());
    const lines = Object.entries(liveCart)
      .filter(([, qty]) => qty > 0)
      .map(([productId, qty]) => ({ productId, qty }));
    setSending(true);
    try {
      const order = await retryOnNetworkError(() => createOrder(shop.id, id, lines), {
        isNetworkError,
        attempts: 3,
      });
      pendingId.current = null;
      setCartState({});
      setPlaced(order);
      catalog.reload();
    } catch (e) {
      // 通信が切れたままのときは同じ ID を残し、もう一度「注文する」で同じ注文を送る
      if (!isNetworkError(e)) pendingId.current = null;
      toast.error(messageFor(e));
      if (
        e instanceof ApiFailure &&
        (e.problem === 'pos-sold-out' || e.problem === 'pos-stock-short')
      )
        catalog.reload();
    } finally {
      setSending(false);
    }
  }

  function onDigit(index: number, delta: 1 | -1) {
    const cp = cartProducts.find((x) => x.id === visible[index]?.id);
    if (!cp || (delta === 1 && !canAddOne(liveCart, cp))) return;
    setCart(changeQty(liveCart, cp.id, delta));
  }

  return (
    <div className="grid gap-4 p-4 pb-32 md:grid-cols-[1fr_20rem] md:pb-4 lg:grid-cols-[1fr_22rem]">
      {placed === null && !sending && (
        <RegisterKeys onDigit={onDigit} onEnter={() => summary.count > 0 && void submit()} />
      )}
      <section aria-label="商品" className="min-w-0">
        <p className="mb-2 hidden text-xs text-text-2 lg:block">
          キーボード: 番号で追加・Shift＋番号で減らす・Enter で注文
        </p>
        {categories.length > 0 && (
          <Tabs value={category} onValueChange={setCategory} className="mb-3">
            <TabsList className="flex-wrap">
              <TabsTrigger value="all">すべて</TabsTrigger>
              {categories.map((c) => (
                <TabsTrigger key={c.id} value={c.id}>
                  {c.name}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
        )}
        {visible.length === 0 ? (
          <p className="rounded-lg border border-dashed p-6 text-center text-sm text-text-2">
            この分類の商品なし
          </p>
        ) : (
          <ul className="grid grid-cols-2 gap-3 lg:grid-cols-3">
            {visible.map((p, i) => {
              const cp = cartProducts.find((x) => x.id === p.id);
              const can = cp ? canAddOne(liveCart, cp) : false;
              const key = keyFor(i);
              const left = p.stock == null ? null : Math.max(0, p.stock - (liveCart[p.id] ?? 0));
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
                    aria-keyshortcuts={key ?? undefined}
                    // マウスで押したあとの Enter が「もう1つ足す」にならないよう、フォーカスを移さない
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => setCart(changeQty(liveCart, p.id, 1))}
                    className="flex h-auto min-h-24 w-full flex-col items-start gap-1 rounded-lg p-3 text-left whitespace-normal"
                  >
                    <span className="text-base font-semibold">
                      {key && (
                        <kbd className="mr-1.5 hidden rounded border px-1 text-xs font-normal opacity-80 lg:inline">
                          {key}
                        </kbd>
                      )}
                      {p.name}
                    </span>
                    <span className="text-lg tabular-nums">{formatYen(p.price)}</span>
                    <span className="text-xs opacity-80">
                      {p.soldOut
                        ? '品切れ'
                        : left != null
                          ? TEXTS.register.stockLeft(left)
                          : cart[p.id]
                            ? `${cart[p.id]} 個選択中`
                            : ''}
                    </span>
                  </Button>
                  <p className="mt-1 text-xs text-text-2">{allergenText(p.allergens)}</p>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      <aside
        aria-label={TEXTS.register.cart}
        className="fixed inset-x-0 bottom-16 z-10 flex flex-col gap-3 border-t bg-background p-4 md:static md:rounded-lg md:border"
      >
        {/* 点数と合計、「注文する」を1行にする（スマホは内訳を開いたときだけ出す） */}
        <div className="flex items-center gap-3">
          <Button
            variant="ghost"
            className="h-auto min-w-0 flex-1 flex-col items-start gap-0 rounded-lg p-0 text-left whitespace-normal hover:bg-transparent sm:h-auto"
            aria-expanded={detail}
            aria-controls="register-cart-detail"
            onClick={() => setDetail((v) => !v)}
          >
            <span className="block text-base font-semibold">
              注文 <span className="text-sm font-normal text-text-2">（{summary.count} 点）</span>
            </span>
            <span className="block text-lg font-semibold tabular-nums" aria-live="polite">
              合計{formatYen(summary.total)}
            </span>
          </Button>
          <Button
            size="lg"
            className="shrink-0 px-6"
            disabled={summary.count === 0 || sending}
            onClick={() => void submit()}
          >
            {sending ? '注文中' : TEXTS.common.placeOrder}
          </Button>
        </div>
        <div
          id="register-cart-detail"
          className={detail ? 'flex flex-col gap-3' : 'hidden md:flex md:flex-col md:gap-3'}
        >
        {summary.lines.length === 0 ? (
          <p className="text-sm text-text-2">商品をタップすると追加されます。</p>
        ) : (
          <ul className="flex max-h-40 flex-col gap-2 overflow-y-auto md:max-h-[50vh]">
            {summary.lines.map((line) => {
              const cp = cartProducts.find((x) => x.id === line.productId);
              return (
                <li key={line.productId} className="flex items-center justify-between gap-2">
                  <span className="min-w-0 flex-1 truncate">{line.name}</span>
                  <span className="flex items-center gap-1">
                    <IconButton
                      aria-label={`${line.name}を1つ減らす`}
                      variant="outline"
                      size="icon-sm"
                      onClick={() => setCart(changeQty(liveCart, line.productId, -1))}
                    >
                      <MinusIcon />
                    </IconButton>
                    <span className="w-8 text-center tabular-nums" aria-label={`${line.name}の数`}>
                      {line.qty}
                    </span>
                    <IconButton
                      aria-label={`${line.name}を1つ増やす`}
                      variant="outline"
                      size="icon-sm"
                      disabled={!cp || !canAddOne(liveCart, cp)}
                      onClick={() => setCart(changeQty(liveCart, line.productId, 1))}
                    >
                      <PlusIcon />
                    </IconButton>
                  </span>
                  <span className="w-20 text-right tabular-nums">{formatYen(line.subtotal)}</span>
                </li>
              );
            })}
          </ul>
        )}
          <Button
            variant="outline"
            disabled={summary.count === 0 || sending}
            onClick={() => setCart({})}
          >
            クリア
          </Button>
        </div>
      </aside>

      <Dialog open={placed !== null} onOpenChange={(open) => !open && setPlaced(null)}>
        <DialogContent className="text-center">
          <DialogTitle>呼び出し番号</DialogTitle>
          <DialogDescription>お客さまに、この番号をお伝えください。</DialogDescription>
          <p className="text-8xl font-bold tabular-nums" data-testid="call-number">
            {placed?.number}
          </p>
          <p className="text-sm text-text-2">合計 {formatYen(placed?.total ?? 0)}</p>
          <DialogFooter>
            <Button size="lg" className="w-full" onClick={() => setPlaced(null)}>
              次の注文へ
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
