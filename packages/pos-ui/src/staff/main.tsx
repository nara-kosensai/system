import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { RouterProvider, createBrowserRouter } from 'react-router';
import '../styles.css';
import { RootLayout, ShopLayout } from './layout';
import { ShopsHome, NotFound } from './pages/ShopsHome';

const router = createBrowserRouter([
  {
    path: '/',
    Component: RootLayout,
    children: [
      { index: true, Component: ShopsHome },
      {
        path: 'login',
        lazy: () => import('./LoginPage').then((m) => ({ Component: m.LoginPage })),
      },
      {
        path: 'device',
        lazy: () => import('./pages/DevicePage').then((m) => ({ Component: m.DevicePage })),
      },
      {
        path: 'staff',
        lazy: () => import('./pages/StaffOverview').then((m) => ({ Component: m.StaffOverview })),
      },
      {
        path: 'staff/:shopId',
        lazy: () => import('./pages/StaffShop').then((m) => ({ Component: m.StaffShop })),
      },
      {
        path: 'shops/:shopId',
        Component: ShopLayout,
        children: [
          {
            index: true,
            lazy: () => import('./pages/Register').then((m) => ({ Component: m.RegisterPage })),
          },
          {
            path: 'kitchen',
            lazy: () => import('./pages/Kitchen').then((m) => ({ Component: m.KitchenPage })),
          },
          {
            path: 'display',
            lazy: () => import('./pages/Display').then((m) => ({ Component: m.DisplayPage })),
          },
          {
            path: 'signage',
            lazy: () => import('./pages/Signage').then((m) => ({ Component: m.SignagePage })),
          },
          {
            path: 'orders',
            lazy: () => import('./pages/Orders').then((m) => ({ Component: m.OrdersPage })),
          },
          {
            path: 'products',
            lazy: () => import('./pages/Products').then((m) => ({ Component: m.ProductsPage })),
          },
          {
            path: 'sales',
            lazy: () => import('./pages/Sales').then((m) => ({ Component: m.SalesPage })),
          },
          {
            path: 'settings',
            lazy: () => import('./pages/Settings').then((m) => ({ Component: m.SettingsPage })),
          },
          {
            path: 'more',
            lazy: () => import('./pages/More').then((m) => ({ Component: m.MorePage })),
          },
        ],
      },
      { path: '*', Component: NotFound },
    ],
  },
]);

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <RouterProvider router={router} />
  </StrictMode>,
);

// 店舗側の殻（キャッシュ）。開発では登録しない（Vite の HMR と競合するため）
if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    void navigator.serviceWorker.register('/sw.js', { scope: '/' });
  });
}
