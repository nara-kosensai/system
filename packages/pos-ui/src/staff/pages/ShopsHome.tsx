import { Navigate, Link } from 'react-router';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  EmptyState,
} from '@kosensai/ui';
import { listShops, type Shop } from '../../api/pos';
import { getPosMe } from '../../api/staff';
import { useLoad } from '../../hooks/useLoad';
import { ErrorBlock, LoadingBlock } from '../common';
import { useDevice, purposeHome } from '../device';

const statusLabel: Record<Shop['status'], string> = {
  preparing: '準備中',
  open: '営業中',
  paused: '休止（受付停止）',
  closed: '終了',
};

const roleLabel: Record<Shop['myRole'], string> = {
  manager: '店長',
  staff: '担当',
  none: '委員会',
};

/** 自分が担当の店舗の一覧。1つだけならその店舗へ進む。端末なら用途の画面へ */
export function ShopsHome() {
  const device = useDevice();
  const shops = useLoad(listShops, 'shops');
  // 委員会かどうか（委員会の一覧を出すか）は、自分の情報（GET /pos/me）で決まる
  const me = useLoad(getPosMe, 'me');
  const committee = me.data?.committee === true;

  if (device) return <Navigate to={purposeHome(device)} replace />;
  if (shops.error !== undefined)
    return (
      <ErrorBlock error={shops.error} onRetry={shops.reload} title="店舗の読み込みに失敗しました" />
    );
  if (shops.data === undefined) return <LoadingBlock label="読み込み中…" />;
  const items = shops.data;
  if (items.length === 1 && items[0]) return <Navigate to={`/shops/${items[0].id}`} replace />;

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-4 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-semibold">担当の店舗</h1>
        {committee && (
          <Button variant="outline" render={<Link to="/staff" />}>
            委員会の一覧
          </Button>
        )}
      </div>
      {items.length === 0 ? (
        <EmptyState
          title="担当の店舗なし"
          description="委員会に担当として登録を依頼してください。"
        />
      ) : (
        <ul className="grid gap-3 sm:grid-cols-2">
          {items.map((shop) => (
            <li key={shop.id}>
              <Card>
                <CardHeader>
                  <CardTitle>{shop.name}</CardTitle>
                  <CardDescription>
                    {shop.place ? `${shop.place}・` : ''}
                    {statusLabel[shop.status]}
                  </CardDescription>
                </CardHeader>
                <CardContent className="flex flex-wrap items-center gap-2">
                  <Badge variant="outline">{roleLabel[shop.myRole]}</Badge>
                  <Button render={<Link to={`/shops/${shop.id}`} />}>レジを開く</Button>
                  <Button variant="outline" render={<Link to={`/shops/${shop.id}/kitchen`} />}>
                    キッチン
                  </Button>
                </CardContent>
              </Card>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function NotFound() {
  return (
    <EmptyState
      className="m-4"
      title="このページはありません"
      description="URL を確認するか、店舗一覧から開き直してください。"
      action={<Button render={<Link to="/" />}>店舗の一覧へ</Button>}
    />
  );
}
