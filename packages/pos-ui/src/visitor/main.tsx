import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../styles.css';
import { Button } from '@kosensai/ui/components/button';
import { Alert, AlertDescription, AlertTitle } from '@kosensai/ui/components/alert';
import { MenuPage } from './MenuPage';
import { OrdersPage } from './OrdersPage';
import { useRoute } from './route';

/** 来場者の画面（/m/）。店舗側の殻・ログインの処理は読み込まない（21-FR-81） */
function VisitorApp() {
  const [route, navigate] = useRoute();
  return (
    <div className="mx-auto min-h-dvh max-w-md px-4 pb-6">
      <nav className="flex items-center justify-between gap-2 py-3" aria-label="来場者の画面">
        <Button variant="ghost" size="sm" onClick={() => navigate('/m/')}>
          メニュー
        </Button>
        <Button variant="ghost" size="sm" onClick={() => navigate('/m/orders')}>
          注文の状態
        </Button>
      </nav>
      {route.kind === 'shop' && <MenuPage key={route.code} code={route.code} navigate={navigate} />}
      {route.kind === 'orders' && <OrdersPage navigate={navigate} />}
      {route.kind === 'home' && (
        <Alert className="my-4">
          <AlertTitle>店頭の QR コードから開いてください</AlertTitle>
          <AlertDescription>
            <p>お店の QR コード（/m/ + 店舗番号の URL）からメニューを開けます。</p>
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <VisitorApp />
  </StrictMode>,
);

// 来場者の殻（/m/ の範囲だけの Service Worker）。開発では登録しない
if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    void navigator.serviceWorker.register('/m/sw.js', { scope: '/m/' });
  });
}
