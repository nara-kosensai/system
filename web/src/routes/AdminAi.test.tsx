// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { McpConnections } from '@/lib/mcp';
import { renderRoute } from '@/test/renderRoute';
import { TEXTS } from '@/lib/texts';
import { AdminAi } from './AdminAi';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { v1 } from '@/lib/auth';

const T = TEXTS.mcp;
const SERVER_URL = 'https://system.example.test/mcp';

const data = (items: McpConnections['items'] = []): McpConnections => ({
  serverUrl: SERVER_URL,
  items,
});

const connection = {
  id: 'c1',
  app: 'claude.ai',
  createdAt: '2026-12-01T01:00:00Z',
  lastUsedAt: '2026-12-20T01:00:00Z',
  expiresAt: '2027-01-19T01:00:00Z',
};

const open = (d: McpConnections) =>
  renderRoute('/admin/ai', {
    path: '/admin/ai',
    element: <AdminAi />,
    loaderData: d,
  });

const deletes = () => vi.mocked(v1).mock.calls.filter(([, method]) => method === 'DELETE');

describe('AI アプリとの連携（接続の管理）', () => {
  beforeEach(() => {
    vi.mocked(v1).mockReset();
    vi.mocked(v1).mockResolvedValue(undefined);
  });

  it('KOS の URL を出し、コピーできる', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    open(data());
    expect(await screen.findByRole('heading', { level: 1, name: T.adminTitle })).toBeTruthy();
    expect(screen.getByRole('textbox', { name: T.urlLabel })).toHaveProperty('value', SERVER_URL);
    await userEvent.click(screen.getByRole('button', { name: T.copyUrl }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(SERVER_URL));
  });

  it('つなぎ方に、Claude と Claude Code の手順と、コマンドを出す', async () => {
    open(data());
    await screen.findByRole('heading', { level: 1, name: T.adminTitle });
    expect(screen.getByText(T.claudeTitle)).toBeTruthy();
    expect(screen.getByText(T.claudeSteps[0])).toBeTruthy();
    expect(screen.getByText(`claude mcp add --transport http kos ${SERVER_URL}`)).toBeTruthy();
  });

  it('つないでいる AI アプリを、日時つきで出す。使っていないものは、未使用と出す', async () => {
    open(data([connection, { ...connection, id: 'c2', app: 'localhost', lastUsedAt: undefined }]));
    expect(await screen.findByText('claude.ai')).toBeTruthy();
    expect(screen.getByText('localhost')).toBeTruthy();
    expect(screen.getAllByText(T.neverUsed)).toHaveLength(1);
    expect(screen.getAllByText(T.expiresAt)).toHaveLength(2);
  });

  it('つないでいるものがなければ、その文を出す', async () => {
    open(data());
    expect(await screen.findByText(T.empty)).toBeTruthy();
  });

  it('個人情報が AI のサービスに送られることを、注意として出す', async () => {
    open(data());
    expect(await screen.findByText(T.privacyNote)).toBeTruthy();
  });

  it('取り消すは、確認のあとに送る。やめたら送らない', async () => {
    open(data([connection]));
    await userEvent.click(
      await screen.findByRole('button', { name: `claude.ai との接続を${T.revoke}` }),
    );
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText(T.revokeTitle('claude.ai'))).toBeTruthy();
    await userEvent.click(within(dialog).getByRole('button', { name: 'キャンセル' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    expect(deletes()).toHaveLength(0);

    await userEvent.click(screen.getByRole('button', { name: `claude.ai との接続を${T.revoke}` }));
    const again = await screen.findByRole('alertdialog');
    await userEvent.click(within(again).getByRole('button', { name: T.revoke }));
    await waitFor(() => expect(deletes()).toHaveLength(1));
    expect(v1).toHaveBeenCalledWith('/mcp/connections/c1', 'DELETE');
  });

  it('取り消しの途中は、ほかの取り消しを押せない', async () => {
    let finish: () => void = () => {};
    vi.mocked(v1).mockImplementation(
      () => new Promise<undefined>((resolve) => (finish = () => resolve(undefined))),
    );
    open(data([connection]));
    await userEvent.click(
      await screen.findByRole('button', { name: `claude.ai との接続を${T.revoke}` }),
    );
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: T.revoke }));
    const row = await screen.findByRole('button', { name: `claude.ai との接続を${T.revoke}` });
    await waitFor(() => expect(row).toHaveProperty('disabled', true));
    finish();
    await waitFor(() => expect(row).toHaveProperty('disabled', false));
  });
});
