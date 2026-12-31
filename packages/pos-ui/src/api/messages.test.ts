import { describe, expect, it } from 'vitest';
import { ApiFailure, NetworkError } from './client';
import { messageFor } from './messages';

describe('messageFor', () => {
  it('通信の失敗は、電波とやり直しを言う', () => {
    expect(messageFor(new NetworkError('x'))).toMatch(/通信に失敗/);
  });

  it('403 の店長だけの操作は、役割の文言にする（API の 403 を分かりやすく）', () => {
    expect(messageFor(new ApiFailure(403, 'forbidden', ''))).toMatch(/役割/);
    expect(messageFor(new ApiFailure(403, 'pos-locked', ''))).toMatch(/固定/);
  });

  it('既知の問題（品切れ・受付停止）は、その文言にする', () => {
    expect(messageFor(new ApiFailure(409, 'pos-sold-out', ''))).toMatch(/品切れ/);
    expect(messageFor(new ApiFailure(409, 'pos-mobile-closed', ''))).toMatch(/受付停止中/);
  });
});
