// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ConfirmProvider } from './ConfirmDialog';
import { PersonAccount } from './PersonAccount';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { ProblemError, v1 } from '@/lib/auth';
import { fetchMe, type Me } from '@/api';
import { TEXTS } from '@/lib/texts';

vi.mock('@/api', async (orig) => ({
  ...(await orig<typeof import('@/api')>()),
  fetchMe: vi.fn(),
}));

const people = [
  { id: 'p1', displayName: '山田 太郎', email: 'yamada1@example.com' },
  { id: 'p2', displayName: '山田 太郎', email: 'yamada2@example.com' },
];
let mergeResult: () => Promise<unknown>;

const I = TEXTS.impersonation;
/** 今の操作者（既定は、画面の人（yamada1）とは別の管理者） */
const me = (over: Partial<Me> = {}): Me => ({
  id: 1,
  email: 'admin@example.com',
  name: '管理者',
  isAdmin: true,
  confirmed: true,
  ...over,
});

beforeEach(() => {
  vi.mocked(fetchMe).mockResolvedValue(me());
  mergeResult = () => Promise.resolve({});
  vi.mocked(v1).mockImplementation((path: string) =>
    path === '/admin/people:merge' ? mergeResult() : Promise.resolve(people),
  );
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

/** 統合のダイアログで相手を選び、確認のダイアログまで進む */
async function toConfirm() {
  const onChanged = vi.fn();
  render(
    <ConfirmProvider>
      <PersonAccount email="yamada1@example.com" name="山田 太郎" onChanged={onChanged} />
    </ConfirmProvider>,
  );
  await userEvent.click(await screen.findByRole('button', { name: '別の人と統合' }));
  await userEvent.type(screen.getByLabelText('名前・メールで探す'), '山田');
  await userEvent.click(screen.getByRole('button', { name: '探す' }));
  await userEvent.click(await screen.findByRole('button', { name: /yamada2@example.com/ }));
  await userEvent.click(screen.getByRole('button', { name: '統合する' }));
  return { confirm: await screen.findByRole('alertdialog'), onChanged };
}

it('確認のあと、一人で統合できる。確認にはメールを出す', async () => {
  const { confirm, onChanged } = await toConfirm();
  expect(confirm).toHaveTextContent('yamada2@example.com');
  expect(v1).not.toHaveBeenCalledWith('/admin/people:merge', 'POST', expect.anything());
  await userEvent.click(within(confirm).getByRole('button', { name: '統合' }));
  await waitFor(() =>
    expect(v1).toHaveBeenCalledWith('/admin/people:merge', 'POST', { keep: 'p1', drop: 'p2' }),
  );
  await waitFor(() => expect(onChanged).toHaveBeenCalled());
});

it('統合できない理由を日本語で表示する', async () => {
  mergeResult = () => Promise.reject(new ProblemError('conflict', 409, 'merge-conflict'));
  const { confirm } = await toConfirm();
  await userEvent.click(within(confirm).getByRole('button', { name: '統合' }));
  expect(await screen.findByText(/両方の人に同じ種類の記録がある/)).toBeInTheDocument();
});

describe('代理操作（この人として操作する）', () => {
  let assign: ReturnType<typeof vi.fn>;
  beforeEach(() => {
    assign = vi.fn();
    vi.stubGlobal('BroadcastChannel', undefined);
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...window.location, assign },
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  /** 画面の人が見つかるまで待つ（統合のボタンが出る） */
  const renderAccount = async () => {
    render(
      <ConfirmProvider>
        <PersonAccount email="yamada1@example.com" name="山田 太郎" onChanged={vi.fn()} />
      </ConfirmProvider>,
    );
    await screen.findByRole('button', { name: '別の人と統合' });
  };
  const startBtn = () => screen.queryByRole('button', { name: I.startButton });

  it('確認のあと、この人として操作を始め、ホームへ読み込み直す', async () => {
    await renderAccount();
    await userEvent.click(await screen.findByRole('button', { name: I.startButton }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(I.confirmTitle('山田 太郎'));
    expect(dialog).toHaveTextContent(I.confirmBody('山田 太郎'));
    await userEvent.click(within(dialog).getByRole('button', { name: I.confirmLabel }));
    await waitFor(() => expect(v1).toHaveBeenCalledWith('/admin/people/p1/impersonate', 'POST'));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'));
  });

  it('キャンセルなら始めない', async () => {
    await renderAccount();
    await userEvent.click(await screen.findByRole('button', { name: I.startButton }));
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.confirmDialog.cancel }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    expect(v1).not.toHaveBeenCalledWith('/admin/people/p1/impersonate', 'POST');
    expect(assign).not.toHaveBeenCalled();
  });

  it('始められなかったら、理由を出す', async () => {
    vi.mocked(v1).mockImplementation((path: string) =>
      path.endsWith('/impersonate')
        ? Promise.reject(new ProblemError('代理操作できません', 403, 'forbidden'))
        : Promise.resolve(people),
    );
    await renderAccount();
    await userEvent.click(await screen.findByRole('button', { name: I.startButton }));
    await userEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: I.confirmLabel,
      }),
    );
    expect(await screen.findByText('代理操作できません')).toBeInTheDocument();
    expect(assign).not.toHaveBeenCalled();
  });

  it('自分自身には出さない', async () => {
    vi.mocked(fetchMe).mockResolvedValue(me({ email: 'YAMADA1@example.com' }));
    await renderAccount();
    expect(startBtn()).toBeNull();
  });

  it('代理操作の間（操作者が別の人）には出さない', async () => {
    vi.mocked(fetchMe).mockResolvedValue(
      me({ name: '山田 太郎', impersonator: { id: 'u9', name: '管理者' } }),
    );
    await renderAccount();
    expect(startBtn()).toBeNull();
  });
});
