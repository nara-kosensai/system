// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '../../test/renderRoute';
import { ShiftBoard, type ShiftBoardData } from './ShiftBoard';

vi.mock('../../api', async (orig) => {
  const api = await orig<typeof import('../../api')>();
  return {
    ...api,
    assignApi: {
      ...api.assignApi,
      board: vi.fn(),
      add: vi.fn(),
      remove: vi.fn(),
      latestRun: vi.fn(),
      run: vi.fn(),
      applyRun: vi.fn(),
    },
    slotApi: { ...api.slotApi, list: vi.fn(), update: vi.fn() },
    confirmApi: { confirm: vi.fn(), unconfirm: vi.fn() },
  };
});
import { assignApi, confirmApi, slotApi } from '../../api';
import { TEXTS } from '@/lib/texts';

const at = (h: number) => new Date(2026, 10, 7, h).toISOString();
const role = {
  departmentId: 1,
  requiresAvailability: true,
  kind: 'general',
  position: null,
  unitId: null,
} as const;
const person = (id: number, name: string) => ({
  id,
  email: `u${id}@example.test`,
  name,
  isAdmin: false,
  targetMinutes: null,
  maxMinutes: null,
  groups: [],
  roles: [role],
});
const slot = (id: number, from: number, to: number) => ({
  id,
  departmentId: 1,
  postId: 1,
  startsAt: at(from),
  endsAt: at(to),
  minPeople: 1,
  maxPeople: 2,
});
const pub = {
  userId: 2,
  slotId: 1,
  departmentId: 1,
  postId: 1,
  post: '受付',
  startsAt: at(9),
  endsAt: at(10),
};
const data = (): ShiftBoardData => ({
  departments: [
    { id: 1, name: '総務部' },
    { id: 2, name: '会計部' },
  ],
  posts: [
    {
      id: 1,
      departmentId: 1,
      name: '受付',
      restricted: false,
      memberIds: [],
      sharedDepartmentIds: [],
    },
  ],
  slots: [slot(1, 9, 10), slot(2, 10, 11), slot(3, 11, 12)],
  users: [person(2, '山田'), person(3, '佐藤')],
  board: {
    assignments: [{ userId: 2, slotId: 1, source: 'manual', locked: true, status: 'confirmed' }],
    published: [pub],
    excludedSlotIds: [],
    availabilities: [],
    unconfirmed: [{ userId: 3, departmentId: 1 }],
    versions: { 1: 'v1', 2: 'w1' },
  },
});
const show = (search = '', desktop = true) => {
  vi.stubGlobal('matchMedia', () => ({
    matches: desktop,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  renderRoute(`/admin/shifts${search}`, {
    path: '/admin/shifts',
    element: <ShiftBoard />,
    shouldRevalidate: () => false, // 本体と同じく、検索部分の変化では取り直さない
    loaderData: data(),
  });
};
/** 追加・取消の1行（日付などの間の文字は見ない） */
const isLine = (line: (shift: string) => string, end: string) => {
  const [head = '', tail = ''] = line('\0').split('\0');
  return (t: string) => t.startsWith(head) && t.endsWith(end + tail);
};
const button = (name: string) => screen.findByRole('button', { name });

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  Element.prototype.scrollIntoView = vi.fn();
  vi.mocked(assignApi.add).mockResolvedValue({ version: 'v2' });
  vi.mocked(assignApi.remove).mockResolvedValue({ version: 'v3' });
  vi.mocked(assignApi.latestRun).mockResolvedValue(null);
  vi.mocked(assignApi.board).mockResolvedValue(data().board);
  vi.mocked(slotApi.list).mockResolvedValue(data().slots);
});

describe('シフト表', () => {
  it('候補を追加でき、版をつないで元に戻せる', async () => {
    show('?slot=2');
    fireEvent.click(await button(TEXTS.shiftBoard.addPerson('佐藤')));
    expect(await button(TEXTS.shiftBoard.removePerson('佐藤'))).toBeTruthy();
    fireEvent.click(await button(TEXTS.shiftBoard.undo));
    await waitFor(() => expect(assignApi.remove).toHaveBeenCalledWith(3, 2, 'v2'));
    expect(assignApi.add).toHaveBeenCalledWith({ userId: 3, slotId: 2 }, 'v1');
    expect(await button(TEXTS.shiftBoard.addPerson('佐藤'))).toBeTruthy();
  });

  it('表の人を選ぶと、移せる枠を押して移動できる', async () => {
    show();
    fireEvent.click(await button('山田'));
    fireEvent.click(await button('受付 10:00–11:00 へ移動'));
    await waitFor(() =>
      expect(assignApi.add).toHaveBeenCalledWith({ userId: 2, slotId: 2, fromSlotId: 1 }, 'v1'),
    );
  });

  it('ほかの人が先に変えていたら、残りの操作をやめて最新の内容に戻す', async () => {
    vi.mocked(assignApi.add).mockRejectedValueOnce(new Error('ほかの人が変更しました'));
    show('?slot=2');
    const [sato, yamada] = [
      await button(TEXTS.shiftBoard.addPerson('佐藤')),
      await button(TEXTS.shiftBoard.addPerson('山田')),
    ];
    fireEvent.click(sato);
    fireEvent.click(yamada);
    await waitFor(() => expect(assignApi.board).toHaveBeenCalled());
    expect(await button(TEXTS.shiftBoard.addPerson('佐藤'))).toBeTruthy();
    expect(assignApi.add).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: TEXTS.shiftBoard.undo })).toHaveProperty(
      'disabled',
      true,
    );
  });

  it('公開済みの人を外すと、公開で変わる人として出し、見ている版で公開する', async () => {
    vi.mocked(confirmApi.confirm).mockResolvedValue({ changed: 1 });
    show('?slot=1');
    expect(await button(TEXTS.adminForm.published)).toBeTruthy();
    fireEvent.click(await button(TEXTS.shiftBoard.removePerson('山田')));
    fireEvent.click(await button('公開（1人）'));
    const panel = within(await screen.findByRole('complementary', { name: TEXTS.common.publish }));
    expect(panel.getByText(isLine(TEXTS.shiftBoard.cancelledLine, '受付'))).toBeTruthy();
    expect(panel.getByRole('region', { name: TEXTS.shiftBoard.unconfirmedCount(1) })).toBeTruthy();
    fireEvent.click(panel.getByRole('button', { name: TEXTS.shiftBoard.publishTo(1) }));
    await waitFor(() => expect(confirmApi.confirm).toHaveBeenCalledWith(1, 'v3'));
  });

  it('自動割り当ては案を出し、適用してから表を変える', async () => {
    const done = {
      id: 5,
      status: 'done',
      phase: 'done',
      startedAt: at(8),
      finishedAt: at(8),
      departmentId: 1,
      result: null,
      error: null,
      proposal: { add: [{ userId: 3, slotId: 2 }], remove: [{ userId: 2, slotId: 1 }] },
    } as const;
    vi.mocked(assignApi.run).mockResolvedValue(structuredClone(done) as never);
    vi.mocked(assignApi.applyRun).mockResolvedValue({ ok: true });
    show('?panel=auto');
    fireEvent.click(await screen.findByRole('radio', { name: TEXTS.shiftBoard.recreateAll }));
    fireEvent.click(await button(TEXTS.shiftBoard.createDraft));
    await waitFor(() =>
      expect(assignApi.run).toHaveBeenCalledWith(
        expect.objectContaining({ departmentId: 1, mode: 'rebuild', balanceHours: false }),
      ),
    );
    expect(
      await screen.findByText(isLine(TEXTS.shiftBoard.addedLine, '10:00–11:00 受付')),
    ).toBeTruthy();
    expect(
      screen.getByRole('button', { name: `山田（${TEXTS.shiftBoard.cancelInDraft}）` }),
    ).toBeTruthy();
    expect(assignApi.board).not.toHaveBeenCalled();
    fireEvent.click(await button(TEXTS.shiftBoard.apply));
    await waitFor(() => expect(assignApi.applyRun).toHaveBeenCalledWith(5));
    await waitFor(() => expect(assignApi.board).toHaveBeenCalled());
  });

  it('必要人数を変えると、不足に反映する', async () => {
    show('?slot=1');
    fireEvent.click(await button('必要人数を増やす'));
    await waitFor(() =>
      expect(slotApi.update).toHaveBeenCalledWith(
        1,
        expect.objectContaining({ minPeople: 2, maxPeople: 2 }),
      ),
    );
    expect(screen.getByText(TEXTS.shiftBoard.shortage(3, 3))).toBeTruthy();
  });

  it('スマホでは一覧と下のパネルになり、枠がうまると次の不足へ進む', async () => {
    show('?slot=2', false);
    const sheet = await screen.findByRole('dialog');
    fireEvent.click(
      within(sheet).getByRole('button', { name: TEXTS.shiftBoard.addPerson('佐藤') }),
    );
    await waitFor(() =>
      expect(within(screen.getByRole('dialog')).getByText(/11:00–12:00 受付/)).toBeTruthy(),
    );
  });
});
