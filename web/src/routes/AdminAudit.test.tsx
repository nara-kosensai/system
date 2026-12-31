// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, expect, it } from 'vitest';
import { AdminAudit, type AdminAuditData } from './AdminAudit';

afterEach(cleanup);

it('変更内容は表の中で広げず、ダイアログで表示する', async () => {
  const data = {
    events: {
      items: [
        {
          seq: 1,
          at: '2026-12-28T00:00:00Z',
          action: 'test.update',
          result: 'success',
          changes: { before: { name: '変更前の名前' }, after: { name: '変更後の名前' } },
        },
      ],
    },
    anchors: [],
    rows: [],
    users: [],
    departments: [],
    posts: [],
    slots: [],
  } as unknown as AdminAuditData;
  const router = createMemoryRouter([{ path: '/', element: <AdminAudit />, loader: () => data }]);
  render(<RouterProvider router={router} />);

  const table = await screen.findByRole('table');
  expect(screen.queryByText(/変更後の名前/)).not.toBeInTheDocument();
  await userEvent.click(within(table).getByRole('button', { name: /変更内容 1 項目/ }));

  const dialog = await screen.findByRole('dialog', { name: 'test.update' });
  expect(within(dialog).getByText('変更前の名前 → 変更後の名前')).toBeInTheDocument();
  expect(table).not.toHaveTextContent('変更後の名前');
});
