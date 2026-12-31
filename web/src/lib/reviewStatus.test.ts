import { describe, expect, it } from 'vitest';
import type { MatrixRow } from './reviews';
import {
  cellViewOf,
  matrixFilterOf,
  rowsFor,
  statusHref,
  statusQueryOf,
  summaryOf,
  visibleRange,
} from './reviewStatus';

const UUID = '6f1c1d2e-3a4b-4c5d-8e9f-0a1b2c3d4e5f';

describe('状況の絞り込み（URL）', () => {
  it('URL の値を読む。知らない値や壊れた値は捨てる', () => {
    const q = statusQueryOf(`?edition=${UUID}&kind=shop&cell=bogus&due=9&mine=1&dept=x`);
    expect(q).toEqual({
      edition: UUID,
      kind: 'shop',
      ownerDepartmentId: undefined,
      participationStatus: undefined,
      cellStatus: undefined,
      dueWithinDays: undefined,
      mine: true,
    });
  });

  it('変えた項目だけ上書きして URL を作る。空の値は付けない', () => {
    const q = statusQueryOf(`?edition=${UUID}&kind=shop`);
    expect(statusHref(q, { kind: undefined, dueWithinDays: 7 })).toBe(
      `/review/status?edition=${UUID}&due=7`,
    );
    expect(statusHref(statusQueryOf(''), {})).toBe('/review/status');
  });

  it('API へは「自分が審査できる」を送らない', () => {
    const f = matrixFilterOf(statusQueryOf(`?mine=1&cell=submitted&due=14`));
    expect(f).toEqual({ cellStatus: 'submitted', dueWithinDays: 14 });
  });
});

describe('行の絞り込み（自分が審査できるもの）', () => {
  const cell = (reviewable: boolean) => ({
    requirementId: 'r',
    submissionId: 's',
    status: 'submitted' as const,
    late: false,
    reviewable,
    readable: true,
  });
  const row = (id: string, reviewable: boolean): MatrixRow => ({
    participationId: id,
    organizationName: 'o',
    participationName: 'p',
    kind: 'shop',
    status: 'ready',
    cells: [cell(reviewable)],
  });
  const rows = [row('a', true), row('b', false)];

  it('mine のときだけ、審査できるセルを持つ行に絞る', () => {
    expect(rowsFor(rows, statusQueryOf(''))).toHaveLength(2);
    expect(rowsFor(rows, statusQueryOf('?mine=1')).map((r) => r.participationId)).toEqual(['a']);
  });
});

describe('セルの見せ方', () => {
  it('状態ごとに記号と文字を決める（対象外は —）', () => {
    expect(cellViewOf({ status: 'approved' })).toMatchObject({ symbol: '✓', label: '承認済み' });
    expect(cellViewOf({ status: 'not_applicable' })).toMatchObject({
      symbol: '—',
      label: '対象外',
    });
  });
});

describe('仮想化の表示範囲', () => {
  it('見える行と上下の余白の行だけを返す', () => {
    expect(visibleRange(0, 520, 52, 1000, 2)).toEqual({ start: 0, end: 12 });
    expect(visibleRange(52 * 100, 520, 52, 1000, 2)).toEqual({ start: 98, end: 112 });
  });
  it('行が少ないときは全部、末尾も超えない', () => {
    expect(visibleRange(0, 520, 52, 3)).toEqual({ start: 0, end: 3 });
    expect(visibleRange(52 * 999, 520, 52, 1000)).toEqual({ start: 993, end: 1000 });
    expect(visibleRange(0, 520, 52, 0)).toEqual({ start: 0, end: 0 });
  });
});

// 状況の上の数: 審査待ち（提出済・審査中）・直し待ち・承認済み・遅れ（承認されていない遅れのセル）
describe('summaryOf', () => {
  it('セルの状態ごとに数える', () => {
    const cell = (status: string, late = false) => ({ status, late }) as never;
    const s = summaryOf([
      { cells: [cell('submitted'), cell('reviewing', true), cell('returned', true)] },
      { cells: [cell('approved', true), cell('draft')] },
    ]);
    expect(s).toEqual({ late: 2, waiting: 2, fixing: 1, approved: 1 });
  });
});

// 上の数を押すと、その状態のセルを持つ行だけに絞る（URL の sum に持つ）
describe('summary filter', () => {
  it('sum を URL に持ち、その状態の行だけ残す', () => {
    const row = (id: string, status: string) =>
      ({ participationId: id, cells: [{ status, late: false, reviewable: false }] }) as unknown as MatrixRow;
    const rows = [row('a', 'returned'), row('b', 'approved')];
    const q = statusQueryOf('sum=fixing');
    expect(q.summary).toBe('fixing');
    expect(rowsFor(rows, q).map((r) => r.participationId)).toEqual(['a']);
    expect(statusHref(q, { summary: undefined })).toBe('/review/status');
  });
});
