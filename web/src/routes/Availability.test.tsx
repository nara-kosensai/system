// @vitest-environment jsdom
import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AvailabilityData } from '../api';
import { renderRoute } from '../test/renderRoute';
import { Availability } from './Availability';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  availabilityApi: { save: vi.fn() },
  adminAvailabilityApi: { save: vi.fn() },
}));
import { availabilityApi } from '../api';
import { TEXTS } from '@/lib/texts';

const at = (h: number) => new Date(2026, 9, 10, h).toISOString();
const base: AvailabilityData = {
  period: { opensAt: null, closesAt: null },
  open: true,
  days: ['2026-10-10'],
  departments: [
    {
      id: 1,
      name: '総務部',
      open: true,
      opensAt: null,
      closesAt: null,
      days: ['2026-10-10'],
    },
  ],
  slots: [
    { departmentId: 1, startsAt: at(9), endsAt: at(10) },
    { departmentId: 1, startsAt: at(10), endsAt: at(11) },
  ],
  submittedAt: null,
  entries: [],
};

const open = (over: Partial<AvailabilityData> = {}) =>
  renderRoute('/availability', {
    path: '/availability',
    element: <Availability />,
    loaderData: { ...base, ...over },
  });
const cell = (name: string | RegExp) => screen.findByRole('button', { name });
const wantCell = () => cell(/^09:00–10:00 総務部/);
const saveMock = vi.mocked(availabilityApi.save);
const flush = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  saveMock.mockReset().mockResolvedValue(undefined);
  localStorage.clear();
  vi.useFakeTimers({ shouldAdvanceTime: true });
});
afterEach(() => vi.useRealTimers());

describe('提出前（未提出）', () => {
  it('何も選ばなくても、確認してから空の希望で提出できる', async () => {
    open();
    fireEvent.click(await cell(TEXTS.common.confirm));
    expect(screen.getByText(TEXTS.availability.allDay)).toBeInTheDocument();
    const submit = await screen.findByRole('button', { name: TEXTS.common.submit });
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    await flush(0);
    expect(saveMock).toHaveBeenCalledWith([]);
  });

  it('塗っても自動保存はせず、端末に下書きを残す', async () => {
    open();
    fireEvent.click(await wantCell());
    await flush(5000);
    expect(saveMock).not.toHaveBeenCalled();
    const draft: unknown = JSON.parse(localStorage.getItem('availability-draft:me')!);
    expect(draft).toEqual([expect.objectContaining({ type: 'want', departmentId: 1 })]);
  });

  it('提出すると下書きを消す', async () => {
    open();
    fireEvent.click(await wantCell());
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.confirm }));
    expect(screen.getByText('◎ 09:00–10:00 総務部')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.submit }));
    await flush(0);
    expect(saveMock).toHaveBeenCalledWith([
      expect.objectContaining({ type: 'want', departmentId: 1 }),
    ]);
    expect(localStorage.getItem('availability-draft:me')).toBeNull();
  });

  it('下書きがあれば開き直したときに知らせ、「続ける」で復元する', async () => {
    localStorage.setItem(
      'availability-draft:me',
      JSON.stringify([
        {
          type: 'want',
          departmentId: 1,
          start: new Date(at(9)).getTime(),
          end: new Date(at(10)).getTime(),
        },
      ]),
    );
    open();
    expect(await screen.findByText(TEXTS.availability.unsavedInput)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.availability.continue }));
    expect((await wantCell()).getAttribute('aria-pressed')).toBe('true');
    expect(screen.queryByText(TEXTS.availability.unsavedInput)).not.toBeInTheDocument();
  });

  it('「削除する」で下書きを消し、塗り直しにならない', async () => {
    localStorage.setItem(
      'availability-draft:me',
      JSON.stringify([
        {
          type: 'want',
          departmentId: 1,
          start: new Date(at(9)).getTime(),
          end: new Date(at(10)).getTime(),
        },
      ]),
    );
    open();
    await screen.findByText(TEXTS.availability.unsavedInput);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.delete }));
    expect(localStorage.getItem('availability-draft:me')).toBeNull();
    expect((await wantCell()).getAttribute('aria-pressed')).toBe('false');
  });

  it('空の下書きや保存済みと同じ下書きでは知らせない', async () => {
    localStorage.setItem('availability-draft:me', '[]');
    open();
    await wantCell();
    expect(screen.queryByText(TEXTS.availability.unsavedInput)).not.toBeInTheDocument();
  });

  it('壊れた下書きがあっても画面は開ける', async () => {
    localStorage.setItem('availability-draft:me', '{not json');
    open();
    expect(await wantCell()).toBeInTheDocument();
  });
});

