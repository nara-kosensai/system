import { describe, expect, it } from 'vitest';
import { businessDay, formatTime, formatYen, minutesSince } from './time';

describe('時刻と円の表示', () => {
  it('営業日は日本時間の日付（UTC の前日の 15 時以降は翌日）', () => {
    expect(businessDay(new Date('2026-12-22T14:59:00Z'))).toBe('2026-12-22');
    expect(businessDay(new Date('2026-12-22T15:00:00Z'))).toBe('2026-12-23');
  });

  it('時刻は日本時間の HH:mm、経過分は切り捨て', () => {
    expect(formatTime('2026-12-22T03:05:00Z')).toBe('12:05');
    expect(minutesSince('2026-12-22T00:00:00Z', Date.parse('2026-12-22T00:07:30Z'))).toBe(7);
  });

  it('円は桁区切りで出す', () => {
    expect(formatYen(1200)).toBe('1,200円');
  });
});
