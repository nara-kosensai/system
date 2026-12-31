// @vitest-environment jsdom
import { ruleMessage } from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { EnterInviteCode, Join } from './Join';

const reply = (status: number, body: unknown) =>
  vi.fn(() => Promise.resolve(new Response(JSON.stringify(body), { status })));

const open = (url = '/join') =>
  render(
    <MemoryRouter initialEntries={[url]}>
      <Join />
    </MemoryRouter>,
  );
const enter = (code: string) => {
  fireEvent.change(screen.getByLabelText(TEXTS.join.codeLabel), { target: { value: code } });
  fireEvent.click(screen.getByRole('button', { name: TEXTS.join.check }));
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('招待コードで登録する画面', () => {
  it('使えるコードなら、所属と参加を出し、Microsoft の登録の入口へ進める', async () => {
    const fetch = reply(200, {
      affiliation: 'student',
      participationName: '焼きそば',
      organizationName: '3年C組',
      role: 'cook',
      expiresAt: '2027-01-05T10:00:00.000Z',
    });
    vi.stubGlobal('fetch', fetch);
    open();
    enter(' ab2c-d3ef');
    const link = await screen.findByRole('link', { name: TEXTS.join.register });
    expect(link.getAttribute('href')).toBe('/api/v1/join/AB2CD3EF/login');
    expect(screen.getByText(/焼きそば/)).toBeTruthy();
    expect(fetch).toHaveBeenCalledWith('/api/v1/join/AB2CD3EF', expect.anything());
  });

  it('使えないコードは、理由を出し、登録には進ませない', async () => {
    vi.stubGlobal('fetch', reply(410, { type: 'https://x/problems/invite-link-unusable' }));
    open();
    enter('AB2CD3EF');
    expect(await screen.findByText(TEXTS.join.unusable)).toBeTruthy();
    expect(screen.queryByRole('link', { name: TEXTS.join.register })).toBeNull();
  });

  it('文字数が足りない間は確かめられない', () => {
    open();
    fireEvent.change(screen.getByLabelText(TEXTS.join.codeLabel), { target: { value: 'AB2' } });
    const check = screen.getByRole<HTMLButtonElement>('button', { name: TEXTS.join.check });
    expect(check.disabled).toBe(true);
  });

  it('以前の招待URL を開いた人には、コードの入力を案内する', () => {
    open('/join?error=url');
    expect(screen.getByText(TEXTS.join.urlRetired)).toBeTruthy();
  });
});

describe('ログインした人が招待コードを入力する画面（10-FR-77）', () => {
  const openCode = (url: string) =>
    render(
      <MemoryRouter initialEntries={[url]}>
        <EnterInviteCode />
      </MemoryRouter>,
    );
  const view = {
    affiliation: 'student',
    participationName: '焼きそば',
    organizationName: '3年C組',
    role: 'member',
    expiresAt: '2027-01-05T10:00:00.000Z',
  };
  /** 確認（GET）と、所属に加わる（POST）の応答 */
  const stub = (status: number, body: unknown) => {
    const fetch = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? new Response(status === 204 ? null : JSON.stringify(body), { status })
          : new Response(JSON.stringify(view), { status: 200 }),
      ),
    );
    vi.stubGlobal('fetch', fetch);
    return fetch;
  };

  it('アカウントを作った直後は、そのことを出し、コードを後にもできる', () => {
    openCode('/join/code?welcome=1');
    expect(screen.getByText(TEXTS.join.created)).toBeTruthy();
    expect(screen.getByRole('link', { name: TEXTS.join.later }).getAttribute('href')).toBe('/');
  });

  it('中身を確かめてから所属に加わり、別のコードも続けて入れられる', async () => {
    const fetch = stub(204, null);
    openCode('/join/code');
    enter('ab2cd3ef');
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.join.apply }));
    expect(await screen.findByText(TEXTS.join.applied)).toBeTruthy();
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/me/invite-code',
      expect.objectContaining({ method: 'POST', body: JSON.stringify({ code: 'AB2CD3EF' }) }),
    );
    fireEvent.click(screen.getByRole('button', { name: TEXTS.join.another }));
    expect(screen.getByLabelText(TEXTS.join.codeLabel)).toBeTruthy();
  });

  it('同じ種類の別の団体に入っているときは、理由を出す', async () => {
    stub(409, { type: 'https://x/problems/rule-violation', rule: 'one-organization-per-kind' });
    openCode('/join/code');
    enter('AB2CD3EF');
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.join.apply }));
    expect(await screen.findByText(ruleMessage('one-organization-per-kind'))).toBeTruthy();
  });
});
