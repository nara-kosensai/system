// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { SettingsPage } from './Settings';
import { ShopContext } from '../shopContext';
import { installFetch, json } from '../../test/fakes';
import { TEXTS } from '../../lib/texts';

const shop = {
  id: 's1',
  code: 'tako',
  name: 'たこ焼き店',
  status: 'open',
  mobileEnabled: true,
  locked: [],
  version: 1,
  myRole: 'manager',
  settings: { autoServeNoKitchen: false },
} as const;

const candidate = {
  personId: 'p-sato',
  name: '佐藤 花子',
  email: 'sato@example.test',
  member: false,
};

describe('設定の担当者の探し方（MemberPicker）', () => {
  afterEach(() => {
    cleanup();
  });

  it('名前で候補を探し、選んで「足す」を押すと、その人の ID で登録される', async () => {
    const { calls } = installFetch([
      { method: 'GET', path: /\/pos\/shops\/s1\/members$/, respond: () => json({ items: [] }) },
      { method: 'GET', path: /\/pos\/shops\/s1\/devices$/, respond: () => json({ items: [] }) },
      {
        method: 'GET',
        path: /\/pos\/shops\/s1\/member-candidates$/,
        respond: ({ url }) =>
          json({ items: url.searchParams.get('q') === '佐藤' ? [candidate] : [] }),
      },
      {
        method: 'PUT',
        path: /\/pos\/shops\/s1\/members\/p-sato$/,
        respond: () => new Response(null, { status: 204 }),
      },
    ]);
    render(
      <MemoryRouter>
        <ShopContext.Provider
          value={{ shop: shop as never, reload: () => undefined, setShop: () => undefined }}
        >
          <SettingsPage />
        </ShopContext.Provider>
      </MemoryRouter>,
    );

    const picker = await screen.findByRole('combobox', { name: TEXTS.settings.memberSearch });
    const add = screen.getByRole('button', { name: TEXTS.common.add });
    expect(add).toBeDisabled();

    await userEvent.type(picker, '佐藤');
    const option = await screen.findByRole('option', { name: /佐藤 花子/ });
    expect(option).toHaveTextContent('sato@example.test');
    await userEvent.click(option);
    expect(add).toBeEnabled();

    await userEvent.click(add);
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/members/p-sato'))).toBe(true),
    );
    const search = calls.find((c) => c.url.includes('member-candidates'));
    expect(search?.url).toContain('q=%E4%BD%90%E8%97%A4');
  });

  it('お知らせは開くと既読になり、未読の数が消える（人ごと）', async () => {
    let read = false;
    const { calls } = installFetch([
      { method: 'GET', path: /\/pos\/shops\/s1\/members$/, respond: () => json({ items: [] }) },
      { method: 'GET', path: /\/pos\/shops\/s1\/devices$/, respond: () => json({ items: [] }) },
      {
        method: 'GET',
        path: /\/pos\/shops\/s1\/notices$/,
        respond: () =>
          json({
            items: [
              {
                id: 'n1',
                title: '搬入のお知らせ',
                body: '明日8時です',
                createdAt: '2026-12-22T01:00:00Z',
                read,
              },
            ],
            unread: read ? 0 : 1,
          }),
      },
      {
        method: 'POST',
        path: /\/pos\/shops\/s1\/notices\/n1\/read$/,
        respond: () => {
          read = true;
          return new Response(null, { status: 204 });
        },
      },
    ]);
    render(
      <MemoryRouter>
        <ShopContext.Provider
          value={{ shop: shop as never, reload: () => undefined, setShop: () => undefined }}
        >
          <SettingsPage />
        </ShopContext.Provider>
      </MemoryRouter>,
    );
    expect(await screen.findByText('搬入のお知らせ')).toBeInTheDocument();
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/notices/n1/read'))).toBe(true));
    await waitFor(() =>
      expect(screen.queryByText(TEXTS.settings.unread(1))).not.toBeInTheDocument(),
    );
  });
});
