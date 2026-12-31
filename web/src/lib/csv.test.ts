import { describe, expect, it } from 'vitest';
import { csvCell } from './csv';

describe('csvCell', () => {
  it('引用符で囲み、中の引用符は二重にする', () => {
    expect(csvCell('a"b')).toBe('"a""b"');
    expect(csvCell('総務部')).toBe('"総務部"');
    expect(csvCell('')).toBe('""');
  });
  it.each(['=1+1', '+1', '-1', '@SUM(A1)', '\t=1', '\r=1'])(
    '数式になる先頭 %j は無害にする',
    (v) => {
      expect(csvCell(v).startsWith(`"'`)).toBe(true);
    },
  );
  it('途中にある記号や、ふつうの文字はそのまま', () => {
    expect(csvCell('a=b')).toBe('"a=b"');
    expect(csvCell('09:00')).toBe('"09:00"');
  });
});
