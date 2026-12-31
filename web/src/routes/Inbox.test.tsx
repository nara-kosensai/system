// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { InboxItem } from '@/lib/inbox';
import { renderRoute } from '@/test/renderRoute';
import { Inbox, type InboxData } from './Inbox';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { v1 } from '@/lib/auth';

const notice = (over: Partial<InboxItem> = {}): InboxItem => ({
  id: 'n1',
  kind: 'notice',
  title: '集合時刻の変更',
  body: '**8時**に集合です',
  link: '',
  priority: 0,
  source: 'announcement',
  createdAt: '2026-12-20T01:00:00Z',
  read: false,
  done: false,
  ...over,
});

const open = (path: string, items: InboxItem[]) =>
  renderRoute(path, {
    path: '/inbox',
    element: <Inbox />,
    loaderData: { items } satisfies InboxData,
  });

describe('受信箱のお知らせの全文', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(v1).mockResolvedValue(undefined);
  });

  it('要約は Markdown の記号を外し、添付の数を出す', async () => {
    open('/inbox', [
      notice({
        attachments: [
          { id: 'f1', name: '地図.pdf', kind: 'pdf', size: 10 },
          { id: 'f2', name: '表.xlsx', kind: 'xlsx', size: 10 },
        ],
      }),
    ]);
    expect(await screen.findByText('8時に集合です')).toBeInTheDocument();
    expect(screen.getByText('添付 2件')).toBeInTheDocument();
  });

  it('押すと ?item で全文を開き、既読にする', async () => {
    const { router } = open('/inbox', [notice()]);
    fireEvent.click(await screen.findByRole('button', { name: /集合時刻の変更/ }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('集合時刻の変更')).toBeInTheDocument();
    expect(await within(dialog).findByText('8時')).toBeInTheDocument();
    expect(router.state.location.search).toBe('?item=n1');
    await waitFor(() => expect(v1).toHaveBeenCalledWith('/inbox/n1/read', 'POST'));
  });

  it('直接 ?item で来ても開き、既読にする', async () => {
    open('/inbox?item=n1', [notice()]);
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
    await waitFor(() => expect(v1).toHaveBeenCalledWith('/inbox/n1/read', 'POST'));
  });

  it('?item の項目が見つからなければ開かない', async () => {
    open('/inbox?item=none', [notice()]);
    expect(await screen.findByText(/集合時刻の変更/)).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('種類の絞り込みに関係なく、items から開く', async () => {
    open('/inbox?kind=todo&item=n1', [notice()]);
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it('システムの通知の本文は Markdown にしない', async () => {
    open('/inbox', [notice({ source: 'documents', body: '**提出**してください' })]);
    expect(await screen.findByText('**提出**してください')).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('本文も添付もないお知らせは、今のまま開かない', async () => {
    open('/inbox', [notice({ body: '' })]);
    fireEvent.click(await screen.findByText('集合時刻の変更'));
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
