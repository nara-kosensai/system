// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MyBuddycom } from '../api';
import { BuddycomCard } from './BuddycomCard';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  markBuddycomViewed: vi.fn(() => Promise.resolve()),
}));
import { markBuddycomViewed } from '../api';

const data: MyBuddycom = {
  loginId: '10001@nara-k.ac.jp',
  password: 'secret-pass',
  closesAt: new Date(2026, 10, 9, 23, 59).toISOString(),
  viewedAt: null,
};

describe('BuddycomCard', () => {
  beforeEach(() => vi.mocked(markBuddycomViewed).mockClear());

  it('ログインIDは見え、パスワードは伏せ字。終了日時を出す', () => {
    render(<BuddycomCard data={data} />);
    expect(screen.getByText('10001@nara-k.ac.jp')).toBeTruthy();
    expect(screen.queryByText('secret-pass')).toBeNull();
    expect(screen.getByText(/11\/9.*23:59 まで/)).toBeTruthy();
    expect(markBuddycomViewed).not.toHaveBeenCalled();
  });

  it('タップで表示し、初めてのときだけ受け取りを記録する', () => {
    render(<BuddycomCard data={data} />);
    fireEvent.click(
      screen.getByRole('button', {
        name: TEXTS.buddycomCard.showValue(TEXTS.buddycomCard.initialPassword),
      }),
    );
    expect(screen.getByText('secret-pass')).toBeTruthy();
    fireEvent.click(
      screen.getByRole('button', {
        name: TEXTS.buddycomCard.hideValue(TEXTS.buddycomCard.initialPassword),
      }),
    );
    fireEvent.click(
      screen.getByRole('button', {
        name: TEXTS.buddycomCard.showValue(TEXTS.buddycomCard.initialPassword),
      }),
    );
    expect(markBuddycomViewed).toHaveBeenCalledTimes(1);
  });

  it('表示済みの人は記録を送らない', () => {
    render(<BuddycomCard data={{ ...data, viewedAt: new Date().toISOString() }} />);
    fireEvent.click(
      screen.getByRole('button', {
        name: TEXTS.buddycomCard.showValue(TEXTS.buddycomCard.initialPassword),
      }),
    );
    expect(markBuddycomViewed).not.toHaveBeenCalled();
  });
});
