// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ShopCreateDialog } from './ShopCreateDialog';
import { SalesNoticeImportDialog } from './SalesNoticeImportDialog';
import { allSalesCsvUrl } from '../api/pos';
import { installFetch, json } from '../test/fakes';
import { TEXTS } from '../lib/texts';

const REQ = '6f1c2a3e-1111-4222-8333-444455556666';

const shop = {
  id: 's9',
  code: 'takoyaki-1',
  name: 'たこ焼き店',
  status: 'preparing',
  mobileEnabled: true,
  settings: { autoServeNoKitchen: false },
  locked: [],
  version: 1,
  myRole: 'none',
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('委員会の店舗作成（ShopCreateDialog。21-FR-75）', () => {
  it('コードが英数字でないあいだは作れない', async () => {
    installFetch([]);
    render(<ShopCreateDialog onClose={() => {}} onCreated={() => {}} />);
    await userEvent.type(screen.getByLabelText(TEXTS.shopCreate.nameLabel), 'たこ焼き店');
    await userEvent.type(screen.getByLabelText(TEXTS.shopCreate.codeLabel), 'たこ焼き');
    expect(
      screen.getByRole('button', { name: TEXTS.shopCreate.submit }).hasAttribute('disabled'),
    ).toBe(true);
  });

  it('場所が空のときは、場所を送らない', async () => {
    const { calls } = installFetch([
      { method: 'POST', path: /\/pos\/shops$/, respond: () => json(shop, 201) },
    ]);
    const onCreated = vi.fn();
    render(<ShopCreateDialog onClose={() => {}} onCreated={onCreated} />);
    await userEvent.type(screen.getByLabelText(TEXTS.shopCreate.nameLabel), 'たこ焼き店');
    await userEvent.type(screen.getByLabelText(TEXTS.shopCreate.codeLabel), 'takoyaki-1');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.shopCreate.submit }));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    const post = calls.find((c) => c.method === 'POST');
    expect(post?.body).toEqual({ code: 'takoyaki-1', name: 'たこ焼き店' });
  });
});

describe('販売届からの商品の取り込み（SalesNoticeImportDialog。21-FR-76）', () => {
  it('承認済みの販売届がないときは、その旨を出す', async () => {
    installFetch([
      {
        method: 'GET',
        path: /\/pos\/shops\/s9\/sales-notices$/,
        respond: () => json({ items: [] }),
      },
    ]);
    render(<SalesNoticeImportDialog shopId="s9" onClose={() => {}} onImported={() => {}} />);
    await waitFor(() => expect(document.body.textContent).toContain(TEXTS.salesImport.noNotices));
  });

  it('要件の ID や JSON の欄は出さず、販売届を一覧から選ぶ', async () => {
    installFetch([
      {
        method: 'GET',
        path: /\/pos\/shops\/s9\/sales-notices$/,
        respond: () =>
          json({
            items: [
              {
                requirementId: REQ,
                name: '模擬店の販売届',
                lists: [
                  {
                    path: 'form.items',
                    label: '品目',
                    keys: [{ key: 'name', label: '商品名', kind: 'text' }],
                  },
                ],
              },
            ],
          }),
      },
    ]);
    render(<SalesNoticeImportDialog shopId="s9" onClose={() => {}} onImported={() => {}} />);
    await waitFor(() =>
      expect(screen.getByRole('combobox', { name: TEXTS.salesImport.noticeLabel })).not.toBeNull(),
    );
    expect(screen.queryByLabelText('販売届の要件 ID')).toBeNull();
    expect(screen.queryByLabelText('品目の配列のパス')).toBeNull();
  });
});

describe('全店舗の売上 CSV の URL（21-FR-73）', () => {
  it('期間を付けて、同じ origin の CSV の URL を作る', () => {
    expect(allSalesCsvUrl('2026-12-25', '2026-12-27')).toBe(
      '/api/v1/pos/sales.csv?from=2026-12-25&to=2026-12-27',
    );
  });
});
