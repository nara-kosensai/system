// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ConfirmProvider } from '@/components/ConfirmDialog';
import { UserActivation } from './UserActivation';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  activationApi: { set: vi.fn(() => Promise.resolve({ updated: 1 })) },
}));
import { activationApi } from '../api';
import { TEXTS } from '@/lib/texts';

const show = (state: Parameters<typeof UserActivation>[0]['state'], onChanged = vi.fn()) => {
  render(
    <ConfirmProvider>
      <UserActivation userId={7} name="山田" state={state} onChanged={onChanged} />
    </ConfirmProvider>,
  );
  return onChanged;
};

describe('ユーザーのアクティベート', () => {
  beforeEach(() => vi.clearAllMocks());

  it('今すぐ有効にする', async () => {
    const changed = show({ userId: 7, activatedAt: null, status: 'inactive', via: null, at: null });
    expect(screen.getByText(TEXTS.common.disabled)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.activation.now }));
    await waitFor(() =>
      expect(activationApi.set).toHaveBeenCalledWith('users', [7], { mode: 'now' }),
    );
    await waitFor(() => expect(changed).toHaveBeenCalled());
  });

  it('日時を予約する', async () => {
    show({ userId: 7, activatedAt: null, status: 'inactive', via: null, at: null });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.activation.scheduleAt }));
    fireEvent.change(await screen.findByLabelText(TEXTS.activation.activeAt), {
      target: { value: '2026-11-07T09:00' },
    });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.activation.schedule }));
    await waitFor(() =>
      expect(activationApi.set).toHaveBeenCalledWith('users', [7], {
        mode: 'at',
        at: new Date('2026-11-07T09:00').toISOString(),
      }),
    );
  });

  it('個人の設定がないときは、解除を押せない（部門の設定で有効な場合も）', () => {
    show({
      userId: 7,
      activatedAt: null,
      status: 'active',
      via: 'department',
      at: '2026-10-01T00:00:00Z',
    });
    expect(screen.getByText('部門')).toBeTruthy();
    expect(
      screen.getByRole('button', { name: TEXTS.common.release }).hasAttribute('disabled'),
    ).toBe(true);
  });

  it('管理者は常に有効で、操作はない', () => {
    show({ userId: 7, activatedAt: null, status: 'active', via: 'admin', at: null });
    expect(screen.getByText('管理者')).toBeTruthy();
    expect(screen.queryByRole('button', { name: TEXTS.activation.now })).toBeNull();
  });
});
