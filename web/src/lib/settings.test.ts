import { describe, expect, it } from 'vitest';
import { hasSample, fileSampleHref } from './submissions';
import { WITHDRAW_PHRASE } from './settings';
import { urlBase64ToUint8Array } from './settings';

describe('設定の補助', () => {
  it('Base64URL の公開鍵を、バイト列にする', () => {
    // "hello" の Base64URL（パディングなし）
    const bytes = urlBase64ToUint8Array('aGVsbG8');
    expect(Array.from(bytes)).toEqual([104, 101, 108, 108, 111]);
  });

  it('退会の確認の言葉は、決まったものだけ', () => {
    expect(WITHDRAW_PHRASE).toBe('退会します');
  });

  it('見本は Word・Excel だけ出す', () => {
    expect(hasSample('申請書.docx')).toBe(true);
    expect(hasSample('予算.XLSX')).toBe(true);
    expect(hasSample('写真.png')).toBe(false);
    expect(hasSample('report.pdf')).toBe(false);
  });

  it('見本の URL は添付の id をエンコードする', () => {
    expect(fileSampleHref('a/b')).toBe('/api/v1/files/a%2Fb/preview');
  });
});
