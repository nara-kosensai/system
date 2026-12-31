import { useState } from 'react';
import {
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
  EmptyState,
  Field,
  FieldLabel,
  Input,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Textarea,
  toast,
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Alert,
  AlertDescription,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@kosensai/ui';
import { cancelOrder, getOrder, listHistoryOrders, type Order } from '../../api/pos';
import { messageFor } from '../../api/messages';
import { useLoad } from '../../hooks/useLoad';
import { businessDay, formatTime, formatYen } from '../../lib/time';
import {
  ErrorBlock,
  LoadingBlock,
  OrderStatusBadge,
  SourceBadge,
  orderStatusLabel,
} from '../common';
import { useShopContext } from '../shopContext';

type Filter = 'all' | Order['kitchenStatus'];
/** 絞りは、サーバーで行う（一覧の件数・続きの取得と合う） */
const statusParam = (f: Filter) => (f === 'all' ? undefined : f);
const filters: { value: Filter; label: string }[] = [
  { value: 'all', label: 'すべて' },
  { value: 'received', label: '受付' },
  { value: 'cooking', label: '調理中' },
  { value: 'ready', label: 'できあがり' },
  { value: 'served', label: '受け渡し済み' },
  { value: 'cancelled', label: '取消' },
];

/**
 * 注文の履歴（21-FR-26）。営業日で見て、状態で絞る。取り消しは、受け渡し前は担当、受け渡し済みは店長（理由が必要）。
 */
export function OrdersPage() {
  const { shop } = useShopContext();
  const [day, setDay] = useState(businessDay());
  const [filter, setFilter] = useState<Filter>('all');
  const [more, setMore] = useState<Order[]>([]);
  const [nextBefore, setNextBefore] = useState<number | undefined>(undefined);
  const [detail, setDetail] = useState<Order | null>(null);
  const [target, setTarget] = useState<Order | null>(null);
  const [reason, setReason] = useState('');

  const list = useLoad(async () => {
    const r = await listHistoryOrders(shop.id, { day, status: statusParam(filter) });
    setMore([]);
    setNextBefore(r.nextBefore);
    return r.items;
  }, `${shop.id}:${day}:${filter}`);

  async function loadMore() {
    if (nextBefore === undefined) return;
    try {
      const r = await listHistoryOrders(shop.id, {
        day,
        before: nextBefore,
        status: statusParam(filter),
      });
      setMore((m) => [...m, ...r.items]);
      setNextBefore(r.nextBefore);
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  const rows = [...(list.data ?? []), ...more];

  async function doCancel(order: Order, why?: string) {
    try {
      await cancelOrder(shop.id, order.id, why);
      toast.success(`${order.number}番の注文を取り消しました`, { description: '在庫を戻しました' });
      setTarget(null);
      setReason('');
      list.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  async function openDetail(order: Order) {
    try {
      const r = await getOrder(shop.id, order.id);
      setDetail(r.order);
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  return (
    <div className="flex flex-col gap-4 p-4">
      <div className="flex flex-wrap items-end gap-3">
        <Field className="w-44">
          <FieldLabel>営業日</FieldLabel>
          <Input type="date" value={day} onChange={(e) => setDay(e.target.value)} />
        </Field>
        <Field className="w-44">
          <FieldLabel>状態</FieldLabel>
          <Select value={filter} onValueChange={(v) => v && setFilter(v)}>
            <SelectTrigger aria-label="状態で絞る" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {filters.map((f) => (
                <SelectItem key={f.value} value={f.value}>
                  {f.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>

      {list.error !== undefined ? (
        <ErrorBlock error={list.error} onRetry={list.reload} title="注文の読み込みに失敗しました" />
      ) : list.data === undefined ? (
        <LoadingBlock label="読み込み中…" />
      ) : rows.length === 0 ? (
        <EmptyState title="該当する注文なし" description="営業日や状態を変えてください。" />
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>番号</TableHead>
              <TableHead>時刻</TableHead>
              <TableHead>経路</TableHead>
              <TableHead className="text-right">金額</TableHead>
              <TableHead>状態</TableHead>
              <TableHead>
                <span className="sr-only">操作</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((o) => {
              const cancellable = o.kitchenStatus !== 'cancelled';
              return (
                <TableRow key={o.id}>
                  <TableCell className="text-lg font-semibold tabular-nums">{o.number}</TableCell>
                  <TableCell>{formatTime(o.createdAt)}</TableCell>
                  <TableCell>
                    <SourceBadge source={o.source} />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">{formatYen(o.total)}</TableCell>
                  <TableCell>
                    <OrderStatusBadge status={o.kitchenStatus} />
                  </TableCell>
                  <TableCell>
                    <div className="flex justify-end gap-2">
                      <Button variant="ghost" size="sm" onClick={() => void openDetail(o)}>
                        詳細
                      </Button>
                      {cancellable && (
                        <Button variant="outline" size="sm" onClick={() => setTarget(o)}>
                          取り消す
                        </Button>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}

      {nextBefore !== undefined && (
        <Button variant="outline" className="self-center" onClick={() => void loadMore()}>
          もっと読む
        </Button>
      )}

      <AlertDialog
        open={target !== null && target.kitchenStatus !== 'served'}
        onOpenChange={(open) => !open && setTarget(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{target?.number}番の注文を取り消しますか</AlertDialogTitle>
            <AlertDialogDescription>
              在庫は戻り、売上と販売数から引かれます。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>やめる</AlertDialogCancel>
            <AlertDialogAction onClick={() => target && void doCancel(target)}>
              取り消す
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog
        open={target !== null && target.kitchenStatus === 'served'}
        onOpenChange={(open) => !open && setTarget(null)}
      >
        <DialogContent>
          <DialogTitle>受け渡し済みの注文の取り消し</DialogTitle>
          <DialogDescription>
            {target?.number}
            番は受け渡し済みです。打ち間違いの訂正のみに使い、理由を必ず書いてください（履歴に残ります）。
          </DialogDescription>
          <Alert variant="warning">
            <AlertDescription>店長のみ可能です。担当は店長に連絡してください。</AlertDescription>
          </Alert>
          <Field>
            <FieldLabel>理由（必須）</FieldLabel>
            <Textarea value={reason} onChange={(e) => setReason(e.target.value)} maxLength={200} />
          </Field>
          <DialogFooter>
            <Button variant="outline" onClick={() => setTarget(null)}>
              やめる
            </Button>
            <Button
              variant="destructive"
              disabled={reason.trim() === ''}
              onClick={() => target && void doCancel(target, reason.trim())}
            >
              取り消す
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={detail !== null} onOpenChange={(open) => !open && setDetail(null)}>
        <DialogContent>
          {detail && (
            <>
              <DialogTitle>
                {detail.number}番（{formatTime(detail.createdAt)}）
              </DialogTitle>
              <DialogDescription>
                <Badge variant="outline">{orderStatusLabel(detail.kitchenStatus)}</Badge>
              </DialogDescription>
              <ul className="flex flex-col gap-1 text-sm">
                {detail.items.map((i) => (
                  <li key={i.id} className="flex justify-between">
                    <span>
                      {i.name} × {i.qty}
                    </span>
                    <span className="tabular-nums">{formatYen(i.unitPrice * i.qty)}</span>
                  </li>
                ))}
              </ul>
              <p className="text-right font-semibold tabular-nums">
                合計 {formatYen(detail.total)}
              </p>
            </>
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
