// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  DevUserSwitcher,
  pushRecent,
  readRecent,
  visibleUsers,
  type DevUserRow,
} from './DevUserSwitcher';

const features = { devLogin: true };
vi.mock('@/lib/auth', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/auth')>()),
  useAuthFeatures: () => mockFeatures.value,
}));
const mockFeatures = vi.hoisted(() => ({
  value: null as null | { devLogin: boolean },
}));

const users: DevUserRow[] = [
  { email: 'admin@example.test', name: '管理 太郎', isAdmin: true, labels: [] },
  {
    email: 'rep@example.test',
    name: '開発 代表者',
    isAdmin: false,
    labels: ['開発用たこ焼き 代表者'],
  },
  {
    email: 'teacher@example.test',
    name: '開発 担当教員',
    isAdmin: false,
    labels: ['開発用たこ焼き 担当教員'],
  },
];

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  });
}

let calls: { url: string; method: string; body?: string }[];
let loginStatus: number;

beforeEach(() => {
  mockFeatures.value = features;
  localStorage.clear();
  calls = [];
  loginStatus = 200;
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET';
      calls.push({ url, method, body: typeof init?.body === 'string' ? init.body : undefined });
      if (url === '/api/v1/me') return json({ name: '開発 代表者', email: 'rep@example.test' });
      if (url === '/api/v1/auth/dev-users') return json(users);
      if (url === '/api/v1/auth/dev-login') {
        return loginStatus === 200
          ? json({ id: 'x', email: 'x', name: 'x', isAdmin: false })
          : json({ title: 'ログインできません' }, loginStatus);
      }
      return json({}, 404);
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('出る条件', () => {
  it('開発用ログインが無効なら何も出さない（API も呼ばない）', () => {
    mockFeatures.value = { devLogin: false };
    const { container } = render(<DevUserSwitcher />);
    expect(container).toBeEmptyDOMElement();
    expect(calls).toHaveLength(0);
  });

  it('features がまだ取れていないあいだは出さない', () => {
    mockFeatures.value = null;
    const { container } = render(<DevUserSwitcher />);
    expect(container).toBeEmptyDOMElement();
  });

  it('有効なら今の人の名前を出す', async () => {
    render(<DevUserSwitcher />);
    expect(
      await screen.findByRole('button', { name: `${TEXTS.devUser.prefix} 開発 代表者` }),
    ).toBeInTheDocument();
  });

  it('未ログインなら「未ログイン」', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({}, 401))),
    );
    render(<DevUserSwitcher />);
    expect(
      await screen.findByRole('button', {
        name: `${TEXTS.devUser.prefix} ${TEXTS.devUser.signedOut}`,
      }),
    ).toBeInTheDocument();
  });
});

describe('一覧と絞り込み', () => {
  it('開くと一覧を出し、管理者には印を付け、役職を出す', async () => {
    const user = userEvent.setup();
    render(<DevUserSwitcher />);
    await user.click(
      await screen.findByRole('button', { name: (name) => name.startsWith(TEXTS.devUser.prefix) }),
    );
    const list = await screen.findByRole('list');
    expect(within(list).getByText('管理者')).toBeInTheDocument();
    expect(within(list).getByText('管理 太郎')).toBeInTheDocument();
    expect(within(list).getByText('開発用たこ焼き 代表者')).toBeInTheDocument();
    expect(calls.map((c) => c.url)).toContain('/api/v1/auth/dev-users');
  });

  it('名前・役職・メールで絞り込める', async () => {
    const user = userEvent.setup();
    render(<DevUserSwitcher />);
    await user.click(
      await screen.findByRole('button', { name: (name) => name.startsWith(TEXTS.devUser.prefix) }),
    );
    const input = await screen.findByRole('textbox', { name: TEXTS.devUser.filter });
    await user.type(input, '担当教員');
    const list = screen.getByRole('list');
    expect(within(list).getAllByRole('button')).toHaveLength(1);
    expect(within(list).getByText('開発 担当教員')).toBeInTheDocument();
    await user.clear(input);
    await user.type(input, 'nobody');
    expect(screen.getByText(TEXTS.devUser.noMatch)).toBeInTheDocument();
  });

  it('一覧が読めないときは短く伝える', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(url === '/api/v1/me' ? json({ name: 'a' }) : json({}, 500)),
      ),
    );
    const user = userEvent.setup();
    render(<DevUserSwitcher />);
    await user.click(
      await screen.findByRole('button', { name: (name) => name.startsWith(TEXTS.devUser.prefix) }),
    );
    expect(await screen.findByText(TEXTS.devUser.loadFailed)).toBeInTheDocument();
  });
});

describe('切り替え', () => {
  it('選ぶと dev-login を呼び、成功したら再読み込みする', async () => {
    const user = userEvent.setup();
    const onSwitched = vi.fn();
    render(<DevUserSwitcher onSwitched={onSwitched} />);
    await user.click(
      await screen.findByRole('button', { name: (name) => name.startsWith(TEXTS.devUser.prefix) }),
    );
    await user.click(await screen.findByRole('button', { name: /^開発 担当教員/ }));
    await waitFor(() => expect(onSwitched).toHaveBeenCalledTimes(1));
    const login = calls.find((c) => c.url === '/api/v1/auth/dev-login');
    expect(login?.method).toBe('POST');
    expect(JSON.parse(login?.body ?? '{}')).toEqual({ email: 'teacher@example.test' });
    expect(readRecent()[0]).toBe('teacher@example.test');
  });

  it('失敗したら短い文を出し、再読み込みはしない', async () => {
    loginStatus = 401;
    const user = userEvent.setup();
    const onSwitched = vi.fn();
    render(<DevUserSwitcher onSwitched={onSwitched} />);
    await user.click(
      await screen.findByRole('button', { name: (name) => name.startsWith(TEXTS.devUser.prefix) }),
    );
    await user.click(await screen.findByRole('button', { name: /^開発 代表者/ }));
    expect(await screen.findByRole('alert')).toHaveTextContent(TEXTS.devUser.switchFailed);
    expect(onSwitched).not.toHaveBeenCalled();
    expect(readRecent()).toEqual([]);
  });

  it('Alt+U で開く', async () => {
    render(<DevUserSwitcher />);
    await screen.findByRole('button', { name: (name) => name.startsWith(TEXTS.devUser.prefix) });
    window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyU', altKey: true }));
    expect(await screen.findByRole('textbox', { name: TEXTS.devUser.filter })).toBeInTheDocument();
  });
});

describe('直近の人', () => {
  it('直近に使った人を上に並べ、最大3人まで覚える', () => {
    let r: string[] = [];
    for (const e of ['a@x', 'b@x', 'c@x', 'd@x', 'b@x']) r = pushRecent(e, r);
    expect(r).toEqual(['b@x', 'd@x', 'c@x']);
    expect(readRecent()).toEqual(['b@x', 'd@x', 'c@x']);
  });

  it('並べ替えは直近の人が先で、ほかは一覧の順のまま', () => {
    const got = visibleUsers(users, ['teacher@example.test'], '').map((u) => u.email);
    expect(got).toEqual(['teacher@example.test', 'admin@example.test', 'rep@example.test']);
  });

  it('壊れた保存値は無いものとして扱う', () => {
    localStorage.setItem('dev-user-switcher:recent', '{not json');
    expect(readRecent()).toEqual([]);
  });
});
