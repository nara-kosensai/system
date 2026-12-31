import { useEffect, useRef, useState } from 'react';
import {
  Button,
  EmptyState,
  Switch,
  Label,
  Tabs,
  TabsList,
  TabsTrigger,
  toast,
  Badge,
} from '@kosensai/ui';
import { MaximizeIcon, MinimizeIcon } from 'lucide-react';
import {
  advanceOrder,
  listHistoryOrders,
  listKitchenOrders,
  markItemDone,
  type AdvanceTo,
  type Order,
  type OrderItem,
} from '../../api/pos';
import { messageFor } from '../../api/messages';
import { useLoad } from '../../hooks/useLoad';
import { useLive } from '../../hooks/useLive';
import { useAutoReload } from '../../hooks/useAutoReload';
import { useFullscreen } from '../../hooks/useFullscreen';
import { useScreenWakeLock } from '../../lib/wakeLock';
import { playChime } from '../../lib/sound';
import { businessDay } from '../../lib/time';
import { ErrorBlock, LoadingBlock, emptyText } from '../common';
import { OrderCard } from '../OrderCard';
import { statusTabs } from '../status';
import { useShopContext } from '../shopContext';
import type { PosShopEvents } from '../../api/events';
import { TEXTS } from '../../lib/texts';

type Tab = (typeof statusTabs)[number]['value'];
const SOUND_KEY = 'pos-kitchen-sound';
const LARGE_KEY = 'pos-kitchen-large';

type TabData = { items: Order[]; hasMore: boolean };

/** タブの注文。済みは件数が多いので、新しい順に pages 回分だけ読む（21-FR-43） */
async function loadTab(shopId: string, tab: Tab, pages: number): Promise<TabData> {
  if (tab === 'served') {
    const day = businessDay();
    const items: Order[] = [];
    let before: number | undefined;
    for (let i = 0; i < pages; i++) {
      const r = await listHistoryOrders(shopId, { day, status: 'served', before });
      items.push(...r.items);
      before = r.nextBefore;
      if (before === undefined) break;
    }
    return { items, hasMore: before !== undefined };
  }
  return { items: await loadOpen(shopId, tab), hasMore: false };
}

async function loadOpen(shopId: string, tab: Exclude<Tab, 'served'>): Promise<Order[]> {
  const items = await listKitchenOrders(shopId);
  if (tab === 'all') return items;
  if (tab === 'cooking')
    return items.filter((o) => o.kitchenStatus === 'received' || o.kitchenStatus === 'cooking');
  return items.filter((o) => o.kitchenStatus === 'ready');
}

/**
 * キッチン（21-FR-40〜42）。注文をカードで古い順に並べ、音で新しい注文を知らせる。
 * 画面は SSE で更新し、通信が切れても EventSource が再接続する。画面は消さない（Wake Lock）。
 */
export function KitchenPage() {
  const { shop } = useShopContext();
  const [tab, setTab] = useState<Tab>('all');
  const [sound, setSound] = useState(() => localStorage.getItem(SOUND_KEY) === '1');
  const [large, setLarge] = useState(() => localStorage.getItem(LARGE_KEY) === '1');
  const [pages, setPages] = useState(1);
  const [now, setNow] = useState(() => Date.now());
  const [busyId, setBusyId] = useState<string | null>(null);
  const soundRef = useRef(sound);
  const seenRef = useRef<Set<string>>(new Set());

  const list = useLoad(() => loadTab(shop.id, tab, pages), `${shop.id}:${tab}:${pages}`);
  const fullscreen = useFullscreen();
  useScreenWakeLock(true);
  useAutoReload(busyId === null);

  useEffect(() => {
    soundRef.current = sound;
    localStorage.setItem(SOUND_KEY, sound ? '1' : '0');
  }, [sound]);

  useEffect(() => {
    localStorage.setItem(LARGE_KEY, large ? '1' : '0');
  }, [large]);

  // 経過時間の表示を30秒ごとに更新する
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 30_000);
    return () => clearInterval(timer);
  }, []);

  // 表示した注文を覚える（次の通知で「新しい注文」かどうかを見分けるため）
  useEffect(() => {
    if (!list.data) return;
    for (const o of list.data.items) seenRef.current.add(o.id);
  }, [list.data]);

  const { online } = useLive<PosShopEvents>(`/api/v1/pos/shops/${shop.id}/events`, {
    order: (d) => {
      if (d.kitchen === 'received' && !seenRef.current.has(d.id)) {
        if (soundRef.current) playChime();
        toast.info(`新しい注文（${d.number}番）`);
      }
      list.reload();
    },
    resync: () => list.reload(),
    catalog: () => undefined,
  });

  async function advance(order: Order, to: AdvanceTo) {
    setBusyId(order.id);
    try {
      await advanceOrder(shop.id, order.id, to);
    } catch (e) {
      toast.error(messageFor(e));
    } finally {
      setBusyId(null);
      list.reload();
    }
  }

  async function itemDone(order: Order, item: OrderItem, done: boolean) {
    setBusyId(order.id);
    try {
      await markItemDone(shop.id, order.id, item.id, done);
    } catch (e) {
      toast.error(messageFor(e));
    } finally {
      setBusyId(null);
      list.reload();
    }
  }

  return (
    <div className="flex flex-col gap-4 p-4 pb-24">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Tabs
          value={tab}
          onValueChange={(v) => {
            setTab(v as Tab);
            setPages(1);
          }}
        >
          <TabsList className="flex-wrap">
            {statusTabs.map((t) => (
              <TabsTrigger key={t.value} value={t.value}>
                {t.label}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <div className="flex flex-wrap items-center gap-3">
          {!online && <Badge variant="warning">接続切れ（自動で再接続）</Badge>}
          <Switch id="kitchen-sound" checked={sound} onCheckedChange={setSound} />
          <Label htmlFor="kitchen-sound">新しい注文の音</Label>
          <Switch id="kitchen-large" checked={large} onCheckedChange={setLarge} />
          <Label htmlFor="kitchen-large">大きく表示</Label>
          {fullscreen.supported && (
            <Button variant="outline" size="sm" onClick={fullscreen.toggle}>
              {fullscreen.active ? <MinimizeIcon /> : <MaximizeIcon />}
              {fullscreen.active ? '全画面を終了' : '全画面'}
            </Button>
          )}
        </div>
      </div>

      {list.error !== undefined ? (
        <ErrorBlock error={list.error} onRetry={list.reload} title="注文の読み込みに失敗しました" />
      ) : list.data === undefined ? (
        <LoadingBlock label="読み込み中" />
      ) : list.data.items.length === 0 ? (
        <EmptyState title={emptyText.orders.title} description={emptyText.orders.description} />
      ) : (
        <ul className={`grid gap-3 ${large ? 'lg:grid-cols-2' : 'md:grid-cols-2 xl:grid-cols-3'}`}>
          {list.data.items.map((order) => (
            <li key={order.id}>
              <OrderCard
                order={order}
                now={now}
                busy={busyId === order.id}
                large={large}
                onAdvance={(to) => void advance(order, to)}
                onItemDone={(item, done) => void itemDone(order, item, done)}
              />
            </li>
          ))}
        </ul>
      )}
      {list.data?.hasMore && (
        <Button
          variant="outline"
          className="self-center"
          disabled={list.loading}
          onClick={() => setPages((n) => n + 1)}
        >
          {TEXTS.kitchen.more}
        </Button>
      )}
    </div>
  );
}
