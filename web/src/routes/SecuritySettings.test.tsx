// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderRoute } from '@/test/renderRoute';
import { SecuritySettings } from './SecuritySettings';

const auth = vi.hoisted(() => ({ features: null as null | { devLogin: boolean; entra: boolean } }));
vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  useAuthFeatures: () => auth.features,
}));

const renderScreen = () =>
  renderRoute('/settings/security', {
    path: '/settings/security',
    element: <SecuritySettings />,
    loaderData: null,
  });

describe('ログインとセキュリティ', () => {
  beforeEach(() => {
    auth.features = null;
  });

  it('Entra ID のとき、Microsoft アカウントのセキュリティの画面への案内だけを出す（Kosensai ID へは送らない）', async () => {
    auth.features = { devLogin: false, entra: true };
    renderScreen();
    expect(await screen.findByRole('link', { name: 'Microsoft アカウントを開く' })).toHaveAttribute(
      'href',
      'https://mysignins.microsoft.com/security-info',
    );
    expect(screen.queryByText(/Kosensai ID/)).toBeNull();
    expect(document.querySelector('a[href*="accounts.nara-kosensai"]')).toBeNull();
  });

  it('Kosensai ID のときは、今のまま Kosensai ID を開く', async () => {
    auth.features = { devLogin: false, entra: false };
    renderScreen();
    expect(await screen.findByRole('link', { name: 'Kosensai ID を開く' })).toHaveAttribute(
      'href',
      'https://accounts.nara-kosensai.com',
    );
  });

  it('機関が決まるまでは、案内のボタンを出さない', async () => {
    renderScreen();
    expect(await screen.findByRole('heading', { name: 'ログインとセキュリティ' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: /を開く/ })).toBeNull();
  });
});
