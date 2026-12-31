// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '../../test/renderRoute';
import { at, scopes, setupData } from './fixtures';
import { scopeDifference } from './scope';
import { ShiftSetup } from './ShiftSetup';

vi.mock('../../api', async (orig) => ({
  ...(await orig<typeof import('../../api')>()),
  slotApi: { generate: vi.fn(), removeAll: vi.fn() },
  scopeApi: { set: vi.fn(), setEventDays: vi.fn() },
  periodApi: { put: vi.fn() },
}));
import { periodApi, scopeApi, slotApi } from '../../api';
import { TEXTS } from '@/lib/texts';

const open = (data: unknown = setupData, path = '/admin/shifts/setup') =>
  renderRoute(path, { path: '/admin/shifts/setup', element: <ShiftSetup />, loaderData: data }, [
    { path: '/admin/shifts/setup/posts/:postId', element: <p>持ち場を開いた画面</p> },
  ]);

beforeEach(() => {
  localStorage.clear();
  for (const f of [slotApi.generate, slotApi.removeAll, scopeApi.set, scopeApi.setEventDays])
    vi.mocked(f)
      .mockReset()
      .mockResolvedValue({ deleted: 3 } as never);
  vi.mocked(periodApi.put)
    .mockReset()
    .mockResolvedValue({} as never);
});

describe('準備', () => {
  it('自分の部門の持ち場を、入れる人・枠・必要な人数・受付とともに出す', async () => {
    open();
    const row = (await screen.findByRole('link', { name: '受付' })).closest('tr')!;
    expect(row).toHaveTextContent(TEXTS.shiftSetup.anyone);
    expect(row).toHaveTextContent('11/7(土) 09:00–13:00・2枠');
    expect(row).toHaveTextContent('1〜3人');
    expect(row).toHaveTextContent(TEXTS.shiftSetup.sameAsAll);
    expect(row).toHaveTextContent(TEXTS.shiftSetup.offDaySlots(1));
    const other = screen.getByRole('link', { name: '本部' }).closest('tr')!;
    expect(other).toHaveTextContent(TEXTS.shiftSetup.limitedTo(1));
    expect(other).toHaveTextContent(TEXTS.common.none);
    expect(screen.queryByRole('link', { name: '調理' })).not.toBeInTheDocument();
  });

  it('枠をまとめて作る日は、日程から選ぶ（固定の日付を使わない）', async () => {
    open();
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.shiftSetup.createSlotsTogether }),
    );
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByRole('checkbox', { name: '11/7(土)' })).toBeChecked();
    expect(within(dialog).getByRole('checkbox', { name: '11/8(日)' })).toBeChecked();
    await userEvent.click(within(dialog).getByRole('checkbox', { name: '11/7(土)' }));
    await userEvent.click(within(dialog).getByRole('checkbox', { name: '本部' }));
    await userEvent.click(
      within(dialog).getByRole('button', { name: TEXTS.shiftSetup.createSlots(9) }),
    );
    await waitFor(() =>
      expect(slotApi.generate).toHaveBeenCalledWith({
        postIds: [10],
        windows: [{ startsAt: at('2026-11-08', '09:00'), endsAt: at('2026-11-08', '18:30') }],
        slotMinutes: 60,
        minPeople: 1,
        maxPeople: 1,
      }),
    );
  });

  it('日程の日を足して保存する', async () => {
    open();
    await userEvent.click(
      await screen.findByRole('button', {
        name: TEXTS.shiftSetup.changeFor(TEXTS.shiftSetup.days),
      }),
    );
    await userEvent.type(await screen.findByLabelText(TEXTS.shiftSetup.addDays), '2026-11-06');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.add }));
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(scopeApi.setEventDays).toHaveBeenCalledWith([
        '2026-11-06',
        '2026-11-07',
        '2026-11-08',
      ]),
    );
  });

  it('部門の対象日だけを個別にできる', async () => {
    open();
    await userEvent.click(
      await screen.findByRole('button', {
        name: TEXTS.shiftSetup.changeFor(TEXTS.shiftSetup.receptionOf('総務部')),
      }),
    );
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.shiftSetup.chooseDay }));
    await userEvent.click(screen.getByRole('checkbox', { name: '11/8(日)' }));
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(scopeApi.set).toHaveBeenCalledWith('department', 1, {
        opensAt: null,
        closesAt: null,
        days: ['2026-11-07'],
      }),
    );
  });

  it('枠の削除は、確認してから部門の分だけ行う', async () => {
    open();
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.shiftSetup.deleteAllSlots }),
    );
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent('3枠');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.shiftSetup.deleteAll }));
    await waitFor(() => expect(slotApi.removeAll).toHaveBeenCalledWith(1));
  });
});

describe('scopeDifference', () => {
  it('上の設定と違うものだけを文字にする', () => {
    expect(scopeDifference(scopes, 'department', 1)).toBeNull();
    const dept = { ...scopes.departments[0]!, days: ['2026-11-08'] };
    const data = { ...scopes, departments: [dept, scopes.departments[1]!] };
    expect(scopeDifference(data, 'department', 1)).toBe('対象日 11/8(日)');
    // 部門の設定をそのまま使う持ち場には、違いがない
    const posts = scopes.posts.map((p) => (p.id === 10 ? { ...p, days: ['2026-11-08'] } : p));
    expect(scopeDifference({ ...data, posts }, 'post', 10)).toBeNull();
    expect(scopeDifference({ ...data, posts }, 'post', 12)).toBe('対象日 全日');
  });
});
