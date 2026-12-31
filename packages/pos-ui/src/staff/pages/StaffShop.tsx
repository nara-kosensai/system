import { useState } from 'react';
import {
  Badge,
  Button,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Switch,
  toast,
} from '@kosensai/ui';
import { Link, useParams } from 'react-router';
import { getShop, patchShop, type Lock, type Shop, type ShopStatus } from '../../api/pos';
import { messageFor } from '../../api/messages';
import { useLoad } from '../../hooks/useLoad';
import { ErrorBlock, LoadingBlock } from '../common';

const locks: { value: Lock; label: string; note: string }[] = [
  {
    value: 'prices',
    label: '価格を固定する',
    note: '店長は価格を変更不可（販売届で承認された価格）',
  },
  { value: 'products', label: '商品の追加・削除を固定する', note: '店長は商品の追加・削除不可' },
  {
    value: 'mobile',
    label: 'モバイルオーダーの受付を固定する',
    note: '店長は受付の開閉を変更不可',
  },
];

const statusOptions: { value: ShopStatus; label: string }[] = [
  { value: 'preparing', label: '準備中' },
  { value: 'open', label: '営業中' },
  { value: 'paused', label: '休止（レジ・モバイル受付停止）' },
  { value: 'closed', label: '終了' },
];

/**
 * 委員会から店舗を開く（21-FR-71・72・75）。店舗の画面はそのまま開いて、店長と同じ操作ができる（操作は委員会の人として残る）。
 * ここでは、店舗の状態と、店長に固定する項目を決める。
 */
export function StaffShop() {
  const { shopId = '' } = useParams();
  const shop = useLoad(() => getShop(shopId), `staff:${shopId}`);
  if (shop.error !== undefined)
    return <ErrorBlock error={shop.error} onRetry={shop.reload} title="店舗を開けませんでした" />;
  if (shop.data === undefined) return <LoadingBlock label="読み込み中…" />;
  return <StaffShopBody key={shop.data.version} shop={shop.data} onChanged={shop.reload} />;
}

function StaffShopBody({ shop, onChanged }: { shop: Shop; onChanged: () => void }) {
  const [busy, setBusy] = useState(false);

  async function update(body: Parameters<typeof patchShop>[2]) {
    setBusy(true);
    try {
      await patchShop(shop.id, shop.version, body);
      toast.success('変更しました');
      onChanged();
    } catch (e) {
      toast.error(messageFor(e));
      onChanged();
    } finally {
      setBusy(false);
    }
  }

  function toggleLock(lock: Lock, on: boolean) {
    const next = on ? [...shop.locked, lock] : shop.locked.filter((l) => l !== lock);
    void update({ locked: Array.from(new Set(next)) });
  }

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6 p-4">
      <header className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 className="text-xl font-semibold">{shop.name}</h1>
          <p className="text-sm text-text-2">コード {shop.code} ・ 委員会の操作</p>
        </div>
        <Button variant="outline" render={<Link to="/staff" />}>
          全店舗へ戻る
        </Button>
      </header>

      <section aria-labelledby="remote" className="flex flex-col gap-3">
        <h2 id="remote" className="text-base font-semibold">
          店舗の画面を開く（店長と同じ操作）
        </h2>
        <div className="flex flex-wrap gap-2">
          <Button render={<Link to={`/shops/${shop.id}`} />}>レジ</Button>
          <Button variant="outline" render={<Link to={`/shops/${shop.id}/kitchen`} />}>
            キッチン
          </Button>
          <Button variant="outline" render={<Link to={`/shops/${shop.id}/products`} />}>
            商品・在庫
          </Button>
          <Button variant="outline" render={<Link to={`/shops/${shop.id}/orders`} />}>
            注文
          </Button>
          <Button variant="outline" render={<Link to={`/shops/${shop.id}/sales`} />}>
            売上
          </Button>
          <Button variant="outline" render={<Link to={`/shops/${shop.id}/settings`} />}>
            設定
          </Button>
        </div>
      </section>

      <section aria-labelledby="state" className="flex flex-col gap-3">
        <h2 id="state" className="text-base font-semibold">
          状態
        </h2>
        <Select
          value={shop.status}
          onValueChange={(v) => v && void update({ status: v })}
          disabled={busy}
        >
          <SelectTrigger aria-label="店舗の状態" className="w-full max-w-sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {statusOptions.map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </section>

      <section aria-labelledby="locks" className="flex flex-col gap-4">
        <h2 id="locks" className="text-base font-semibold">
          店長に固定する項目
        </h2>
        <p className="text-sm text-text-2">
          固定すると店長は変更不可（403）。委員会はいつでも変更できます。
        </p>
        {locks.map((l) => (
          <div key={l.value} className="flex items-start justify-between gap-4">
            <div>
              <Label htmlFor={`lock-${l.value}`}>{l.label}</Label>
              <p className="text-xs text-text-2">{l.note}</p>
            </div>
            <div className="flex items-center gap-2">
              {shop.locked.includes(l.value) && <Badge variant="outline">固定中</Badge>}
              <Switch
                id={`lock-${l.value}`}
                checked={shop.locked.includes(l.value)}
                disabled={busy}
                onCheckedChange={(on) => toggleLock(l.value, on)}
              />
            </div>
          </div>
        ))}
      </section>
    </div>
  );
}