describe('提出後（自動保存）', () => {
  const submitted = { submittedAt: new Date(2026, 9, 1).toISOString() };

  it('変更の1秒後に自動で保存する（それより前には保存しない）', async () => {
    open(submitted);
    fireEvent.click(await wantCell());
    await flush(900);
    expect(saveMock).not.toHaveBeenCalled();
    await flush(200);
    expect(saveMock).toHaveBeenCalledTimes(1);
    expect(saveMock).toHaveBeenCalledWith([
      expect.objectContaining({ type: 'want', departmentId: 1 }),
    ]);
    expect(await screen.findByText(TEXTS.availability.saved)).toBeInTheDocument();
  });

  it('続けて操作しても、保存は最後の1回にまとまる', async () => {
    open(submitted);
    fireEvent.click(await wantCell());
    await flush(600);
    fireEvent.click(await cell(/^10:00–11:00 総務部/));
    await flush(600);
    expect(saveMock).not.toHaveBeenCalled();
    await flush(500);
    expect(saveMock).toHaveBeenCalledTimes(1);
    expect(saveMock.mock.calls[0]![0]).toHaveLength(1); // 2つの枠は結合される
  });

  it('保存し終えたあとは、同じ内容を送り直さない', async () => {
    open(submitted);
    fireEvent.click(await wantCell());
    await flush(1500);
    await flush(5000);
    expect(saveMock).toHaveBeenCalledTimes(1);
  });

  it('失敗したら、その旨を出し、保存ボタンで再送できる', async () => {
    saveMock.mockRejectedValueOnce(new Error('network'));
    open(submitted);
    fireEvent.click(await wantCell());
    await flush(1200);
    expect(await screen.findByText(TEXTS.common.saveFailed)).toBeInTheDocument();
    // 失敗のあとは自動では再送しない
    await flush(5000);
    expect(saveMock).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await flush(0);
    expect(saveMock).toHaveBeenCalledTimes(2);
  });

  it('変更がなければ、保存のボタンを出さない', async () => {
    open(submitted);
    await wantCell();
    expect(screen.queryByRole('button', { name: TEXTS.common.save })).not.toBeInTheDocument();
  });
});

describe('時間ごとの入力', () => {
  const draft = () =>
    (
      JSON.parse(localStorage.getItem('availability-draft:me') ?? '[]') as {
        type: string;
        start: number;
        end: number;
      }[]
    ).map((e) => [e.type, new Date(e.start).getHours(), new Date(e.end).getHours()]);

  it('「終日」で1日中入れないにし、もう一度押すと戻る', async () => {
    open();
    fireEvent.click(await cell(/終日/));
    expect(draft()).toEqual([['ng', 9, 11]]);
    expect(await wantCell()).toBeDisabled(); // 入れない時間は、入りたいを選べない
    fireEvent.click(await cell(/終日/));
    expect(await wantCell()).toBeEnabled();
  });

  it('1時間の途中で切れる入力は「一部」と示し、押すと1時間にそろえる', async () => {
    open({
      submittedAt: at(1),
      entries: [
        {
          type: 'want',
          departmentId: 1,
          startsAt: at(9),
          endsAt: new Date(2026, 9, 10, 9, 30).toISOString(),
        },
      ],
    });
    fireEvent.click(await cell(/^09:00–10:00 総務部に入りたい（一部）$/));
    await flush(1100);
    expect(saveMock).toHaveBeenCalledWith([
      { type: 'want', departmentId: 1, startsAt: at(9), endsAt: at(10) },
    ]);
  });

  it('日を順に進み、確認から前の日に戻れる', async () => {
    const at2 = (h: number) => new Date(2026, 9, 11, h).toISOString();
    open({
      days: ['2026-10-10', '2026-10-11'],
      slots: [...base.slots, { departmentId: 1, startsAt: at2(13), endsAt: at2(14) }],
    });
    fireEvent.click(await cell(/^次へ$/));
    expect(await cell(/^13:00–14:00 入れない$/)).toBeInTheDocument();
    fireEvent.click(await cell(TEXTS.common.confirm));
    fireEvent.click(await cell(/^10\/10\(土\)を修正$/));
    expect(await wantCell()).toBeInTheDocument();
  });
});

describe('受付期間外', () => {
  it('提出も自動保存もできない', async () => {
    open({
      open: false,
      submittedAt: new Date(2026, 9, 1).toISOString(),
      departments: [{ ...base.departments[0]!, open: false }],
    });
    expect(await screen.findByText(TEXTS.availability.outsidePeriod)).toBeInTheDocument();
    const c = await wantCell();
    expect(c).toBeDisabled();
    fireEvent.click(c);
    await flush(3000);
    expect(saveMock).not.toHaveBeenCalled();
  });
});
