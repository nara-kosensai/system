// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { forgetMe } from './api';
import { routes } from './appRoutes';
import { ConfirmProvider } from '@/components/ConfirmDialog';
import { LEGACY_URLS, legacyTarget } from '@/lib/legacyUrls';

type Handler = (method: string) => { status?: number; body?: unknown };
let isAdmin = false;
let signedIn = true;
let reads: string[] = [];
/** 旧 users の行がない人（/api/me は 401。/api/v1/me は 200 で legacyId がない） */
let legacyGone = false;
let participations: unknown[] = [];
const mine = {
  id: 'p1',
  name: '模擬店A',
  kind: 'shop',
  status: 'ready',
  organizationId: 'o1',
  organizationName: '第一団体',
  fiscalYearId: 'y1',
  fiscalYearName: '今年度',
  isCurrent: true,
  memberships: [{ id: 'm1', role: 'representative' }],
  advisor: false,
};
const inbox = [
  {
    id: 'n1',
    kind: 'notice',
    title: '集合時刻の変更',
    body: '8時です',
    link: '',
    priority: 0,
    source: 'announcement',
    createdAt: '2026-10-01T00:00:00Z',
    read: false,
    done: false,
  },
];
const api: Record<string, Handler> = {
  '/api/me': () =>
    signedIn && !legacyGone
      ? { body: { id: 1, email: 'a@example.test', name: '山田', isAdmin, confirmed: true } }
      : { status: 401 },
  '/api/v1/me': () =>
    signedIn && legacyGone
      ? {
          body: {
            id: '0b1c2d3e-0000-4000-8000-000000000001',
            email: 'a@example.test',
            name: '山田',
            isAdmin,
            aal: 'aal1',
            amr: [],
          },
        }
      : { status: 401 },
  '/api/v1/me/participations': () => ({ body: participations }),
  '/api/v1/participations/p1/submission-summaries': () => ({ body: [] }),
  '/api/v1/participations/p1/advisors': () => ({ body: [] }),
  '/api/v1/participations/p1/members': () => ({ status: 403, body: {} }),
  '/api/v1/participations/p1/membership-requests': () => ({ status: 403, body: {} }),
  '/api/v1/meta': () => ({ body: { features: ['auth:go'] } }),
  '/api/v1/inbox': () => ({ body: inbox }),
  '/api/v1/inbox/count': () => ({ body: { unread: 1, openTodos: 0 } }),
  '/api/app/availability': () => ({
    body: {
      period: { opensAt: null, closesAt: null },
      open: false,
      days: [],
      departments: [],
      slots: [],
      submittedAt: null,
      entries: [],
    },
  }),
  '/api/app/shifts': () => ({ body: { publishedAt: null, shifts: [] } }),
  '/api/app/map/markers': () => ({ body: [] }),
};

