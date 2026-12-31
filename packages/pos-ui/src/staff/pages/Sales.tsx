import { useRef, useState } from 'react';
import {
  Button,
  Field,
  FieldLabel,
  Input,
  Table,
  TableBody,
  TableCell,
  TableFooter,
  TableHead,
  TableHeader,
  TableRow,
} from '@kosensai/ui';
import { getSales, salesCsvUrl } from '../../api/pos';
import { getPosMe } from '../../api/staff';
import { useLoad } from '../../hooks/useLoad';
import { useLive } from '../../hooks/useLive';
import { businessDay, formatYen } from '../../lib/time';
import { ErrorBlock, LoadingBlock } from '../common';
import { useShopContext } from '../shopContext';
import type { PosShopEvents } from '../../api/events';

/**
 * 売上（21-FR-60・62）。営業日ごとの、商品ごとの販売数と売上・総売上高。取り消した注文は入らない。
 * CSV は委員会だけが、営業日の範囲で出す（UTF-8・BOM 付き）。
 */
export function SalesPage() {
  const { shop } = useShopContext();
  // CSV は委員会だけ（21-FR-62。サーバーでも確かめる）
  const committee = useLoad(getPosMe, 'me').data?.committee === true;
  const [day, setDay] = useState(businessDay());
  const sales = useLoad(() => getSales(shop.id, day), `${shop.id}:${day}`);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  // 売上は注文と在庫の変化で変わる。取り直しは1秒に1回まで（21-FR-61）
  const refreshSoon = () => {
    if (timer.current) return;
    timer.current = setTimeout(() => {
      timer.current = null;
      sales.reload();
    }, 1000);
  };
  const { online } = useLive<PosShopEvents>(`/api/v1/pos/shops/${shop.id}/events`, {
    order: refreshSoon,
    product: refreshSoon,
    catalog: refreshSoon,
    resync: refreshSoon,
  });

  return (
    <div className="flex flex-col gap-4 p-4">
      <div className="flex flex-wrap items-end gap-3">
        <Field className="w-44">
          <FieldLabel>営業日</FieldLabel>
          <Input
            type="date"
            value={day}
            onChange={(e) => e.target.value && setDay(e.target.value)}
          />
        </Field>
        {committee && (
          <Button
            variant="outline"
            render={<a href={salesCsvUrl(shop.id, day, day)} download={`売上-${day}.csv`} />}
          >
            CSV を出力
          </Button>
        )}
        {!online && (
          <span className="text-sm text-text-2">
            接続が切れています（開き直すと最新になります）
          </span>
        )}
      </div>

      {sales.error !== undefined ? (
        <ErrorBlock
          error={sales.error}
          onRetry={sales.reload}
          title="売上の読み込みに失敗しました"
        />
      ) : sales.data === undefined ? (
        <LoadingBlock label="読み込み中…" />
      ) : (
        <>
          <p className="text-sm text-text-2">
            {sales.data.day} の総売上高{' '}
            <span className="text-lg font-semibold text-foreground tabular-nums">
              {formatYen(sales.data.total)}
            </span>
            （{sales.data.orders}件）
          </p>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>商品</TableHead>
                <TableHead className="text-right">販売数</TableHead>
                <TableHead className="text-right">売上</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {sales.data.products.map((p) => (
                <TableRow key={p.productId}>
                  <TableCell>{p.name}</TableCell>
                  <TableCell className="text-right tabular-nums">{p.qty}</TableCell>
                  <TableCell className="text-right tabular-nums">{formatYen(p.sales)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
            <TableFooter>
              <TableRow>
                <TableCell>合計</TableCell>
                <TableCell className="text-right tabular-nums">
                  {sales.data.products.reduce((n, p) => n + p.qty, 0)}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatYen(sales.data.total)}
                </TableCell>
              </TableRow>
            </TableFooter>
          </Table>
        </>
      )}
    </div>
  );
}
