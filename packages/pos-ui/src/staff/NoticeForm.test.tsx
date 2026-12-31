// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NoticeForm } from './NoticeForm';
import { installFetch, json, problem } from '../test/fakes';
import { TEXTS } from '../lib/texts';

const shops = [
  { id: 's1', name: 'たこ焼き店' },
  { id: 's2', name: '焼きそば店' },
];

const sent = { id: 'n1', title: 'x', body: 'y', createdAt: '2026-12-22T03:00:00Z', read: false };

async function fill(title: string, body: string) {
  await userEvent.type(screen.getByLabelText(TEXTS.notice.titleLabel), title);
  await userEvent.type(screen.getByLabelText(TEXTS.notice.bodyLabel), body);
}

describe('委員会のお知らせの送信（NoticeForm。21-FR-74）', () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('件名と本文が空のあいだは送れない', () => {
    installFetch([]);
    render(<NoticeForm shops={shops} />);
    expect(
      screen.getByRole('button', { name: TEXTS.notice.sendTo(TEXTS.notice.allShops) }),
    ).toBeDisabled();
  });

  it('全店舗を選ぶと、店舗ごとに1通ずつ同じ件名・本文で送る', async () => {
    const { calls } = installFetch([
      { method: 'POST', path: /\/pos\/shops\/s1\/notices$/, respond: () => json(sent, 201) },
      { method: 'POST', path: /\/pos\/shops\/s2\/notices$/, respond: () => json(sent, 201) },
    ]);
    render(<NoticeForm shops={shops} />);
    await fill('集合時間', '明日は9時に集合です');
    await userEvent.click(
      screen.getByRole('button', { name: TEXTS.notice.sendTo(TEXTS.notice.allShops) }),
    );
    await waitFor(() => expect(calls.filter((c) => c.method === 'POST')).toHaveLength(2));
    const posts = calls.filter((c) => c.method === 'POST');
    expect(posts.map((c) => c.url).sort()).toEqual([
      '/api/v1/pos/shops/s1/notices',
      '/api/v1/pos/shops/s2/notices',
    ]);
    for (const c of posts)
      expect(c.body).toEqual({ title: '集合時間', body: '明日は9時に集合です' });
    // 送れたら入力を空に戻す
    await waitFor(() => expect(screen.getByLabelText(TEXTS.notice.titleLabel)).toHaveValue(''));
  });

  it('1店舗を選ぶと、その店舗だけに送る', async () => {
    const { calls } = installFetch([
      { method: 'POST', path: /\/pos\/shops\/s2\/notices$/, respond: () => json(sent, 201) },
    ]);
    render(<NoticeForm shops={shops} />);
    await userEvent.click(screen.getByRole('combobox', { name: TEXTS.notice.recipientLabel }));
    await userEvent.click(await screen.findByRole('option', { name: '焼きそば店' }));
    await fill('備品', '紙皿が足りません');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.notice.sendTo('焼きそば店') }));
    await waitFor(() => expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1));
    expect(calls.filter((c) => c.method === 'POST')[0]?.url).toBe('/api/v1/pos/shops/s2/notices');
  });

  it('一部の店舗だけ失敗したら、本文を残して、もう一度送れるようにする', async () => {
    const { calls } = installFetch([
      { method: 'POST', path: /\/pos\/shops\/s1\/notices$/, respond: () => json(sent, 201) },
      {
        method: 'POST',
        path: /\/pos\/shops\/s2\/notices$/,
        respond: () => problem(403, 'pos-forbidden'),
      },
    ]);
    render(<NoticeForm shops={shops} />);
    await fill('件名', '本文');
    await userEvent.click(
      screen.getByRole('button', { name: TEXTS.notice.sendTo(TEXTS.notice.allShops) }),
    );
    await waitFor(() => expect(calls.filter((c) => c.method === 'POST')).toHaveLength(2));
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: TEXTS.notice.sendTo(TEXTS.notice.allShops) }),
      ).toBeEnabled(),
    );
    expect(screen.getByLabelText(TEXTS.notice.titleLabel)).toHaveValue('件名');
    expect(screen.getByLabelText(TEXTS.notice.bodyLabel)).toHaveValue('本文');
  });

  it('件名の前後の空白は取って送る', async () => {
    const { calls } = installFetch([
      { method: 'POST', path: /\/pos\/shops\/s1\/notices$/, respond: () => json(sent, 201) },
      { method: 'POST', path: /\/pos\/shops\/s2\/notices$/, respond: () => json(sent, 201) },
    ]);
    render(<NoticeForm shops={shops} />);
    await fill('  件名  ', '  本文 ');
    await userEvent.click(
      screen.getByRole('button', { name: TEXTS.notice.sendTo(TEXTS.notice.allShops) }),
    );
    await waitFor(() => expect(calls.filter((c) => c.method === 'POST')).toHaveLength(2));
    expect(calls.filter((c) => c.method === 'POST')[0]?.body).toEqual({
      title: '件名',
      body: '本文',
    });
  });
});
