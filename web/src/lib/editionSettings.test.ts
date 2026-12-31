import { describe, expect, it } from 'vitest';
import type { AdminFiscalYear } from '@/lib/documentsAdmin';
import {
  addDays,
  type BusinessCalendarDay,
  type HeadcountRow,
  extraSchemaError,
  headcountErrors,
  headcountRows,
  holidayError,
  holidayRange,
  nextYearOf,
  toHeadcountRules,
  type EditionDetail,
} from './editionSettings';

const y = (number: number, extra: Partial<EditionDetail> = {}): EditionDetail => ({
  id: `y${number}`,
  number,
  name: `${number}年度`,
  status: 'prep',
  isCurrent: false,
  days: [],
  ...extra,
});

describe('年度の詳細の検査（10-FR-47・33・04・12-FR-22）', () => {
  it('人数: 決めた役割だけを送り、上限 0 は無制限として通す', () => {
    const rows = headcountRows([{ role: 'cook', min: 2, max: 0 }]);
    expect(headcountErrors(rows).valid).toBe(true);
    expect(toHeadcountRules(rows)).toEqual([{ role: 'cook', min: 2, max: 0 }]);
  });

  it('人数: 上限が下限より小さい・整数でない・空はその役割だけ止める', () => {
    const rows = headcountRows([]).map((r): HeadcountRow =>
      r.role === 'cook'
        ? { ...r, enabled: true, min: 5, max: 3 }
        : r.role === 'seller'
          ? { ...r, enabled: true, min: 1.5, max: 2 }
          : r.role === 'member'
            ? { ...r, enabled: true, min: '', max: 2 }
            : r,
    );
    const { rows: msgs, valid } = headcountErrors(rows);
    expect(valid).toBe(false);
    expect(msgs.filter((m) => m !== null)).toHaveLength(3);
  });

  it('追加項目: JSON が壊れていれば止め、オブジェクトなら通す', () => {
    expect(extraSchemaError('{"type":')).toMatch(/JSON/);
    expect(extraSchemaError('[1]')).toMatch(/オブジェクト/);
    expect(extraSchemaError('{"type":"object"}')).toBeNull();
  });

  it('休業日: 同じ日の二重は止め、営業日に戻した日は追加できる', () => {
    const existing: BusinessCalendarDay[] = [{ day: '2026-12-05', isHoliday: true, note: '' }];
    expect(holidayError('2026-12-05', existing)).toMatch(/すでに/);
    expect(
      holidayError('2026-12-05', [{ day: '2026-12-05', isHoliday: false, note: '' }]),
    ).toBeNull();
    expect(holidayError('', existing)).toMatch(/日付/);
  });

  it('休業日の範囲: 準備の開始から会期の最終日の次の日まで（to は含まない）', () => {
    expect(
      holidayRange(y(2, { prepFrom: '2026-11-30', days: ['2026-12-06', '2026-12-05'] })),
    ).toEqual({ from: '2026-11-30', to: '2026-12-07' });
    expect(holidayRange(y(3))).toBeNull();
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
  });

  it('次の年度: 回の番号が一つ後（なければ最も近い後）。最後の回は null', () => {
    const years = [y(1), y(3), y(2)];
    expect(nextYearOf(years, y(1))?.number).toBe(2);
    expect(nextYearOf(years, y(3))).toBeNull();
    const ai: AdminFiscalYear = y(2);
    expect(nextYearOf(years, ai)?.number).toBe(3);
  });
});