beforeEach(() => {
  isAdmin = false;
  signedIn = true;
  legacyGone = false;
  participations = [];
  reads = [];
  localStorage.clear();
  forgetMe();
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const path = String(input).split('?')[0]!;
      if (path.endsWith('/read')) {
        reads.push(path);
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      const r = api[path]?.(init?.method ?? 'GET') ?? { status: 404, body: {} };
      return Promise.resolve(
        new Response(JSON.stringify(r.body ?? {}), {
          status: r.status ?? 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const open = (path: string) => {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(
    <ConfirmProvider>
      <RouterProvider router={router} />
    </ConfirmProvider>,
  );
  return router;
};
const at = (r: ReturnType<typeof open>) => r.state.location.pathname + r.state.location.search;

describe('以前の URL', () => {
  it('検索部分と id を引き継いで転送する', () => {
    expect(legacyTarget('/map', {}, '?post=5&edit=1')).toBe('/staff/map?post=5&edit=1');
    expect(legacyTarget('/shifts', {}, '?tab=request')).toBe('/staff/shifts/requests');
    expect(legacyTarget('/shifts', {}, '')).toBe('/staff/shifts');
    expect(legacyTarget('/admin/users/:userId/availability', { userId: '3' }, '')).toBe(
      '/admin/people/3?tab=availability',
    );
    expect(legacyTarget('/admin/posts/:postId', { postId: 'new' }, '?dept=2')).toBe(
      '/admin/shifts/setup/posts/new?dept=2',
    );
  });

  it('消した Buddycom の利用者・利用枠・CSV 作成の画面は、利用者（ユーザー）かログイン情報へ転送する', () => {
    expect(legacyTarget('/admin/buddycom/members', {}, '?tab=all')).toBe('/admin/people?tab=all');
    expect(legacyTarget('/admin/license-groups', {}, '')).toBe('/admin/people');
    expect(legacyTarget('/admin/license-groups/grants', {}, '')).toBe('/admin/buddycom');
    expect(legacyTarget('/admin/buddycom/licenses', {}, '')).toBe('/admin/buddycom');
    expect(legacyTarget('/admin/buddycom/license-export', {}, '')).toBe('/admin/buddycom');
    expect(legacyTarget('/admin/buddycom/export', {}, '')).toBe('/admin/buddycom');
  });

  it('消した画面を開くと、転送先になる', async () => {
    const r = open('/admin/buddycom/export');
    await waitFor(() => expect(at(r)).toBe('/admin/buddycom'));
  });

  it('転送先は、転送の表の中にない（二重の転送・輪にならない）', () => {
    for (const to of Object.values(LEGACY_URLS))
      expect(LEGACY_URLS[to.split('?')[0]!]).toBeUndefined();
  });

  it('実際に開くと、新しい画面になる', async () => {
    const r = open('/shifts?tab=shifts');
    await screen.findByRole('heading', { level: 1, name: 'シフト' }, { timeout: 5000 });
    expect(at(r)).toBe('/staff/shifts/mine');
  });
});

describe('骨格', () => {
  it('一般の人には、切り替えと管理の画面を出さない', async () => {
    open('/');
    await screen.findByRole('heading', { level: 1, name: '山田さん' });
    expect(screen.queryByRole('button', { name: /ワークスペース/ })).toBeNull();
    expect(document.querySelector('a[href^="/admin"]')).toBeNull();
    expect(document.querySelector('a[href="/staff/shifts"]')).not.toBeNull();
  });

  it('管理者が切り替えると、ナビがそのワークスペースの画面だけになる', async () => {
    isAdmin = true;
    const r = open('/inbox');
    await screen.findByText('集合時刻の変更', undefined, { timeout: 5000 });
    expect(document.querySelector('a[href="/admin/votes"]')).toBeNull();
    // PC のサイドバーとスマホのヘッダーに1つずつある
    await userEvent.click(
      screen.getAllByRole('button', { name: TEXTS.shell.workspace('スタッフ') })[0]!,
    );
    const list = await screen.findByRole('navigation', { name: TEXTS.shell.workspaceSwitcher });
    await userEvent.click(within(list).getByRole('link', { name: '企画' }));
    // 旧の企画の URL は、管理の「当日」へ転送する
    await waitFor(() => expect(r.state.location.pathname).toBe('/admin/event-day'));
    await screen.findAllByRole('button', { name: TEXTS.shell.workspace('管理') });
    expect(document.querySelector('a[href="/staff/org"]')).toBeNull();
  });

  it('権限のない画面は、ナビを残して 403 を出し、覚えない', async () => {
    const r = open('/admin/votes');
    // 旧の URL は当日の画面へ転送され、そこで 403 を出す
    await screen.findByText(TEXTS.common.noPermission);
    await waitFor(() => expect(at(r)).toBe('/admin/event-day'));
    expect(document.querySelector('a[href="/staff/shifts"]')).not.toBeNull();
    expect(localStorage.getItem('hr:nav:last')).toBeNull();
  });

  it('AI アプリの許可の画面は、管理者だけ開ける（一般の人には 403 を出す）', async () => {
    const q =
      '/oauth/authorize?response_type=code&client_id=abc&redirect_uri=https%3A%2F%2Fclaude.ai%2Fcb&code_challenge=x&code_challenge_method=S256';
    open(q);
    await screen.findByText(TEXTS.common.noPermission);
    cleanup();
    forgetMe();
    isAdmin = true;
    open(q);
    await screen.findByRole(
      'heading',
      { level: 1, name: TEXTS.mcp.authorizeTitle },
      { timeout: 5000 },
    );
  });

  it('ない画面は、日本語で知らせる', async () => {
    open('/staff/nothing');
    await screen.findByText(TEXTS.routeError.notFound);
  });

  it('ログインしていなければ、戻り先を付けてログインへ送る', async () => {
    signedIn = false;
    const r = open('/staff/map?post=5');
    await waitFor(() => expect(r.state.location.pathname).toBe('/login'));
    expect(new URLSearchParams(r.state.location.search).get('next')).toBe('/staff/map?post=5');
    await screen.findByRole('link', { name: TEXTS.common.login });
  });
});

describe('ホームの読み込み', () => {
  // 審査の立場の応答が返らない間に、ホームのデータを取りに行くか
  const openWhileReviewPending = async () => {
    const normal = globalThis.fetch;
    const calls: string[] = [];
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
      const path = String(input).split('?')[0]!;
      calls.push(path);
      if (path === '/api/v1/me/review-summary') return new Promise<Response>(() => {});
      return normal(input, init);
    });
    open('/');
    await waitFor(() => expect(calls).toContain('/api/v1/me/review-summary'));
    await new Promise((r) => setTimeout(r, 50));
    return calls;
  };

  it('管理者は、立場の確認を待たずにデータを取りに行く', async () => {
    isAdmin = true;
    expect(await openWhileReviewPending()).toContain('/api/app/shifts');
  });

  it('一般の人は、立場が分かってからデータを取りに行く', async () => {
    expect(await openWhileReviewPending()).not.toContain('/api/app/shifts');
  });
});

describe('審査待ち', () => {
  const staffOnly = { reviewer: false, staff: true, pending: 0 };
  beforeEach(() => {
    api['/api/v1/me/review-summary'] = () => ({ body: staffOnly });
    api['/api/v1/me/reviews'] = () => ({ body: [] });
  });
  afterEach(() => {
    delete api['/api/v1/me/review-summary'];
    delete api['/api/v1/me/reviews'];
  });

  it('管理者は、審査の担当でなくても開ける', async () => {
    isAdmin = true;
    open('/review');
    await screen.findByRole('heading', { level: 1, name: TEXTS.review.queue }, { timeout: 5000 });
  });

  it('担当でないスタッフは開けず、メニューにも出さない', async () => {
    open('/review');
    await screen.findByText(TEXTS.common.noPermission);
    expect(document.querySelector('a[href="/review"]')).toBeNull();
  });
});

describe('平の実行委員', () => {
  // 部門に所属しているだけで、審査の担当ではない人
  beforeEach(() => {
    api['/api/v1/me/review-summary'] = () => ({
      body: { reviewer: false, staff: false, pending: 0 },
    });
  });
  afterEach(() => {
    delete api['/api/v1/me/review-summary'];
  });

  // 転送だけの経路を除いた、審査・管理・ステージの本番の画面のすべて
  const paths = (list: typeof routes): string[] =>
    list.flatMap((r) => [...(r.path && r.lazy ? [r.path] : []), ...paths(r.children ?? [])]);
  const closed = paths(routes).filter((p) => /^\/(review|admin|stage)(\/|$)/.test(p));

  it('調べる画面に、審査と管理の画面が入っている', () => {
    expect(closed).toEqual(
      expect.arrayContaining(['/review', '/review/status', '/review/exports', '/admin']),
    );
    expect(closed.length).toBeGreaterThan(25);
  });

  it('お知らせと資料の管理は、メニューに出さない', async () => {
    open('/staff/buddycom');
    await waitFor(() => expect(document.querySelector('a[href="/staff/buddycom"]')).not.toBeNull());
    expect(
      document.querySelector('a[href="/staff/announcements"], a[href="/staff/materials"]'),
    ).toBeNull();
  });

  it.each(closed)('%s は開けず、メニューにも出さない', async (path) => {
    open(path.replace(/:\w+\??/g, '1'));
    await screen.findByText(TEXTS.common.noPermission);
    expect(document.querySelector('a[href^="/review"], a[href^="/admin"]')).toBeNull();
  });
});

describe('受信箱', () => {
  it('行き先のないお知らせは、その場で既読にできる', async () => {
    open('/inbox?kind=notice');
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.inbox.markRead }, { timeout: 5000 }),
    );
    expect(reads).toEqual(['/api/v1/inbox/n1/read']);
    expect(screen.queryByRole('button', { name: TEXTS.inbox.markRead })).toBeNull();
  });
});

describe('旧 users の行がない管理者', () => {
  it('/api/v1 だけを使う管理の画面は開ける（旧い API の画面は開けない）', async () => {
    legacyGone = true;
    isAdmin = true;
    open('/admin/settings');
    await screen.findByRole('heading', { level: 1, name: TEXTS.systemSettings.title });
    open('/admin/people');
    await screen.findByText(TEXTS.common.noPermission);
  });

  it('お知らせと資料は、旧 users の行がなくても開ける（スタッフの画面）', async () => {
    legacyGone = true;
    isAdmin = true;
    const r = open('/staff/announcements');
    // 画面の中身は、ここでは見ない（API の応答を用意していない）。権限で止められないことだけを確かめる
    await new Promise((res) => setTimeout(res, 200));
    expect(r.state.location.pathname).toBe('/staff/announcements');
    expect(screen.queryByText(TEXTS.common.noPermission)).toBeNull();
  });
});

describe('団体', () => {
  it('旧 users の行がない人は、スタッフの画面を開けず、ホームに団体の一覧を出す', async () => {
    legacyGone = true;
    participations = [mine];
    const r = open('/staff/map');
    await screen.findByText(TEXTS.common.noPermission);
    expect(r.state.location.pathname).toBe('/staff/map');
    open('/');
    await screen.findByRole('heading', { level: 1, name: '山田さん' });
    expect(document.querySelector('a[href="/staff/shifts"]')).toBeNull();
    expect(document.querySelector('a[href="/orgs/p1"]')).not.toBeNull();
  });

  it('自分の参加でない団体は、一般の人には開けない', async () => {
    participations = [mine];
    open('/orgs/zz');
    await screen.findByText(TEXTS.common.noPermission);
  });

  it('自分の参加が1つだけなら、一覧を出さずに概要へ移る', async () => {
    participations = [mine];
    const r = open('/orgs');
    await waitFor(() => expect(r.state.location.pathname).toBe('/orgs/p1'));
    await screen.findByRole('heading', { level: 1, name: '模擬店A' });
    expect(document.querySelector('a[href="/orgs/p1/submissions"]')).not.toBeNull();
  });
});
