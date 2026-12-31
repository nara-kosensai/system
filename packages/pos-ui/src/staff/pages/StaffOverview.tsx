import { useRef, useState } from 'react';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  Field,
  FieldLabel,
  Input,
  Label,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  toast,
} from '@kosensai/ui';
import {
  allSalesCsvUrl,
  getMobileSetting,
  getOverview,
  getSalesRange,
  putMobileSetting,
} from '../../api/pos';
import { messageFor } from '../../api/messages';
import { useLoad } from '../../hooks/useLoad';
import { useLive } from '../../hooks/useLive';
import { businessDay, formatYen } from '../../lib/time';
import { ErrorBlock, LoadingBlock } from '../common';
import { NoticeForm } from '../NoticeForm';
import { ShopCreateDialog } from '../ShopCreateDialog';
import { Link } from 'react-router';
import { FileDownIcon, PlusIcon } from 'lucide-react';
import type { PosShopEvents } from '../../api/events';

const statusLabel = {
  preparing: '準備中',
  open: '営業中',
  paused: '休止',
  closed: '終了',
} as const;

/**
 * 委員会の全店舗の一覧（21-FR-70・73）。状態・待ち・品切れ・今日の総売上高を出し、通知で1秒以内に更新する。
 * 全店舗のモバイルの受付を、まとめて止める・再開する（21-FR-55）。
 */
