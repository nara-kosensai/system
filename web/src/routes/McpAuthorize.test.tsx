// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ProblemError } from '@/lib/auth';
import { renderRoute } from '@/test/renderRoute';
import { TEXTS } from '@/lib/texts';
import { McpAuthorize } from './McpAuthorize';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { v1 } from '@/lib/auth';

const T = TEXTS.mcp;
const QUERY =
  'response_type=code&client_id=abc&redirect_uri=https%3A%2F%2Fclaude.ai%2Fapi%2Fmcp%2Fcallback' +
  '&code_challenge=xyz&code_challenge_method=S256&state=s1';

/** 画面の移動（location.assign）を覚える */
function stubLocation() {
  const assign = vi.fn();
  vi.stubGlobal('location', { assign });
  return assign;
}

const open = (path = `/oauth/authorize?${QUERY}`) =>
  renderRoute(
    path,
    {
      path: '/oauth/authorize',
      element: <McpAuthorize />,
      loaderData: { name: '山田太郎' },
    },
    [{ path: '/', element: <p>ホーム</p> }],
  );

const allowButton = () => screen.queryByRole('button', { name: T.allow });
const posts = () => vi.mocked(v1).mock.calls.filter(([, method]) => method === 'POST');

describe('AI アプリを KOS につなぐ（許可の画面）', () => {
  beforeEach(() => {
    vi.mocked(v1).mockReset();
  });
  afterEach(() => vi.unstubAllGlobals());

  it('開いただけでは、何も送らず、戻り先と、できることを出す', async () => {
    const assign = stubLocation();
    open();
    expect(await screen.findByRole('heading', { level: 1, name: T.authorizeTitle })).toBeTruthy();
    expect(screen.getByText('claude.ai')).toBeTruthy();
    expect(screen.getByText(T.canDoBody)).toBeTruthy();
    expect(screen.getByText('山田太郎')).toBeTruthy();
    expect(screen.getByText(T.privacy)).toBeTruthy();
    expect(screen.getByText(T.notYours)).toBeTruthy();
    expect(v1).not.toHaveBeenCalled();
    expect(assign).not.toHaveBeenCalled();
  });

  it('ループバックの戻り先は、この端末のアプリと出す', async () => {
    stubLocation();
    open(
      `/oauth/authorize?${QUERY.replace(/redirect_uri=[^&]*/, 'redirect_uri=http%3A%2F%2F127.0.0.1%3A5555%2Fcallback')}`,
    );
    expect(await screen.findByText(T.target)).toBeTruthy();
    expect(screen.getByText('この端末のアプリ（localhost）')).toBeTruthy();
  });

  it('許可を押したら、camelCase で送り、返った戻り先へ移る', async () => {
    const assign = stubLocation();
    vi.mocked(v1).mockResolvedValue({
      redirectUrl: 'https://claude.ai/api/mcp/callback?code=c1&state=s1',
    });
    open();
    fireEvent.click(await screen.findByRole('button', { name: T.allow }));
    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith('https://claude.ai/api/mcp/callback?code=c1&state=s1'),
    );
    expect(v1).toHaveBeenCalledTimes(1);
    expect(v1).toHaveBeenCalledWith('/mcp/connections', 'POST', {
      responseType: 'code',
      clientId: 'abc',
      redirectUri: 'https://claude.ai/api/mcp/callback',
      codeChallenge: 'xyz',
      codeChallengeMethod: 'S256',
      state: 's1',
    });
  });

  it('state も resource もないときは、送らない', async () => {
    stubLocation();
    vi.mocked(v1).mockResolvedValue({ redirectUrl: 'https://claude.ai/cb' });
    open(`/oauth/authorize?${QUERY.replace('&state=s1', '')}`);
    fireEvent.click(await screen.findByRole('button', { name: T.allow }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    const body = posts()[0]![2] as Record<string, unknown>;
    expect(body).not.toHaveProperty('state');
    expect(body).not.toHaveProperty('resource');
  });

  it('送っている間と移動の間は、もう一度押しても送らない', async () => {
    const assign = stubLocation();
    let finish: (v: { redirectUrl: string }) => void = () => {};
    vi.mocked(v1).mockImplementation(() => new Promise((resolve) => (finish = resolve)));
    open();
    const button = await screen.findByRole('button', { name: T.allow });
    fireEvent.click(button);
    fireEvent.click(button);
    await waitFor(() => expect(button).toHaveProperty('disabled', true));
    expect(posts()).toHaveLength(1);
    finish({ redirectUrl: 'https://claude.ai/cb' });
    await waitFor(() => expect(assign).toHaveBeenCalledTimes(1));
    expect(posts()).toHaveLength(1);
    expect(button).toHaveProperty('disabled', true);
  });

  it('送れなかったら、理由を出し、もう一度押せる', async () => {
    const assign = stubLocation();
    vi.mocked(v1).mockRejectedValueOnce(new ProblemError('エラー', 500, 'internal'));
    open();
    fireEvent.click(await screen.findByRole('button', { name: T.allow }));
    expect(await screen.findByText(T.failed)).toBeTruthy();
    expect(assign).not.toHaveBeenCalled();
    expect(allowButton()).toHaveProperty('disabled', false);
  });

  it('400（invalid-mcp-request）は、やり直しの文だけを出し、許可のボタンを出さない', async () => {
    stubLocation();
    vi.mocked(v1).mockRejectedValueOnce(new ProblemError('不正', 400, 'invalid-mcp-request'));
    open();
    fireEvent.click(await screen.findByRole('button', { name: T.allow }));
    expect(await screen.findByText(T.restart)).toBeTruthy();
    expect(allowButton()).toBeNull();
  });

  it('必須のクエリが足りなければ、許可のボタンを出さず、やり直しの文を出す', async () => {
    open('/oauth/authorize?client_id=abc');
    expect(await screen.findByText(T.restart)).toBeTruthy();
    expect(allowButton()).toBeNull();
    expect(screen.queryByRole('button', { name: T.deny })).toBeNull();
  });

  it('戻り先が URL として読めなければ、やり直しの文を出す', async () => {
    open(`/oauth/authorize?${QUERY.replace(/redirect_uri=[^&]*/, 'redirect_uri=%E3%81%82')}`);
    expect(await screen.findByText(T.restart)).toBeTruthy();
    expect(allowButton()).toBeNull();
  });

  it('やめるは、送らず、戻り先へも飛ばさず、ホームへ戻る', async () => {
    const assign = stubLocation();
    const { router } = open();
    fireEvent.click(await screen.findByRole('button', { name: T.deny }));
    await waitFor(() => expect(router.state.location.pathname).toBe('/'));
    expect(v1).not.toHaveBeenCalled();
    expect(assign).not.toHaveBeenCalled();
  });
});
