// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { cleanup, fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { renderRoute } from '../test/renderRoute';
import { Home, type HomeData } from './Home';
import type { Me, MyBuddycom } from '../api';
import { vi } from 'vitest';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  markBuddycomViewed: vi.fn(() => Promise.resolve()),
}));

afterEach(() => cleanup());

const me = {
  id: 'p1',
  email: 'r@example.test',
  name: '放送 太郎',
  isAdmin: false,
  confirmed: true,
  legacy: false,
} as Me;

const rosterData = (buddycom: MyBuddycom | null): HomeData => ({
  me,
  rosterOnly: true,
  availability: null,
  shifts: [],
  buddycom,
  profile: null,
  markedPosts: [],
  inbox: [],
  participations: [],
});

const card: MyBuddycom = {
  loginId: '11401@nara-k.ac.jp',
  password: 'init-pass',
  closesAt: null,
  viewedAt: null,
};

describe('利用者の登録だけの人のホーム（10-FR-58）', () => {
  it('ホームは受信箱と Buddycom のカードだけ。ログインIDは見え、パスワードは伏せ字でタップで表示する', async () => {
    renderRoute('/', {
      path: '/',
      element: <Home />,
      loaderData: rosterData(card),
    });
    expect(await screen.findByRole('heading', { name: 'Buddycom' })).toBeTruthy();
    expect(screen.getByText('11401@nara-k.ac.jp')).toBeTruthy();
    expect(screen.queryByText('init-pass')).toBeNull();
    fireEvent.click(
      screen.getByRole('button', {
        name: TEXTS.buddycomCard.showValue(TEXTS.buddycomCard.initialPassword),
      }),
    );
    expect(screen.getByText('init-pass')).toBeTruthy();
    // 高実・ほかの所属の画面（シフト・団体）は出さない
    expect(screen.queryByRole('heading', { name: TEXTS.home.upcomingShift })).toBeNull();
    expect(screen.queryByText(/次のシフト|いまのシフト/)).toBeNull();
  });

  it('Buddycom のログイン情報がなければ、そう書く', async () => {
    renderRoute('/', {
      path: '/',
      element: <Home />,
      loaderData: rosterData(null),
    });
    expect(await screen.findByText(TEXTS.buddycomCard.none)).toBeTruthy();
    expect(screen.queryByText('init-pass')).toBeNull();
  });
});
