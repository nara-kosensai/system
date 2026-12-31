import { describe, expect, it } from 'vitest';
import { adminSteps } from './adminSteps';

type In = Parameters<typeof adminSteps>[0];
const base = (over: Partial<In> = {}): In =>
  ({
    period: { opensAt: null, closesAt: null },
    scopes: { departments: [], posts: [], scopes: [], eventDays: [] },
    status: [],
    slots: [],
    users: [{ id: 1 }],
    assign: { assignments: [], published: [], excludedSlotIds: [], shortages: [], violations: [] },
    run: null,
    ...over,
  }) as unknown as In;
const done = (d: In) => adminSteps(d).map((s) => s.done);
const current = (d: In) => adminSteps(d).find((s) => !s.done)?.title;

describe('adminSteps', () => {
  it('何も無ければ、最初の「ユーザーを登録する」が次', () => {
    expect(current(base())).toBe('ユーザーを登録');
  });
  it('ユーザーが管理者1人だけでは完了にならない', () => {
    expect(done(base())[0]).toBe(false);
    expect(done(base({ users: [{ id: 1 }, { id: 2 }] as In['users'] }))[0]).toBe(true);
  });
  it('枠があれば「持ち場と枠」は完了', () => {
    expect(done(base({ slots: [{ id: 1 }] as In['slots'] }))[1]).toBe(true);
  });
  it('受付期間は、全部門に開始と締切があって初めて完了', () => {
    const dep = (o: string | null, c: string | null) => ({ opensAt: o, closesAt: c });
    const scopes = (deps: unknown[]) =>
      ({ departments: deps, posts: [], scopes: [], eventDays: [] }) as unknown as In['scopes'];
    expect(done(base({ scopes: scopes([dep('a', 'b'), dep('a', null)]) }))[2]).toBe(false);
    expect(done(base({ scopes: scopes([dep('a', 'b')]) }))[2]).toBe(true);
    expect(done(base({ scopes: scopes([]) }))[2]).toBe(false);
  });
  it('割り当てが完了していても、不足か未公開が残っていれば最後の手前は未完了', () => {
    const slot = {
      id: 1,
      departmentId: 1,
      postId: 1,
      startsAt: '2026-11-07T00:00:00Z',
      endsAt: '2026-11-07T01:00:00Z',
    };
    const pair = { ...slot, userId: 1, slotId: 1 };
    const published = (published: unknown[], shortages: unknown[] = []) =>
      done(
        base({
          slots: [slot] as In['slots'],
          assign: {
            assignments: [pair],
            published,
            excludedSlotIds: [],
            shortages,
            violations: [],
          } as unknown as In['assign'],
        }),
      )[5];
    expect(published([])).toBe(false);
    expect(published([pair], [{ slotId: 2, missing: 1 }])).toBe(false);
    expect(published([pair])).toBe(true);
  });
  it('割り当ては、実行が done のときだけ完了', () => {
    const run = (status: string) => ({ status, startedAt: '2026-10-10T00:00:00Z' }) as In['run'];
    expect(done(base({ run: run('failed') }))[4]).toBe(false);
    expect(done(base({ run: run('done') }))[4]).toBe(true);
  });
});
