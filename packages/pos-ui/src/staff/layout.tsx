import { useEffect, useState } from 'react';
import { Link, Navigate, Outlet, useLocation, useParams } from 'react-router';
import { Button, Toaster } from '@kosensai/ui';
import {
  ChefHat as ChefHatIcon,
  ChevronDown as ChevronDownIcon,
  FolderOpen as FolderOpenIcon,
  MoreHorizontal as MoreHorizontalIcon,
  ReceiptText as ReceiptTextIcon,
  Store as StoreIcon,
} from 'lucide-react';
import {
  getDeviceSelf,
  getShop,
  isPublicPath,
  session,
  type DeviceSelf,
  type Shop,
} from '../api/pos';
import { useLoad } from '../hooks/useLoad';
import { DeviceContext, allowedSubpath, purposeHome, useDevice } from './device';
import { ErrorBlock, LoadingBlock } from './common';
import { ShopContext, useShopContext } from './shopContext';

/**
 * 最上位の殻。最初に「共用端末か」を確かめ（GET /pos/device）、端末なら端末の殻（ログインの案内なし）にする。
 * 確かめ終わるまで子は描かない（端末の Cookie を持つ要求が、先にログインへ飛ばされないように）。
 */
export function RootLayout() {
  const location = useLocation();
  const [device, setDevice] = useState<DeviceSelf | null | undefined>(undefined);
  useEffect(() => {
    let alive = true;
    getDeviceSelf().then(
      (d) => {
        session.deviceMode = true;
        if (alive) setDevice(d);
      },
      () => {
        session.deviceMode = false;
        if (alive) setDevice(null);
      },
    );
    return () => {
      alive = false;
    };
  }, []);

  if (device === undefined) return <LoadingBlock label="確認中" />;
  return (
    <DeviceContext.Provider value={device}>
      {device || isPublicPath(location.pathname) ? null : <StaffHeader />}
      <Outlet />
      <Toaster />
    </DeviceContext.Provider>
  );
}

function StaffHeader() {
  const location = useLocation();
  const shopId = location.pathname.match(/^\/shops\/([^/]+)/)?.[1];
  return (
    <header className="sticky top-0 z-20 flex items-center gap-3 border-b bg-background px-4 py-2">
      <Link to="/" aria-label="KOS">
        <img src="/logos/svg/kos-logo.svg" alt="" className="h-6 w-auto" />
      </Link>
      {shopId && <ShopSwitch shopId={shopId} />}
    </header>
  );
}

/** 店の名前。押すと店舗の一覧へ移る（案の切り替え） */
function ShopSwitch({ shopId }: { shopId: string }) {
  const shop = useLoad(() => getShop(shopId), shopId);
  return (
    <Link
      to="/"
      aria-label="店舗の一覧"
      className="hover:bg-muted flex min-w-0 items-center gap-1 rounded-md px-2 py-1 font-semibold"
    >
      <span className="truncate">{shop.data?.name ?? '店舗'}</span>
      <ChevronDownIcon className="size-4 shrink-0" aria-hidden />
    </Link>
  );
}

const navItems = [
  { to: '', label: 'レジ' },
  { to: '/kitchen', label: 'キッチン' },
  { to: '/products', label: '商品・在庫' },
  { to: '/orders', label: '注文' },
  { to: '/sales', label: '売上' },
  { to: '/settings', label: '設定' },
] as const;

/** 店舗の殻: 店舗を読み、担当の画面の切り替えを出す。端末では用途の画面だけ */
export function ShopLayout() {
  const { shopId = '' } = useParams();
  const device = useDevice();
  const location = useLocation();
  const shop = useLoad<Shop>(() => getShop(shopId), shopId);

  if (shop.loading && shop.data === undefined && shop.error === undefined)
    return <LoadingBlock label="読み込み中" />;
  if (shop.error !== undefined || shop.data === undefined) {
    return (
      <ErrorBlock error={shop.error} onRetry={shop.reload} title="店舗の読み込みに失敗しました" />
    );
  }
  const current = shop.data;

  if (device) {
    const base = `/shops/${shopId}`;
    const sub = location.pathname.startsWith(base)
      ? location.pathname.slice(base.length).replace(/\/$/, '')
      : '';
    if (sub !== allowedSubpath(device.purpose)) {
      return <Navigate to={purposeHome(device)} replace />;
    }
  }

  return (
    <ShopContext.Provider value={{ shop: current, reload: shop.reload, setShop: shop.setData }}>
      <div className="min-h-dvh pb-16 md:grid md:grid-cols-[11rem_1fr] md:pb-0">
        {!device && <ShopSidebar shopId={shopId} />}
        <main className="min-w-0">
          {device ? (
            <div className="flex items-center justify-between gap-2 border-b px-4 py-2">
              <span className="font-semibold">{current.name}</span>
              <span className="text-sm text-text-2">端末の画面</span>
            </div>
          ) : null}
          <Outlet />
        </main>
        {!device && <ShopBottomNav shopId={shopId} />}
      </div>
    </ShopContext.Provider>
  );
}

function ShopSidebar({ shopId }: { shopId: string }) {
  const { shop } = useShopContext();
  return (
    <aside className="hidden border-r bg-muted/40 p-3 md:block" aria-label="店舗の画面">
      <p className="mb-1 truncate px-2 text-sm font-semibold">{shop.name}</p>
      <nav className="flex flex-col gap-1">
        {navItems.map((item) => (
          <Button
            key={item.to}
            variant="ghost"
            className="justify-start"
            render={<Link to={`/shops/${shopId}${item.to}`} />}
          >
            {item.label}
          </Button>
        ))}
        <Button variant="ghost" className="justify-start" render={<Link to="/" />}>
          店舗を切り替える
        </Button>
      </nav>
    </aside>
  );
}

/** スマホの下のメニュー（レジ・キッチン・注文・商品・その他）。売上と設定は「その他」から入る（Figma の案） */
const bottomNavItems = [
  { to: '', label: 'レジ', Icon: StoreIcon },
  { to: '/kitchen', label: 'キッチン', Icon: ChefHatIcon },
  { to: '/orders', label: '注文', Icon: ReceiptTextIcon },
  { to: '/products', label: '商品', Icon: FolderOpenIcon },
  { to: '/more', label: 'その他', Icon: MoreHorizontalIcon },
] as const;

/** 下のメニューの高さは h-16（4rem）。レジの注文の帯は bottom-16 で、この上に置く（pages/Register.tsx） */
const BOTTOM_NAV_HEIGHT = 'h-16';

function ShopBottomNav({ shopId }: { shopId: string }) {
  const { pathname } = useLocation();
  const base = `/shops/${shopId}`;
  const current = pathname.startsWith(base) ? pathname.slice(base.length).replace(/\/$/, '') : '';
  return (
    <nav
      aria-label="店舗の画面の切り替え"
      className={`fixed inset-x-0 bottom-0 z-20 flex ${BOTTOM_NAV_HEIGHT} border-t bg-background md:hidden`}
    >
      {bottomNavItems.map(({ to, label, Icon }) => {
        const active = current === to;
        return (
          <Link
            key={to}
            to={`${base}${to}`}
            aria-current={active ? 'page' : undefined}
            className="flex min-w-0 flex-1 flex-col items-center justify-center gap-0.5 text-xs"
          >
            <span
              className={`flex h-7 w-14 items-center justify-center rounded-full ${active ? 'bg-muted' : ''}`}
            >
              <Icon className="size-5" aria-hidden />
            </span>
            <span className={active ? 'font-semibold' : 'text-text-2'}>{label}</span>
          </Link>
        );
      })}
    </nav>
  );
}
