import { lazy, StrictMode, Suspense } from 'react';
import { createRoot } from 'react-dom/client';
import { createBrowserRouter, RouterProvider } from 'react-router';
import './styles.css';
import { Toaster } from '@kosensai/ui';
import { ConfirmProvider } from '@/components/ConfirmDialog';
import { ImpersonationBand } from '@/components/ImpersonationBand';
import { fetchAuthFeatures } from '@/lib/auth';
import { setupPwa } from '@/lib/pwa';
import { routes } from './appRoutes';

const router = createBrowserRouter(routes);

// 開発用の人の切り替え。サーバーの開発用ログインが有効なとき（手元の開発とステージング）だけ読み込む
const DevUserSwitcher = lazy(async () =>
  (await fetchAuthFeatures()).devLogin
    ? { default: (await import('@/components/dev/DevUserSwitcher')).DevUserSwitcher }
    : { default: () => null },
);

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    {/* 代理操作の帯は、どの画面の上にも出す（枠の外の /welcome なども含む） */}
    <ImpersonationBand />
    <ConfirmProvider>
      <RouterProvider router={router} />
    </ConfirmProvider>
    <Toaster />
    <Suspense fallback={null}>
      <DevUserSwitcher />
    </Suspense>
  </StrictMode>,
);

setupPwa();