export function StaffOverview() {
  const [day, setDay] = useState(businessDay());
  const [from, setFrom] = useState(businessDay());
  const [to, setTo] = useState(businessDay());
  const overview = useLoad(() => getOverview(day), `overview:${day}`);
  const mobile = useLoad(getMobileSetting, 'mobile');
  const range = useLoad(() => getSalesRange(from, to), `range:${from}:${to}`);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [creating, setCreating] = useState(false);

  // 通知が続けて来ても、取り直しは1秒に1回まで（21-FR-61）
  const refreshSoon = () => {
    if (timer.current) return;
    timer.current = setTimeout(() => {
      timer.current = null;
      overview.reload();
      range.reload();
    }, 1000);
  };

  const { online } = useLive<PosShopEvents>('/api/v1/pos/events', {
    order: refreshSoon,
    product: refreshSoon,
    catalog: refreshSoon,
    shop: refreshSoon,
    resync: refreshSoon,
  });

  async function setPaused(paused: boolean) {
    try {
      await putMobileSetting(paused);
      toast.success(
        paused ? '全店舗のモバイル受付を停止しました' : '全店舗のモバイル受付を再開しました',
      );
      mobile.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  if (overview.error !== undefined)
    return (
      <ErrorBlock
        error={overview.error}
        onRetry={overview.reload}
        title="全店舗の一覧の読み込みに失敗しました"
      />
    );
  if (overview.data === undefined) return <LoadingBlock label="読み込み中…" />;
  const o = overview.data;

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-6 p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-semibold">委員会（全店舗）</h1>
        <div className="flex items-center gap-2">
          {!online && <Badge variant="warning">接続が切れています</Badge>}
          <Button variant="outline" onClick={() => setCreating(true)}>
            <PlusIcon />
            店舗を作る
          </Button>
          <Button variant="outline" render={<Link to="/" />}>
            自分の店舗へ
          </Button>
        </div>
      </div>

      <section aria-labelledby="totals" className="grid gap-3 sm:grid-cols-3">
        <div className="rounded-lg border p-4">
          <p className="text-sm text-text-2" id="totals">
            {o.day} の総売上高（全店舗）
          </p>
          <p className="text-3xl font-semibold tabular-nums">{formatYen(o.total)}</p>
        </div>
        <div className="rounded-lg border p-4">
          <p className="text-sm text-text-2">注文数（全店舗）</p>
          <p className="text-3xl font-semibold tabular-nums">{o.orders}</p>
        </div>
        <div className="flex flex-col justify-between gap-2 rounded-lg border p-4">
          <div className="flex items-center justify-between gap-2">
            <Label htmlFor="mobile-global">全店舗のモバイル受付を停止</Label>
            <Switch
              id="mobile-global"
              checked={mobile.data?.paused ?? false}
              disabled={mobile.data === undefined}
              onCheckedChange={(v) => void setPaused(v)}
            />
          </div>
          <p className="text-xs text-text-2">停止すると、来場者の注文を全店舗で受け付けません。</p>
        </div>
      </section>

      <div className="flex flex-col gap-2">
        <Field className="w-44">
          <FieldLabel>営業日</FieldLabel>
          <Input
            type="date"
            value={day}
            onChange={(e) => e.target.value && setDay(e.target.value)}
          />
        </Field>
      </div>

      {o.items.length === 0 ? (
        <Alert>
          <AlertTitle>店舗なし</AlertTitle>
          <AlertDescription>「店舗を作る」から、模擬店のレジの店舗を作れます。</AlertDescription>
        </Alert>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>店舗</TableHead>
              <TableHead>状態</TableHead>
              <TableHead>モバイル</TableHead>
              <TableHead className="text-right">待ち</TableHead>
              <TableHead className="text-right">品切れ</TableHead>
              <TableHead className="text-right">総売上高</TableHead>
              <TableHead>
                <span className="sr-only">操作</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {o.items.map((row) => (
              <TableRow key={row.shop.id}>
                <TableCell className="font-medium">{row.shop.name}</TableCell>
                <TableCell>{statusLabel[row.shop.status]}</TableCell>
                <TableCell>{row.shop.mobileEnabled ? '受付中' : '停止中'}</TableCell>
                <TableCell className="text-right tabular-nums">{row.queue}</TableCell>
                <TableCell className="text-right tabular-nums">{row.soldOutCount}</TableCell>
                <TableCell className="text-right tabular-nums">{formatYen(row.total)}</TableCell>
                <TableCell>
                  <Button
                    variant="outline"
                    size="sm"
                    render={<Link to={`/staff/${row.shop.id}`} />}
                  >
                    開く
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      <section aria-labelledby="range" className="flex flex-col gap-3">
        <h2 id="range" className="text-base font-semibold">
          営業日ごとの集計（全店舗）
        </h2>
        <div className="flex flex-wrap items-end gap-3">
          <Field className="w-44">
            <FieldLabel>から</FieldLabel>
            <Input
              type="date"
              value={from}
              onChange={(e) => e.target.value && setFrom(e.target.value)}
            />
          </Field>
          <Field className="w-44">
            <FieldLabel>まで</FieldLabel>
            <Input
              type="date"
              value={to}
              onChange={(e) => e.target.value && setTo(e.target.value)}
            />
          </Field>
          <Button variant="outline" render={<a href={allSalesCsvUrl(from, to)} download />}>
            <FileDownIcon />
            全店舗の売上 CSV
          </Button>
        </div>
        {range.error !== undefined ? (
          <ErrorBlock
            error={range.error}
            onRetry={range.reload}
            title="集計の読み込みに失敗しました"
          />
        ) : range.data === undefined ? (
          <LoadingBlock label="読み込み中…" />
        ) : range.data.length === 0 ? (
          <p className="text-sm text-text-2">この期間の注文なし。</p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>営業日</TableHead>
                <TableHead className="text-right">注文数</TableHead>
                <TableHead className="text-right">総売上高</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {range.data.map((d) => (
                <TableRow key={d.date}>
                  <TableCell>{d.date}</TableCell>
                  <TableCell className="text-right tabular-nums">{d.totalOrders}</TableCell>
                  <TableCell className="text-right tabular-nums">
                    {formatYen(d.totalSales)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </section>

      {o.items.length > 0 && <NoticeForm shops={o.items.map((row) => row.shop)} />}

      {creating && (
        <ShopCreateDialog
          onClose={() => setCreating(false)}
          onCreated={() => {
            overview.reload();
            mobile.reload();
          }}
        />
      )}
    </div>
  );
}
