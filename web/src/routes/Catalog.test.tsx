// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import userEvent from '@testing-library/user-event';
import { screen, within } from '@testing-library/react';
import { renderRoute } from '../test/renderRoute';
import { Catalog, type CatalogData } from './Catalog';

const data: CatalogData = {
  catalog: {
    fetchedAt: '2026-11-04T00:00:00.000Z',
    shops: [
      {
        id: 'm-01',
        name: 'フランクフルト',
        org: 'バレーボール部',
        location: 'M-01',
        description: '',
        menu: [{ id: 'a', name: 'フランク', price: 300, description: 'ジューシー' }],
      },
    ],
    exhibitions: [{ id: 'art', name: '美術部', location: '本館 2F', summary: '作品展示' }],
  },
};

describe('Catalog', () => {
  it('模擬店・メニュー・展示を切り替えて表示する', async () => {
    renderRoute('/staff/catalog', {
      path: '/staff/catalog',
      element: <Catalog />,
      loaderData: data,
    });
    const shop = (await screen.findByText('フランクフルト')).closest('tr')!;
    expect(within(shop).getByText('バレーボール部')).toBeTruthy();

    await userEvent.click(screen.getByRole('tab', { name: /メニュー（1）/ }));
    const menu = screen.getByText('フランク').closest('tr')!;
    expect(within(menu).getByText('¥300')).toBeTruthy();

    await userEvent.click(screen.getByRole('tab', { name: /展示（1）/ }));
    expect(screen.getByText('作品展示')).toBeTruthy();
  });
});
