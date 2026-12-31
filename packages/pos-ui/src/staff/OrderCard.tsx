import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Checkbox,
  IconButton,
  Label,
} from '@kosensai/ui';
import { ChevronLeftIcon } from 'lucide-react';
import type { AdvanceTo, Order, OrderItem } from '../api/pos';
import { formatTime, formatYen, minutesSince } from '../lib/time';
import { OrderStatusBadge, SourceBadge } from './common';

const nextStep: Partial<Record<Order['kitchenStatus'], { to: AdvanceTo; label: string }>> = {
  received: { to: 'cooking', label: '調理開始' },
  cooking: { to: 'ready', label: 'できあがり' },
  ready: { to: 'served', label: '受渡し済み' },
};

const backLabel: Partial<Record<Order['kitchenStatus'], string>> = {
  cooking: '受付に戻す',
  ready: '調理中に戻す',
  served: 'できあがりに戻す',
};

/**
 * キッチンの注文の1枚（21-FR-40・41）。番号・経過時間・経路・明細（できたの印）・進みの操作。
 * 明細の「できた」が全部付くと、サーバーができあがりにする。
 */
export function OrderCard({
  order,
  now,
  busy,
  large = false,
  onAdvance,
  onItemDone,
}: {
  order: Order;
  now: number;
  busy: boolean;
  /** 離れた所からも読める大きさ（21-FR-43） */
  large?: boolean;
  onAdvance: (to: AdvanceTo) => void;
  onItemDone: (item: OrderItem, done: boolean) => void;
}) {
  const itemText = large ? 'text-2xl' : 'text-base';
  const next = nextStep[order.kitchenStatus];
  const back = backLabel[order.kitchenStatus];
  const elapsed = order.kitchenStatus === 'served' ? null : minutesSince(order.createdAt, now);

  return (
    <Card data-slot="order-card" data-order-number={order.number} className="gap-3 py-4">
      <CardHeader className="flex flex-row items-start justify-between gap-2">
        <div className="flex flex-col gap-1">
          <CardTitle className={`tabular-nums leading-none ${large ? 'text-7xl' : 'text-4xl'}`}>
            {order.number}
          </CardTitle>
          <span className="text-xs text-text-2">
            {formatTime(order.createdAt)} 受付
            {elapsed !== null && ` ・ ${elapsed}分経過`}
          </span>
        </div>
        <div className="flex flex-col items-end gap-1">
          <OrderStatusBadge status={order.kitchenStatus} />
          <SourceBadge source={order.source} />
        </div>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <ul className="flex flex-col gap-2">
          {order.items.map((item) => {
            const id = `${order.id}-${item.id}`;
            return (
              <li key={item.id} className="flex items-center gap-3">
                {item.needsKitchen ? (
                  <>
                    <Checkbox
                      id={id}
                      checked={item.doneAt !== undefined}
                      disabled={busy || order.kitchenStatus === 'served'}
                      onCheckedChange={(checked) => onItemDone(item, checked)}
                    />
                    <Label htmlFor={id} className={`min-w-0 flex-1 ${itemText}`}>
                      {item.name}
                    </Label>
                  </>
                ) : (
                  <span className={`min-w-0 flex-1 pl-7 text-text-2 ${itemText}`}>
                    {item.name}（調理なし）
                  </span>
                )}
                <span className={`font-semibold tabular-nums ${large ? 'text-3xl' : 'text-lg'}`}>
                  × {item.qty}
                </span>
              </li>
            );
          })}
        </ul>
        <p className="text-sm text-text-2">合計 {formatYen(order.total)}</p>
        <div className="flex flex-wrap gap-2">
          {next && (
            <Button className="flex-1" size="lg" disabled={busy} onClick={() => onAdvance(next.to)}>
              {next.label}
            </Button>
          )}
          {back && (
            <IconButton
              aria-label={`${order.number}番を${back}`}
              title={back}
              variant="outline"
              size="icon-lg"
              disabled={busy}
              onClick={() => onAdvance('back')}
            >
              <ChevronLeftIcon />
            </IconButton>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
