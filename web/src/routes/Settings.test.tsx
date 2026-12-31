// @vitest-environment jsdom
import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Me } from '../api';
import { getDesign, setDesign } from '@/lib/design';
import { REVISION } from '@/lib/revision';
import { setTheme } from '@/lib/theme';
import { renderRoute } from '@/test/renderRoute';
import { Settings } from './Settings';
import { SettingsAccount } from './SettingsAccount';
import { SettingsDisplay } from './SettingsDisplay';
import { TEXTS } from '@/lib/texts';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  useAuthFeatures: () => null,
  logout: vi.fn(),
}));

const me = { id: 1, email: 'a@example.test', name: '山田', isAdmin: false, confirmed: true } as Me;

/** 外観の3択（端末に合わせる・ライト・ダーク の順） */
const options = () =>
  within(screen.getByRole('group', { name: TEXTS.settings.appearance })).getAllByRole('radio');
const checked = (i: number) => expect(options()[i]?.getAttribute('aria-checked')).toBe('true');

describe('Settings 外観', () => {
  beforeEach(() => {
    setTheme('system');
    window.localStorage.clear();
  });

  it('端末に合わせる・ライト・ダークの3択。既定は端末に合わせる', async () => {
    renderRoute('/settings/display', { path: '/settings/display', element: <SettingsDisplay />, loaderData: null });
    expect(await screen.findByRole('group', { name: TEXTS.settings.appearance })).toBeTruthy();
    expect(options()).toHaveLength(3);
    checked(0);
  });

  it('選ぶと保存され、キーボードでも選べる', async () => {
    const user = userEvent.setup();
    renderRoute('/settings/display', { path: '/settings/display', element: <SettingsDisplay />, loaderData: null });
    await user.click(await screen.findByText(TEXTS.settings.dark));
    checked(2);
    expect(window.localStorage.getItem('hr:theme')).toBe('dark');
    options()[2]?.focus();
    await user.keyboard('{ArrowUp}');
    checked(1);
    expect(window.localStorage.getItem('hr:theme')).toBe('light');
  });
});

describe('Settings 画面のデザイン', () => {
  beforeEach(() => {
    setDesign('current');
    window.localStorage.clear();
  });

  it('既定は現在のデザイン。選ぶと端末に保存し、戻すと消える', async () => {
    const user = userEvent.setup();
    renderRoute('/settings/display', { path: '/settings/display', element: <SettingsDisplay />, loaderData: null });
    const group = await screen.findByRole('group', { name: TEXTS.settings.screenDesign });
    const radios = () => within(group).getAllByRole('radio');
    expect(radios().map((r) => r.getAttribute('aria-checked'))).toEqual(['true', 'false']);
    await user.click(within(group).getByText(TEXTS.settings.newDesign));
    expect(radios()[1]?.getAttribute('aria-checked')).toBe('true');
    expect(window.localStorage.getItem('hr:design')).toBe('new');
    await user.click(within(group).getByText(TEXTS.settings.currentDesign));
    expect(window.localStorage.getItem('hr:design')).toBeNull();
  });

  it('別のタブで変えたら合わせる。知らない値は現在のデザインにする', async () => {
    renderRoute('/settings/display', { path: '/settings/display', element: <SettingsDisplay />, loaderData: null });
    const group = await screen.findByRole('group', { name: TEXTS.settings.screenDesign });
    const set = (v: string) => {
      window.localStorage.setItem('hr:design', v);
      act(() => void window.dispatchEvent(new StorageEvent('storage', { key: 'hr:design' })));
    };
    set('new');
    expect(within(group).getAllByRole('radio')[1]?.getAttribute('aria-checked')).toBe('true');
    set('unknown');
    expect(getDesign()).toBe('current');
  });
});

describe('設定の アカウントとデータ', () => {
  it('Copyright のページへ進める', async () => {
    const user = userEvent.setup();
    const { router } = renderRoute(
      '/settings/account',
      { path: '/settings/account', element: <SettingsAccount />, loaderData: null },
      [{ path: '/settings/copyright', element: <p>Copyright のページ</p> }],
    );
    const link = await screen.findByRole('link', { name: 'Copyright' });
    expect(link.getAttribute('href')).toBe('/settings/copyright');
    await user.click(link);
    expect(router.state.location.pathname).toBe('/settings/copyright');
  });
});

describe('Settings リビジョン', () => {
  it('今のリビジョンを出し、コピーできる', async () => {
    const user = userEvent.setup();
    renderRoute('/settings', { path: '/settings', element: <Settings />, loaderData: { me } });
    const card = await screen.findByRole('region', { name: TEXTS.settings.revision });
    expect(within(card).getByText(REVISION)).toBeTruthy();
    await user.click(within(card).getByRole('button', { name: TEXTS.settings.copyRevision }));
    expect(await navigator.clipboard.readText()).toBe(REVISION);
  });
});
